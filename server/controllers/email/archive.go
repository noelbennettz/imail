package email

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/i18n"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/quota"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cast"
	"xorm.io/xorm"
)

// ExportFolder streams every message in a folder as mbox, the format every mail
// client and `formail`/`mb2md` can read. It streams instead of building the
// archive in memory: a full folder can be larger than the server's RAM.
func ExportFolder(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	groupID := cast.ToInt(req.URL.Query().Get("group_id"))
	if groupID < 0 {
		groupID = 0
	}

	query := `SELECT e.id FROM email e JOIN user_email ue ON e.id = ue.email_id
		WHERE ue.user_id = ? AND ue.status <> ? AND ue.group_id = ?
		ORDER BY e.id ASC`
	var ids []int
	if err := db.Instance.SQL(query, ctx.UserID, 3, groupID).Find(&ids); err != nil {
		log.WithContext(ctx).Errorf("export folder: %v", err)
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}

	filename := fmt.Sprintf("imail-folder-%d-%s.mbox", groupID, time.Now().Format("20060102"))
	w.Header().Set("Content-Type", "application/mbox; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")

	for _, id := range ids {
		var email models.Email
		has, err := db.Instance.ID(id).Get(&email)
		if err != nil || !has {
			continue
		}
		raw := exportMessage(&email)
		// The mbox "From " separator line: mboxrd escaping keeps a body line
		// that starts with "From " from being read as a new message.
		_, _ = fmt.Fprintf(w, "From %s %s\n", envelopeFrom(email.FromAddress), email.SendDate.Format("Mon Jan _2 15:04:05 2006"))
		_, _ = io.WriteString(w, mboxEscape(raw))
		if !strings.HasSuffix(raw, "\n") {
			_, _ = io.WriteString(w, "\n")
		}
		_, _ = io.WriteString(w, "\n")
	}
}

// exportMessage prefers the stored original bytes and rebuilds a message only
// for rows that never had them (a webmail send before raw_mime was kept).
func exportMessage(email *models.Email) string {
	if strings.TrimSpace(email.RawMIME) != "" {
		return email.RawMIME
	}
	parsed := &parsemail.Email{
		Subject: email.Subject,
		Text:    []byte(email.Text.String),
		HTML:    []byte(email.Html.String),
	}
	parsed.From = &parsemail.User{Name: email.FromName, EmailAddress: email.FromAddress}
	_ = json.Unmarshal([]byte(email.To), &parsed.To)
	_ = json.Unmarshal([]byte(email.Cc), &parsed.Cc)
	var attachments []*parsemail.Attachment
	_ = json.Unmarshal([]byte(email.Attachments), &attachments)
	parsed.Attachments = attachments
	parsed.MsgID = email.MsgID
	parsed.Date = email.SendDate.Format(time.RFC1123Z)
	return string(parsed.BuildBytes(&context.Context{Lang: "en"}, false))
}

func envelopeFrom(address string) string {
	if strings.TrimSpace(address) == "" {
		return "unknown@invalid"
	}
	return strings.ReplaceAll(strings.TrimSpace(address), " ", "_")
}

// mboxEscape applies mboxrd quoting: any line beginning with "From " (and the
// already-quoted ">From ") gains one more ">".
func mboxEscape(raw string) string {
	if !strings.Contains(raw, "From ") {
		return raw
	}
	lines := strings.Split(raw, "\n")
	for i, line := range lines {
		if strings.HasPrefix(line, "From ") || strings.HasPrefix(line, ">From ") {
			lines[i] = ">" + line
		}
	}
	return strings.Join(lines, "\n")
}

// ImportResult is what the UI reports after an upload.
type ImportResult struct {
	Imported int      `json:"imported"`
	Failed   []string `json:"failed"`
}

// ImportMessage stores a .eml file uploaded by the mailbox owner.
//
// Only .eml is accepted: an mbox archive needs splitting, and guessing wrong
// would scatter one mailbox across another. The message goes through the same
// parser as inbound SMTP, so headers, body and attachments behave identically.
func ImportMessage(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	groupID := cast.ToInt(req.URL.Query().Get("group_id"))
	if groupID < 0 {
		groupID = 0
	}
	if groupID > 0 {
		if _, isDefault := models.GroupCodeToName[groupID]; !isDefault {
			var folder models.Group
			found, folderErr := db.Instance.Where("id=? and user_id=?", groupID, ctx.UserID).Get(&folder)
			if folderErr != nil || !found {
				response.NewErrorResponse(response.ParamsError, "folder not found", "").FPrint(w)
				return
			}
		}
	}
	// 30 MiB: a little over the composer's attachment ceiling, so a message that
	// could be sent can also be imported.
	if err := req.ParseMultipartForm(30 << 20); err != nil {
		response.NewErrorResponse(response.ParamsError, "upload too large", "").FPrint(w)
		return
	}
	file, header, err := req.FormFile("file")
	if err != nil {
		response.NewErrorResponse(response.ParamsError, "file is required", "").FPrint(w)
		return
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, 30<<20))
	if err != nil {
		response.NewErrorResponse(response.ParamsError, "cannot read upload", "").FPrint(w)
		return
	}
	if len(raw) == 0 {
		response.NewErrorResponse(response.ParamsError, "empty file", "").FPrint(w)
		return
	}

	// An empty recipient list, not nil: the parser distributes the Envelope-To
	// addresses it is given and indexes the slice.
	email := parsemail.NewEmailFromReader([]string{}, strings.NewReader(string(raw)), len(raw))
	if email == nil || email.From == nil || email.From.EmailAddress == "" {
		response.NewErrorResponse(response.ParamsError, "not a mail message", "").FPrint(w)
		return
	}
	if email.Subject == "" && len(email.Text) == 0 && len(email.HTML) == 0 && len(email.Attachments) == 0 {
		response.NewErrorResponse(response.ParamsError, "not a mail message", "").FPrint(w)
		return
	}

	owner := &models.User{}
	if has, err := db.Instance.ID(ctx.UserID).Get(owner); err != nil || !has {
		response.NewErrorResponse(response.ServerError, "mailbox not found", "").FPrint(w)
		return
	}
	size := len(raw)
	if err := quota.Check([]*models.User{owner}, size); err != nil {
		response.NewErrorResponse(response.ParamsError, i18n.GetText(ctx.Lang, "quota_exceeded"), "").FPrint(w)
		return
	}

	msgID := email.MsgID
	if msgID == "" {
		msgID = parsemail.GenerateMsgID(config.Instance.Domain)
	}
	modelEmail := models.Email{
		Type:        0,
		Subject:     email.Subject,
		ReplyTo:     json2string(email.ReplyTo),
		FromName:    email.From.Name,
		FromAddress: email.From.EmailAddress,
		To:          json2string(email.To),
		Cc:          json2string(email.Cc),
		Bcc:         json2string(email.Bcc),
		Text:        sql.NullString{String: string(email.Text), Valid: true},
		Html:        sql.NullString{String: string(email.HTML), Valid: true},
		Sender:      json2string(email.Sender),
		Attachments: json2string(email.Attachments),
		RawMIME:     string(raw),
		Size:        size,
		SendDate:    time.Now(),
		CreateTime:  time.Now(),
		MsgID:       msgID,
		ThreadRefs:  json2string(importRefs(email)),
	}

	err = db.Transaction(db.Instance, func(session *xorm.Session) error {
		if _, err := session.Insert(&modelEmail); err != nil {
			return err
		}
		relation := models.UserEmail{
			UserID:  ctx.UserID,
			EmailID: modelEmail.Id,
			Status:  0,
			IsRead:  1,
			GroupId: groupID,
		}
		_, err := session.Insert(&relation)
		return err
	})
	if err != nil {
		log.WithContext(ctx).Errorf("import %s: %v", header.Filename, err)
		response.NewErrorResponse(response.ServerError, err.Error(), "").FPrint(w)
		return
	}
	response.NewSuccessResponse(ImportResult{Imported: 1}).FPrint(w)
}

// importRefs mirrors the SMTP path: keep the thread chain an imported message
// carries, so a mailbox restored from .eml files keeps its conversations.
func importRefs(email *parsemail.Email) []string {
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
