package web

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

var build = fstest.MapFS{
	"index.html":                     {Data: []byte("<!doctype html>shell")},
	"index.html.br":                  {Data: []byte("brotli-shell")},
	"index.html.gz":                  {Data: []byte("gzip-shell")},
	"favicon.svg":                    {Data: []byte("<svg/>")},
	"_app/immutable/entry/app.js":    {Data: []byte("console.log(1)")},
	"_app/immutable/entry/app.js.br": {Data: []byte("brotli-js")},
	"_app/version.json":              {Data: []byte(`{"version":"1"}`)},
}

func get(t *testing.T, h http.Handler, method, target, acceptEncoding string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	if acceptEncoding != "" {
		req.Header.Set("Accept-Encoding", acceptEncoding)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHandler(t *testing.T) {
	notFound := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTeapot) })
	h := Handler(build, notFound)
	tests := []struct {
		name, method, target, accept string
		status                       int
		body, encoding, cache, ctype string
	}{
		{name: "root is the shell", method: "GET", target: "/", status: 200, body: "<!doctype html>shell", cache: "no-cache", ctype: "text/html; charset=utf-8"},
		{name: "deep link is the shell", method: "GET", target: "/agents/123", status: 200, body: "<!doctype html>shell", cache: "no-cache"},
		{name: "brotli preferred", method: "GET", target: "/agents", accept: "gzip, deflate, br", status: 200, body: "brotli-shell", encoding: "br"},
		{name: "gzip when no brotli", method: "GET", target: "/", accept: "gzip", status: 200, body: "gzip-shell", encoding: "gzip"},
		{name: "q=0 refuses brotli", method: "GET", target: "/", accept: "br;q=0, gzip", status: 200, body: "gzip-shell", encoding: "gzip"},
		{name: "file without copies", method: "GET", target: "/favicon.svg", accept: "br", status: 200, body: "<svg/>", cache: "no-cache", ctype: "image/svg+xml"},
		{name: "immutable asset", method: "GET", target: "/_app/immutable/entry/app.js", accept: "br", status: 200, body: "brotli-js", encoding: "br", cache: "public, max-age=31536000, immutable", ctype: "text/javascript; charset=utf-8"},
		{name: "mutable app file", method: "GET", target: "/_app/version.json", status: 200, cache: "no-cache"},
		{name: "missing bundle is not the shell", method: "GET", target: "/_app/immutable/gone.js", status: http.StatusTeapot},
		{name: "api stays api", method: "GET", target: "/api/nope", status: http.StatusTeapot},
		{name: "writes are not pages", method: "POST", target: "/agents", status: http.StatusTeapot},
		{name: "head", method: "HEAD", target: "/settings", status: 200},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := get(t, h, tt.method, tt.target, tt.accept)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d", rec.Code, tt.status)
			}
			if tt.body != "" && rec.Body.String() != tt.body {
				t.Errorf("body = %q, want %q", rec.Body.String(), tt.body)
			}
			if got := rec.Header().Get("Content-Encoding"); got != tt.encoding {
				t.Errorf("Content-Encoding = %q, want %q", got, tt.encoding)
			}
			if tt.cache != "" && rec.Header().Get("Cache-Control") != tt.cache {
				t.Errorf("Cache-Control = %q, want %q", rec.Header().Get("Cache-Control"), tt.cache)
			}
			if tt.ctype != "" && rec.Header().Get("Content-Type") != tt.ctype {
				t.Errorf("Content-Type = %q, want %q", rec.Header().Get("Content-Type"), tt.ctype)
			}
		})
	}
}

func TestHandlerWithoutBuild(t *testing.T) {
	h := Handler(fstest.MapFS{".gitkeep": {}}, http.NotFoundHandler())
	rec := get(t, h, "GET", "/", "")
	if rec.Code != http.StatusNotFound || rec.Header().Get("Content-Type") != "application/problem+json" {
		t.Fatalf("got %d %q, want a 404 problem", rec.Code, rec.Header().Get("Content-Type"))
	}
}
