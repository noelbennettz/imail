package http_server

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"strings"
)

// gzipAPI compresses JSON API responses larger than the threshold. The API
// builds its JSON in memory, so buffering the response costs nothing extra and
// keeps the session middleware's Set-Cookie headers intact. Streaming file
// routes (folder export, .eml download) stay uncompressed and unbuffered.
func gzipAPI(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !shouldCompressAPI(r.URL.Path, r.Header.Get("Accept-Encoding")) {
			next.ServeHTTP(w, r)
			return
		}
		buf := &bufferedResponse{header: w.Header()}
		next.ServeHTTP(buf, r)
		status := buf.status
		if status == 0 {
			status = http.StatusOK
		}
		body := buf.body.Bytes()
		compressible := status != http.StatusNoContent && status != http.StatusNotModified
		if compressible && len(body) >= 512 && len(buf.header.Values("Content-Encoding")) == 0 {
			var compressed bytes.Buffer
			compressed.Grow(len(body) / 3)
			writer, err := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
			if err == nil {
				if _, err = writer.Write(body); err == nil {
					if err = writer.Close(); err == nil && compressed.Len() < len(body) {
						buf.header.Set("Content-Encoding", "gzip")
						buf.header.Del("Content-Length")
						buf.header.Add("Vary", "Accept-Encoding")
						body = compressed.Bytes()
					}
				}
			}
		}
		w.WriteHeader(status)
		if r.Method != http.MethodHead && len(body) > 0 {
			_, _ = w.Write(body)
		}
	})
}

func shouldCompressAPI(path, acceptEncoding string) bool {
	if !strings.HasPrefix(path, "/api/") || !acceptsGzip(acceptEncoding) {
		return false
	}
	switch {
	case path == "/api/email/export", strings.HasPrefix(path, "/api/email/eml/"):
		return false
	}
	return true
}

type bufferedResponse struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (b *bufferedResponse) Header() http.Header { return b.header }

func (b *bufferedResponse) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

func (b *bufferedResponse) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	return b.body.Write(p)
}
