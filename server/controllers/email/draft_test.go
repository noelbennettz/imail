package email

import (
	"encoding/base64"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noelbennettz/imail/consts"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
	"github.com/spf13/cast"
)

func draftBody(t *testing.T, id int, subject string, attachments []map[string]string) string {
	t.Helper()
	body, err := json.Marshal(map[string]any{
		"id":      id,
		"from":    map[string]string{"name": "Neo", "email": "neo@example.com"},
		"to":      []map[string]string{{"name": "Ada", "email": "ada@example.org"}},
		"subject": subject,
		"html":    "<p>hello</p>",
		"attrs":   attachments,
	})
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

func callSaveDraft(t *testing.T, ctx *context.Context, body string) response.Response {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("POST", "/api/email/draft", strings.NewReader(body))
	SaveDraft(ctx, recorder, request)
	return decodeWebmailResponse(t, recorder)
}

func callGetDraft(t *testing.T, ctx *context.Context, id int) response.Response {
	t.Helper()
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/api/email/draft/"+cast.ToString(id), nil)
	GetDraft(ctx, recorder, request)
	return decodeWebmailResponse(t, recorder)
}

// A draft has to survive as a server row: the browser copy died with the tab
// and never carried attachments.
func TestDraftSaveAndReopen(t *testing.T) {
	engine := openWebmailTestEngine(t, filepath.Join(t.TempDir(), "draft.db"))
	ctx := &context.Context{UserID: 1, UserAccount: "neo", UserName: "Neo", UserDomain: "example.com", Lang: "en"}

	data := base64.StdEncoding.EncodeToString([]byte("pdf-bytes"))
	saved := callSaveDraft(t, ctx, draftBody(t, 0, "First draft", []map[string]string{
		{"name": "report.pdf", "data": "data:application/pdf;base64," + data},
	}))
	if saved.ErrorNo != 0 {
		t.Fatalf("save draft: %+v", saved)
	}
	id := cast.ToInt(saved.Data.(map[string]any)["id"])
	if id == 0 {
		t.Fatal("save draft returned no id")
	}

	got := callGetDraft(t, ctx, id)
	if got.ErrorNo != 0 {
		t.Fatalf("reopen draft: %+v", got)
	}
	view := got.Data.(map[string]any)
	if view["subject"] != "First draft" {
		t.Fatalf("subject = %v", view["subject"])
	}
	// The attachment comes back as the data URL the editor's picker uses, so
	// reopening a draft keeps the file attached.
	atts := view["attrs"].([]any)
	if len(atts) != 1 {
		t.Fatalf("attachments = %v", atts)
	}
	att := atts[0].(map[string]any)
	if att["name"] != "report.pdf" || !strings.HasSuffix(att["data"].(string), data) {
		t.Fatalf("attachment round-trip = %v", att)
	}

	var ue models.UserEmail
	if has, _ := engine.Where("email_id=?", id).Get(&ue); !has || ue.Status != consts.EmailStatusDrafts {
		t.Fatalf("user_email status = %d, want draft", ue.Status)
	}

	stranger := &context.Context{UserID: 2, UserAccount: "eve", UserName: "Eve", UserDomain: "example.com", Lang: "en"}
	if got := callGetDraft(t, stranger, id); got.ErrorNo == 0 {
		t.Fatal("another mailbox could read the draft")
	}
	if saved := callSaveDraft(t, stranger, draftBody(t, id, "hijack", nil)); saved.ErrorNo == 0 {
		t.Fatal("another mailbox could overwrite the draft")
	}
}

// Autosave has to update the same row, otherwise every pause in typing would
// leave a new draft in the folder.
func TestDraftSaveUpdatesTheSameRow(t *testing.T) {
	engine := openWebmailTestEngine(t, filepath.Join(t.TempDir(), "draft.db"))
	ctx := &context.Context{UserID: 1, UserAccount: "neo", UserName: "Neo", UserDomain: "example.com", Lang: "en"}

	first := callSaveDraft(t, ctx, draftBody(t, 0, "Draft", nil))
	id := cast.ToInt(first.Data.(map[string]any)["id"])
	second := callSaveDraft(t, ctx, draftBody(t, id, "Draft edited", nil))
	if second.ErrorNo != 0 {
		t.Fatalf("second save: %+v", second)
	}
	if got := cast.ToInt(second.Data.(map[string]any)["id"]); got != id {
		t.Fatalf("second save returned %d, want the same %d", got, id)
	}

	count, err := engine.Count(&models.Email{})
	if err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 1 {
		t.Fatalf("email rows = %d, want 1", count)
	}
	copies, err := engine.Count(&models.UserEmail{})
	if err != nil || copies != 1 {
		t.Fatalf("user_email rows = %d err %v, want 1", copies, err)
	}

	if got := callGetDraft(t, ctx, id); got.Data.(map[string]any)["subject"] != "Draft edited" {
		t.Fatalf("subject after edit = %v", got.Data.(map[string]any)["subject"])
	}
}

// Once the draft is sent or moved, the draft endpoints must stop serving it.
func TestDraftRejectsNonDraftRows(t *testing.T) {
	engine := openWebmailTestEngine(t, filepath.Join(t.TempDir(), "draft.db"))
	ctx := &context.Context{UserID: 1, UserAccount: "neo", UserName: "Neo", UserDomain: "example.com", Lang: "en"}

	saved := callSaveDraft(t, ctx, draftBody(t, 0, "Draft", nil))
	id := cast.ToInt(saved.Data.(map[string]any)["id"])
	if _, err := engine.Table(&models.UserEmail{}).Where("email_id=?", id).Update(map[string]any{"status": consts.EmailStatusSent}); err != nil {
		t.Fatalf("flip status: %v", err)
	}
	if got := callGetDraft(t, ctx, id); got.ErrorNo == 0 {
		t.Fatal("a sent message was served as a draft")
	}
	if saved := callSaveDraft(t, ctx, draftBody(t, id, "edit", nil)); saved.ErrorNo == 0 {
		t.Fatal("a sent message was overwritten as a draft")
	}
}

// The sender check is the one Send applies: a mailbox cannot draft as someone
// else.
func TestDraftRejectsForeignSender(t *testing.T) {
	openWebmailTestEngine(t, filepath.Join(t.TempDir(), "draft.db"))
	ctx := &context.Context{UserID: 1, UserAccount: "neo", UserName: "Neo", UserDomain: "example.com", Lang: "en"}

	body, err := json.Marshal(map[string]any{
		"from":    map[string]string{"name": "Someone", "email": "someone@example.com"},
		"subject": "forged",
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved := callSaveDraft(t, ctx, string(body)); saved.ErrorNo == 0 {
		t.Fatal("draft accepted a sender that belongs to another mailbox")
	}
}
