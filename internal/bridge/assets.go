package bridge

import (
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var versionedAsset = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*-[A-Z0-9]{8}\.(js|css|woff2?|ttf|svg)$`)

// Every request reaches the session gate before revalidation. Private code can
// be reused with 304, but cannot be served from a fresh cache after logout.
func (r *Relay) serveAsset(w http.ResponseWriter, req *http.Request, name string) {
	if !versionedAsset.MatchString(name) {
		http.NotFound(w, req)
		return
	}
	path := filepath.Join(r.webDir, "assets", name)
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, req)
		return
	}
	encoding := ""
	br, gz := encodingQuality(req.Header.Get("Accept-Encoding"), "br"), encodingQuality(req.Header.Get("Accept-Encoding"), "gzip")
	choices := []struct {
		name    string
		quality float64
	}{{"br", br}, {"gzip", gz}}
	if gz > br {
		choices[0], choices[1] = choices[1], choices[0]
	}
	for _, choice := range choices {
		if choice.quality <= 0 {
			continue
		}
		suffix := "." + choice.name
		if choice.name == "gzip" {
			suffix = ".gz"
		}
		if compressed, err := os.Open(path + suffix); err == nil {
			f.Close()
			f = compressed
			encoding = choice.name
			break
		}
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, req)
		return
	}
	// ServeContent cannot infer whether Content-Encoding was precomputed.
	// Supply the size of the selected representation for GET and HEAD.
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "private, no-cache")
	w.Header().Set("X-Portal-Cache", "revalidate")
	w.Header().Set("Vary", "Accept-Encoding")
	w.Header().Set("ETag", `"`+name+"-"+encoding+`"`)
	w.Header().Set("Content-Type", mime.TypeByExtension(filepath.Ext(name)))
	if encoding != "" {
		w.Header().Set("Content-Encoding", encoding)
	}
	http.ServeContent(w, req, name, time.Time{}, f)
}

func encodingQuality(header, encoding string) float64 {
	wildcard := float64(0)
	for _, part := range strings.Split(header, ",") {
		fields := strings.Split(strings.TrimSpace(part), ";")
		name := strings.TrimSpace(fields[0])
		if name != encoding && name != "*" {
			continue
		}
		q := float64(1)
		for _, field := range fields[1:] {
			key, value, ok := strings.Cut(strings.TrimSpace(field), "=")
			if ok && key == "q" {
				parsed, err := strconv.ParseFloat(value, 64)
				if err != nil || !(parsed >= 0 && parsed <= 1) {
					q = 0
				} else {
					q = parsed
				}
			}
		}
		if name == encoding {
			return q
		}
		wildcard = q
	}
	return wildcard
}
