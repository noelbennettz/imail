package mailops

import (
	"strings"

	"github.com/noelbennettz/imail/consts"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

// ReportSpam is the user's own verdict on one message. "junk" moves the message
// to Junk and remembers the sender as blocked; "not_spam" does the reverse and
// remembers an allowance, which then outranks the DMARC verdict for that sender.
func ReportSpam(ctx *context.Context, id int, action string) (int8, error) {
	if id <= 0 {
		return 0, invalid("params error")
	}
	action = strings.ToLower(strings.TrimSpace(action))
	if action != "junk" && action != "not_spam" {
		return 0, invalid("unknown action")
	}
	var ue models.UserEmail
	owned, err := db.Instance.Where("email_id = ? and user_id = ?", id, ctx.UserID).Get(&ue)
	if err != nil {
		return 0, err
	}
	if !owned {
		return 0, forbidden("not your message")
	}
	var email models.Email
	has, err := db.Instance.ID(id).Omit("raw_mime").Get(&email)
	if err != nil || !has {
		return 0, notFound("message not found")
	}

	status := consts.EmailStatusWait
	kind := models.SenderAllowed
	if action == "junk" {
		status = consts.EmailStatusJunk
		kind = models.SenderBlocked
	}

	session := db.Instance.NewSession()
	defer session.Close()
	if err := session.Begin(); err != nil {
		return 0, err
	}
	if _, err := session.Table(&models.UserEmail{}).Where("id = ?", ue.ID).
		Cols("status", "group_id").Update(map[string]any{"status": status, "group_id": 0}); err != nil {
		_ = session.Rollback()
		return 0, err
	}
	address := strings.ToLower(strings.TrimSpace(email.FromAddress))
	if address != "" {
		// One entry per sender and mailbox: learning "not spam" after an earlier
		// block has to replace the block, not sit beside it.
		if _, err := session.Where("user_id = ? and address = ?", ctx.UserID, address).Delete(&models.SenderList{}); err != nil {
			_ = session.Rollback()
			return 0, err
		}
		if _, err := session.Insert(&models.SenderList{UserID: ctx.UserID, Address: address, Kind: kind}); err != nil {
			_ = session.Rollback()
			return 0, err
		}
	}
	if err := session.Commit(); err != nil {
		return 0, err
	}
	log.WithContext(ctx).Infof("spam report: message %d action %s sender %s", id, action, address)
	return status, nil
}
