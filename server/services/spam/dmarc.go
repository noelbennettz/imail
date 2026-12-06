// Package spam decides whether an inbound message belongs in Junk.
//
// The verdict is deliberately explainable: it is a small set of signals that
// each produce a sentence the webmail can show, not a score from a trained
// filter. A self-hosted server cannot maintain training data, and an
// unexplained silent filter is worse than one the user can argue with.
package spam

import (
	"context"
	"net"
	"strings"
	"time"
)

// DMARCPolicy is the published policy of a domain.
type DMARCPolicy string

const (
	PolicyNone       DMARCPolicy = "none"
	PolicyQuarantine DMARCPolicy = "quarantine"
	PolicyReject     DMARCPolicy = "reject"
	// PolicyUnknown means no _dmarc record was found, so the domain makes no
	// claim and its mail is not judged on DMARC.
	PolicyUnknown DMARCPolicy = ""
)

// LookupTXT resolves TXT records. It is a variable so tests can answer without
// a network round trip.
var LookupTXT = func(ctx context.Context, name string) ([]string, error) {
	resolver := net.Resolver{}
	lookupCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	return resolver.LookupTXT(lookupCtx, name)
}

// DMARC returns the policy a domain publishes. Receivers only act on
// p=quarantine and p=reject; p=none asks for visibility, not filtering.
func DMARC(ctx context.Context, domain string) DMARCPolicy {
	domain = strings.TrimSpace(strings.ToLower(domain))
	if domain == "" {
		return PolicyUnknown
	}
	records, err := LookupTXT(ctx, "_dmarc."+domain)
	if err != nil {
		// A missing record is the common case and not an error worth logging
		// on every message; a real resolver failure looks the same here.
		return PolicyUnknown
	}
	for _, record := range records {
		policy, ok := parseDMARCRecord(record)
		if ok {
			return policy
		}
	}
	return PolicyUnknown
}

// parseDMARCRecord reads the p= (and, when present, sp=) tag of a DMARC record.
func parseDMARCRecord(record string) (DMARCPolicy, bool) {
	fields := strings.Split(record, ";")
	tags := map[string]string{}
	for _, field := range fields {
		key, value, found := strings.Cut(strings.TrimSpace(field), "=")
		if !found {
			continue
		}
		tags[strings.ToLower(strings.TrimSpace(key))] = strings.ToLower(strings.TrimSpace(value))
	}
	if tags["v"] != "dmarc1" {
		return PolicyUnknown, false
	}
	policy := DMARCPolicy(tags["p"])
	switch policy {
	case PolicyNone, PolicyQuarantine, PolicyReject:
		return policy, true
	default:
		// An unparsable p= means the record is broken; treat it as no policy
		// rather than guessing what the domain wanted.
		return PolicyUnknown, true
	}
}
