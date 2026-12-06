package del_email

import (
	"log/slog"
	"time"

	"github.com/noelbennettz/imail/consts"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cast"

	"xorm.io/xorm"
)
import . "xorm.io/builder"

func DelEmail(ctx *context.Context, ids []int, forcedDel bool) error {
	session := db.Instance.NewSession()
	defer session.Close()
	if err := session.Begin(); err != nil {
		return err
	}
	for _, id := range ids {
		err := deleteOne(session, ctx.UserID, cast.ToInt64(id), forcedDel)
		if err != nil {
			session.Rollback()
			return err
		}
	}
	return session.Commit()
}

type num struct {
	Num int `xorm:"num"`
}

func deleteOne(session *xorm.Session, userID int, id int64, forcedDel bool) error {
	if !forcedDel {
		_, err := session.Table(&models.UserEmail{}).Where("email_id=? and user_id=?", id, userID).Update(map[string]interface{}{
			"status":     consts.EmailStatusDel,
			"group_id":   0,
			"trashed_at": time.Now().Unix(),
		})
		return err
	}
	// Delete the association first
	var ue models.UserEmail
	_, err := session.Table(&models.UserEmail{}).Where("email_id=? and user_id=?", id, userID).Delete(&ue)
	if err != nil {
		return err
	}
	// Check whether anyone still has permission on the email
	var Num num
	_, err = session.Table(&models.UserEmail{}).Select("count(1) as num").Where("email_id=? ", id).Get(&Num)
	if err != nil {
		return err
	}
	if Num.Num == 0 {
		var email models.Email
		_, err = session.Table(&email).Where("id=?", id).Delete(&email)

	}
	return err
}

func DelByUID(ctx *context.Context, ids []int) error {
	session := db.Instance.NewSession()
	defer session.Close()
	if err := session.Begin(); err != nil {
		return err
	}
	defer session.Rollback()
	for _, id := range ids {
		var ue models.UserEmail
		if _, err := session.Table("user_email").Where(Eq{"id": id, "user_id": ctx.UserID}).Get(&ue); err != nil {
			return err
		}
		if ue.ID == 0 {
			// A UID range can contain gaps; keep going so later messages in
			// the same UID EXPUNGE are still removed.
			log.WithContext(ctx).Warn("no user email found")
			continue
		}
		emailId := ue.EmailID

		// Delete the association first
		if _, err := session.Table(&models.UserEmail{}).Where("id=? and user_id=?", id, ctx.UserID).Delete(&ue); err != nil {
			slog.Error("SQLError", slog.Any("err", err))
			return err
		}

		// Check whether anyone still has permission on the email
		var Num num
		if _, err := session.Table(&models.UserEmail{}).Select("count(1) as num").Where("email_id=? ", emailId).Get(&Num); err != nil {
			slog.Error("SQLError", slog.Any("err", err))
			return err
		}
		if Num.Num == 0 {
			var email models.Email
			if _, err := session.Table(&email).Where("id=?", emailId).Delete(&email); err != nil {
				slog.Error("SQLError", slog.Any("err", err))
				return err
			}
		}
	}
	return session.Commit()
}

type trashedRow struct {
	UserID  int `xorm:"user_id"`
	EmailID int `xorm:"email_id"`
}

// EmptyTrash permanently deletes every message the user has moved to Trash.
func EmptyTrash(ctx *context.Context) (int64, error) {
	var rows []trashedRow
	if err := db.Instance.Table("user_email").Select("email_id").
		Where("user_id=? and (status=? or group_id=?)", ctx.UserID, consts.EmailStatusDel, models.Deleted).
		Find(&rows); err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	session := db.Instance.NewSession()
	defer session.Close()
	if err := session.Begin(); err != nil {
		return 0, err
	}
	for _, row := range rows {
		if err := deleteOne(session, ctx.UserID, int64(row.EmailID), true); err != nil {
			session.Rollback()
			return 0, err
		}
	}
	if err := session.Commit(); err != nil {
		return 0, err
	}
	return int64(len(rows)), nil
}

// PurgeTrashBefore deletes trashed copies older than the cutoff for every
// mailbox. The retention job calls it once a day; an empty result is normal.
//
// The age is measured from trashed_at, which is stored as unix seconds. The
// comparison stays in SQL because an integer needs no timezone handling, and
// the dialect drivers convert timestamps inconsistently. Messages trashed
// before the column existed carry 0 and are never purged automatically, which
// is the safe answer for an irreversible delete.
func PurgeTrashBefore(before time.Time) (int64, error) {
	var rows []trashedRow
	if err := db.Instance.Table("user_email").
		Select("user_id,email_id").
		Where("(status=? or group_id=?) and trashed_at > 0 and trashed_at < ?",
			consts.EmailStatusDel, models.Deleted, before.Unix()).
		Find(&rows); err != nil {
		return 0, err
	}
	if len(rows) == 0 {
		return 0, nil
	}
	session := db.Instance.NewSession()
	defer session.Close()
	if err := session.Begin(); err != nil {
		return 0, err
	}
	for _, row := range rows {
		if err := deleteOne(session, row.UserID, int64(row.EmailID), true); err != nil {
			session.Rollback()
			return 0, err
		}
	}
	if err := session.Commit(); err != nil {
		return 0, err
	}
	return int64(len(rows)), nil
}
