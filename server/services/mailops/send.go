package mailops

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/consts"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/queue"
	"github.com/noelbennettz/imail/services/quota"
	"github.com/noelbennettz/imail/utils/array"
	"github.com/noelbennettz/imail/utils/context"
	"github.com/noelbennettz/imail/utils/send"
	log "github.com/sirupsen/logrus"
	"xorm.io/xorm"
)

type SendUser struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

type SendAttachment struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

// SendRequest is the composer payload shared by the web editor and the API.
type SendRequest struct {
	ReplyTo     []SendUser       `json:"reply_to"`
	From        SendUser         `json:"from"`
	To          []SendUser       `json:"to"`
	Bcc         []SendUser       `json:"bcc"`
	Cc          []SendUser       `json:"cc"`
	Subject     string           `json:"subject"`
	Text        string           `json:"text"`   // Plaintext message (optional)
	HTML        string           `json:"html"`   // Html message (optional)
	Sender      SendUser         `json:"sender"` // override From as SMTP envelope sender (optional)
	ReadReceipt []string         `json:"read_receipt"`
	Attachments []SendAttachment `json:"attrs"`
	// HoldSeconds delays delivery, which gives the sender a window to undo the
	// send before any remote server has seen the message. It is capped: a long
	// hold would be a scheduled send, which this server does not offer.
	HoldSeconds int `json:"hold_seconds"`
}

// maxSendHold bounds the undo window. A longer delay would be a scheduled send,
// and the queue is not a scheduler.
const maxSendHold = 60 * time.Second

// webmailPendingError marks a composed message that is waiting in the outbound
// queue, so the sent folder shows why it is not marked sent yet.
const webmailPendingError = "waiting for delivery to other servers"

// Send validates, renders and queues one outbound message. The sent copy, its
// mailbox relation and the queue rows commit together.
func Send(ctx *context.Context, reqData SendRequest) (map[string]any, error) {
	if reqData.From.Email != "" {
		infos := strings.Split(reqData.From.Email, "@")
		if len(infos) != 2 || !array.InArray(infos[1], config.Instance.Domains) {
			return nil, invalid("params error")
		}
		// An alias belongs to the mailbox it delivers to, so its owner may send
		// from it. This is also what keeps SPF/DKIM alignment honest: the server
		// signs the alias domain, which it hosts.
		if !ctx.IsAdmin && !strings.EqualFold(infos[0], ctx.UserAccount) && !config.Instance.IsAliasOf(reqData.From.Email, ctx.UserAccount) {
			return nil, invalid("params error")
		}
		if !ctx.IsAdmin && ctx.UserDomain != "" && !strings.EqualFold(infos[1], ctx.UserDomain) && !config.Instance.IsAliasOf(reqData.From.Email, ctx.UserAccount) {
			return nil, invalid("sender domain is not assigned to this mailbox")
		}
	}

	if reqData.From.Email == "" {
		domain := config.Instance.Domain
		if ctx.UserDomain != "" {
			domain = ctx.UserDomain
		}
		reqData.From.Email = ctx.UserAccount + "@" + domain
	}
	if reqData.From.Email == "" {
		return nil, invalid("sender is required")
	}
	if reqData.From.Name == "" {
		reqData.From.Name = ctx.UserName
	}
	if reqData.Subject == "" {
		return nil, invalid("subject is required")
	}
	if len(reqData.To) <= 0 {
		return nil, invalid("recipient is required")
	}
	if len(reqData.To)+len(reqData.Cc)+len(reqData.Bcc) > 50 {
		return nil, invalid("too many recipients (at most 50)")
	}

	e := &parsemail.Email{}
	for _, to := range reqData.To {
		e.To = append(e.To, &parsemail.User{Name: to.Name, EmailAddress: to.Email})
	}
	for _, bcc := range reqData.Bcc {
		e.Bcc = append(e.Bcc, &parsemail.User{Name: bcc.Name, EmailAddress: bcc.Email})
	}
	for _, cc := range reqData.Cc {
		e.Cc = append(e.Cc, &parsemail.User{Name: cc.Name, EmailAddress: cc.Email})
	}
	e.From = &parsemail.User{Name: reqData.From.Name, EmailAddress: reqData.From.Email}
	if reqData.Sender.Email != "" {
		e.Sender = &parsemail.User{Name: reqData.Sender.Name, EmailAddress: reqData.Sender.Email}
	} else {
		e.Sender = &parsemail.User{Name: reqData.From.Name, EmailAddress: reqData.From.Email}
	}
	e.Text = []byte(reqData.Text)
	e.HTML = []byte(reqData.HTML)
	e.Subject = reqData.Subject
	for _, att := range reqData.Attachments {
		att.Data = strings.TrimPrefix(att.Data, "data:")
		infos := strings.SplitN(att.Data, ";", 2)
		if len(infos) != 2 {
			return nil, invalid("attachment data is malformed")
		}
		contentType := infos[0]
		content := strings.TrimPrefix(infos[1], "base64,")
		decoded, err := base64.StdEncoding.DecodeString(content)
		if err != nil {
			log.WithContext(ctx).Errorf("attachment decoding error! %v", err)
			return nil, invalid("attachment data is malformed")
		}
		e.Attachments = append(e.Attachments, &parsemail.Attachment{
			Filename:    att.Name,
			ContentType: contentType,
			Content:     decoded,
		})
	}

	// The message is rendered once: the stored copy and the queue rows must
	// carry exactly the bytes that are delivered.
	rawMIME := e.BuildBytes(ctx, true)
	modelSize := len(rawMIME)
	// The sender's stored copy counts against their quota like any other
	// mailbox row. Without this an account could exceed its quota freely by
	// sending (or holding) large messages.
	var owner models.User
	if hasOwner, ownerErr := db.Instance.ID(ctx.UserID).Get(&owner); ownerErr != nil {
		return nil, ownerErr
	} else if hasOwner {
		if err := quota.Check([]*models.User{&owner}, modelSize); err != nil {
			return nil, invalid("mailbox quota exceeded")
		}
	}
	// Every envelope recipient is queued, local mailboxes included: the queue
	// row commits with the message, so nothing depends on an inline delivery
	// that would be lost if the process stopped right after the commit.
	_, allRecipients := send.SplitRecipients(
		append(append(append([]*parsemail.User{}, e.To...), e.Cc...), e.Bcc...),
		nil,
	)
	queued := len(allRecipients) > 0

	hold := time.Duration(reqData.HoldSeconds) * time.Second
	if hold < 0 {
		hold = 0
	}
	if hold > maxSendHold {
		hold = maxSendHold
	}
	if !queued {
		hold = 0
	}

	initialStatus := int8(consts.EmailStatusSent)
	initialError := sql.NullString{}
	if queued {
		initialStatus = consts.EmailStatusDeliveryPending
		initialError = sql.NullString{String: webmailPendingError, Valid: true}
	}

	modelEmail := models.Email{
		Type:         consts.EmailTypeSend,
		Subject:      e.Subject,
		ReplyTo:      jsonString(e.ReplyTo),
		FromName:     e.From.Name,
		FromAddress:  e.From.EmailAddress,
		To:           jsonString(e.To),
		Bcc:          jsonString(e.Bcc),
		Cc:           jsonString(e.Cc),
		Text:         sql.NullString{String: string(e.Text), Valid: true},
		Html:         sql.NullString{String: string(e.HTML), Valid: true},
		Sender:       jsonString(e.Sender),
		Attachments:  jsonString(e.Attachments),
		RawMIME:      string(rawMIME),
		Size:         modelSize,
		SPFCheck:     1,
		DKIMCheck:    1,
		SendUserID:   ctx.UserID,
		SendDate:     time.Now(),
		CronSendTime: time.Now(),
		Status:       initialStatus,
		CreateTime:   time.Now(),
		MsgID:        parsemail.GenerateMsgID(config.Instance.Domain),
		Error:        initialError,
	}

	err := db.Transaction(db.Instance, func(session *xorm.Session) error {
		if _, err := session.Insert(&modelEmail); err != nil {
			return err
		}
		if modelEmail.Id <= 0 {
			return errors.New("email insert returned no id")
		}
		relation := models.UserEmail{
			UserID:  ctx.UserID,
			EmailID: modelEmail.Id,
			Status:  modelEmail.Status,
			IsRead:  1,
		}
		if _, err := session.Insert(&relation); err != nil {
			return err
		}
		if !queued {
			return nil
		}
		entries, err := queue.Entries(modelEmail.Id, modelEmail.MsgID, e.From.EmailAddress, allRecipients, time.Now())
		if err != nil {
			return err
		}
		if hold > 0 {
			for i := range entries {
				entries[i].NextAttempt = entries[i].NextAttempt.Add(hold)
			}
		}
		for i := range entries {
			if _, err := session.Insert(&entries[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		log.WithContext(ctx).Errorf("CRITICAL audit_event=initial_persist_failed direction=webmail msg_id=%q error=%v", modelEmail.MsgID, err)
		return nil, err
	}

	log.WithContext(ctx).Infof("Message %d queued for %d recipient(s)", modelEmail.Id, len(allRecipients))
	return map[string]any{
		"id":           modelEmail.Id,
		"hold_seconds": int(hold / time.Second),
	}, nil
}

func jsonString(d any) string {
	by, _ := json.Marshal(d)
	return string(by)
}
