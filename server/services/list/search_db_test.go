package list

import (
	"path/filepath"
	"testing"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
)

// The search runs through the same SQL on SQLite, MySQL and PostgreSQL, so the
// behaviour is verified on whichever backend the matrix provides.
func openListDB(t *testing.T) {
	t.Helper()
	backend, _ := testdb.Backend()
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "list.db"), &models.Email{}, &models.UserEmail{})
	oldEngine, oldConfig := db.Instance, config.Instance
	db.Instance = engine
	dbType := backend
	if dbType == "" {
		dbType = config.DBTypeSQLite
	}
	config.Instance = &config.Config{DbType: dbType}
	t.Cleanup(func() {
		db.Instance = oldEngine
		config.Instance = oldConfig
	})
}

func insertMail(t *testing.T, subject, text, html, fromName, fromAddress, attachments string, status int8, groupId int) {
	t.Helper()
	email := &models.Email{
		Subject:     subject,
		FromName:    fromName,
		FromAddress: fromAddress,
		To:          "[]",
		Attachments: attachments,
		Size:        10,
	}
	email.Text.String, email.Text.Valid = text, text != ""
	email.Html.String, email.Html.Valid = html, html != ""
	if _, err := db.Instance.Insert(email); err != nil {
		t.Fatalf("insert email: %v", err)
	}
	if _, err := db.Instance.Insert(&models.UserEmail{UserID: 1, EmailID: email.Id, Status: status, GroupId: groupId}); err != nil {
		t.Fatalf("insert user_email: %v", err)
	}
}

func subjects(t *testing.T, tag dto.SearchTag, keyword string) []string {
	t.Helper()
	items, _ := GetEmailList(&context.Context{UserID: 1}, tag, keyword, false, 0, 50)
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Subject)
	}
	return out
}

func containsSubject(list []string, want string) bool {
	for _, subject := range list {
		if subject == want {
			return true
		}
	}
	return false
}

func TestSearchSpansFoldersAndIgnoresCase(t *testing.T) {
	openListDB(t)
	insertMail(t, "Quarterly Report", "attached numbers", "", "Ada", "ada@example.org", "[]", 0, 0)
	insertMail(t, "Filed away", "the quarterly figures", "", "Grace", "grace@example.org", "[]", 0, 77)

	all := dto.SearchTag{Type: -1, Status: -1, GroupId: -1, AllFolders: true}
	got := subjects(t, all, "QUARTERLY")
	if !containsSubject(got, "Quarterly Report") || !containsSubject(got, "Filed away") {
		t.Fatalf("global search missed a folder: %v", got)
	}

	// The same keyword inside the inbox keeps the folder restriction.
	inbox := subjects(t, dto.SearchTag{Type: 0, Status: -1, GroupId: 0}, "quarterly")
	if containsSubject(inbox, "Filed away") {
		t.Fatalf("folder search leaked another folder: %v", inbox)
	}
}

func TestSearchCoversHtmlAndSender(t *testing.T) {
	openListDB(t)
	insertMail(t, "HTML only", "", "<p>needle in html</p>", "Ada Lovelace", "ada@example.org", "[]", 0, 0)
	insertMail(t, "Plain", "haystack", "", "Bob", "bob@example.net", "[]", 0, 0)

	all := dto.SearchTag{Type: -1, Status: -1, GroupId: -1, AllFolders: true}
	if got := subjects(t, all, "needle"); !containsSubject(got, "HTML only") {
		t.Fatalf("HTML body was not searched: %v", got)
	}
	if got := subjects(t, all, "lovelace"); !containsSubject(got, "HTML only") {
		t.Fatalf("sender name was not searched: %v", got)
	}
}

func TestSearchFilters(t *testing.T) {
	openListDB(t)
	insertMail(t, "With file", "body", "", "Ada", "ada@example.org", `[{"Filename":"x.pdf"}]`, 0, 0)
	insertMail(t, "Without file", "body", "", "Grace", "grace@example.org", "[]", 0, 0)
	insertMail(t, "Trashed", "body", "", "Ada", "ada@example.org", "[]", 3, 0)

	all := dto.SearchTag{Type: -1, Status: -1, GroupId: -1, AllFolders: true, HasAttachment: true}
	got := subjects(t, all, "")
	if len(got) != 1 || got[0] != "With file" {
		t.Fatalf("has-attachment filter returned %v", got)
	}

	fromAda := dto.SearchTag{Type: -1, Status: -1, GroupId: -1, AllFolders: true, From: "ada@example"}
	got = subjects(t, fromAda, "")
	if len(got) != 1 || got[0] != "With file" {
		t.Fatalf("from filter returned %v", got)
	}

	// A global search hides what the owner discarded.
	if got := subjects(t, dto.SearchTag{Type: -1, Status: -1, GroupId: -1, AllFolders: true}, ""); containsSubject(got, "Trashed") {
		t.Fatalf("global search returned a trashed message: %v", got)
	}
}
