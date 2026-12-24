package email

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/utils/context"
)

const sampleEML = "From: Ada <ada@example.org>\r\n" +
	"To: neo@example.com\r\n" +
	"Subject: Restored message\r\n" +
	"Message-Id: <restored@example.org>\r\n" +
	"References: <root@example.org>\r\n" +
	"Date: Mon, 02 Jan 2006 15:04:05 -0700\r\n" +
	"MIME-Version: 1.0\r\n" +
	"Content-Type: text/plain; charset=utf-8\r\n\r\n" +
	"body that starts a line\r\nFrom here the mbox reader would break\r\n"

func uploadEML(t *testing.T, ctx *context.Context, groupID int, content []byte) (int, string) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, err := writer.CreateFormFile("file", "message.eml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("POST", "/api/email/import?group_id="+strconv.Itoa(groupID), body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	ImportMessage(ctx, recorder, request)
	decoded := decodeWebmailResponse(t, recorder)
	return decoded.ErrorNo, recorder.Body.String()
}

// Import keeps what the file carried: headers, body and the thread chain.
func TestImportStoresAnEmlFile(t *testing.T) {
	engine, _ := useWebmailTestDatabase(t)
	if _, err := engine.Insert(&models.User{ID: 1, Account: "neo", Name: "Neo", Domain: "example.com", Password: "x"}); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	ctx := &context.Context{UserID: 1, UserAccount: "neo", UserName: "Neo", Lang: "en"}
	if _, err := engine.Insert(&models.Group{ID: 7, UserId: 1, Name: "Archive", FullPath: "Archive"}); err != nil {
		t.Fatalf("insert group: %v", err)
	}

	if errNo, body := uploadEML(t, ctx, 7, []byte(sampleEML)); errNo != 0 {
		t.Fatalf("import failed: %s", body)
	}

	var stored models.Email
	has, err := engine.Desc("id").Get(&stored)
	if err != nil || !has {
		t.Fatalf("stored email: has=%t err=%v", has, err)
	}
	if stored.Subject != "Restored message" || stored.FromAddress != "ada@example.org" {
		t.Fatalf("stored = %+v", stored)
	}
	if !strings.Contains(stored.RawMIME, "From here the mbox reader would break") {
		t.Fatal("the original bytes were not kept")
	}
	if !strings.Contains(stored.ThreadRefs, "root@example.org") {
		t.Fatalf("thread chain dropped: %q", stored.ThreadRefs)
	}

	var relation models.UserEmail
	if has, err := engine.Where("email_id = ?", stored.Id).Get(&relation); err != nil || !has {
		t.Fatalf("relation: has=%t err=%v", has, err)
	}
	if relation.UserID != 1 || relation.GroupId != 7 || relation.IsRead != 1 {
		t.Fatalf("relation = %+v", relation)
	}
}

func TestImportRejectsGarbage(t *testing.T) {
	openWebmailTestEngine(t, "/tmp/"+strings.ReplaceAll(t.Name(), "/", "_")+".db")
	ctx := &context.Context{UserID: 1, UserAccount: "neo", UserName: "Neo", Lang: "en"}
	if errNo, _ := uploadEML(t, ctx, 0, []byte("this is not a mail message")); errNo == 0 {
		t.Fatal("garbage was imported")
	}
	if errNo, _ := uploadEML(t, ctx, 0, nil); errNo == 0 {
		t.Fatal("an empty upload was imported")
	}
}

// The export is mbox: a separator line per message and mboxrd quoting, so a
// body line starting with "From " does not split the message in two.
func TestExportFolderStreamsMbox(t *testing.T) {
	engine, _ := useWebmailTestDatabase(t)
	ctx := &context.Context{UserID: 1, UserAccount: "neo", UserName: "Neo", Lang: "en"}
	seed := &models.Email{
		Subject: "Export me", FromName: "Ada", FromAddress: "ada@example.org",
		To: "[]", RawMIME: "From: ada@example.org\r\nSubject: Export me\r\n\r\nFrom the start\r\n",
	}
	if _, err := engine.Insert(seed); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, err := engine.Insert(&models.UserEmail{UserID: 1, EmailID: seed.Id, Status: 0, GroupId: 0}); err != nil {
		t.Fatalf("relation: %v", err)
	}

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "/api/email/export?group_id=0", nil)
	ExportFolder(ctx, recorder, request)

	if ct := recorder.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/mbox") {
		t.Fatalf("content type = %q", ct)
	}
	body := recorder.Body.String()
	if !strings.HasPrefix(body, "From ada@example.org ") {
		t.Fatalf("mbox does not start with a separator: %q", body[:min(40, len(body))])
	}
	if !strings.Contains(body, ">From the start") {
		t.Fatalf("mboxrd escaping missing: %q", body)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
