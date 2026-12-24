package http_server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func gzipTestFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html":   {Data: []byte("<!doctype html><div id=app></div>")},
		"assets/a.js":  {Data: []byte(strings.Repeat("export const value = 'compressed static asset';\n", 80))},
		"assets/a.css": {Data: []byte(strings.Repeat(".rule { color: red; }\n", 80))},
	}
}

func TestStaticServerCompressesAndCaches(t *testing.T) {
	srv := newStaticServer(gzipTestFS())
	handler := http.HandlerFunc(srv.ServeHTTP)

	// Compressible hashed asset: gzip body, immutable cache, ETag.
	request := httptest.NewRequest(http.MethodGet, "/assets/a.js", nil)
	request.Header.Set("Accept-Encoding", "gzip, deflate")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", got)
	}
	if got := recorder.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Fatalf("Cache-Control = %q", got)
	}
	etag := recorder.Header().Get("ETag")
	if etag == "" {
		t.Fatal("missing ETag")
	}
	reader, err := gzip.NewReader(recorder.Body)
	if err != nil {
		t.Fatalf("gzip reader: %v", err)
	}
	decoded, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("decompress: %v", err)
	}
	if string(decoded) != string(gzipTestFS()["assets/a.js"].Data) {
		t.Fatal("compressed body did not round-trip")
	}

	// A client without gzip still gets the raw bytes.
	request = httptest.NewRequest(http.MethodGet, "/assets/a.css", nil)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Header().Get("Content-Encoding") != "" {
		t.Fatal("unrequested gzip encoding")
	}
	if !strings.Contains(recorder.Body.String(), ".rule { color: red; }") {
		t.Fatal("raw body missing")
	}

	// Revalidation returns 304 with no body.
	request = httptest.NewRequest(http.MethodGet, "/assets/a.js", nil)
	request.Header.Set("Accept-Encoding", "gzip")
	request.Header.Set("If-None-Match", etag)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotModified || recorder.Body.Len() != 0 {
		t.Fatalf("revalidation = %d with %d bytes, want 304 empty", recorder.Code, recorder.Body.Len())
	}

	// index.html stays revalidated so a new build is picked up.
	request = httptest.NewRequest(http.MethodGet, "/", nil)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || recorder.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("index = %d cache %q", recorder.Code, recorder.Header().Get("Cache-Control"))
	}
	if !strings.Contains(recorder.Body.String(), "id=app") {
		t.Fatal("index body missing")
	}

	request = httptest.NewRequest(http.MethodGet, "/missing.js", nil)
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("missing status = %d, want 404", recorder.Code)
	}
}
