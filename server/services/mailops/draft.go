package mailops

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"mime"
	"path/filepath"
	"strings"
	"time"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/consts"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/quota"
	"github.com/noelbennettz/imail/utils/context"
)

// DraftRequest is the composer payload. It deliberately matches SendRequest so
// the editor can post the same object to either endpoint.
type DraftRequest struct {
	ID          int              `json:"id"`
	From        SendUser         `json:"from"`
	To          []SendUser       `json:"to"`
	Cc          []SendUser       `json:"cc"`
	Bcc         []SendUser       `json:"bcc"`
	Subject     string           `json:"subject"`
	Text        string           `json:"text"`
	HTML        string           `json:"html"`
	Attachments []SendAttachment `json:"attrs"`
}

type DraftAttachment struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

type DraftView struct {
	ID          int               `json:"id"`
	From        SendUser          `json:"from"`
	To          []SendUser        `json:"to"`
	Cc          []SendUser        `json:"cc"`
	Bcc         []SendUser        `json:"bcc"`
	Subject     string            `json:"subject"`
	Text        string            `json:"text"`
	HTML        string            `json:"html"`
	Attachments []DraftAttachment `json:"attrs"`
}

func draftSender(ctx *context.Context, from SendUser) (parsemail.User, bool) {
	if from.Email == "" {
		domain := config.Instance.Domain
		if ctx.UserDomain != "" {
			domain = ctx.UserDomain
		}
		from.Email = ctx.UserAccount + "@" + domain
	}
	parts := strings.Split(from.Email, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return parsemail.User{}, false
	}
	if !ctx.IsAdmin {
		isAlias := config.Instance.IsAliasOf(from.Email, ctx.UserAccount)
		if !strings.EqualFold(parts[0], ctx.UserAccount) && !isAlias {
			return parsemail.User{}, false
		}
		if ctx.UserDomain != "" && !strings.EqualFold(parts[1], ctx.UserDomain) && !isAlias {
			return parsemail.User{}, false
		}
	}
	name := from.Name
	if name == "" {
		name = ctx.UserName
	}
	return parsemail.User{Name: name, EmailAddress: from.Email}, true
}

func draftUsers(list []SendUser) []*parsemail.User {
	users := make([]*parsemail.User, 0, len(list))
	for _, item := range list {
		address := strings.TrimSpace(item.Email)
		if address == "" {
			continue
		}
		users = append(users, &parsemail.User{Name: item.Name, EmailAddress: address})
	}
	return users
}

func draftViewUsers(raw string) []SendUser {
	list := make([]SendUser, 0)
	var parsed []*parsemail.User
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return list
	}
	for _, item := range parsed {
		if item == nil || item.EmailAddress == "" {
			continue
		}
		list = append(list, SendUser{Name: item.Name, Email: item.EmailAddress})
	}
	return list
}

// draftAttachmentFromRequest decodes one composer attachment. The editor sends
// a data URL, so the base64 prefix is stripped before decoding.
func draftAttachmentFromRequest(att SendAttachment) (*parsemail.Attachment, bool) {
	name := strings.TrimSpace(att.Name)
	if name == "" {
		return nil, false
	}
	data := att.Data
	if index := strings.Index(data, ","); index >= 0 && strings.Contains(data[:index], "base64") {
		data = data[index+1:]
	}
	content, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, false
	}
	contentType := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return &parsemail.Attachment{Filename: name, ContentType: contentType, Content: content}, true
}

// draftAttachmentView re-encodes a stored attachment so the editor can show it
// again as a file it received from the picker.
func draftAttachmentView(att parsemail.Attachment) DraftAttachment {
	contentType := att.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return DraftAttachment{
		Name: att.Filename,
		Data: "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(att.Content),
	}
}

// SaveDraft stores the composer state as a mail row with status "draft" and
// returns its id. One function creates and updates, which is what a debounced
// autosave needs: the first save returns an id, later saves reuse it.
func SaveDraft(ctx *context.Context, reqData DraftRequest) (int, error) {
	sender, ok := draftSender(ctx, reqData.From)
	if !ok {
		return 0, invalid("sender is not yours")
	}

	var email models.Email
	if reqData.ID > 0 {
		var ue models.UserEmail
		owned, err := db.Instance.Where("email_id=? and user_id=?", reqData.ID, ctx.UserID).Get(&ue)
		if err != nil {
			return 0, err
		}
		if !owned || ue.Status != consts.EmailStatusDrafts {
			return 0, forbidden("not a draft")
		}
		has, err := db.Instance.ID(reqData.ID).Get(&email)
		if err != nil || !has {
			return 0, notFound("draft not found")
		}
	}

	attachments := make([]*parsemail.Attachment, 0, len(reqData.Attachments))
	for _, att := range reqData.Attachments {
		if decoded, valid := draftAttachmentFromRequest(att); valid {
			attachments = append(attachments, decoded)
		}
	}

	size := len(reqData.Text) + len(reqData.HTML)
	for _, att := range attachments {
		size += len(att.Content)
	}
	previousSize := email.Size
	var owner models.User
	if hasOwner, ownerErr := db.Instance.ID(ctx.UserID).Get(&owner); ownerErr != nil {
		return 0, ownerErr
	} else if hasOwner {
		if delta := size - previousSize; delta > 0 {
			if err := quota.Check([]*models.User{&owner}, delta); err != nil {
				return 0, invalid("mailbox quota exceeded")
			}
		}
	}
	if email.MsgID == "" {
		email.MsgID = parsemail.GenerateMsgID(config.Instance.Domain)
	}
	email.Type = 0
	email.Subject = reqData.Subject
	email.FromName = sender.Name
	email.FromAddress = sender.EmailAddress
	email.To = jsonString(draftUsers(reqData.To))
	email.Cc = jsonString(draftUsers(reqData.Cc))
	email.Bcc = jsonString(draftUsers(reqData.Bcc))
	email.Text = sql.NullString{String: reqData.Text, Valid: true}
	email.Html = sql.NullString{String: reqData.HTML, Valid: true}
	email.Attachments = jsonString(attachments)
	email.SendDate = time.Now()
	email.Status = 0
	email.Size = size

	session := db.Instance.NewSession()
	defer session.Close()
	if err := session.Begin(); err != nil {
		return 0, err
	}
	if email.Id == 0 {
		if _, err := session.Insert(&email); err != nil {
			_ = session.Rollback()
			return 0, err
		}
		ue := &models.UserEmail{UserID: ctx.UserID, EmailID: email.Id, Status: consts.EmailStatusDrafts, IsRead: 1}
		if _, err := session.Insert(ue); err != nil {
			_ = session.Rollback()
			return 0, err
		}
	} else {
		updates := map[string]any{
			"subject":      email.Subject,
			"from_name":    email.FromName,
			"from_address": email.FromAddress,
			"to":           email.To,
			"cc":           email.Cc,
			"bcc":          email.Bcc,
			"text":         email.Text,
			"html":         email.Html,
			"attachments":  email.Attachments,
			"send_date":    email.SendDate,
			"size":         email.Size,
		}
		if _, err := session.Table(&models.Email{}).ID(email.Id).Update(updates); err != nil {
			_ = session.Rollback()
			return 0, err
		}
	}
	if err := session.Commit(); err != nil {
		return 0, err
	}
	return email.Id, nil
}

// GetDraft returns the composer payload of one draft, including attachment
// data, which the generic detail endpoint does not expose.
func GetDraft(ctx *context.Context, id int) (*DraftView, error) {
	if id <= 0 {
		return nil, invalid("invalid ID")
	}
	var ue models.UserEmail
	owned, err := db.Instance.Where("email_id=? and user_id=?", id, ctx.UserID).Get(&ue)
	if err != nil {
		return nil, err
	}
	if !owned || ue.Status != consts.EmailStatusDrafts {
		return nil, forbidden("not a draft")
	}
	var email models.Email
	has, err := db.Instance.ID(id).Omit("raw_mime").Get(&email)
	if err != nil {
		return nil, err
	}
	if !has {
		return nil, notFound("draft not found")
	}
	view := &DraftView{
		ID:      email.Id,
		From:    SendUser{Name: email.FromName, Email: email.FromAddress},
		To:      draftViewUsers(email.To),
		Cc:      draftViewUsers(email.Cc),
		Bcc:     draftViewUsers(email.Bcc),
		Subject: email.Subject,
		Text:    email.Text.String,
		HTML:    email.Html.String,
	}
	var attachments []parsemail.Attachment
	if err := json.Unmarshal([]byte(email.Attachments), &attachments); err == nil {
		for _, att := range attachments {
			view.Attachments = append(view.Attachments, draftAttachmentView(att))
		}
	}
	return view, nil
}
