package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/apitoken"
	imailctx "github.com/noelbennettz/imail/utils/context"
)

type apiFixture struct {
	owner  *models.User
	ctx    *imailctx.Context
	mail   models.Email
	folder *models.Group
}

func setupAPIFixture(t *testing.T) *apiFixture {
	t.Helper()
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "api.db"),
		&models.User{}, &models.Email{}, &models.UserEmail{}, &models.Group{},
		&models.MailboxState{}, &models.SenderList{}, &models.EmailQueue{})
	oldDB := db.Instance
	oldConfig := config.Instance
	enabled := true
	db.Instance = engine
	config.Instance = &config.Config{
		DbType: config.DBTypeSQLite, Domain: "example.com", Domains: []string{"example.com", "example.net"},
		ApiAccessEnabled: &enabled,
	}
	config.SetApiAccessEnabled(true)
	t.Cleanup(func() {
		db.Instance = oldDB
		config.Instance = oldConfig
		config.SetApiAccessEnabled(true)
	})

	owner := &models.User{Account: "neo", Name: "Neo", Domain: "example.com", Quota: 1024 * 1024, ApiEnabled: 1}
	if _, err := engine.Insert(owner); err != nil {
		t.Fatal(err)
	}
	mail := models.Email{
		Type: 0, Subject: "Quarterly report", FromName: "Ada", FromAddress: "ada@example.org",
		To: `[{"Name":"Neo","EmailAddress":"neo@example.com"}]`, Sender: `{"Name":"Ada","EmailAddress":"ada@example.org"}`,
		Text: sqlString("Attached numbers"), Html: sqlString("<p>Attached numbers</p>"), Status: 0, Size: 500,
	}
	if _, err := engine.Insert(&mail); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Insert(&models.UserEmail{UserID: owner.ID, EmailID: mail.Id, IsRead: 0, Status: 0}); err != nil {
		t.Fatal(err)
	}
	folder := &models.Group{Name: "Work", UserId: owner.ID, FullPath: "Work"}
	if _, err := engine.Insert(folder); err != nil {
		t.Fatal(err)
	}
	ctx := &imailctx.Context{}
	ctx.Context = context.Background()
	ctx.UserID = owner.ID
	ctx.UserAccount = owner.Account
	ctx.UserName = owner.Name
	ctx.UserDomain = owner.Domain
	ctx.Lang = "en"
	return &apiFixture{owner: owner, ctx: ctx, mail: mail, folder: folder}
}

func sqlString(value string) (out struct {
	String string
	Valid  bool
},
) {
	out.String, out.Valid = value, true
	return
}

func principalWith(f *apiFixture, scopes ...string) *Principal {
	set := make(map[string]bool, len(scopes))
	for _, scope := range scopes {
		set[scope] = true
	}
	return &Principal{Ctx: f.ctx, Scopes: set}
}

func decodeResult(t *testing.T, value any) map[string]any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestManifestFiltersByScope(t *testing.T) {
	f := setupAPIFixture(t)
	readOnly := principalWith(f, ScopeMailRead)
	full := principalWith(f, ScopeAccountRead, ScopeAccountWrite, ScopeMailRead, ScopeMailWrite, ScopeMailSend)

	readNames := map[string]bool{}
	for _, tool := range Manifest(readOnly) {
		readNames[tool.Name] = true
	}
	if !readNames["list_emails"] || !readNames["get_email"] || readNames["send_email"] || readNames["mark_read"] || readNames["get_account"] {
		t.Fatalf("read-only manifest = %v", readNames)
	}
	if len(Manifest(full)) != len(registry) {
		t.Fatalf("full manifest = %d tools, want %d", len(Manifest(full)), len(registry))
	}
	if _, err := Invoke(readOnly, "mark_read", json.RawMessage(`{"ids":[1]}`)); err == nil {
		t.Fatal("a read-only token invoked a write tool")
	}
}

func TestAccountAndMailboxOperations(t *testing.T) {
	f := setupAPIFixture(t)
	all := principalWith(f, ScopeAccountRead, ScopeAccountWrite, ScopeMailRead, ScopeMailWrite, ScopeMailSend)

	account, err := Invoke(all, "get_account", nil)
	if err != nil {
		t.Fatal(err)
	}
	info := decodeResult(t, account)
	if info["account"] != "neo" || info["api_available"] != true || info["api_enabled"] != true {
		t.Fatalf("account = %+v", info)
	}
	if _, err := Invoke(all, "update_profile", json.RawMessage(`{"name":"Thomas Anderson","signature":"-- Neo"}`)); err != nil {
		t.Fatalf("update_profile: %v", err)
	}

	folders, err := Invoke(all, "list_folders", nil)
	if err != nil {
		t.Fatal(err)
	}
	folderData, _ := json.Marshal(folders)
	if !strings.Contains(string(folderData), `"label":"Inbox"`) || !strings.Contains(string(folderData), `"label":"Work"`) {
		t.Fatalf("folders = %s", folderData)
	}
	if !strings.Contains(string(folderData), `"unread":1`) {
		t.Fatalf("folder badges = %s", folderData)
	}

	listed, err := Invoke(all, "list_emails", json.RawMessage(`{"keyword":"quarter","current_page":1,"page_size":10}`))
	if err != nil {
		t.Fatal(err)
	}
	listInfo := decodeResult(t, listed)
	rows, _ := listInfo["list"].([]any)
	if len(rows) != 1 || rows[0].(map[string]any)["title"] != "Quarterly report" {
		t.Fatalf("list_emails = %+v", listInfo)
	}

	detailValue, err := Invoke(all, "get_email", json.RawMessage(`{"id":`+jsonInt(f.mail.Id)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	detail := decodeResult(t, detailValue)
	if detail["subject"] != "Quarterly report" {
		t.Fatalf("get_email = %+v", detail)
	}
	var beforeRead models.UserEmail
	if _, err := db.Instance.Where("email_id = ?", f.mail.Id).Get(&beforeRead); err != nil || beforeRead.IsRead != 0 {
		t.Fatalf("get_email changed is_read to %d (err %v), want a read-only lookup", beforeRead.IsRead, err)
	}

	if _, err := Invoke(all, "mark_read", json.RawMessage(`{"ids":[`+jsonInt(f.mail.Id)+`]}`)); err != nil {
		t.Fatalf("mark_read: %v", err)
	}
	var relation models.UserEmail
	if _, err := db.Instance.Where("email_id = ?", f.mail.Id).Get(&relation); err != nil || relation.IsRead != 1 {
		t.Fatalf("is_read = %d err=%v", relation.IsRead, err)
	}
	if _, err := Invoke(all, "star_email", json.RawMessage(`{"ids":[`+jsonInt(f.mail.Id)+`],"starred":true}`)); err != nil {
		t.Fatalf("star_email: %v", err)
	}
	if _, err := db.Instance.Where("email_id = ?", f.mail.Id).Get(&relation); err != nil || relation.Starred != 1 {
		t.Fatalf("starred = %d err=%v", relation.Starred, err)
	}
	if _, err := Invoke(all, "move_email", json.RawMessage(`{"ids":[`+jsonInt(f.mail.Id)+`],"group_name":"Work"}`)); err != nil {
		t.Fatalf("move_email: %v", err)
	}
	if _, err := db.Instance.Where("email_id = ?", f.mail.Id).Get(&relation); err != nil || relation.GroupId != f.folder.ID {
		t.Fatalf("group_id = %d want %d err=%v", relation.GroupId, f.folder.ID, err)
	}

	saved, err := Invoke(all, "save_draft", json.RawMessage(`{"subject":"Draft","text":"hello","to":[{"name":"Ada","email":"ada@example.org"}]}`))
	if err != nil {
		t.Fatalf("save_draft: %v", err)
	}
	draftID := int(decodeResult(t, saved)["id"].(float64))
	draft, err := Invoke(all, "get_draft", json.RawMessage(`{"id":`+jsonInt(draftID)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	if decodeResult(t, draft)["subject"] != "Draft" {
		t.Fatalf("get_draft = %+v", draft)
	}

	created, err := Invoke(all, "create_folder", json.RawMessage(`{"name":"Archive","parent_id":0}`))
	if err != nil {
		t.Fatalf("create_folder: %v", err)
	}
	newFolderID := int(decodeResult(t, created)["id"].(float64))
	if _, err := Invoke(all, "delete_folder", json.RawMessage(`{"id":`+jsonInt(newFolderID)+`}`)); err != nil {
		t.Fatalf("delete_folder: %v", err)
	}

	if _, err := Invoke(all, "delete_email", json.RawMessage(`{"ids":[`+jsonInt(f.mail.Id)+`]}`)); err != nil {
		t.Fatalf("delete_email: %v", err)
	}
	var afterDelete models.UserEmail
	if has, err := db.Instance.Where("email_id = ?", f.mail.Id).Get(&afterDelete); err != nil || !has || afterDelete.Status != 3 {
		t.Fatalf("status after delete = %d has=%t err=%v", afterDelete.Status, has, err)
	}
	if _, err := Invoke(all, "empty_trash", nil); err != nil {
		t.Fatalf("empty_trash: %v", err)
	}
	count, _ := db.Instance.Where("email_id = ?", f.mail.Id).Count(&models.UserEmail{})
	if count != 0 {
		t.Fatalf("rows after empty_trash = %d", count)
	}
}

func jsonInt(v int) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func mcpCall(t *testing.T, p *Principal, method string, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeMCP(w, r, p) })
	request := httptest.NewRequest(method, "/mcp", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	mux.ServeHTTP(recorder, request)
	var decoded map[string]any
	if recorder.Body.Len() > 0 {
		_ = json.Unmarshal(recorder.Body.Bytes(), &decoded)
	}
	return recorder, decoded
}

func TestMCPHandshakeListAndCall(t *testing.T) {
	f := setupAPIFixture(t)
	readOnly := principalWith(f, ScopeMailRead)

	recorder, init := mcpCall(t, readOnly, http.MethodPost, `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`)
	if recorder.Code != http.StatusOK || init["result"].(map[string]any)["protocolVersion"] != "2025-03-26" {
		t.Fatalf("initialize = %d %+v", recorder.Code, init)
	}
	_, toolsResp := mcpCall(t, readOnly, http.MethodPost, `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	tools := toolsResp["result"].(map[string]any)["tools"].([]any)
	names := map[string]bool{}
	for _, tool := range tools {
		names[tool.(map[string]any)["name"].(string)] = true
	}
	if !names["list_emails"] || names["mark_read"] || names["send_email"] {
		t.Fatalf("mcp tools = %v", names)
	}

	_, call := mcpCall(t, readOnly, http.MethodPost, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_emails","arguments":{}}}`)
	result := call["result"].(map[string]any)
	if result["isError"] != false {
		t.Fatalf("tools/call result = %+v", result)
	}
	content := result["content"].([]any)[0].(map[string]any)["text"].(string)
	if !strings.Contains(content, "Quarterly report") {
		t.Fatalf("tools/call text = %s", content)
	}

	_, denied := mcpCall(t, readOnly, http.MethodPost, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"mark_read","arguments":{"ids":[1]}}}`)
	if denied["result"].(map[string]any)["isError"] != true {
		t.Fatalf("scope-denied call = %+v", denied)
	}

	recorder, _ = mcpCall(t, readOnly, http.MethodGet, "")
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET /mcp = %d, want 405", recorder.Code)
	}
	recorder, _ = mcpCall(t, readOnly, http.MethodPost, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if recorder.Code != http.StatusAccepted || recorder.Body.Len() != 0 {
		t.Fatalf("notification = %d %q", recorder.Code, recorder.Body.String())
	}
	_, batch := mcpCall(t, readOnly, http.MethodPost, `[{"jsonrpc":"2.0","id":5,"method":"ping"},{"jsonrpc":"2.0","id":6,"method":"tools/list"}]`)
	_ = batch
	// Batch responses are arrays; re-parse to confirm two answers came back.
	batchRecorder, _ := mcpCall(t, readOnly, http.MethodPost, `[{"jsonrpc":"2.0","id":5,"method":"ping"},{"jsonrpc":"2.0","id":6,"method":"tools/list"}]`)
	var arr []map[string]any
	if err := json.Unmarshal(batchRecorder.Body.Bytes(), &arr); err != nil || len(arr) != 2 {
		t.Fatalf("batch = %s err=%v", batchRecorder.Body.String(), err)
	}
}

func TestRESTToolsAndCall(t *testing.T) {
	f := setupAPIFixture(t)
	p := principalWith(f, ScopeMailRead)
	toolsHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeTools(w, r, p) })
	recorder := httptest.NewRecorder()
	toolsHandler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/tools", nil))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"list_emails"`) || strings.Contains(recorder.Body.String(), `"send_email"`) {
		t.Fatalf("tools = %d %s", recorder.Code, recorder.Body.String())
	}

	callHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { ServeCall(w, r, p) })
	recorder = httptest.NewRecorder()
	callHandler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/call",
		strings.NewReader(`{"name":"list_emails","arguments":{}}`)))
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"ok":true`) {
		t.Fatalf("call ok = %d %s", recorder.Code, recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	callHandler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/call",
		strings.NewReader(`{"name":"mark_read","arguments":{"ids":[1]}}`)))
	if recorder.Code != http.StatusForbidden || !strings.Contains(recorder.Body.String(), `"ok":false`) {
		t.Fatalf("call denied = %d %s", recorder.Code, recorder.Body.String())
	}
	recorder = httptest.NewRecorder()
	callHandler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/v1/call",
		strings.NewReader(`{"name":"does_not_exist","arguments":{}}`)))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("call unknown = %d %s", recorder.Code, recorder.Body.String())
	}
}

var _ = apitoken.ScopeMailRead
