package email

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/utils/context"
	log "github.com/sirupsen/logrus"
)

// suggestionLimit caps the dropdown; more than a handful of rows is a search,
// not an autocomplete.
const suggestionLimit = 8

type recipientSuggestion struct {
	Name    string `json:"name"`
	Address string `json:"address"`
}

// SuggestRecipients returns addresses the mailbox has written to or received
// from, most recent first. It reads the mail history instead of a contact book
// on purpose: there is no address book yet, and the people a mailbox actually
// exchanges mail with are the useful suggestions.
func SuggestRecipients(ctx *context.Context, w http.ResponseWriter, req *http.Request) {
	q := strings.ToLower(strings.TrimSpace(req.URL.Query().Get("q")))
	like := "%" + q + "%"

	type row struct {
		FromName    string `xorm:"from_name"`
		FromAddress string `xorm:"from_address"`
	}

	// Received mail: the sender.
	var received []row
	if err := db.Instance.SQL(`SELECT e.from_name, e.from_address FROM email e
		JOIN user_email ue ON e.id = ue.email_id
		WHERE ue.user_id = ? AND e.type = 0 AND LOWER(e.from_address) LIKE ?
		ORDER BY e.id DESC LIMIT 300`, ctx.UserID, like).Find(&received); err != nil {
		log.WithContext(ctx).Errorf("suggest recipients: %v", err)
	}

	// Sent mail: the recipients, which are stored as JSON arrays. The column
	// "to" is a keyword on PostgreSQL and a string literal in MySQL unless
	// ANSI_QUOTES is on, so the identifier is quoted to match the live dialect.
	toColumn := `"to"`
	if dialect := db.Instance.Dialect(); dialect != nil && dialect.URI() != nil && dialect.URI().DBType == "mysql" {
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
	out := make([]recipientSuggestion, 0, suggestionLimit)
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
		out = append(out, recipientSuggestion{Name: strings.TrimSpace(name), Address: address})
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

	response.NewSuccessResponse(out).FPrint(w)
}
