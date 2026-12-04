package httpapi

import (
	"context"
	"io"
	"net/http"
)

// JSONFiller derives fields of a response value just before WriteJSON encodes
// it (avatar.Resolver.Fill fills avatar_url on user objects). It must not
// modify v; it returns v or a modified copy.
type JSONFiller func(ctx context.Context, v any) any

// FillJSON makes every WriteJSON call of later handlers pass its value through
// fill. Handlers need not know about it.
func FillJSON(fill JSONFiller) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if fill == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next.ServeHTTP(&fillingWriter{ResponseWriter: w, ctx: r.Context(), fill: fill}, r)
		})
	}
}

// fillingWriter carries the filler to WriteJSON. It forwards flushing (SSE),
// ReadFrom (sendfile for downloads) and Unwrap (http.ResponseController).
type fillingWriter struct {
	http.ResponseWriter
	ctx  context.Context
	fill JSONFiller
}

func (w *fillingWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *fillingWriter) FlushError() error {
	return http.NewResponseController(w.ResponseWriter).Flush()
}

func (w *fillingWriter) Flush() { _ = w.FlushError() }

func (w *fillingWriter) ReadFrom(src io.Reader) (int64, error) {
	if rf, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		return rf.ReadFrom(src)
	}
	return io.Copy(writerOnly{w.ResponseWriter}, src)
}

// writerOnly hides any ReadFrom method so io.Copy does not recurse.
type writerOnly struct{ io.Writer }

// prepareJSON applies the filler installed by FillJSON, if any.
func prepareJSON(w http.ResponseWriter, v any) any {
	for range 8 {
		switch t := w.(type) {
		case *fillingWriter:
			return t.fill(t.ctx, v)
		case interface{ Unwrap() http.ResponseWriter }:
			w = t.Unwrap()
		default:
			return v
		}
	}
	return v
}
