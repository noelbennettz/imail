package http_server

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
)

// staticFile is one embedded asset with both its identity and a cached gzip
// copy. The binary embeds the whole Vue build, so compressing on every request
// would burn CPU on the VPS for no reason; doing it once and keeping ~1 MB of
// compressed bytes makes repeat requests a byte copy.
type staticFile struct {
	raw         []byte
	gzipped     []byte
	contentType string
	etag        string
	compress    bool
}

type staticServer struct {
	fsys  fs.FS
	files map[string]*staticFile
	mu    sync.RWMutex
}

func newStaticServer(fsys fs.FS) *staticServer {
	return &staticServer{fsys: fsys, files: make(map[string]*staticFile)}
}

var (
	sharedStaticOnce sync.Once
	sharedStatic     *staticServer
)

// embeddedStatic returns the one cache shared by the normal server, the HTTPS
// listener and the setup wizard. The cache is filled in the background at
// startup so the first request for a large chunk does not pay for its gzip
// compression on the request path.
func embeddedStatic() *staticServer {
	sharedStaticOnce.Do(func() {
		fe, err := fs.Sub(local, "dist")
		if err != nil {
			panic(err)
		}
		sharedStatic = newStaticServer(fe)
		go sharedStatic.warm()
	})
	return sharedStatic
}

func (s *staticServer) warm() {
	names := make([]string, 0, 64)
	_ = fs.WalkDir(s.fsys, ".", func(name string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() {
			names = append(names, name)
		}
		return nil
	})
	for _, name := range names {
		_, _ = s.load(name)
	}
}

func isCompressibleType(contentType string) bool {
	base := strings.ToLower(strings.TrimSpace(strings.Split(contentType, ";")[0]))
	switch {
	case strings.HasPrefix(base, "text/"):
		return true
	case base == "application/javascript", base == "application/json",
		base == "application/xml", base == "image/svg+xml":
		return true
	}
	return false
}

func (s *staticServer) load(name string) (*staticFile, error) {
	s.mu.RLock()
	cached := s.files[name]
	s.mu.RUnlock()
	if cached != nil {
		return cached, nil
	}
	raw, err := fs.ReadFile(s.fsys, name)
	if err != nil {
		return nil, err
	}
	contentType := mime.TypeByExtension(path.Ext(name))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	// The build emits JS as .js; make sure the browser sees UTF-8 text even on
	// a host whose mime.types table is sparse.
	if strings.HasSuffix(name, ".js") {
		contentType = "text/javascript; charset=utf-8"
	} else if strings.HasSuffix(name, ".css") {
		contentType = "text/css; charset=utf-8"
	} else if strings.HasSuffix(name, ".html") {
		contentType = "text/html; charset=utf-8"
	} else if strings.HasSuffix(name, ".svg") {
		contentType = "image/svg+xml"
	}
	sum := sha256.Sum256(raw)
	entry := &staticFile{
		raw:         raw,
		contentType: contentType,
		etag:        `"` + hex.EncodeToString(sum[:12]) + `"`,
		compress:    isCompressibleType(contentType) && len(raw) >= 512,
	}
	if entry.compress {
		var buf bytes.Buffer
		buf.Grow(len(raw) / 3)
		writer, gzipErr := gzip.NewWriterLevel(&buf, gzip.BestCompression)
		if gzipErr == nil {
			if _, err := writer.Write(raw); err == nil {
				if err = writer.Close(); err == nil {
					entry.gzipped = buf.Bytes()
				}
			}
		}
	}
	s.mu.Lock()
	if existing := s.files[name]; existing != nil {
		s.mu.Unlock()
		return existing, nil
	}
	s.files[name] = entry
	s.mu.Unlock()
	return entry, nil
}

func acceptsGzip(header string) bool {
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(strings.TrimSpace(part), ";")
		if !strings.EqualFold(strings.TrimSpace(fields[0]), "gzip") {
			continue
		}
		disabled := false
		for _, param := range fields[1:] {
			kv := strings.SplitN(strings.TrimSpace(param), "=", 2)
			if len(kv) == 2 && strings.EqualFold(strings.TrimSpace(kv[0]), "q") &&
				strings.TrimSpace(kv[1]) == "0" {
				disabled = true
			}
		}
		return !disabled
	}
	return false
}

func (s *staticServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if name == "" || name == "." {
		name = "index.html"
	}
	entry, err := s.load(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasPrefix(name, "assets/") {
		// Vite names every chunk with a content hash, so it can be cached
		// forever; index.html must stay revalidated to pick up a new build.
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	w.Header().Set("Content-Type", entry.contentType)
	w.Header().Set("ETag", entry.etag)
	if strings.Contains(r.Header.Get("If-None-Match"), entry.etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := entry.raw
	if entry.compress {
		w.Header().Add("Vary", "Accept-Encoding")
		if acceptsGzip(r.Header.Get("Accept-Encoding")) && len(entry.gzipped) > 0 && len(entry.gzipped) < len(entry.raw) {
			w.Header().Set("Content-Encoding", "gzip")
			body = entry.gzipped
		}
	}
	w.Header().Set("Content-Length", itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits [20]byte
	i := len(digits)
	for n > 0 {
		i--
		digits[i] = byte('0' + n%10)
		n /= 10
	}
	return string(digits[i:])
}
