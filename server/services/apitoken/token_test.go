package apitoken

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
)

func openTokenTestDB(t *testing.T) (*models.User, *models.User) {
	t.Helper()
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "tokens.db"), &models.User{}, &models.ApiToken{})
	oldDB := db.Instance
	oldConfig := config.Instance
	oldEnabled := config.ApiAccessEnabled()
	db.Instance = engine
	config.Instance = &config.Config{Domain: "example.com", Domains: []string{"example.com"}}
	config.SetApiAccessEnabled(true)
	t.Cleanup(func() {
		db.Instance = oldDB
		config.Instance = oldConfig
		config.SetApiAccessEnabled(oldEnabled)
	})
	owner := &models.User{Account: "neo", Name: "Neo", Domain: "example.com", ApiEnabled: 1}
	other := &models.User{Account: "eve", Name: "Eve", Domain: "example.com", ApiEnabled: 1}
	if _, err := engine.Insert(owner); err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Insert(other); err != nil {
		t.Fatal(err)
	}
	return owner, other
}

func TestTokenLifecycleAndSwitches(t *testing.T) {
	owner, other := openTokenTestDB(t)
	view, secret, err := Create(owner.ID, "laptop", []string{ScopeMailRead, ScopeMailSend, ScopeMailRead}, 30)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if !strings.HasPrefix(secret, TokenPrefix) || view.ID == 0 {
		t.Fatalf("secret/view = %q %+v", secret, view)
	}
	if len(view.Scopes) != 2 || view.ExpiresAt <= time.Now().Unix() {
		t.Fatalf("view = %+v", view)
	}
	var stored models.ApiToken
	if _, err := db.Instance.ID(view.ID).Get(&stored); err != nil {
		t.Fatal(err)
	}
	if stored.Hash == secret || strings.Contains(stored.Hash, secret) {
		t.Fatal("stored plaintext instead of the hash")
	}

	user, token, err := Authenticate(secret)
	if err != nil || user.ID != owner.ID || token.ID != view.ID {
		t.Fatalf("authenticate = %+v %+v %v", user, token, err)
	}
	list, err := List(owner.ID)
	if err != nil || len(list) != 1 || list[0].ID != view.ID {
		t.Fatalf("list = %+v %v", list, err)
	}

	// The administrator's switch turns every token off without deleting it.
	config.SetApiAccessEnabled(false)
	if _, _, err := Authenticate(secret); err == nil {
		t.Fatal("token accepted while the server switch was off")
	}
	config.SetApiAccessEnabled(true)

	// The owner's own switch does the same.
	if _, err := db.Instance.Table(&models.User{}).ID(owner.ID).Update(map[string]any{"api_enabled": 0}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Authenticate(secret); err == nil {
		t.Fatal("token accepted while the account switch was off")
	}
	if _, err := db.Instance.Table(&models.User{}).ID(owner.ID).Update(map[string]any{"api_enabled": 1}); err != nil {
		t.Fatal(err)
	}

	// Expiry is checked from the timestamp.
	if _, err := db.Instance.Table(&models.ApiToken{}).ID(view.ID).Update(map[string]any{"expires_at": time.Now().Add(-time.Minute).Unix()}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Authenticate(secret); err == nil {
		t.Fatal("expired token was accepted")
	}

	// Another account cannot revoke it; the owner can.
	if err := Delete(other.ID, view.ID); err == nil {
		t.Fatal("another account deleted the token")
	}
	if err := Delete(owner.ID, view.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, _, err := Authenticate(secret); err == nil {
		t.Fatal("deleted token was accepted")
	}
}

func TestTokenCreateValidation(t *testing.T) {
	owner, _ := openTokenTestDB(t)
	for _, tc := range []struct {
		name   string
		scopes []string
		days   int
	}{
		{"", []string{ScopeMailRead}, 0},
		{"   ", []string{ScopeMailRead}, 0},
		{strings.Repeat("x", 65), []string{ScopeMailRead}, 0},
		{"no scopes", nil, 0},
		{"unknown", []string{"mail:delete-everything"}, 0},
		{"negative expiry", []string{ScopeMailRead}, -1},
		{"too long expiry", []string{ScopeMailRead}, 3651},
	} {
		if _, _, err := Create(owner.ID, tc.name, tc.scopes, tc.days); err == nil {
			t.Fatalf("%q / %v / %d was accepted", tc.name, tc.scopes, tc.days)
		}
	}
	if _, _, err := Create(99999, "orphan", []string{ScopeMailRead}, 0); err == nil {
		t.Fatal("token created for a missing account")
	}
}
