package mailops

import (
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

// CancelSend withdraws a message that is still inside its undo window. It only
// works while every queue row is untouched: once a worker has started delivering
// to any recipient, part of the world already has the message and cancelling
// would be a lie.
func CancelSend(ctx *context.Context, id int) error {
	if id <= 0 {
		return invalid("invalid ID")
	}
	var ue models.UserEmail
	owned, err := db.Instance.Where("email_id = ? and user_id = ?", id, ctx.UserID).Get(&ue)
	if err != nil {
		return err
	}
	if !owned {
		return forbidden("not your message")
	}
	var rows []models.EmailQueue
	if err := db.Instance.Where("email_id = ?", id).Find(&rows); err != nil {
		return err
	}
	if len(rows) == 0 {
		return invalid("already delivered")
	}
	for _, row := range rows {
		if row.State != models.EmailQueuePending {
			return invalid("already delivered")
		}
	}
	session := db.Instance.NewSession()
	defer session.Close()
	if err := session.Begin(); err != nil {
		return err
	}
	// Conditional on the pending state: a worker that claimed a row between the
	// check above and this statement must win, and the cancel must fail.
	affected, err := session.Where("email_id = ? and state = ?", id, models.EmailQueuePending).
		Delete(&models.EmailQueue{})
	if err != nil {
		_ = session.Rollback()
		return err
	}
	if affected != int64(len(rows)) {
		_ = session.Rollback()
		return invalid("already delivered")
	}
	if _, err := session.Where("email_id = ? and user_id = ?", id, ctx.UserID).Delete(&models.UserEmail{}); err != nil {
		_ = session.Rollback()
		return err
	}
	if _, err := session.ID(id).Delete(&models.Email{}); err != nil {
		_ = session.Rollback()
		return err
	}
	if err := session.Commit(); err != nil {
		return err
	}
	log.WithContext(ctx).Infof("send cancelled: message %d", id)
	return nil
}
