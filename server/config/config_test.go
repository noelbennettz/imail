package config

import (
	"testing"

	"github.com/noelbennettz/imail/utils/netutil"
)

func TestApplyDefaultsNormalizesNetworkModes(t *testing.T) {
	cases := []struct {
		listen string
		egress string
	}{
		{listen: "", egress: ""},
		{listen: "v4", egress: "v6"},
		{listen: "IPV6", egress: "IPV4"},
		{listen: "both", egress: "both"},
		{listen: "nonsense", egress: "nonsense"},
	}
	for _, tc := range cases {
		cfg := Config{ListenMode: tc.listen, EgressMode: tc.egress}
		cfg.ApplyDefaults()
		if cfg.ListenMode != netutil.NormalizeMode(tc.listen) {
			t.Fatalf("ListenMode = %q, want %q", cfg.ListenMode, netutil.NormalizeMode(tc.listen))
		}
		if cfg.EgressMode != netutil.NormalizeMode(tc.egress) {
			t.Fatalf("EgressMode = %q, want %q", cfg.EgressMode, netutil.NormalizeMode(tc.egress))
		}
	}
}

func TestApplyDefaultsNormalizesRouting(t *testing.T) {
	cfg := &Config{
		Aliases: map[string][]string{
			" Info@Example.COM ": {" Neo ", "neo", "", "TRINITY"},
			"info@example.com":   {"bob"},
			"not-an-address":     {"neo"},
			"":                   {"neo"},
		},
		CatchAll: map[string]string{
			"Second.Example": " Inbox ",
			"":               "neo",
		},
	}
	cfg.ApplyDefaults()

	// Two spellings of the same alias merge instead of one silently winning,
	// and duplicates and empty targets are dropped.
	targets := cfg.AliasTargets("info", "example.com")
	want := []string{"neo", "trinity", "bob"}
	if len(targets) != len(want) {
		t.Fatalf("targets = %v, want %v", targets, want)
	}
	for i, target := range want {
		if targets[i] != target {
			t.Fatalf("targets[%d] = %q, want %q", i, targets[i], target)
		}
	}
	if got := cfg.AliasTargets("not-an-address", "example.com"); len(got) != 0 {
		t.Fatalf("an address without @ became an alias: %v", got)
	}
	if got := cfg.CatchAllAccount("second.example"); got != "inbox" {
		t.Fatalf("catch-all = %q", got)
	}
	if got := cfg.CatchAllAccount("unknown.example"); got != "" {
		t.Fatalf("catch-all for an unconfigured domain = %q", got)
	}

	if !cfg.IsAliasOf("INFO@example.com", "Trinity") {
		t.Fatal("IsAliasOf should be case-insensitive on both sides")
	}
	if cfg.IsAliasOf("info@example.com", "inbox") {
		t.Fatal("IsAliasOf accepted an account that is not a target")
	}
}

func TestApplyDefaultsKeepsFailedSigninLimitOn(t *testing.T) {
	// A config.json written before the setting existed has no field; the
	// decoded pointer is nil and the protection must stay on.
	var legacy Config
	legacy.ApplyDefaults()
	if legacy.LimitFailedSignins == nil {
		t.Fatal("LimitFailedSignins = nil after ApplyDefaults, want a value")
	}
	if !*legacy.LimitFailedSignins {
		t.Fatal("LimitFailedSignins = false for a config without the field, want true")
	}
	if !LoginLimiterEnabled() {
		t.Fatal("live limiter setting is off for a config without the field")
	}

	disabled := false
	explicit := Config{LimitFailedSignins: &disabled}
	explicit.ApplyDefaults()
	if explicit.LimitFailedSignins == nil || *explicit.LimitFailedSignins {
		t.Fatal("ApplyDefaults overrode an explicit false")
	}
	if LoginLimiterEnabled() {
		t.Fatal("live limiter setting is on after an explicit false")
	}

	// Leave the process-wide value enabled so other tests see the default.
	enabled := true
	enabledConfig := Config{LimitFailedSignins: &enabled}
	enabledConfig.ApplyDefaults()
}

func TestRedactedRemovesSecrets(t *testing.T) {
	cfg := &Config{
		DbType:             DBTypeMySQL,
		DbDSN:              "user:secret@tcp(db:3306)/imail",
		DNSApiToken:        "dns-secret",
		DomainCertificates: map[string]DomainCertificate{"example.com": {Mode: "dns-cloudflare", Token: "cf-secret"}},
	}
	red := cfg.Redacted()
	if red.DbDSN != "[redacted]" {
		t.Fatalf("DbDSN = %q, want redacted", red.DbDSN)
	}
	if red.DNSApiToken != "" {
		t.Fatalf("DNSApiToken = %q, want empty", red.DNSApiToken)
	}
	if token := red.DomainCertificates["example.com"].Token; token != "" {
		t.Fatalf("certificate token = %q, want empty", token)
	}
	if cfg.DbDSN == red.DbDSN {
		t.Fatal("original config was mutated")
	}
	sqlite := (&Config{DbType: DBTypeSQLite, DbDSN: "/data/imail.db"}).Redacted()
	if sqlite.DbDSN != "/data/imail.db" {
		t.Fatalf("sqlite path = %q, want kept", sqlite.DbDSN)
	}
}
