package detail

import (
	"encoding/json"
	"fmt"
	"mime"
	"strings"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
	"github.com/noelbennettz/imail/utils/errors"
)

// RawSource returns the message as a downloadable .eml body. Stored raw MIME is
// used when it exists (mail received over SMTP, and webmail sends); older rows
// only carry the parsed columns, so a minimal RFC 5322 message is rebuilt for
// them. The rebuilt form keeps the text and HTML body but cannot recover
// attachments, which only ever lived inside the raw source.
func RawSource(ctx *context.Context, id int) ([]byte, string, error) {
	var ue models.UserEmail
	found, err := db.Instance.Where("email_id = ? AND user_id = ?", id, ctx.UserID).Get(&ue)
	if err != nil {
		return nil, "", err
	}
	if (!found || ue.ID == 0) && !ctx.IsAdmin {
		return nil, "", errors.New("Not authorized")
	}

	var email models.Email
	has, err := db.Instance.ID(id).Get(&email)
	if err != nil {
		return nil, "", err
	}
	if !has {
		return nil, "", errors.New("Not found")
	}

	if strings.TrimSpace(email.RawMIME) != "" {
		return []byte(email.RawMIME), emlFilename(email.Subject, id), nil
	}
	return rebuildMIME(&email), emlFilename(email.Subject, id), nil
}

// emlFilename builds an attachment name that cannot break the header or escape
// the download directory, and never ends up empty.
func emlFilename(subject string, id int) string {
	name := strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|', '\r', '\n', '\t':
			return '-'
		}
		if r < 0x20 {
			return -1
		}
		return r
	}, strings.TrimSpace(subject))
	name = strings.TrimSpace(name)
	runes := []rune(name)
	if len(runes) == 0 {
		name = fmt.Sprintf("message-%d", id)
	} else if len(runes) > 80 {
		name = string(runes[:80])
	}
	return name + ".eml"
}

// rebuiltBoundary is fixed so the rebuilt message is stable and testable.
const rebuiltBoundary = "imail-rebuilt-boundary"

func rebuildMIME(email *models.Email) []byte {
	var b strings.Builder
	write := func(key, value string) {
		value = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(value, "\r", " "), "\n", " "))
		if value == "" {
			return
		}
		b.WriteString(key)
		b.WriteString(": ")
		b.WriteString(value)
		b.WriteString("\r\n")
	}

	from := parsemail.User{EmailAddress: email.FromAddress, Name: email.FromName}
	write("From", from.Build())
	write("To", buildAddressHeader(email.To))
	write("Cc", buildAddressHeader(email.Cc))
	write("Reply-To", buildAddressHeader(email.ReplyTo))
	write("Subject", mime.QEncoding.Encode("utf-8", email.Subject))
	date := email.SendDate
	if date.IsZero() {
		date = email.CreateTime
	}
	write("Date", date.Format("Mon, 02 Jan 2006 15:04:05 -0700"))
	write("Message-ID", email.MsgID)
	write("MIME-Version", "1.0")

	text := email.Text.String
	html := email.Html.String
	switch {
	case text != "" && html != "":
		write("Content-Type", "multipart/alternative; boundary="+rebuiltBoundary)
		b.WriteString("\r\n")
		b.WriteString("--" + rebuiltBoundary + "\r\n")
		b.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
		b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
		b.WriteString(text)
		b.WriteString("\r\n--" + rebuiltBoundary + "\r\n")
		b.WriteString("Content-Type: text/html; charset=utf-8\r\n")
		b.WriteString("Content-Transfer-Encoding: 8bit\r\n\r\n")
		b.WriteString(html)
		b.WriteString("\r\n--" + rebuiltBoundary + "--\r\n")
	case html != "":
		write("Content-Type", "text/html; charset=utf-8")
		write("Content-Transfer-Encoding", "8bit")
		b.WriteString("\r\n")
		b.WriteString(html)
		b.WriteString("\r\n")
	default:
		write("Content-Type", "text/plain; charset=utf-8")
		write("Content-Transfer-Encoding", "8bit")
		b.WriteString("\r\n")
		b.WriteString(text)
		b.WriteString("\r\n")
	}
	return []byte(b.String())
}

// buildAddressHeader renders a stored JSON address list as a header value,
// falling back to the raw string when it is not JSON (pre-migration rows).
func buildAddressHeader(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var users []*parsemail.User
	if err := json.Unmarshal([]byte(raw), &users); err != nil || len(users) == 0 {
		return raw
	}
	parts := make([]string, 0, len(users))
	for _, user := range users {
		if user == nil || user.EmailAddress == "" {
			continue
		}
		parts = append(parts, user.Build())
	}
	return strings.Join(parts, ", ")
}
