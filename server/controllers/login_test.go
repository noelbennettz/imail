package controllers

import (
	"net/http"
	"testing"
)

// A client can prepend entries to X-Forwarded-For; the address the local proxy
// appended on the right is the one the limiter must key on.
func TestLoginSourceUsesRightmostForwardedEntry(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "http://example.test/api/login", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.RemoteAddr = "127.0.0.1:43210"
	req.Header.Set("X-Forwarded-For", "198.51.100.1, 203.0.113.7")
	if got := loginSource(req); got != "203.0.113.7" {
		t.Fatalf("loginSource = %q, want the proxy-appended address", got)
	}
	req.Header.Set("X-Forwarded-For", "203.0.113.7, 127.0.0.1")
	if got := loginSource(req); got != "203.0.113.7" {
		t.Fatalf("loginSource skipped the real client behind a loopback proxy: %q", got)
	}
	req.RemoteAddr = "198.51.100.9:43210"
	req.Header.Set("X-Forwarded-For", "203.0.113.7")
	if got := loginSource(req); got != "198.51.100.9" {
		t.Fatalf("a remote peer's forwarded header was trusted: %q", got)
	}
}
