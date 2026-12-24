package smtp_server

import (
	"path/filepath"
	"testing"

	"github.com/noelbennettz/imail/config"
	"github.com/noelbennettz/imail/db"
	"github.com/noelbennettz/imail/dto/parsemail"
	"github.com/noelbennettz/imail/internal/testdb"
	"github.com/noelbennettz/imail/models"
)

func openRoutingDB(t *testing.T, cfg *config.Config) {
	t.Helper()
	engine := testdb.Open(t, filepath.Join(t.TempDir(), "routing.db"), &models.User{})
	oldDB, oldConfig := db.Instance, config.Instance
	db.Instance = engine
	config.Instance = cfg
	t.Cleanup(func() {
		db.Instance = oldDB
		config.Instance = oldConfig
	})
	for _, user := range []models.User{
		{Account: "neo", Name: "Neo", Domain: "example.com", Password: "x"},
		{Account: "trinity", Name: "Trinity", Domain: "example.com", Password: "x"},
		{Account: "inbox", Name: "Catch all", Domain: "second.example", Password: "x"},
		{Account: "four", Name: "Four", Domain: "second.example", Password: "x"},
		{Account: "boss", Name: "Admin", Domain: "example.com", Password: "x", IsAdmin: 1},
		{Account: "gone", Name: "Disabled", Domain: "example.com", Password: "x", Disabled: 1},
	} {
		if _, err := engine.Insert(&user); err != nil {
			t.Fatalf("insert user: %v", err)
		}
	}
}

func routingConfig() *config.Config {
	cfg := &config.Config{
		Domain:  "example.com",
		Domains: []string{"example.com", "second.example"},
		Aliases: map[string][]string{
			"info@example.com":     {"neo", "trinity"},
			"sales@second.example": {"trinity"},
			"INFO@Example.COM":     {"neo"}, // case is normalized on load
		},
		CatchAll: map[string]string{"second.example": "inbox"},
	}
	cfg.ApplyDefaults()
	return cfg
}

func mailTo(addresses ...string) *parsemail.Email {
	email := &parsemail.Email{From: &parsemail.User{EmailAddress: "sender@remote.example"}}
	for _, address := range addresses {
		email.To = append(email.To, &parsemail.User{EmailAddress: address})
	}
	return email
}

func accountsOf(users []*models.User) map[string]bool {
	out := map[string]bool{}
	for _, user := range users {
		out[user.Account] = true
	}
	return out
}

// An alias delivers to every account it lists, at the domain it is written for.
func TestAliasDeliversToEveryTarget(t *testing.T) {
	openRoutingDB(t, routingConfig())
	users, drop, err := resolveIncomingUsers(nil, mailTo("info@example.com"), 0, nil, true, true)
	if err != nil || drop {
		t.Fatalf("resolve: drop=%t err=%v", drop, err)
	}
	got := accountsOf(users)
	if len(got) != 2 || !got["neo"] || !got["trinity"] {
		t.Fatalf("alias delivered to %v", got)
	}
}

// The same local part under another domain is a different alias.
func TestAliasIsDomainSpecific(t *testing.T) {
	openRoutingDB(t, routingConfig())
	users, _, err := resolveIncomingUsers(nil, mailTo("info@second.example"), 0, nil, true, true)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	// info@second.example is not an alias and does not exist as a mailbox, so
	// the catch-all for second.example answers.
	if got := accountsOf(users); !got["inbox"] {
		t.Fatalf("delivered to %v, want the catch-all", got)
	}
}

// A real mailbox always wins over the catch-all.
func TestRealMailboxBeatsCatchAll(t *testing.T) {
	openRoutingDB(t, routingConfig())
	users, _, err := resolveIncomingUsers(nil, mailTo("four@second.example"), 0, nil, true, true)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := accountsOf(users); !got["four"] || got["inbox"] {
		t.Fatalf("delivered to %v", got)
	}
}

// An alias may point at a mailbox on another domain; the domain filter follows
// the mailbox, not the alias.
func TestAliasToAnotherDomain(t *testing.T) {
	openRoutingDB(t, routingConfig())
	users, _, err := resolveIncomingUsers(nil, mailTo("sales@second.example"), 0, nil, true, true)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := accountsOf(users); !got["trinity"] {
		t.Fatalf("delivered to %v", got)
	}
}

// A catch-all must not bring a disabled mailbox back to life.
func TestCatchAllSkipsDisabledMailbox(t *testing.T) {
	cfg := routingConfig()
	cfg.CatchAll = map[string]string{"example.com": "gone"}
	openRoutingDB(t, cfg)
	users, _, err := resolveIncomingUsers(nil, mailTo("nobody@example.com"), 0, nil, true, true)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if got := accountsOf(users); got["gone"] {
		t.Fatalf("a disabled mailbox received catch-all mail: %v", got)
	}
}

// Without any routing the old behaviour stands: an unknown recipient still
// reaches the administrator.
func TestRoutingLeavesUnknownRecipientsAlone(t *testing.T) {
	cfg := &config.Config{Domain: "example.com", Domains: []string{"example.com"}}
	cfg.ApplyDefaults()
	openRoutingDB(t, cfg)
	users, _, err := resolveIncomingUsers(nil, mailTo("nobody@example.com"), 0, nil, true, true)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	got := accountsOf(users)
	if !got["boss"] || len(got) != 1 {
		t.Fatalf("unknown recipient resolved to %v, want only the administrator", got)
	}
}

// A disabled mailbox must not receive mail at all, and its addressed mail must
// not fall through to the catch-all or the administrator.
func TestDisabledMailboxDoesNotReceiveInbound(t *testing.T) {
	openRoutingDB(t, routingConfig())
	users, drop, err := resolveIncomingUsers(nil, mailTo("gone@example.com"), 0, nil, true, true)
	if err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if !drop || len(users) != 0 {
		t.Fatalf("disabled mailbox resolved to %v (drop=%t), want dropped", accountsOf(users), drop)
	}
}

// Envelope domains are case-insensitive.
func TestIncomingDomainIsCaseInsensitive(t *testing.T) {
	openRoutingDB(t, routingConfig())
	users, drop, err := resolveIncomingUsers(nil, mailTo("neo@EXAMPLE.COM"), 0, nil, true, true)
	if err != nil || drop {
		t.Fatalf("resolve: drop=%t err=%v", drop, err)
	}
	if got := accountsOf(users); len(got) != 1 || !got["neo"] {
		t.Fatalf("uppercase domain resolved to %v, want neo", got)
	}
}
