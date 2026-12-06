package email

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noelbennettz/imail/consts"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
)

func openSpamDB(t *testing.T) {
	t.Helper()
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "spam.db"),
		&models.Email{}, &models.UserEmail{}, &models.SenderList{})
	old := db.Instance
	db.Instance = engine
	t.Cleanup(func() { db.Instance = old })
}

func seedMessage(t *testing.T, userID int, address string, status int8) int {
	t.Helper()
	email := &models.Email{Subject: "hello", FromName: "Sender", FromAddress: address, To: "[]"}
	if _, err := db.Instance.Insert(email); err != nil {
		t.Fatalf("insert email: %v", err)
	}
	if _, err := db.Instance.Insert(&models.UserEmail{UserID: userID, EmailID: email.Id, Status: status}); err != nil {
		t.Fatalf("insert user_email: %v", err)
	}
	return email.Id
}

func reportSpam(t *testing.T, ctx *context.Context, id int, action string) (int, string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"id": id, "action": action})
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("POST", "/api/email/spam", strings.NewReader(string(body)))
	ReportSpam(ctx, recorder, request)
	decoded := decodeWebmailResponse(t, recorder)
	if decoded.ErrorNo != 0 {
		return decoded.ErrorNo, ""
	}
	return 0, recorder.Body.String()
}

func statusOf(t *testing.T, id, userID int) int8 {
	t.Helper()
	var ue models.UserEmail
	if has, err := db.Instance.Where("email_id = ? and user_id = ?", id, userID).Get(&ue); err != nil || !has {
		t.Fatalf("read user_email: has=%t err=%v", has, err)
	}
	return ue.Status
}

func senderEntry(t *testing.T, userID int, address string) (models.SenderList, bool) {
	t.Helper()
	var row models.SenderList
	has, err := db.Instance.Where("user_id = ? and address = ?", userID, address).Get(&row)
	if err != nil {
		t.Fatalf("read sender list: %v", err)
	}
	return row, has
}

func TestReportSpamMovesAndBlocks(t *testing.T) {
	openSpamDB(t)
	ctx := &context.Context{UserID: 1, UserAccount: "neo"}
	id := seedMessage(t, 1, "Spammer@Example.org", consts.EmailStatusWait)

	if errNo, body := reportSpam(t, ctx, id, "junk"); errNo != 0 {
		t.Fatalf("report spam failed: %s", body)
	}
	if got := statusOf(t, id, 1); got != consts.EmailStatusJunk {
		t.Fatalf("status = %d, want junk", got)
	}
	row, has := senderEntry(t, 1, "spammer@example.org")
	if !has || row.Kind != models.SenderBlocked {
		t.Fatalf("sender entry = %+v has=%t", row, has)
	}

	// The owner changes their mind: the block is replaced, not duplicated.
	if errNo, body := reportSpam(t, ctx, id, "not_spam"); errNo != 0 {
		t.Fatalf("report not spam failed: %s", body)
	}
	if got := statusOf(t, id, 1); got != consts.EmailStatusWait {
		t.Fatalf("status = %d, want inbox", got)
	}
	row, has = senderEntry(t, 1, "spammer@example.org")
	if !has || row.Kind != models.SenderAllowed {
		t.Fatalf("sender entry after release = %+v has=%t", row, has)
	}
	count, err := db.Instance.Count(&models.SenderList{})
	if err != nil || count != 1 {
		t.Fatalf("sender rows = %d err %v, want 1", count, err)
	}
}

func TestReportSpamRejectsForeignMessage(t *testing.T) {
	openSpamDB(t)
	id := seedMessage(t, 1, "someone@example.org", consts.EmailStatusWait)
	stranger := &context.Context{UserID: 2, UserAccount: "eve"}
	if errNo, _ := reportSpam(t, stranger, id, "junk"); errNo == 0 {
		t.Fatal("a message was junked for a mailbox that does not own it")
	}
	if errNo, _ := reportSpam(t, stranger, id, "nonsense"); errNo == 0 {
		t.Fatal("an unknown action was accepted")
	}
}
