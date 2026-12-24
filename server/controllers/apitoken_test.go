package controllers

import (
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/response"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/apitoken"
	"github.com/noelbennettz/imail/utils/context"
)

func setupTokenController(t *testing.T) *models.User {
	t.Helper()
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "apitoken.db"), &models.User{}, &models.ApiToken{})
	oldDB := db.Instance
	oldRoot := config.ROOT_PATH
	oldInstance := config.Instance
	oldEnabled := config.ApiAccessEnabled()
	db.Instance = engine
	config.ROOT_PATH = t.TempDir() + "/"
	enabled := true
	config.Instance = &config.Config{
		Domain: "example.com", Domains: []string{"example.com"}, ApiAccessEnabled: &enabled,
	}
	config.SetApiAccessEnabled(true)
	if err := config.WriteConfig(config.Instance); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Instance = oldDB
		config.ROOT_PATH = oldRoot
		config.Instance = oldInstance
		config.SetApiAccessEnabled(oldEnabled)
	})
	user := &models.User{Account: "neo", Name: "Neo", Domain: "example.com"}
	if _, err := engine.Insert(user); err != nil {
		t.Fatal(err)
	}
	return user
}

func TestUserApiSwitchAndTokens(t *testing.T) {
	user := setupTokenController(t)
	ctx := &context.Context{UserID: user.ID, UserAccount: user.Account, Lang: "en"}

	recorder := httptest.NewRecorder()
	ApiSettingsInfo(ctx, recorder, httptest.NewRequest("POST", "/api/settings/api/info", nil))
	info := decodeResponse(t, recorder)
	data := info.Data.(map[string]any)
	if info.ErrorNo != 0 || data["global_enabled"] != true || data["enabled"] != false || len(data["tokens"].([]any)) != 0 {
		t.Fatalf("initial info = %+v", info)
	}

	recorder = httptest.NewRecorder()
	CreateApiToken(ctx, recorder, httptest.NewRequest("POST", "/api/settings/api/token/create",
		strings.NewReader(`{"name":"laptop","scopes":["mail:read"],"expires_in_days":30}`)))
	if got := decodeResponse(t, recorder); got.ErrorNo == 0 {
		t.Fatalf("token created before opting in: %+v", got)
	}

	recorder = httptest.NewRecorder()
	SetApiEnabled(ctx, recorder, httptest.NewRequest("POST", "/api/settings/api/enable", strings.NewReader(`{"enabled":true}`)))
	if got := decodeResponse(t, recorder); got.ErrorNo != 0 {
		t.Fatalf("enable: %+v", got)
	}

	recorder = httptest.NewRecorder()
	CreateApiToken(ctx, recorder, httptest.NewRequest("POST", "/api/settings/api/token/create",
		strings.NewReader(`{"name":"laptop","scopes":["mail:read","account:read"],"expires_in_days":30}`)))
	created := decodeResponse(t, recorder)
	if created.ErrorNo != 0 {
		t.Fatalf("create token: %+v", created)
	}
	createdData := created.Data.(map[string]any)
	secret, _ := createdData["token"].(string)
	if !strings.HasPrefix(secret, apitoken.TokenPrefix) {
		t.Fatalf("secret = %q", secret)
	}
	record := createdData["record"].(map[string]any)
	id := int(record["id"].(float64))
	if _, _, err := apitoken.Authenticate(secret); err != nil {
		t.Fatalf("new token rejected: %v", err)
	}

	recorder = httptest.NewRecorder()
	ApiSettingsInfo(ctx, recorder, httptest.NewRequest("POST", "/api/settings/api/info", nil))
	listed := decodeResponse(t, recorder).Data.(map[string]any)
	if listed["enabled"] != true || len(listed["tokens"].([]any)) != 1 {
		t.Fatalf("listed info = %+v", listed)
	}

	recorder = httptest.NewRecorder()
	DeleteApiToken(ctx, recorder, httptest.NewRequest("POST", "/api/settings/api/token/delete",
		strings.NewReader(`{"id":`+jsonNumber(id)+`}`)))
	if got := decodeResponse(t, recorder); got.ErrorNo != 0 {
		t.Fatalf("delete token: %+v", got)
	}

	// Turning the account switch off stops tokens and hides them on reload.
	recorder = httptest.NewRecorder()
	SetApiEnabled(ctx, recorder, httptest.NewRequest("POST", "/api/settings/api/enable", strings.NewReader(`{"enabled":false}`)))
	if got := decodeResponse(t, recorder); got.ErrorNo != 0 {
		t.Fatalf("disable: %+v", got)
	}
	recorder = httptest.NewRecorder()
	CreateApiToken(ctx, recorder, httptest.NewRequest("POST", "/api/settings/api/token/create",
		strings.NewReader(`{"name":"again","scopes":["mail:read"]}`)))
	if got := decodeResponse(t, recorder); got.ErrorNo != response.NoAccessPrivileges {
		t.Fatalf("create while disabled = %+v", got)
	}
}

func jsonNumber(v int) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func TestAdminApiSwitchPersistsAndHides(t *testing.T) {
	user := setupTokenController(t)
	adminCtx := &context.Context{UserID: user.ID, IsAdmin: true, Lang: "en"}
	userCtx := &context.Context{UserID: user.ID, Lang: "en"}

	recorder := httptest.NewRecorder()
	SaveAdminApiSettings(userCtx, recorder, httptest.NewRequest("POST", "/api/admin/api/save", strings.NewReader(`{"enabled":false}`)))
	if got := decodeResponse(t, recorder); got.ErrorNo != response.NoAccessPrivileges {
		t.Fatalf("non-admin save = %+v", got)
	}

	recorder = httptest.NewRecorder()
	SaveAdminApiSettings(adminCtx, recorder, httptest.NewRequest("POST", "/api/admin/api/save", strings.NewReader(`{"enabled":false}`)))
	if got := decodeResponse(t, recorder); got.ErrorNo != 0 {
		t.Fatalf("admin save = %+v", got)
	}
	if config.ApiAccessEnabled() {
		t.Fatal("live switch stayed on")
	}
	stored, err := config.ReadConfig()
	if err != nil || stored.ApiAccessEnabled == nil || *stored.ApiAccessEnabled {
		t.Fatalf("config.json switch = %+v err=%v", stored.ApiAccessEnabled, err)
	}

	recorder = httptest.NewRecorder()
	ApiSettingsInfo(userCtx, recorder, httptest.NewRequest("POST", "/api/settings/api/info", nil))
	info := decodeResponse(t, recorder).Data.(map[string]any)
	if info["global_enabled"] != false {
		t.Fatalf("user info after global off = %+v", info)
	}
	recorder = httptest.NewRecorder()
	SetApiEnabled(userCtx, recorder, httptest.NewRequest("POST", "/api/settings/api/enable", strings.NewReader(`{"enabled":true}`)))
	if got := decodeResponse(t, recorder); got.ErrorNo != response.NoAccessPrivileges {
		t.Fatalf("enable while hidden = %+v", got)
	}

	recorder = httptest.NewRecorder()
	SaveAdminApiSettings(adminCtx, recorder, httptest.NewRequest("POST", "/api/admin/api/save", strings.NewReader(`{"enabled":true}`)))
	if got := decodeResponse(t, recorder); got.ErrorNo != 0 || !config.ApiAccessEnabled() {
		t.Fatalf("re-enable = %+v", got)
	}
}
