package http_server

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
	"github.com/noelbennettz/imail/services/api"
	"github.com/noelbennettz/imail/services/apitoken"
)

func setupBearerTest(t *testing.T) (*models.User, string) {
	t.Helper()
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "bearer.db"), &models.User{}, &models.ApiToken{}, &models.Email{}, &models.UserEmail{})
	oldDB := db.Instance
	oldConfig := config.Instance
	oldEnabled := config.ApiAccessEnabled()
	db.Instance = engine
	enabled := true
	config.Instance = &config.Config{Domain: "example.com", Domains: []string{"example.com"}, ApiAccessEnabled: &enabled}
	config.SetApiAccessEnabled(true)
	t.Cleanup(func() {
		db.Instance = oldDB
		config.Instance = oldConfig
		config.SetApiAccessEnabled(oldEnabled)
	})
	user := &models.User{Account: "neo", Name: "Neo", Domain: "example.com", ApiEnabled: 1}
	if _, err := engine.Insert(user); err != nil {
		t.Fatal(err)
	}
	_, secret, err := apitoken.Create(user.ID, "test", []string{apitoken.ScopeMailRead}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return user, secret
}

func TestBearerAuthOnAPISurface(t *testing.T) {
	user, secret := setupBearerTest(t)
	handler := tokenInterceptor(api.ServeTools)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest("GET", "/api/v1/tools", nil))
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d, want 401", recorder.Code)
	}

	request := httptest.NewRequest("GET", "/api/v1/tools", nil)
	request.Header.Set("Authorization", "Bearer "+secret)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), `"list_emails"`) {
		t.Fatalf("valid token = %d %s", recorder.Code, recorder.Body.String())
	}

	// Turning the account switch off rejects the token on the next request.
	if _, err := db.Instance.Table(&models.User{}).ID(user.ID).Update(map[string]any{"api_enabled": 0}); err != nil {
		t.Fatal(err)
	}
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("disabled account = %d, want 401", recorder.Code)
	}
	if _, err := db.Instance.Table(&models.User{}).ID(user.ID).Update(map[string]any{"api_enabled": 1}); err != nil {
		t.Fatal(err)
	}

	// The server-wide switch rejects every token as well.
	config.SetApiAccessEnabled(false)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusUnauthorized {
		t.Fatalf("global off = %d, want 401", recorder.Code)
	}
}
