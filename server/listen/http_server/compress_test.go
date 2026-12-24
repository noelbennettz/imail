package http_server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGzipAPICompressesJSONAndKeepsCookies(t *testing.T) {
	payload := `{"errorNo":0,"data":"` + strings.Repeat("x", 2048) + `"}`
	handler := gzipAPI(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "imail_session", Value: "token", HttpOnly: true})
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, payload)
	}))

	request := httptest.NewRequest(http.MethodPost, "/api/email/list", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if got := recorder.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if recorder.Header().Get("Set-Cookie") == "" {
		t.Fatal("session cookie lost during compression")
	}
	reader, err := gzip.NewReader(recorder.Body)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := io.ReadAll(reader)
	if err != nil || string(decoded) != payload {
		t.Fatalf("decoded = %q err=%v", decoded, err)
	}

	// No Accept-Encoding: plain response.
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/email/list", nil))
	if recorder.Header().Get("Content-Encoding") != "" || recorder.Body.String() != payload {
		t.Fatalf("unexpected plain response: %q", recorder.Header().Get("Content-Encoding"))
	}

	// Small responses skip gzip overhead.
	small := gzipAPI(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	request = httptest.NewRequest(http.MethodPost, "/api/email/read", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	recorder = httptest.NewRecorder()
	small.ServeHTTP(recorder, request)
	if recorder.Header().Get("Content-Encoding") != "" {
		t.Fatal("small response was compressed")
	}

	// Streaming exports stay untouched.
	stream := gzipAPI(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, payload)
	}))
	request = httptest.NewRequest(http.MethodGet, "/api/email/export", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	recorder = httptest.NewRecorder()
	stream.ServeHTTP(recorder, request)
	if recorder.Header().Get("Content-Encoding") != "" || recorder.Body.String() != payload {
		t.Fatal("export stream was buffered/compressed")
	}
}
