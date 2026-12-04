package attachment

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Layout under CENTRUM_DATA_DIR (paths stored relative, with forward slashes):
//
//	artifacts/<sha256[0:2]>/<sha256>   uploaded artifacts (content-addressed)
//	provider-cache/<attachment id>     cached provider files
//	tmp/                               partial uploads/downloads
const (
	artifactsDir = "artifacts"
	cacheDir     = "provider-cache"
	tmpDir       = "tmp"
)

// MaxCachedProviderFile is the largest provider file kept in the cache;
// larger files are streamed without caching.
const MaxCachedProviderFile int64 = 512 << 20

// tempFile creates a file under <dataDir>/tmp.
func tempFile(dataDir string) (*os.File, error) {
	dir := filepath.Join(dataDir, tmpDir)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, err
	}
	return os.CreateTemp(dir, "part-*")
}

// moveInto renames a finished temp file to rel (relative, slash-separated)
// under dataDir. An existing file with the same content-addressed name is kept.
func moveInto(dataDir, tmpPath, rel string, keepExisting bool) error {
	if !validRel(rel) {
		return fmt.Errorf("attachment: invalid storage path %q", rel)
	}
	dst := filepath.Join(dataDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return err
	}
	if keepExisting {
		if _, err := os.Stat(dst); err == nil {
			return os.Remove(tmpPath)
		}
	}
	return os.Rename(tmpPath, dst)
}

// validRel accepts only clean relative slash paths inside the data directory.
func validRel(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") || strings.ContainsRune(rel, 0) {
		return false
	}
	if path.Clean(rel) != rel {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// openStored opens a stored file through an os.Root so that no stored path
// (even a corrupted one) can escape the data directory.
func openStored(dataDir, rel string) (*os.File, error) {
	if !validRel(rel) {
		return nil, os.ErrNotExist
	}
	root, err := os.OpenRoot(dataDir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(filepath.FromSlash(rel))
}

func artifactPath(sum string) string { return artifactsDir + "/" + sum[:2] + "/" + sum }

func cachePath(id string) string { return cacheDir + "/" + id }

// SanitizeName turns a client-supplied file name into a display name: the
// base name only, without control characters, at most 255 runes.
func SanitizeName(name string) string {
	name = strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(name, "/"); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	if name == "." || name == ".." {
		name = ""
	}
	if utf8.RuneCountInString(name) > 255 {
		r := []rune(name)
		ext := path.Ext(name)
		if utf8.RuneCountInString(ext) > 20 {
			ext = ""
		}
		name = string(r[:255-utf8.RuneCountInString(ext)]) + ext
	}
	return name
}

// normalizeContentType parses a declared type (empty when unusable).
func normalizeContentType(ct string) string {
	if ct == "" {
		return ""
	}
	mt, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return ""
	}
	if cs, ok := params["charset"]; ok && strings.HasPrefix(mt, "text/") {
		return mime.FormatMediaType(mt, map[string]string{"charset": cs})
	}
	return mt
}

// safeTypes are served with their own Content-Type; everything else
// (HTML, SVG, XML, JavaScript, unknown) is served as application/octet-stream.
var safeTypes = map[string]bool{
	"text/plain": true, "text/csv": true, "text/markdown": true,
	"application/json": true, "application/pdf": true, "application/zip": true,
	"application/gzip": true, "application/x-gzip": true, "application/x-tar": true,
	"application/x-7z-compressed": true, "application/x-xz": true, "application/x-bzip2": true,
	"application/vnd.tcpdump.pcap": true, "application/x-executable": true, "application/x-elf": true,
	"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true,
	"application/octet-stream": true,
}

// servedContentType is the Content-Type sent for a stored type.
func servedContentType(stored string) string {
	mt := normalizeContentType(stored)
	base := mt
	if i := strings.IndexByte(base, ';'); i >= 0 {
		base = base[:i]
	}
	if !safeTypes[base] {
		return "application/octet-stream"
	}
	return mt
}

// setDownloadHeaders sets the headers that keep a download from being
// rendered by the browser.
func setDownloadHeaders(w http.ResponseWriter, name, contentType string) {
	h := w.Header()
	h.Set("Content-Type", servedContentType(contentType))
	h.Set("Content-Disposition", contentDisposition(name))
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-cache")
}

// contentDisposition builds `attachment; filename="ascii"; filename*=UTF-8”pct`.
func contentDisposition(name string) string {
	if name == "" {
		name = "download"
	}
	ascii := strings.Map(func(r rune) rune {
		switch {
		case r < 0x20 || r >= 0x7f:
			return '_'
		case r == '"' || r == '\\' || r == ';' || r == '%':
			return '_'
		}
		return r
	}, name)
	return fmt.Sprintf(`attachment; filename="%s"; filename*=UTF-8''%s`, ascii, url.PathEscape(name))
}

// errTooLarge marks an upload above the size limit.
var errTooLarge = errors.New("attachment: file too large")

// limitedCopy copies at most max bytes; more returns errTooLarge.
func limitedCopy(dst io.Writer, src io.Reader, max int64) (int64, error) {
	n, err := io.Copy(dst, io.LimitReader(src, max+1))
	if err != nil {
		return n, err
	}
	if n > max {
		return n, errTooLarge
	}
	return n, nil
}
