package email

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
)

// Sending must count the stored sent copy against the sender's quota and record
// a non-zero size on the email row.
func TestWebmailSendEnforcesSenderQuotaAndRecordsSize(t *testing.T) {
	engine, _ := useWebmailTestDatabase(t)
	if _, err := engine.Insert(&models.User{ID: 1, Account: "sender", Name: "Sender", Domain: "example.com", Quota: 100}); err != nil {
		t.Fatal(err)
	}
	ctx := &context.Context{UserID: 1, UserAccount: "sender", UserName: "Sender", UserDomain: "example.com", Lang: "en"}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("POST", "/api/email/send", strings.NewReader(webmailRequestBody(t, "remote@other.example")))
	Send(ctx, recorder, request)
	if decoded := decodeWebmailResponse(t, recorder); decoded.ErrorNo == 0 {
		t.Fatal("a message larger than the sender's quota was sent")
	}

	if _, err := engine.Table(&models.User{}).ID(1).Update(map[string]any{"quota": 0}); err != nil {
		t.Fatal(err)
	}
	recorder = httptest.NewRecorder()
	request = httptest.NewRequest("POST", "/api/email/send", strings.NewReader(webmailRequestBody(t, "remote@other.example")))
	Send(ctx, recorder, request)
	if decoded := decodeWebmailResponse(t, recorder); decoded.ErrorNo != 0 {
		t.Fatalf("send with unlimited quota failed: %+v", decoded)
	}
	var stored models.Email
	if found, err := engine.Desc("id").Get(&stored); err != nil || !found {
		t.Fatalf("stored email: found=%t err=%v", found, err)
	}
	if stored.Size <= 0 {
		t.Fatalf("stored send size = %d, want > 0", stored.Size)
	}
}

func TestWebmailDraftEnforcesSenderQuota(t *testing.T) {
	engine, _ := useWebmailTestDatabase(t)
	if _, err := engine.Insert(&models.User{ID: 1, Account: "neo", Name: "Neo", Domain: "example.com", Quota: 100}); err != nil {
		t.Fatal(err)
	}
	ctx := &context.Context{UserID: 1, UserAccount: "neo", UserName: "Neo", UserDomain: "example.com", Lang: "en"}
	body := draftBody(t, 0, "Draft", nil)
	// draftBody carries a subject and HTML; push the body past the 100-byte cap.
	body = strings.Replace(body, "hello", strings.Repeat("x", 300), 1)
	if saved := callSaveDraft(t, ctx, body); saved.ErrorNo == 0 {
		t.Fatal("a draft larger than the sender's quota was saved")
	}
}
