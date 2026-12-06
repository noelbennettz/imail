package session

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/alexedwards/scs/v2"
	"github.com/alexedwards/scs/v2/memstore"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
	_ "modernc.org/sqlite"
	"xorm.io/xorm"
)

func TestAuthVersionMigrationPreservesExistingUsers(t *testing.T) {
	engine, err := xorm.NewEngine("sqlite", filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer engine.Close()
	_, err = engine.Exec(`CREATE TABLE user (
		id INTEGER PRIMARY KEY AUTOINCREMENT NOT NULL, account TEXT NOT NULL UNIQUE,
		name TEXT NOT NULL, password TEXT NOT NULL, disabled INTEGER NOT NULL DEFAULT 0,
		is_admin INTEGER NOT NULL DEFAULT 0)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.Exec(`INSERT INTO user (account,name,password) VALUES ('existing','Existing user','test-hash')`); err != nil {
		t.Fatal(err)
	}
	// Database startup uses this same Sync2 call to add the version column.
	if err := engine.Sync2(&models.User{}); err != nil {
		t.Fatal(err)
	}
	var user models.User
	found, err := engine.Where("account=?", "existing").Get(&user)
	if err != nil || !found {
		t.Fatalf("existing user missing: %v", err)
	}
	if user.AuthVersion != 0 || user.Password != "test-hash" {
		t.Fatal("migration changed existing credentials")
	}
}

func setupSessionTest(t *testing.T) (*models.User, context.Context) {
	t.Helper()
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "session.db"), &models.User{})
	oldDB := db.Instance
	db.Instance = engine
	oldManager := Instance
	Instance = scs.New()
	Instance.Store = memstore.New()
	t.Cleanup(func() {
		db.Instance = oldDB
		Instance = oldManager
	})

	user := &models.User{Account: "neo", Name: "Neo", Domain: "example.com", Password: "x"}
	if _, err := engine.Insert(user); err != nil {
		t.Fatalf("insert user: %v", err)
	}

	ctx, err := Instance.Load(context.Background(), "")
	if err != nil {
		t.Fatalf("load session: %v", err)
	}
	if err := Login(ctx, user); err != nil {
		t.Fatalf("login: %v", err)
	}
	return user, ctx
}

// Signing out everywhere bumps the version so a second device's session stops
// working, while the session that asked stays signed in with the new version.
func TestSignOutEverywhereKeepsOnlyThisSession(t *testing.T) {
	user, ctx := setupSessionTest(t)

	other, err := Instance.Load(context.Background(), "")
	if err != nil {
		t.Fatalf("load second session: %v", err)
	}
	Instance.Put(other, "user_id", user.ID)
	Instance.Put(other, "auth_version", user.AuthVersion)
	if current, err := CurrentUser(other); err != nil || current == nil {
		t.Fatalf("the second session should start valid: %+v %v", current, err)
	}

	if err := SignOutEverywhere(ctx, user); err != nil {
		t.Fatalf("sign out everywhere: %v", err)
	}

	var stored models.User
	if _, err := db.Instance.ID(user.ID).Get(&stored); err != nil {
		t.Fatalf("read user: %v", err)
	}
	if stored.AuthVersion != user.AuthVersion+1 {
		t.Fatalf("auth version = %d, want %d", stored.AuthVersion, user.AuthVersion+1)
	}

	if current, err := CurrentUser(ctx); err != nil || current == nil {
		t.Fatalf("the requesting session was logged out too: %+v %v", current, err)
	}
	if current, err := CurrentUser(other); err != nil || current != nil {
		t.Fatalf("the other session survived: %+v %v", current, err)
	}
}
