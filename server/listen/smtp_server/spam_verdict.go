package smtp_server

import (
	"strings"

	"github.com/noelbennettz/imail/consts"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/spam"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

// senderRules fetches the owner's allow/block entries for one address across
// the given mailboxes in a single query.
func senderRules(userIDs []int, address string) map[int]spam.SenderRule {
	rules := map[int]spam.SenderRule{}
	if len(userIDs) == 0 || address == "" {
		return rules
	}
	var rows []models.SenderList
	err := db.Instance.In("user_id", userIDs).Where("address = ?", strings.ToLower(address)).Find(&rows)
	if err != nil {
		log.Errorf("read sender list: %v", err)
		return rules
	}
	for _, row := range rows {
		if row.Kind == models.SenderAllowed {
			rules[row.UserID] = spam.SenderAllowedByUser
		} else {
			rules[row.UserID] = spam.SenderBlockedByUser
		}
	}
	return rules
}

// classifyInbound applies the spam verdict to a freshly stored message.
//
// The message row is shared between recipients, so the score and reason live
// there, while the junk state is per mailbox: one member blocking a sender does
// not move the mail for everyone else.
func classifyInbound(ctx *context.Context, users []*models.User, email *parsemail.Email, saved *models.Email, spfPassed, dkimPassed, spoofed bool) {
	if saved == nil || email == nil || email.From == nil {
		return
	}
	_, fromDomain := email.From.GetDomainAccount()

	userIDs := make([]int, 0, len(users))
	for _, user := range users {
		userIDs = append(userIDs, user.ID)
	}
	rules := senderRules(userIDs, email.From.EmailAddress)

	policy := spam.DMARC(ctx, fromDomain)

	// The message-level verdict uses no owner and no list: it records what the
	// server measured, which is what the reader sees as an explanation.
	measured := spam.Evaluate(spam.Input{
		FromDomain:         fromDomain,
		SPFPassed:          spfPassed,
		DKIMPassed:         dkimPassed,
		Policy:             policy,
		SpoofedLocalDomain: spoofed,
	})

	reason := measured.Reason
	score := measured.Score
	for _, user := range users {
		verdict := measured
		if rule, ok := rules[user.ID]; ok {
			verdict = spam.Evaluate(spam.Input{
				FromDomain:         fromDomain,
				SPFPassed:          spfPassed,
				DKIMPassed:         dkimPassed,
				Policy:             policy,
				SpoofedLocalDomain: spoofed,
				SenderRule:         rule,
			})
			if verdict.Reason != "" {
				reason = verdict.Reason
				score = verdict.Score
			}
		}
		status := consts.EmailStatusWait
		if verdict.Junk {
			status = consts.EmailStatusJunk
		}
		if _, err := db.Instance.Table(&models.UserEmail{}).
			Where("email_id = ? and user_id = ?", saved.Id, user.ID).
			Cols("status").Update(map[string]any{"status": status}); err != nil {
			log.WithContext(ctx).Errorf("classify spam for user %d: %v", user.ID, err)
		}
	}

	if _, err := db.Instance.Table(&models.Email{}).Where("id = ?", saved.Id).
		Cols("spam_score", "spam_reason").
		Update(map[string]any{"spam_score": score, "spam_reason": reason}); err != nil {
		log.WithContext(ctx).Errorf("store spam verdict: %v", err)
	}
	saved.SpamScore, saved.SpamReason = score, reason
}
