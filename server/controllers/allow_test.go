package controllers

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAllowStateChangeAcceptsSameSiteGetAndPost(t *testing.T) {
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		req := httptest.NewRequest(method, "http://mail.example.com/api/logout", nil)
		req.Host = "mail.example.com"
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if !AllowStateChange(httptest.NewRecorder(), req) {
			t.Fatalf("%s from same-origin was rejected", method)
		}
	}
}

func TestAllowStateChangeRejectsCrossSiteAndOtherMethods(t *testing.T) {
	cases := []*http.Request{
		func() *http.Request {
			r := httptest.NewRequest(http.MethodGet, "http://mail.example.com/api/logout", nil)
			r.Header.Set("Sec-Fetch-Site", "cross-site")
			return r
		}(),
		func() *http.Request {
			r := httptest.NewRequest(http.MethodGet, "http://mail.example.com/api/logout", nil)
			r.Header.Set("Origin", "https://evil.example")
			return r
		}(),
		func() *http.Request {
			r := httptest.NewRequest(http.MethodGet, "http://mail.example.com/api/logout", nil)
			r.Header.Set("Referer", "https://evil.example/page")
			return r
		}(),
		httptest.NewRequest(http.MethodDelete, "http://mail.example.com/api/logout", nil),
	}
	for i, req := range cases {
		req.Host = "mail.example.com"
		if AllowStateChange(httptest.NewRecorder(), req) {
			t.Fatalf("case %d was accepted", i)
		}
	}
}
