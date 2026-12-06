package detail

import (
	"path/filepath"
	"testing"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
)

func openThreadDB(t *testing.T) {
	t.Helper()
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "thread.db"), &models.Email{}, &models.UserEmail{})
	old := db.Instance
	db.Instance = engine
	t.Cleanup(func() { db.Instance = old })
}

func insertThreadMail(t *testing.T, userID int, subject, msgID, refs string) int {
	t.Helper()
	row := &models.Email{Subject: subject, FromName: "S", FromAddress: "s@example.org", To: "[]", MsgID: msgID, ThreadRefs: refs}
	if _, err := db.Instance.Insert(row); err != nil {
		t.Fatalf("insert email: %v", err)
	}
	if _, err := db.Instance.Insert(&models.UserEmail{UserID: userID, EmailID: row.Id}); err != nil {
		t.Fatalf("insert user_email: %v", err)
	}
	return row.Id
}

// A reply that arrives under a changed subject still belongs to the thread when
// the References header says so.
func TestThreadFollowsReferencesNotSubject(t *testing.T) {
	openThreadDB(t)
	ctx := &context.Context{UserID: 1}
	root := insertThreadMail(t, 1, "Budget", "root@example.org", "[]")
	child := insertThreadMail(t, 1, "Different subject entirely", "child@example.org", `["root@example.org"]`)

	messages, total, err := GetEmailThread(ctx, child, false, 0, 10)
	if err != nil {
		t.Fatalf("thread: %v", err)
	}
	if total != 2 || len(messages) != 2 {
		t.Fatalf("thread = %d messages, total %d, want 2", len(messages), total)
	}
	got := []int{messages[0].Id, messages[1].Id}
	if got[0] != root || got[1] != child {
		t.Fatalf("thread order = %v, want [%d %d]", got, root, child)
	}
}

// Messages with the same subject but no reference chain still group, which is
// all the server can do for mail sent by clients that do not set References.
func TestThreadFallsBackToSubject(t *testing.T) {
	openThreadDB(t)
	ctx := &context.Context{UserID: 1}
	first := insertThreadMail(t, 1, "Lunch", "l1@example.org", "[]")
	second := insertThreadMail(t, 1, "Re: Lunch", "l2@example.org", "[]")

	messages, total, err := GetEmailThread(ctx, second, false, 0, 10)
	if err != nil {
		t.Fatalf("thread: %v", err)
	}
	if total != 2 || len(messages) != 2 {
		t.Fatalf("thread = %d messages, total %d, want 2", len(messages), total)
	}
	if messages[0].Id != first {
		t.Fatalf("first message = %d, want %d", messages[0].Id, first)
	}
}

// A LIKE over the id column can match a longer id that merely contains this
// one; the handler re-checks, so a lookalike chain must not be joined.
func TestThreadIgnoresPartialIDMatch(t *testing.T) {
	openThreadDB(t)
	ctx := &context.Context{UserID: 1}
	anchor := insertThreadMail(t, 1, "Alpha", "b@example.org", `["aaa@example.org"]`)
	insertThreadMail(t, 1, "Beta", "c@example.org", `["aaaa@example.org"]`)

	root, ids := referenceThreadIDs(ctx, anchor)
	if root != "aaa@example.org" {
		t.Fatalf("root = %q", root)
	}
	if len(ids) != 1 || !ids[anchor] {
		t.Fatalf("partial id matched %v", ids)
	}
}
