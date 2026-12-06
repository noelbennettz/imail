package email

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/consts"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

// draftRequest is the composer payload. It deliberately matches sendRequest so
// the editor can post the same object to either endpoint.
type draftRequest struct {
	ID          int          `json:"id"`
	From        user         `json:"from"`
	To          []user       `json:"to"`
	Cc          []user       `json:"cc"`
	Bcc         []user       `json:"bcc"`
	Subject     string       `json:"subject"`
	Text        string       `json:"text"`
	HTML        string       `json:"html"`
	Attachments []attachment `json:"attrs"`
}

type draftAttachment struct {
	Name string `json:"name"`
	Data string `json:"data"`
}

type draftView struct {
	ID          int               `json:"id"`
	From        user              `json:"from"`
	To          []user            `json:"to"`
	Cc          []user            `json:"cc"`
	Bcc         []user            `json:"bcc"`
	Subject     string            `json:"subject"`
	Text        string            `json:"text"`
	HTML        string            `json:"html"`
	Attachments []draftAttachment `json:"attrs"`
}

// draftSender resolves and validates the From address the way Send does, and
// falls back to the account's own address.
func draftSender(ctx *context.Context, from user) (parsemail.User, bool) {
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

func draftUsers(list []user) []*parsemail.User {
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

func draftViewUsers(raw string) []user {
	list := make([]user, 0)
	var parsed []*parsemail.User
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return list
	}
	for _, item := range parsed {
		if item == nil || item.EmailAddress == "" {
			continue
		}
		list = append(list, user{Name: item.Name, Email: item.EmailAddress})
	}
	return list
}

// draftAttachmentFromRequest decodes one composer attachment. The editor sends
// a data URL, so the base64 prefix is stripped before decoding.
func draftAttachmentFromRequest(att attachment) (*parsemail.Attachment, bool) {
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
func draftAttachmentView(att parsemail.Attachment) draftAttachment {
	contentType := att.ContentType
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	return draftAttachment{
		Name: att.Filename,
		Data: "data:" + contentType + ";base64," + base64.StdEncoding.EncodeToString(att.Content),
	}
}

// SaveDraft stores the composer state as a mail row with status "draft" and
// returns its id. One endpoint creates and updates, which is what a debounced
// autosave needs: the first save returns an id, later saves reuse it.
func SaveDraft(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	reqBytes, err := io.ReadAll(req.Body)
	if err != nil {
		log.WithContext(ctx).Errorf("ReadError:%v", err)
		response.NewErrorResponse(response.ParamsError, "params error", err.Error()).FPrint(w)
		return
	}
	var reqData draftRequest
	if err := json.Unmarshal(reqBytes, &reqData); err != nil {
		response.NewErrorResponse(response.ParamsError, "params error", err.Error()).FPrint(w)
		return
	}

	sender, ok := draftSender(ctx, reqData.From)
	if !ok {
		response.NewErrorResponse(response.ParamsError, "sender is not yours", "").FPrint(w)
		return
	}

	var email models.Email
	if reqData.ID > 0 {
		var ue models.UserEmail
		owned, err := db.Instance.Where("email_id=? and user_id=?", reqData.ID, ctx.UserID).Get(&ue)
		if err != nil {
			response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
			return
		}
		if !owned || ue.Status != consts.EmailStatusDrafts {
			response.NewErrorResponse(response.NoAccessPrivileges, "not a draft", "").FPrint(w)
			return
		}
		has, err := db.Instance.ID(reqData.ID).Get(&email)
		if err != nil || !has {
			response.NewErrorResponse(response.ServerError, "draft not found", "").FPrint(w)
			return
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
	if email.MsgID == "" {
		email.MsgID = parsemail.GenerateMsgID(config.Instance.Domain)
	}
	email.Type = 0
	email.Subject = reqData.Subject
	email.FromName = sender.Name
	email.FromAddress = sender.EmailAddress
	email.To = json2string(draftUsers(reqData.To))
	email.Cc = json2string(draftUsers(reqData.Cc))
	email.Bcc = json2string(draftUsers(reqData.Bcc))
	email.Text = sql.NullString{String: reqData.Text, Valid: true}
	email.Html = sql.NullString{String: reqData.HTML, Valid: true}
	email.Attachments = json2string(attachments)
	email.SendDate = time.Now()
	email.Status = 0
	email.Size = size

	session := db.Instance.NewSession()
	defer session.Close()
	if err := session.Begin(); err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	if email.Id == 0 {
		if _, err := session.Insert(&email); err != nil {
			_ = session.Rollback()
			response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
			return
		}
		ue := &models.UserEmail{UserID: ctx.UserID, EmailID: email.Id, Status: consts.EmailStatusDrafts, IsRead: 1}
		if _, err := session.Insert(ue); err != nil {
			_ = session.Rollback()
			response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
			return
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
			response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
			return
		}
	}
	if err := session.Commit(); err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}

	response.NewSuccessResponse(map[string]any{"id": email.Id}).FPrint(w)
}

// GetDraft returns the composer payload of one draft, including attachment data,
// which the generic detail endpoint does not expose. The editor reopens a draft
// through this route, not through the message view.
func GetDraft(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	id := 0
	if _, err := fmt.Sscanf(strings.TrimPrefix(req.URL.Path, "/api/email/draft/"), "%d", &id); err != nil || id <= 0 {
		response.NewErrorResponse(response.ParamsError, "invalid ID", "").FPrint(w)
		return
	}

	var ue models.UserEmail
	owned, err := db.Instance.Where("email_id=? and user_id=?", id, ctx.UserID).Get(&ue)
	if err != nil {
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	if !owned || ue.Status != consts.EmailStatusDrafts {
		response.NewErrorResponse(response.NoAccessPrivileges, "not a draft", "").FPrint(w)
		return
	}

	var email models.Email
	has, err := db.Instance.ID(id).Get(&email)
	if err != nil || !has {
		response.NewErrorResponse(response.ServerError, "draft not found", "").FPrint(w)
		return
	}

	view := draftView{
		ID:      email.Id,
		From:    user{Name: email.FromName, Email: email.FromAddress},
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
	response.NewSuccessResponse(view).FPrint(w)
}
