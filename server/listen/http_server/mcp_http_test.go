package http_server

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/models"
)

func bearerRequest(t *testing.T, method, url, token, body string) (*http.Response, string) {
	t.Helper()
	request, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, _ := io.ReadAll(response.Body)
	return response, string(data)
}

// The whole path through the real router: a signed-in member opts in, creates
// a token, calls MCP and REST with it, then the administrator turns the server
// switch off and the same token is refused.
func TestMCPAndTokenRoutesEndToEnd(t *testing.T) {
	f := newAuthFixture(t)
	if err := f.db.Sync2(&models.ApiToken{}, &models.Group{}, &models.MailboxState{}, &models.SenderList{}, &models.EmailQueue{}); err != nil {
		t.Fatal(err)
	}
	oldConfig := config.Instance
	enabled := true
	config.Instance = &config.Config{
		Domain: "example.com", Domains: []string{"example.com"}, WebDomain: "example.com",
		ApiAccessEnabled: &enabled,
	}
	config.SetApiAccessEnabled(true)
	t.Cleanup(func() {
		config.Instance = oldConfig
		config.SetApiAccessEnabled(true)
	})

	member := f.login(t, "member", "initial-password")
	info := f.call(t, member, "/api/user/info", map[string]any{})
	infoData := info.Data.(map[string]any)
	if info.ErrorNo != 0 || infoData["api_available"] != true || infoData["api_enabled"] != false {
		t.Fatalf("member info before opt-in = %+v", info)
	}

	enable := f.call(t, member, "/api/settings/api/enable", map[string]any{"enabled": true})
	if enable.ErrorNo != 0 {
		t.Fatalf("enable = %+v", enable)
	}
	created := f.call(t, member, "/api/settings/api/token/create", map[string]any{
		"name": "cli", "scopes": []string{"mail:read", "account:read"},
	})
	if created.ErrorNo != 0 {
		t.Fatalf("create token = %+v", created)
	}
	token := created.Data.(map[string]any)["token"].(string)
	tokenID := int(created.Data.(map[string]any)["record"].(map[string]any)["id"].(float64))
	if !strings.HasPrefix(token, "imail_") {
		t.Fatalf("token = %q", token)
	}

	// Missing Bearer is refused on the token-only surface.
	response, body := bearerRequest(t, http.MethodGet, f.server.URL+"/api/v1/tools", "", "")
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token = %d %s", response.StatusCode, body)
	}

	response, body = bearerRequest(t, http.MethodGet, f.server.URL+"/api/v1/tools", token, "")
	if response.StatusCode != http.StatusOK || !strings.Contains(body, `"list_emails"`) || strings.Contains(body, `"send_email"`) {
		t.Fatalf("tools = %d %s", response.StatusCode, body)
	}
	response, body = bearerRequest(t, http.MethodPost, f.server.URL+"/api/v1/call", token,
		`{"name":"list_emails","arguments":{}}`)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, `"ok":true`) {
		t.Fatalf("call list_emails = %d %s", response.StatusCode, body)
	}
	response, body = bearerRequest(t, http.MethodPost, f.server.URL+"/api/v1/call", token,
		`{"name":"send_email","arguments":{"subject":"x"}}`)
	if response.StatusCode != http.StatusForbidden {
		t.Fatalf("call without scope = %d %s", response.StatusCode, body)
	}

	response, body = bearerRequest(t, http.MethodPost, f.server.URL+"/mcp", token,
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, `"protocolVersion":"2025-06-18"`) {
		t.Fatalf("mcp initialize = %d %s", response.StatusCode, body)
	}
	response, body = bearerRequest(t, http.MethodPost, f.server.URL+"/mcp", token,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_emails","arguments":{}}}`)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, `"isError":false`) {
		t.Fatalf("mcp tools/call = %d %s", response.StatusCode, body)
	}

	// Revoking the token from the settings page stops the same credential.
	revoked := f.call(t, member, "/api/settings/api/token/delete", map[string]any{"id": tokenID})
	if revoked.ErrorNo != 0 {
		t.Fatalf("revoke = %+v", revoked)
	}
	response, _ = bearerRequest(t, http.MethodGet, f.server.URL+"/api/v1/tools", token, "")
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked token = %d, want 401", response.StatusCode)
	}

	// Recreate and verify the administrator's switch hides and rejects it.
	created = f.call(t, member, "/api/settings/api/token/create", map[string]any{
		"name": "cli2", "scopes": []string{"mail:read"},
	})
	token = created.Data.(map[string]any)["token"].(string)

	// A non-admin cannot change the server switch.
	denied := f.call(t, member, "/api/admin/api/save", map[string]any{"enabled": false})
	if denied.ErrorNo == 0 {
		t.Fatalf("member changed the global switch: %+v", denied)
	}

	admin := f.login(t, "admin", "initial-password")
	saved := f.call(t, admin, "/api/admin/api/save", map[string]any{"enabled": false})
	if saved.ErrorNo != 0 {
		t.Fatalf("admin save = %+v", saved)
	}
	response, _ = bearerRequest(t, http.MethodPost, f.server.URL+"/mcp", token,
		`{"jsonrpc":"2.0","id":3,"method":"ping"}`)
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("token after global off = %d, want 401", response.StatusCode)
	}
	info = f.call(t, member, "/api/user/info", map[string]any{})
	infoData = info.Data.(map[string]any)
	if infoData["api_available"] != false {
		t.Fatalf("info after global off = %+v", info)
	}
	hidden := f.call(t, member, "/api/settings/api/info", map[string]any{})
	hiddenInfo := hidden.Data.(map[string]any)
	if hiddenInfo["global_enabled"] != false || len(hiddenInfo["tokens"].([]any)) != 0 {
		t.Fatalf("token metadata leaked while hidden: %+v", hiddenInfo)
	}
}

var _ = json.Marshal

func TestAdminTokenStaysOwnerScoped(t *testing.T) {
	f := newAuthFixture(t)
	if err := f.db.Sync2(&models.ApiToken{}, &models.Group{}, &models.MailboxState{}, &models.SenderList{}, &models.EmailQueue{}); err != nil {
		t.Fatal(err)
	}
	oldConfig := config.Instance
	enabled := true
	config.Instance = &config.Config{
		Domain: "example.com", Domains: []string{"example.com"}, WebDomain: "example.com",
		ApiAccessEnabled: &enabled,
	}
	config.SetApiAccessEnabled(true)
	t.Cleanup(func() {
		config.Instance = oldConfig
		config.SetApiAccessEnabled(true)
	})

	// An administrator's own mailbox: roles still apply to the account info,
	// but the token cannot use the admin bypass to read another mailbox.
	admin := f.login(t, "admin", "initial-password")
	if got := f.call(t, admin, "/api/settings/api/enable", map[string]any{"enabled": true}); got.ErrorNo != 0 {
		t.Fatalf("enable admin: %+v", got)
	}
	created := f.call(t, admin, "/api/settings/api/token/create", map[string]any{
		"name": "admin-cli", "scopes": []string{"account:read", "mail:read"},
	})
	if created.ErrorNo != 0 {
		t.Fatalf("create admin token: %+v", created)
	}
	token := created.Data.(map[string]any)["token"].(string)

	email := &models.Email{Subject: "Member private", FromName: "S", FromAddress: "s@example.org", To: "[]"}
	if _, err := f.db.Insert(email); err != nil {
		t.Fatal(err)
	}
	if _, err := f.db.Insert(&models.UserEmail{UserID: f.member.ID, EmailID: email.Id}); err != nil {
		t.Fatal(err)
	}

	response, body := bearerRequest(t, http.MethodPost, f.server.URL+"/api/v1/call", token,
		`{"name":"get_email","arguments":{"id":`+jsonNumberForTest(email.Id)+`}}`)
	if response.StatusCode != http.StatusForbidden || !strings.Contains(body, `"ok":false`) {
		t.Fatalf("admin token read another mailbox: %d %s", response.StatusCode, body)
	}
	response, body = bearerRequest(t, http.MethodPost, f.server.URL+"/api/v1/call", token,
		`{"name":"get_account","arguments":{}}`)
	if response.StatusCode != http.StatusOK || !strings.Contains(body, `"is_admin":true`) {
		t.Fatalf("admin account info = %d %s", response.StatusCode, body)
	}
}

func jsonNumberForTest(v int) string {
	data, _ := json.Marshal(v)
	return string(data)
}
