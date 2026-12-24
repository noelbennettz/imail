package smtp_server

import (
	"bytes"
	"database/sql"
	oerrors "errors"
	"io"
	"net"
	"strings"
	"time"

	smtplib "github.com/emersion/go-smtp"
	"github.com/mileusna/spf"
	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/consts"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/listen/imap_server"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/quota"
	"github.com/noelbennettz/imail/services/rule"
	"github.com/noelbennettz/imail/utils/array"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cast"
)

// DropUnknownRecipientEmails is a code-level feature switch
// When set to true, mail addressed to non-existent users is dropped and never stored in the database
// This effectively prevents spam produced by scanners from landing in the first user's (admin's) mailbox
// Note: this switch can only be changed by editing the code, it is not exposed as user configuration
const DropUnknownRecipientEmails = true

func (s *Session) Data(r io.Reader) error {
	ctx := s.Ctx

	log.WithContext(ctx).Debugf("Email received")

	emailData, err := io.ReadAll(r)
	if err != nil {
		log.WithContext(ctx).Error("Unable to read email content", err)
		return err
	}
	s.RawEmailData = emailData

	email := parsemail.NewEmailFromReader(s.To, bytes.NewReader(emailData), len(emailData))
	if email == nil {
		// Not a message at all: a permanent failure, so a broken sender does not
		// keep retrying the same bytes.
		return &smtplib.SMTPError{
			Code:         554,
			EnhancedCode: smtplib.EnhancedCode{5, 6, 0},
			Message:      "message could not be parsed",
		}
	}

	if s.From != "" {
		from := parsemail.BuilderUser(s.From)
		if email.From == nil {
			email.From = from
		}
		if email.From.EmailAddress != from.EmailAddress {
			// The from in the protocol does not match the from in the message content, treat it as spam
			// log.WithContext(s.Ctx).Infof("Spam, rejecting mail")
			// return nil
		}
	}

	// Receiving vs. sending: any authenticated session is treated as outbound.
	if s.Ctx.UserID > 0 {
		account, fromDomain := email.From.GetDomainAccount()
		fromDomain = strings.ToLower(strings.TrimSpace(fromDomain))
		isAlias := config.Instance.IsAliasOf(email.From.EmailAddress, ctx.UserAccount)
		if account != ctx.UserAccount && !ctx.IsAdmin && !isAlias {
			return oerrors.New("no auth")
		}
		if fromDomain == "" || !array.InArray(fromDomain, config.Instance.Domains) {
			return oerrors.New("no auth: sender domain is not configured")
		}
		if ctx.UserDomain != "" && !strings.EqualFold(fromDomain, ctx.UserDomain) && !isAlias {
			return oerrors.New("no auth: sender domain does not belong to this mailbox")
		}

		return s.deliverOutgoingEmail(email)

	} else {
		// Inbound mail
		var dkimStatus, SPFStatus bool

		// DKIM validation
		dkimStatus = parsemail.Check(ctx, bytes.NewReader(emailData))

		SPFStatus = spfCheck(s.RemoteAddress.String(), envelopeSender(email, s.From))

		fromDomain := ""
		if email.From != nil {
			_, fromDomain = email.From.GetDomainAccount()
		}
		fromDomain = strings.ToLower(strings.TrimSpace(fromDomain))
		_, envelopeDomain := splitAddress(s.From)
		envelopeDomain = strings.ToLower(strings.TrimSpace(envelopeDomain))
		spoofed := (array.InArray(fromDomain, config.Instance.Domains) || array.InArray(envelopeDomain, config.Instance.Domains)) && !SPFStatus
		if spoofed {
			dkimStatus = false
		}
		email.Authentication = parsemail.NewEmailAuthentication(SPFStatus, dkimStatus)

		users, dbEmail, saveErr := saveEmail(ctx, len(emailData), emailData, email, 0, 0, s.To, SPFStatus, dkimStatus, nil)
		if saveErr != nil {
			log.WithContext(ctx).Errorf("CRITICAL audit_event=initial_persist_failed direction=inbound msg_id=%q error=%v", email.MsgID, saveErr)
			var smtpErr *smtplib.SMTPError
			if oerrors.As(saveErr, &smtpErr) {
				return smtpErr
			}
			return localPersistenceSMTPError()
		}

		if email.MessageId > 0 {
			// Classify before the rules run: a rule that files the message
			// somewhere else is the owner's explicit choice and must win.
			classifyInbound(ctx, users, email, dbEmail, SPFStatus, dkimStatus, spoofed)
			log.WithContext(ctx).Debugf("Start executing mail rules!")
			for _, user := range users {
				// Execute the mail rules
				rs := rule.GetAllRules(ctx, user.ID)
				for _, r := range rs {
					if rule.MatchRule(ctx, r, email) {
						rule.DoRule(ctx, r, email, user, emailData)
					}
				}
			}
		}

		log.WithContext(ctx).Debugf("Persisting received mail completed")
		var ue []*models.UserEmail
		err = db.Instance.Table(&models.UserEmail{}).Where("email_id=?", email.MessageId).Find(&ue)
		if err != nil {
			log.WithContext(ctx).Errorf("sql Error :%+v", err)
		}

		// Notify via IDLE command
		for _, user := range users {
			imap_server.IdleNotice(ctx, user.ID, dbEmail)
		}

	}

	return nil
}

// saveEmail writes the message, its mailbox relations and - for outbound mail
// with remote recipients - the outbound queue row in one transaction.
func saveEmail(ctx *context.Context, size int, rawMIME []byte, email *parsemail.Email, sendUserID int, emailType int, reallyTo []string, SPFStatus, dkimStatus bool, enqueue *outboundQueue) ([]*models.User, *models.Email, error) {
	if email == nil {
		return nil, nil, oerrors.New("email is missing")
	}
	if email.From == nil {
		return nil, nil, oerrors.New("email sender is missing")
	}
	if emailType == int(consts.EmailTypeReceive) && email.Authentication != nil {
		SPFStatus = email.Authentication.SPFPassed
		dkimStatus = email.Authentication.DKIMPassed
	}

	users, drop, err := resolveIncomingUsers(ctx, email, emailType, reallyTo, SPFStatus, dkimStatus)
	if err != nil || drop {
		return users, nil, err
	}

	msgID := email.MsgID
	if msgID == "" {
		msgID = parsemail.GenerateMsgID(config.Instance.Domain)
	}
	if email.Size == 0 {
		email.Size = size
	}

	modelEmail := models.Email{
		Type:         cast.ToInt8(emailType),
		Subject:      email.Subject,
		ReplyTo:      json2string(email.ReplyTo),
		FromName:     email.From.Name,
		FromAddress:  email.From.EmailAddress,
		To:           json2string(email.To),
		Bcc:          json2string(email.Bcc),
		Cc:           json2string(email.Cc),
		Text:         sql.NullString{String: string(email.Text), Valid: true},
		Html:         sql.NullString{String: string(email.HTML), Valid: true},
		Sender:       json2string(email.Sender),
		Attachments:  json2string(email.Attachments),
		RawMIME:      string(rawMIME),
		Size:         email.Size,
		SPFCheck:     boolInt8(SPFStatus),
		DKIMCheck:    boolInt8(dkimStatus),
		SendUserID:   sendUserID,
		SendDate:     time.Now(),
		Status:       cast.ToInt8(email.Status),
		CreateTime:   time.Now(),
		CronSendTime: time.Now(),
		MsgID:        msgID,
		ThreadRefs:   json2string(threadReferences(email)),
	}

	var userIDs []int
	if emailType == int(consts.EmailTypeReceive) {
		for _, user := range users {
			userIDs = append(userIDs, user.ID)
		}
	} else {
		modelEmail.Status = consts.EmailStatusDeliveryPending
		modelEmail.Error = sql.NullString{String: deliveryPendingError, Valid: true}
		userIDs = []int{sendUserID}
	}

	// Enforce mailbox capacity before writing the message.
	quotaUsers := users
	if emailType != int(consts.EmailTypeReceive) {
		var owner models.User
		if _, ownerErr := db.Instance.ID(sendUserID).Get(&owner); ownerErr == nil {
			quotaUsers = []*models.User{&owner}
		}
	}
	if err := quota.Check(quotaUsers, modelEmail.Size); err != nil {
		log.WithContext(ctx).Warnf("quota rejected message for %v: %v", userIDs, err)
		return users, nil, &smtplib.SMTPError{
			Code:         452,
			EnhancedCode: smtplib.EnhancedCode{4, 2, 2},
			Message:      "Mailbox quota exceeded",
		}
	}

	log.WithContext(ctx).Debugf("Saving to database!")
	saved, err := persistInitialAudit(ctx, modelEmail, userIDs, enqueue)
	if err != nil {
		return users, nil, err
	}
	email.MessageId = cast.ToInt64(saved.Id)
	email.MsgID = saved.MsgID
	return users, saved, nil
}

// threadReferences is the chain a message answers: the References header when
// the sender sent one, and the In-Reply-To id when it did not. Stored as a JSON
// array so a thread is rebuilt from ids, not from the subject line.
func threadReferences(email *parsemail.Email) []string {
	refs := make([]string, 0, len(email.References)+1)
	seen := map[string]bool{}
	for _, id := range email.References {
		if id != "" && !seen[id] {
			seen[id] = true
			refs = append(refs, id)
		}
	}
	if email.InReplyTo != "" && !seen[email.InReplyTo] {
		refs = append(refs, email.InReplyTo)
	}
	return refs
}

// envelopeSender is the address SPF must authenticate: the SMTP MAIL FROM,
// falling back to the From header only when the envelope is empty.
func envelopeSender(email *parsemail.Email, envelope string) string {
	if strings.TrimSpace(envelope) != "" {
		return strings.TrimSpace(envelope)
	}
	if email != nil && email.From != nil {
		return email.From.EmailAddress
	}
	return ""
}

func splitAddress(address string) (account, domain string) {
	address = strings.TrimSpace(address)
	account, domain, found := strings.Cut(address, "@")
	if !found {
		return "", ""
	}
	return strings.TrimSpace(account), strings.TrimSpace(domain)
}

func spfCheck(remoteAddress, sender string) bool {
	// spf validation. The remote address is host:port on both stacks
	// ("1.2.3.4:25" and "[2001:db8::1]:25"), and an IPv6 zone may be attached.
	host := remoteAddress
	if h, _, err := net.SplitHostPort(remoteAddress); err == nil {
		host = h
	}
	if zone := strings.LastIndex(host, "%"); zone >= 0 {
		host = host[:zone]
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	if ip == nil {
		log.Debugf("spfCheck: cannot parse remote address %q", remoteAddress)
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		ip = v4
	}

	// Only a globally routable sender address can authenticate with SPF. A
	// private, loopback, link-local or unspecified peer is never proof that the
	// envelope sender is authorised to send for the domain.
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return false
	}

	_, domain := splitAddress(sender)
	if domain == "" {
		return false
	}

	res := spf.CheckHost(ip, strings.ToLower(domain), sender, "")
	// spf.None means the domain publishes no SPF record, which is not a pass.
	return res == spf.Pass
}
