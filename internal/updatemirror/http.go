package updatemirror

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"goim/internal/debupdate"
)

// LatestResponse is served at GET /u/latest.json for lightweight client checks.
type LatestResponse struct {
	Schema          int       `json:"schema"`
	LatestVersion   string    `json:"latest_version"`
	AvailableAssets []string  `json:"available_assets"`
	NotesAvailable  bool      `json:"notes_available"`
	MaxConcurrent   int       `json:"max_concurrent"`
	ActiveDownloads int       `json:"active_downloads"`
	UpdatedAt       time.Time `json:"updated_at,omitempty"`
}

// IsLANAddress reports whether addr is a loopback or private RFC1918/ULA IP.
// Link-local addresses (e.g. 169.254.0.0/16 cloud metadata) are explicitly excluded.
func IsLANAddress(host string) bool {
	ip, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil {
		return false
	}
	ip = ip.Unmap()
	return ip.IsLoopback() || ip.IsPrivate()
}

// Handler serves read-only LAN update mirror endpoints under /u/:
//   - GET /u, /u/, /u/index.html (HTML download page for Latest)
//   - GET /u/latest.json
//   - GET /u/releases/v<version>/ (HTML download page for specific version)
//   - GET /u/releases/v<version>/goim-update.json(.sig|.deb-amd64|.deb-arm64)
//   - GET /u/releases/v<version>/notes.md
//   - GET /u/releases/v<version>/assets/<filename>
func (s *Store) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")

		path := r.URL.Path
		if path == "/u" {
			http.Redirect(w, r, "/u/", http.StatusFound)
			return
		}
		if path == "/u/" || path == "/u/index.html" {
			s.serveDownloadPage(w, "")
			return
		}
		if path == "/u/latest.json" {
			s.serveLatest(w)
			return
		}
		rest, ok := strings.CutPrefix(path, "/u/releases/v")
		if !ok {
			http.NotFound(w, r)
			return
		}
		ver, tail, ok := strings.Cut(rest, "/")
		if !ok {
			if clean, valid := StableVersion(rest); valid && clean == rest {
				http.Redirect(w, r, "/u/releases/v"+clean+"/", http.StatusFound)
				return
			}
			http.NotFound(w, r)
			return
		}
		if clean, valid := StableVersion(ver); !valid || clean != ver {
			http.NotFound(w, r)
			return
		}
		switch tail {
		case "", "index.html":
			s.serveDownloadPage(w, ver)
		case FeedName, FeedName + ".sig", debupdate.MetadataName("amd64"), debupdate.MetadataName("arm64"):
			s.serveMetadataFile(w, r, ver, tail, "application/json")
		case "notes.md":
			s.serveMetadataFile(w, r, ver, "notes.md", "text/markdown; charset=utf-8")
		default:
			assetName, ok := strings.CutPrefix(tail, "assets/")
			if !ok || assetName == "" || strings.ContainsAny(assetName, `/\`) {
				http.NotFound(w, r)
				return
			}
			s.serveAsset(w, r, ver, assetName)
		}
	})
}

func (s *Store) serveLatest(w http.ResponseWriter) {
	s.mu.Lock()
	latest := s.index.LatestVersion
	resp := LatestResponse{
		Schema:          1,
		LatestVersion:   latest,
		MaxConcurrent:   s.maxConcurrent,
		ActiveDownloads: s.active,
	}
	if v, ok := s.index.Versions[latest]; ok {
		resp.NotesAvailable = v.HasNotes
		resp.UpdatedAt = v.ImportedAt
		for _, a := range v.Assets {
			if fileExists(s.assetPath(latest, a.Name)) {
				resp.AvailableAssets = append(resp.AvailableAssets, a.Name)
			}
		}
	}
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(resp)
}

func (s *Store) serveMetadataFile(w http.ResponseWriter, r *http.Request, version, fileName, contentType string) {
	s.mu.Lock()
	_, ok := s.index.Versions[version]
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	full := filepath.Join(s.versionDir(version), fileName)
	f, err := os.Open(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(fileName, ".sig") {
		contentType = "text/plain; charset=utf-8"
	}
	w.Header().Set("Content-Type", contentType)
	http.ServeContent(w, r, fileName, info.ModTime(), f)
}

func (s *Store) serveAsset(w http.ResponseWriter, r *http.Request, version, assetName string) {
	expected, err := s.lookupExpectedAsset(version, assetName)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	full := s.assetPath(version, expected.Name)
	f, err := os.Open(full)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}

	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(w, r, expected.Name, info.ModTime(), f)
		return
	}

	if !s.tryAcquireSlot() {
		retry := retryAfterSeconds()
		w.Header().Set("Retry-After", strconv.Itoa(retry))
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte("LAN update mirror is busy; retry later\n"))
		return
	}
	defer s.releaseSlot()

	cw := &countingResponseWriter{ResponseWriter: w}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+expected.Name+`"`)
	http.ServeContent(cw, r, expected.Name, info.ModTime(), f)

	// Record download count when transfer reaches end (full GET or final range chunk).
	isNewDownload := r.Header.Get("Range") == "" || strings.HasPrefix(r.Header.Get("Range"), "bytes=0-")
	if cw.written > 0 {
		s.recordServed(version, expected.Name, cw.written, isNewDownload && cw.status < 400)
	}
}

func (s *Store) tryAcquireSlot() bool {
	s.mu.Lock()
	if s.active >= s.maxConcurrent {
		s.mu.Unlock()
		return false
	}
	s.active++
	s.mu.Unlock()
	s.notify()
	return true
}

func (s *Store) releaseSlot() {
	s.mu.Lock()
	if s.active > 0 {
		s.active--
	}
	s.mu.Unlock()
	s.notify()
}

func (s *Store) recordServed(version, assetName string, bytes int64, countDownload bool) {
	s.mu.Lock()
	s.index.BytesServed += bytes
	if countDownload {
		s.index.TotalDownloads++
		if v, ok := s.index.Versions[version]; ok {
			v.Downloads++
			for i := range v.Assets {
				if v.Assets[i].Name == assetName {
					v.Assets[i].Downloads++
					break
				}
			}
			s.index.Versions[version] = v
		}
	}
	_ = s.saveIndexLocked()
	s.mu.Unlock()
	s.notify()
}

func retryAfterSeconds() int {
	var b [2]byte
	_, _ = rand.Read(b[:])
	// 5..18 seconds jittered backoff to spread 100+ clients cleanly.
	return 5 + int(binary.LittleEndian.Uint16(b[:])%14)
}

type countingResponseWriter struct {
	http.ResponseWriter
	status  int
	written int64
}

func (c *countingResponseWriter) WriteHeader(code int) {
	c.status = code
	c.ResponseWriter.WriteHeader(code)
}

func (c *countingResponseWriter) Write(p []byte) (int, error) {
	if c.status == 0 {
		c.status = http.StatusOK
	}
	n, err := c.ResponseWriter.Write(p)
	c.written += int64(n)
	return n, err
}
