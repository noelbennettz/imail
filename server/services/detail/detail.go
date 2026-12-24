package detail

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
	"github.com/noelbennettz/imail/utils/errors"
	log "github.com/sirupsen/logrus"
)

func GetEmailDetail(ctx *context.Context, id int, markRead bool) (*response.EmailResponseData, error) {
	// Check whether the email belongs to the current user
	var ue models.UserEmail
	_, err := db.Instance.Where("email_id = ? AND user_id = ?", id, ctx.UserID).Get(&ue)
	if err != nil {
		log.Error(err)
	}
	if ue.ID == 0 && !ctx.IsAdmin {
		return nil, errors.New("Not authorized")
	}

	// Fetch the email content. raw_mime is the full stored source including
	// every attachment body and is never part of the detail JSON; leaving it
	// out avoids reading megabytes the response immediately throws away.
	// /api/email/eml/ and the source view still read it explicitly.
	var row models.Email
	_, err = db.Instance.Table("email").Omit("raw_mime").Where("id=?", id).Get(&row)
	if err != nil {
		log.WithContext(ctx).Errorf("SQL error:%+v", err)
		return nil, err
	}
	email := response.EmailResponseData{Email: row}

	email.IsRead = ue.IsRead
	email.Starred = ue.Starred
	email.UeStatus = ue.Status

	if markRead && ue.IsRead == 0 {
		ue.IsRead = 1
		_, err = db.Instance.Where("id=?", ue.ID).Update(&ue)
		if err != nil {
			log.WithContext(ctx).Errorf("SQL error:%+v", err)
		}
	}

	// Replace cid references in the content with urls
	if email.Attachments != "" {
		var atts []parsemail.Attachment
		_ = json.Unmarshal([]byte(email.Attachments), &atts)
		for _, att := range atts {
			email.Html = sql.NullString{
				String: strings.ReplaceAll(email.Html.String, fmt.Sprintf("cid:%s", att.ContentID), fmt.Sprintf("/attachments/%d/%s", id, att.ContentID)),
			}
		}
	}

	return &email, nil
}

// SetRead flips the read flag of one message. Ownership is checked first so an
// id belonging to another mailbox cannot be touched.
func SetRead(ctx *context.Context, id int, read bool) error {
	var ue models.UserEmail
	found, err := db.Instance.Where("email_id = ? AND user_id = ?", id, ctx.UserID).Get(&ue)
	if err != nil {
		return err
	}
	if !found || ue.ID == 0 {
		return errors.New("Not authorized")
	}
	value := int8(0)
	if read {
		value = 1
	}
	if ue.IsRead == value {
		return nil
	}
	_, err = db.Instance.Table(&models.UserEmail{}).ID(ue.ID).Update(map[string]interface{}{"is_read": value})
	return err
}

// SetStarred sets or clears the star on the user's own copies of the given
// messages. Ids the user does not own are ignored rather than rejected, so a
// batch after a concurrent delete still applies to the rest.
func SetStarred(ctx *context.Context, ids []int, starred bool) error {
	if len(ids) == 0 {
		return nil
	}
	value := int8(0)
	if starred {
		value = 1
	}
	_, err := db.Instance.Table(&models.UserEmail{}).
		In("email_id", ids).Where("user_id = ?", ctx.UserID).
		Update(map[string]interface{}{"starred": value})
	return err
}

// MakeRead changes one mailbox copy (user_email.id), not every copy of the same
// message, so reading a folder copy does not mark another folder's copy read.
func MakeRead(ctx *context.Context, uid int, read bool) {
	value := 0
	if read {
		value = 1
	}
	if _, err := db.Instance.Table(&models.UserEmail{}).
		Where("id = ? and user_id=?", uid, ctx.UserID).
		Update(map[string]interface{}{"is_read": value}); err != nil {
		log.WithContext(ctx).Errorf("update read state: %v", err)
	}
}
