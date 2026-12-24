package api

import (
	"encoding/json"
	"math"
	"strings"
	"time"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/i18n"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/group"
	"github.com/noelbennettz/imail/services/list"
	"github.com/noelbennettz/imail/services/quota"
	"github.com/noelbennettz/imail/utils/array"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cast"
)

// ListEmailsRequest is the query shared by the web list and the API tool.
type ListEmailsRequest struct {
	Keyword     string
	Tag         dto.SearchTag
	CurrentPage int
	PageSize    int
}

type ListEmailsResult struct {
	CurrentPage int         `json:"current_page"`
	TotalPage   int         `json:"total_page"`
	List        []*EmailRow `json:"list"`
}

type EmailRow struct {
	ID        int           `json:"id"`
	Title     string        `json:"title"`
	Desc      string        `json:"desc"`
	Datetime  string        `json:"datetime"`
	IsRead    bool          `json:"is_read"`
	Starred   bool          `json:"starred"`
	Sender    MailboxUser   `json:"sender"`
	To        []MailboxUser `json:"to"`
	Dangerous bool          `json:"dangerous"`
	Error     string        `json:"error"`
}

type MailboxUser struct {
	Name         string `json:"Name"`
	EmailAddress string `json:"EmailAddress"`
}

// ListEmails is the mailbox listing used by /api/email/list and by the
// list_emails tool. It keeps the existing response shape so both callers see
// the same rows.
func ListEmails(ctx *context.Context, req ListEmailsRequest) (*ListEmailsResult, error) {
	if req.CurrentPage < 1 {
		req.CurrentPage = 1
	}
	if req.PageSize <= 0 {
		req.PageSize = 15
	}
	if req.PageSize > 100 {
		req.PageSize = 100
	}
	offset := (req.CurrentPage - 1) * req.PageSize

	emailList, total := list.GetEmailList(ctx, req.Tag, req.Keyword, false, offset, req.PageSize)
	rows := make([]*EmailRow, 0, len(emailList))
	for _, email := range emailList {
		var sender MailboxUser
		_ = json.Unmarshal([]byte(email.Sender), &sender)
		if sender.EmailAddress == "" {
			sender.EmailAddress = email.FromAddress
			sender.Name = email.FromName
		}
		var tos []MailboxUser
		_ = json.Unmarshal([]byte(email.To), &tos)
		authentication := parsemail.NewEmailAuthentication(email.SPFCheck == 1, email.DKIMCheck == 1)
		rows = append(rows, &EmailRow{
			ID:        email.Id,
			Title:     email.Subject,
			Desc:      truncateText(email.Text.String, 240),
			Datetime:  email.SendDate.UTC().Format(time.RFC3339),
			IsRead:    email.IsRead == 1,
			Starred:   email.Starred == 1,
			Sender:    sender,
			To:        tos,
			Dangerous: authentication.Dangerous,
			Error:     email.Error.String,
		})
	}
	return &ListEmailsResult{
		CurrentPage: req.CurrentPage,
		TotalPage:   cast.ToInt(math.Ceil(cast.ToFloat64(total) / cast.ToFloat64(req.PageSize))),
		List:        rows,
	}, nil
}

func truncateText(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}

// ListFolders returns the sidebar folders with their unread counts. The web
// controller and the list_folders tool share this one implementation.
func ListFolders(ctx *context.Context) []*group.GroupItem {
	retData := []*group.GroupItem{
		{
			Label: i18n.GetText(ctx.Lang, "inbox"),
			Tag:   dto.SearchTag{Type: 0, Status: -1, GroupId: 0}.ToString(),
		},
		{
			// Starred is a view, not a folder: it spans every mailbox the user
			// owns and never moves a message.
			Label: i18n.GetText(ctx.Lang, "starred"),
			Tag:   dto.SearchTag{Type: -1, Status: -1, GroupId: -1, Starred: 1}.ToString(),
		},
		{
			Label: i18n.GetText(ctx.Lang, "outbox"),
			Tag:   dto.SearchTag{Type: 1, Status: -1}.ToString(),
		},
		{
			Label: i18n.GetText(ctx.Lang, "sketch"),
			Tag:   dto.SearchTag{Type: 0, Status: 4}.ToString(),
		},
		{
			Label: i18n.GetText(ctx.Lang, "junk"),
			Tag:   dto.SearchTag{Type: -1, Status: 5}.ToString(),
		},
		{
			Label: i18n.GetText(ctx.Lang, "deleted"),
			Tag:   dto.SearchTag{Type: -1, Status: 3}.ToString(),
		},
	}
	retData = array.Merge(retData, group.GetGroupInfoList(ctx))

	// Badges are computed after the folders are assembled so the client only
	// needs one request to draw the sidebar. The whole list is counted in one
	// batch instead of issuing one query per folder.
	tags := make([]dto.SearchTag, len(retData))
	for i, item := range retData {
		_ = json.Unmarshal([]byte(item.Tag), &tags[i])
	}
	unread := group.UnreadForTags(ctx, tags)
	for i, item := range retData {
		item.Unread = unread[i]
	}
	return retData
}

// AccountInfo is the account payload used by /api/user/info and get_account.
func AccountInfo(ctx *context.Context) (map[string]any, error) {
	domains := config.Instance.Domains
	domains = array.Difference(domains, []string{config.Instance.Domain})
	domains = append([]string{config.Instance.Domain}, domains...)

	var self models.User
	_, _ = db.Instance.ID(ctx.UserID).Get(&self)
	used, _ := quota.UsedBytes(ctx.UserID)

	return map[string]any{
		"account":       ctx.UserAccount,
		"name":          ctx.UserName,
		"is_admin":      self.IsAdmin == 1,
		"domains":       domains,
		"domain":        ctx.UserDomain,
		"quota":         self.Quota,
		"quota_used":    used,
		"signature":     self.Signature,
		"api_available": config.ApiAccessEnabled(),
		"api_enabled":   self.ApiEnabled == 1,
	}, nil
}

// UpdateProfile changes the owner's display name and signature.
func UpdateProfile(ctx *context.Context, name, signature string) (map[string]any, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, opError(400, "name is required")
	}
	if len([]rune(name)) > 64 {
		return nil, opError(400, "name is too long")
	}
	// A signature is HTML that the composer inserts; the same ceiling as a
	// mail body keeps one profile from owning most of the database.
	if len(signature) > 32*1024 {
		return nil, opError(400, "signature is too long")
	}
	if _, err := db.Instance.Table(&models.User{}).Where("id = ?", ctx.UserID).
		Cols("name", "signature").Update(map[string]any{"name": name, "signature": signature}); err != nil {
		return nil, err
	}
	return map[string]any{"name": name, "signature": signature}, nil
}

type RecipientSuggestion struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// SuggestRecipients returns addresses the mailbox has written to or received
// from, most recent first.
func SuggestRecipients(ctx *context.Context, q string) ([]RecipientSuggestion, error) {
	const suggestionLimit = 8
	q = strings.ToLower(strings.TrimSpace(q))
	like := "%" + q + "%"

	type row struct {
		FromName    string `xorm:"from_name"`
		FromAddress string `xorm:"from_address"`
	}
	var received []row
	if err := db.Instance.SQL(`SELECT e.from_name, e.from_address FROM email e
		JOIN user_email ue ON e.id = ue.email_id
		WHERE ue.user_id = ? AND e.type = 0 AND LOWER(e.from_address) LIKE ?
		ORDER BY e.id DESC LIMIT 300`, ctx.UserID, like).Find(&received); err != nil {
		log.WithContext(ctx).Errorf("suggest recipients: %v", err)
	}

	toColumn := `"to"`
	if db.MySQL() {
		toColumn = "`to`"
	}
	type sentRow struct {
		To string `xorm:"recipient_to"`
		Cc string `xorm:"cc"`
	}
	var sent []sentRow
	if err := db.Instance.SQL(`SELECT e.`+toColumn+` AS recipient_to, e.cc FROM email e
		JOIN user_email ue ON e.id = ue.email_id
		WHERE ue.user_id = ? AND e.type = 1
		ORDER BY e.id DESC LIMIT 300`, ctx.UserID).Find(&sent); err != nil {
		log.WithContext(ctx).Errorf("suggest recipients: %v", err)
	}

	seen := map[string]bool{}
	out := make([]RecipientSuggestion, 0, suggestionLimit)
	add := func(name, address string) {
		address = strings.TrimSpace(address)
		if address == "" || !strings.Contains(address, "@") {
			return
		}
		key := strings.ToLower(address)
		if seen[key] || len(out) >= suggestionLimit {
			return
		}
		if q != "" && !strings.Contains(key, q) && !strings.Contains(strings.ToLower(name), q) {
			return
		}
		seen[key] = true
		out = append(out, RecipientSuggestion{Name: strings.TrimSpace(name), Address: address})
	}
	for _, item := range received {
		add(item.FromName, item.FromAddress)
	}
	for _, item := range sent {
		for _, raw := range []string{item.To, item.Cc} {
			if len(out) >= suggestionLimit {
				break
			}
			var users []*parsemail.User
			if json.Unmarshal([]byte(raw), &users) != nil {
				continue
			}
			for _, user := range users {
				if user != nil {
					add(user.Name, user.EmailAddress)
				}
			}
		}
	}
	return out, nil
}
