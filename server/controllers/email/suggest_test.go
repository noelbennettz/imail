package email

import (
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
)

func openSuggestDB(t *testing.T) {
	t.Helper()
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "suggest.db"), &models.Email{}, &models.UserEmail{})
	old := db.Instance
	db.Instance = engine
	t.Cleanup(func() { db.Instance = old })
}

func insertSuggestMail(t *testing.T, userID int, emailType int8, from, to, cc string) {
	t.Helper()
	row := &models.Email{Type: emailType, Subject: "s", FromName: "Sender", FromAddress: from, To: to, Cc: cc}
	if _, err := db.Instance.Insert(row); err != nil {
		t.Fatalf("insert email: %v", err)
	}
	if _, err := db.Instance.Insert(&models.UserEmail{UserID: userID, EmailID: row.Id}); err != nil {
		t.Fatalf("insert user_email: %v", err)
	}
}

func suggestions(t *testing.T, userID int, q string) []map[string]any {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/api/email/suggest?q="+q, nil)
	SuggestRecipients(&context.Context{UserID: userID}, recorder, request)
	decoded := decodeWebmailResponse(t, recorder)
	if decoded.ErrorNo != 0 {
		t.Fatalf("suggest failed: %+v", decoded)
	}
	list, _ := decoded.Data.([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		out = append(out, item.(map[string]any))
	}
	return out
}

// Suggestions come from the mail history, newest first, and never leave the
// mailbox: another user's correspondents must not show up.
func TestSuggestRecipientsFromHistory(t *testing.T) {
	openSuggestDB(t)
	insertSuggestMail(t, 1, 0, "ada@example.org", "[]", "[]")
	insertSuggestMail(t, 1, 1, "neo@example.com",
		`[{"Name":"Grace","EmailAddress":"grace@example.org"}]`, `[{"Name":"","EmailAddress":"ada@example.org"}]`)
	insertSuggestMail(t, 2, 0, "stranger@example.net", "[]", "[]")

	all := suggestions(t, 1, "")
	if len(all) != 2 {
		t.Fatalf("suggestions = %v, want 2", all)
	}
	addresses := map[string]bool{}
	for _, item := range all {
		addresses[item["address"].(string)] = true
	}
	if !addresses["ada@example.org"] || !addresses["grace@example.org"] {
		t.Fatalf("suggestions = %v", all)
	}
	if addresses["stranger@example.net"] {
		t.Fatal("a suggestion leaked from another mailbox")
	}

	// The display name is carried through when there is one.
	var grace map[string]any
	for _, item := range all {
		if item["address"] == "grace@example.org" {
			grace = item
		}
	}
	if grace == nil || grace["name"] != "Grace" {
		t.Fatalf("grace suggestion = %v", grace)
	}

	filtered := suggestions(t, 1, "gra")
	if len(filtered) != 1 || filtered[0]["address"] != "grace@example.org" {
		t.Fatalf("filtered suggestions = %v", filtered)
	}
}
