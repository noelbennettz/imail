package email

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
	"github.com/spf13/cast"
)

func sendWithHold(t *testing.T, ctx *context.Context, holdSeconds int) (int, int) {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"from":         map[string]string{"name": "Sender", "email": "sender@example.com"},
		"to":           []map[string]string{{"name": "", "email": "remote@other.example"}},
		"subject":      "with a hold",
		"text":         "body",
		"hold_seconds": holdSeconds,
	})
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("POST", "/api/email/send", strings.NewReader(string(body)))
	Send(ctx, recorder, request)
	decoded := decodeWebmailResponse(t, recorder)
	if decoded.ErrorNo != 0 {
		t.Fatalf("send failed: %+v", decoded)
	}
	data := decoded.Data.(map[string]any)
	return cast.ToInt(data["id"]), cast.ToInt(data["hold_seconds"])
}

func callCancel(t *testing.T, ctx *context.Context, id int) int {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"id": id})
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("POST", "/api/email/send/cancel", strings.NewReader(string(body)))
	CancelSend(ctx, recorder, request)
	return decodeWebmailResponse(t, recorder).ErrorNo
}

// A held message is not claimable until the window expires.
func TestSendHoldDelaysTheQueue(t *testing.T) {
	engine, _ := useWebmailTestDatabase(t)
	ctx := &context.Context{UserID: 1, UserAccount: "sender", UserName: "Sender", Lang: "en"}

	id, hold := sendWithHold(t, ctx, 15)
	if id == 0 || hold != 15 {
		t.Fatalf("send returned id %d hold %d", id, hold)
	}
	var row models.EmailQueue
	if has, err := engine.Where("email_id = ?", id).Get(&row); err != nil || !has {
		t.Fatalf("queue row: has=%t err=%v", has, err)
	}
	if row.NextAttempt.Before(time.Now().Add(10 * time.Second)) {
		t.Fatalf("next attempt = %v, want it at least ten seconds out", row.NextAttempt)
	}

	// A hold longer than the cap is clamped, never turned into a scheduled send.
	_, clamped := sendWithHold(t, ctx, 86400)
	if clamped != 60 {
		t.Fatalf("hold = %d, want the 60s cap", clamped)
	}
}

func TestCancelSendWithdrawsAHeldMessage(t *testing.T) {
	engine, _ := useWebmailTestDatabase(t)
	ctx := &context.Context{UserID: 1, UserAccount: "sender", UserName: "Sender", Lang: "en"}

	id, _ := sendWithHold(t, ctx, 30)
	if errNo := callCancel(t, ctx, id); errNo != 0 {
		t.Fatalf("cancel failed with %d", errNo)
	}
	for _, check := range []struct {
		name  string
		count func() (int64, error)
	}{
		{"email", func() (int64, error) { return engine.ID(id).Count(&models.Email{}) }},
		{"queue", func() (int64, error) { return engine.Where("email_id = ?", id).Count(&models.EmailQueue{}) }},
		{"user_email", func() (int64, error) { return engine.Where("email_id = ?", id).Count(&models.UserEmail{}) }},
	} {
		count, err := check.count()
		if err != nil {
			t.Fatalf("count %s: %v", check.name, err)
		}
		if count != 0 {
			t.Fatalf("%s rows = %d after cancel", check.name, count)
		}
	}
}

// Once a worker has touched a row, cancelling would claim something false.
func TestCancelSendRefusesAfterDeliveryStarted(t *testing.T) {
	engine, _ := useWebmailTestDatabase(t)
	ctx := &context.Context{UserID: 1, UserAccount: "sender", UserName: "Sender", Lang: "en"}

	id, _ := sendWithHold(t, ctx, 30)
	if _, err := engine.Table(&models.EmailQueue{}).Where("email_id = ?", id).
		Update(map[string]any{"state": models.EmailQueueDelivering}); err != nil {
		t.Fatalf("flip state: %v", err)
	}
	if errNo := callCancel(t, ctx, id); errNo == 0 {
		t.Fatal("a message already being delivered was cancelled")
	}
}

func TestCancelSendRejectsForeignMessage(t *testing.T) {
	openWebmailTestEngine(t, t.TempDir()+"/webmail.db")
	sender := &context.Context{UserID: 1, UserAccount: "sender", UserName: "Sender", Lang: "en"}
	id, _ := sendWithHold(t, sender, 30)

	stranger := &context.Context{UserID: 2, UserAccount: "eve", UserName: "Eve", Lang: "en"}
	if errNo := callCancel(t, stranger, id); errNo == 0 {
		t.Fatal("another mailbox cancelled the message")
	}
	_ = db.Instance
}
