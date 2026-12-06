package spam

import (
	"context"
	"errors"
	"testing"
)

func TestParseDMARCRecord(t *testing.T) {
	cases := []struct {
		record string
		want   DMARCPolicy
		ok     bool
	}{
		{"v=DMARC1; p=reject; rua=mailto:x@example.org", PolicyReject, true},
		{"v=DMARC1; p=quarantine; pct=50", PolicyQuarantine, true},
		{"v=DMARC1; p=none", PolicyNone, true},
		{"V=DMARC1; P=REJECT", PolicyReject, true},
		{"v=spf1 include:_spf.example.org -all", PolicyUnknown, false},
		{"v=DMARC1; p=bogus", PolicyUnknown, true},
	}
	for _, c := range cases {
		got, ok := parseDMARCRecord(c.record)
		if ok != c.ok || got != c.want {
			t.Errorf("parseDMARCRecord(%q) = %q,%t want %q,%t", c.record, got, ok, c.want, c.ok)
		}
	}
}

func TestDMARCUsesResolverAndSurvivesFailure(t *testing.T) {
	old := LookupTXT
	defer func() { LookupTXT = old }()

	asked := ""
	LookupTXT = func(_ context.Context, name string) ([]string, error) {
		asked = name
		return []string{"v=spf1 -all", "v=DMARC1; p=quarantine"}, nil
	}
	if got := DMARC(context.Background(), "Example.ORG"); got != PolicyQuarantine {
		t.Fatalf("DMARC = %q, want quarantine", got)
	}
	if asked != "_dmarc.example.org" {
		t.Fatalf("looked up %q", asked)
	}

	LookupTXT = func(context.Context, string) ([]string, error) { return nil, errors.New("nxdomain") }
	if got := DMARC(context.Background(), "example.org"); got != PolicyUnknown {
		t.Fatalf("DMARC on a resolver error = %q, want unknown", got)
	}
	if got := DMARC(context.Background(), ""); got != PolicyUnknown {
		t.Fatalf("DMARC without a domain = %q, want unknown", got)
	}
}

// The owner's list outranks every measurement, in both directions.
func TestEvaluateSenderListWins(t *testing.T) {
	failing := Input{SPFPassed: false, DKIMPassed: false, Policy: PolicyReject}
	if v := Evaluate(failing); !v.Junk {
		t.Fatal("a reject domain with both checks failing should be junk")
	}

	allowed := failing
	allowed.SenderRule = SenderAllowedByUser
	if v := Evaluate(allowed); v.Junk {
		t.Fatal("an allowed sender was junked")
	}

	passing := Input{SPFPassed: true, DKIMPassed: true, Policy: PolicyReject}
	blocked := passing
	blocked.SenderRule = SenderBlockedByUser
	if v := Evaluate(blocked); !v.Junk || v.Reason != ReasonBlockedSender {
		t.Fatalf("a blocked sender was kept: %+v", v)
	}
}

func TestEvaluateDMARCPolicy(t *testing.T) {
	cases := []struct {
		name   string
		in     Input
		junk   bool
		score  int
		reason string
	}{
		{"reject both fail", Input{Policy: PolicyReject}, true, 2, ReasonDMARCRejectBothFail},
		{"quarantine both fail", Input{Policy: PolicyQuarantine}, true, 2, ReasonDMARCQuarantineBoth},
		{"reject spf passes", Input{Policy: PolicyReject, SPFPassed: true}, false, 1, ReasonDMARCPolicyNoSignal},
		{"reject dkim passes", Input{Policy: PolicyReject, DKIMPassed: true}, false, 1, ReasonDMARCPolicyNoSignal},
		{"reject both pass", Input{Policy: PolicyReject, SPFPassed: true, DKIMPassed: true}, false, 0, ""},
		{"no policy both fail", Input{Policy: PolicyNone}, false, 1, ReasonSPFFailedNoDKIM},
		{"unknown policy both pass", Input{Policy: PolicyUnknown, SPFPassed: true, DKIMPassed: true}, false, 0, ""},
		{"spoofed local", Input{Policy: PolicyNone, SpoofedLocalDomain: true}, true, 2, ReasonSpoofedLocalDomain},
	}
	for _, c := range cases {
		v := Evaluate(c.in)
		if v.Junk != c.junk || v.Score != c.score || v.Reason != c.reason {
			t.Errorf("%s: got %+v want junk=%t score=%d reason=%q", c.name, v, c.junk, c.score, c.reason)
		}
	}
}
