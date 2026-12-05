// Package web serves the web app from the server: the SvelteKit static build,
// embedded at build time, so one container is the whole origin
// (docs/src/content/docs/deployment/overview.md, "One image").
//
// The root Dockerfile copies frontend/build into dist/ before `go build`. In
// development dist/ holds only .gitkeep and the Vite dev server serves the app.
package web

import (
	"embed"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"

	"github.com/yorukot/centrum/backend/internal/httpapi"
)

//go:embed all:dist
var dist embed.FS

// immutablePrefix holds the hashed bundles: a file there never changes.
const immutablePrefix = "_app/immutable/"

// encodings are the precompressed copies the build writes, in order of preference.
var encodings = []struct{ name, ext string }{{"br", ".br"}, {"gzip", ".gz"}}

// Build is the embedded build of the web app (only .gitkeep in development).
func Build() fs.FS {
	files, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // the embed pattern guarantees dist/
	}
	return files
}

// Handler answers GET and HEAD for every path outside /api/: a file of the
// build, or index.html, whose router shows the page. A missing file under
// /_app/ is a 404, so a stale tab gets an error instead of HTML for a script.
// Other requests go to notFound.
func Handler(files fs.FS, notFound http.Handler) http.Handler {
	_, err := fs.Stat(files, "index.html")
	built := err == nil
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if (r.Method != http.MethodGet && r.Method != http.MethodHead) || name == "api" || strings.HasPrefix(name, "api/") {
			notFound.ServeHTTP(w, r)
			return
		}
		if !built {
			httpapi.WriteError(w, r, http.StatusNotFound, httpapi.ProblemNotFound,
				"This server was built without the web app. In development, open the Vite dev server (mise run dev:web).")
			return
		}
		if name == "" || !isFile(files, name) {
			if strings.HasPrefix(name, "_app/") {
				notFound.ServeHTTP(w, r)
				return
			}
			name = "index.html"
		}
		serve(w, r, files, name)
	})
}

func isFile(files fs.FS, name string) bool {
	info, err := fs.Stat(files, name)
	return err == nil && !info.IsDir()
}

// serve writes a file, or its precompressed copy when the client accepts it.
func serve(w http.ResponseWriter, r *http.Request, files fs.FS, name string) {
	h := w.Header()
	if strings.HasPrefix(name, immutablePrefix) {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	if ctype := mime.TypeByExtension(path.Ext(name)); ctype != "" {
		h.Set("Content-Type", ctype)
	}
	file := name
	accept := r.Header.Get("Accept-Encoding")
	for _, enc := range encodings {
		if !isFile(files, name+enc.ext) {
			continue
		}
		h.Set("Vary", "Accept-Encoding")
		if acceptsEncoding(accept, enc.name) {
			h.Set("Content-Encoding", enc.name)
			file = name + enc.ext
			break
		}
	}
	http.ServeFileFS(w, r, files, file)
}

// acceptsEncoding reports whether an Accept-Encoding header lists enc with a
// weight above zero.
func acceptsEncoding(header, enc string) bool {
	for part := range strings.SplitSeq(header, ",") {
		token, params, _ := strings.Cut(part, ";")
		if !strings.EqualFold(strings.TrimSpace(token), enc) {
			continue
		}
		for param := range strings.SplitSeq(params, ";") {
			key, value, _ := strings.Cut(strings.TrimSpace(param), "=")
			if strings.EqualFold(key, "q") {
				q, err := strconv.ParseFloat(value, 64)
				return err == nil && q > 0
			}
		}
		return true
	}
	return false
}
