package del_email

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
)

func openTestDB(t *testing.T) {
	t.Helper()
	backend, _ := testdb.Backend()
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "test.db"), &models.Email{}, &models.UserEmail{})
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

func insertMessage(t *testing.T, status int8) (*models.Email, *models.UserEmail) {
	t.Helper()
	email := &models.Email{
		Subject:     "message",
		FromAddress: "ada@example.org",
		To:          "[]",
		MsgID:       "msg-" + time.Now().Format("150405.000000"),
		Size:        10,
	}
	if _, err := db.Instance.Insert(email); err != nil {
		t.Fatalf("insert email: %v", err)
	}
	ue := &models.UserEmail{UserID: 1, EmailID: email.Id, Status: status}
	if _, err := db.Instance.Insert(ue); err != nil {
		t.Fatalf("insert user_email: %v", err)
	}
	return email, ue
}

// insertTrashed creates a message in Trash with an explicit trash timestamp,
// which is what retention actually reads.
func insertTrashed(t *testing.T, trashedAt time.Time) (*models.Email, *models.UserEmail) {
	t.Helper()
	email, ue := insertMessage(t, 3)
	if _, err := db.Instance.Table(&models.UserEmail{}).Where("id=?", ue.ID).
		Update(map[string]interface{}{"trashed_at": trashedAt.Unix()}); err != nil {
		t.Fatalf("set trashed_at: %v", err)
	}
	return email, ue
}

// Retention deletes only what is in Trash: a message in the inbox must survive
// a purge that runs with a cutoff far in the future.
func TestPurgeTrashBeforeKeepsInbox(t *testing.T) {
	openTestDB(t)
	trashed, _ := insertTrashed(t, time.Now().Add(-time.Hour))
	inbox, _ := insertMessage(t, 0)

	count, err := PurgeTrashBefore(time.Now().Add(time.Hour))
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if count != 1 {
		t.Fatalf("purged %d copies, want 1", count)
	}

	var ue models.UserEmail
	has, err := db.Instance.Where("email_id=?", trashed.Id).Get(&ue)
	if err != nil {
		t.Fatalf("query trashed copy: %v", err)
	}
	if has {
		t.Fatal("trashed copy survived the purge")
	}
	has, err = db.Instance.Where("email_id=?", inbox.Id).Get(&ue)
	if err != nil {
		t.Fatalf("query inbox copy: %v", err)
	}
	if !has {
		t.Fatal("inbox message was purged")
	}

	// The email row itself is only removed once no copy references it.
	var email models.Email
	has, err = db.Instance.ID(trashed.Id).Get(&email)
	if err != nil {
		t.Fatalf("query email: %v", err)
	}
	if has {
		t.Fatal("orphaned email row survived the purge")
	}
}

// A cutoff in the past must not touch a copy that was just trashed, otherwise
// the daily job would delete new trash on the first run.
func TestPurgeTrashBeforeRespectsCutoff(t *testing.T) {
	openTestDB(t)
	insertTrashed(t, time.Now())

	count, err := PurgeTrashBefore(time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if count != 0 {
		t.Fatalf("purged %d copies before the cutoff, want 0", count)
	}
}

// The retention clock starts when the message is trashed, not when it was
// received: a year-old message deleted today has to survive a seven-day policy.
func TestPurgeTrashBeforeMeasuresFromTrashedAt(t *testing.T) {
	openTestDB(t)
	fresh, _ := insertTrashed(t, time.Now())
	old, _ := insertTrashed(t, time.Now().AddDate(0, 0, -10))
	// A received copy carries an old create time but was never trashed.
	never, _ := insertMessage(t, 0)

	count, err := PurgeTrashBefore(time.Now().AddDate(0, 0, -7))
	if err != nil {
		t.Fatalf("purge: %v", err)
	}
	if count != 1 {
		t.Fatalf("purged %d copies, want 1", count)
	}

	// Each check uses its own struct: xorm adds the primary key of a non-zero
	// bean to the WHERE clause, so reusing one would carry the previous id.
	var freshCopy, oldCopy, neverCopy models.UserEmail
	if has, _ := db.Instance.Where("email_id=?", fresh.Id).Get(&freshCopy); !has {
		t.Fatal("recently trashed message was purged")
	}
	if has, _ := db.Instance.Where("email_id=?", old.Id).Get(&oldCopy); has {
		t.Fatal("trash older than the retention period survived")
	}
	if has, _ := db.Instance.Where("email_id=?", never.Id).Get(&neverCopy); !has {
		t.Fatal("message that was never trashed was purged")
	}
}

// EmptyTrash is the user-facing action and must remove only that user's trash.
func TestEmptyTrashLeavesOtherMailboxesAlone(t *testing.T) {
	openTestDB(t)
	mine, _ := insertTrashed(t, time.Now())
	otherEmail := &models.Email{Subject: "other", FromAddress: "bob@example.org", To: "[]", MsgID: "other-msg", Size: 10}
	if _, err := db.Instance.Insert(otherEmail); err != nil {
		t.Fatalf("insert email: %v", err)
	}
	if _, err := db.Instance.Insert(&models.UserEmail{UserID: 1, EmailID: otherEmail.Id, Status: 0}); err != nil {
		t.Fatalf("insert user_email: %v", err)
	}

	count, err := EmptyTrash(&context.Context{UserID: 1})
	if err != nil {
		t.Fatalf("empty trash: %v", err)
	}
	if count != 1 {
		t.Fatalf("emptied %d copies, want 1", count)
	}

	var ue models.UserEmail
	has, err := db.Instance.Where("email_id=?", mine.Id).Get(&ue)
	if err != nil {
		t.Fatalf("query trashed copy: %v", err)
	}
	if has {
		t.Fatal("trashed copy survived empty trash")
	}
	has, err = db.Instance.Where("email_id=?", otherEmail.Id).Get(&ue)
	if err != nil {
		t.Fatalf("query inbox copy: %v", err)
	}
	if !has {
		t.Fatal("inbox message was removed by empty trash")
	}
}
