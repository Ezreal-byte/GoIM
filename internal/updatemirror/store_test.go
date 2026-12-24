package updatemirror

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/update"
)

func makeSignedReleaseDir(t *testing.T, version string, payload []byte) (pubBase64 string, dir string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	feed := update.Feed{
		Schema:  update.SchemaVersion,
		App:     AppID,
		Channel: Channel,
		Latest: update.Release{
			Version:  version,
			Date:     time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC),
			NotesURL: ReleasesBaseURL + "/tag/v" + version,
			Assets: []update.Asset{
				{
					OS: "windows", Arch: "amd64", Format: update.FormatNSIS,
					URL: AssetURL(version, "windows", "amd64", "-Setup.exe"), Size: int64(len(payload)), SHA256: digest,
				},
				{
					OS: "windows", Arch: "amd64", Format: update.FormatZIP,
					URL: AssetURL(version, "windows", "amd64", ".zip"), Size: int64(len(payload)), SHA256: digest,
				},
			},
		},
	}
	feedBytes, err := json.MarshalIndent(feed, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	sig, err := update.Sign(feedBytes, priv)
	if err != nil {
		t.Fatal(err)
	}
	dir = t.TempDir()
	for name, data := range map[string][]byte{
		FeedName:           feedBytes,
		FeedName + ".sig":  []byte(sig + "\n"),
		"RELEASE_NOTES.md": []byte("# GoIM " + version + "\n\n## 新功能\n\n- 支持局域网内网更新\n"),
		AssetName(version, "windows", "amd64", ".zip"): payload,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return base64.StdEncoding.EncodeToString(pub), dir
}

func TestImportLocalVerifiesSignatureAndDigest(t *testing.T) {
	payload := []byte(strings.Repeat("goim-portable-bytes-", 256))
	pub, srcDir := makeSignedReleaseDir(t, "0.3.5", payload)

	store, err := Open(t.TempDir(), pub, 4, nil)
	if err != nil {
		t.Fatal(err)
	}
	ver, imported, err := store.ImportLocal([]string{srcDir})
	if err != nil {
		t.Fatalf("ImportLocal failed: %v", err)
	}
	if ver != "0.3.5" || len(imported) != 1 || imported[0] != "GoIM_0.3.5_windows_amd64.zip" {
		t.Fatalf("ver=%q imported=%v", ver, imported)
	}
	if err := store.SetLatest("0.3.5"); err != nil {
		t.Fatalf("SetLatest: %v", err)
	}
	snap := store.Snapshot(true, "http://192.168.10.12:54321")
	if snap.LatestVersion != "0.3.5" || len(snap.Versions) != 1 || snap.Versions[0].CachedCount != 1 {
		t.Fatalf("unexpected snapshot: %+v", snap)
	}

	// Tampering with package bytes must fail SHA-256 verification.
	tampered := append([]byte(nil), payload...)
	tampered[0] ^= 0xff
	if err := os.WriteFile(filepath.Join(srcDir, "GoIM_0.3.5_windows_amd64.zip"), tampered, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ImportLocal([]string{srcDir}); err == nil {
		t.Fatal("expected tampered package to be rejected")
	}

	// Tampering with goim-update.json must fail Ed25519 signature verification.
	if err := os.WriteFile(filepath.Join(srcDir, FeedName), []byte(`{"schema":1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ImportLocal([]string{srcDir}); err == nil {
		t.Fatal("expected tampered feed to be rejected")
	}
}

func TestHTTPServeRangeAndConcurrencyThrottle(t *testing.T) {
	payload := []byte(strings.Repeat("0123456789abcdef", 1024))
	pub, srcDir := makeSignedReleaseDir(t, "0.3.5", payload)
	store, err := Open(t.TempDir(), pub, 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ImportLocal([]string{srcDir}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetLatest("0.3.5"); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(store.Handler())
	defer srv.Close()

	// 1. /u/latest.json
	resp, err := http.Get(srv.URL + "/u/latest.json")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("latest.json: %v %v", resp, err)
	}
	var latest LatestResponse
	if err := json.NewDecoder(resp.Body).Decode(&latest); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if latest.LatestVersion != "0.3.5" || len(latest.AvailableAssets) != 1 || !latest.NotesAvailable {
		t.Fatalf("unexpected latest: %+v", latest)
	}

	// 2. Range resume on asset
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/u/releases/v0.3.5/assets/GoIM_0.3.5_windows_amd64.zip", nil)
	req.Header.Set("Range", "bytes=100-199")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != http.StatusPartialContent {
		t.Fatalf("range status: %v %v", resp, err)
	}
	resp.Body.Close()

	// 3. Path traversal is rejected with 404
	resp, err = http.Get(srv.URL + "/u/releases/v0.3.5/assets/..%2Fgoim-update.json")
	if err != nil || resp.StatusCode != http.StatusNotFound {
		t.Fatalf("traversal status: %v %v", resp, err)
	}
	resp.Body.Close()

	// 4. Concurrency limit returns 503 + Retry-After
	if !store.tryAcquireSlot() {
		t.Fatal("failed to acquire test slot")
	}
	resp, err = http.Get(srv.URL + "/u/releases/v0.3.5/assets/GoIM_0.3.5_windows_amd64.zip")
	store.releaseSlot()
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("busy status = %d retry-after = %q, want 503 with Retry-After", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
}

func TestIsLANAddress(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "192.168.10.12", "10.0.0.5", "172.16.1.2", "fd12::1", "::1"} {
		if !IsLANAddress(host) {
			t.Fatalf("IsLANAddress(%q) = false, want true", host)
		}
	}
	for _, host := range []string{"8.8.8.8", "1.1.1.1", "140.82.114.4", "169.254.169.254", "fe80::1", "example.com", ""} {
		if IsLANAddress(host) {
			t.Fatalf("IsLANAddress(%q) = true, want false", host)
		}
	}
}

func TestDownloadPageServesCachedPackagesOverLAN(t *testing.T) {
	pub, srcDir := makeSignedReleaseDir(t, "0.3.6", []byte("fake-portable-zip"))

	store, err := Open(t.TempDir(), pub, 2, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ImportLocal([]string{srcDir}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetLatest("0.3.6"); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/u/", nil)
	rec := httptest.NewRecorder()
	store.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /u/ status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"v0.3.6", "GoIM_0.3.6_windows_amd64.zip", "/u/releases/v0.3.6/assets/GoIM_0.3.6_windows_amd64.zip", "下载安装包"} {
		if !strings.Contains(body, want) {
			t.Fatalf("GET /u/ HTML missing %q", want)
		}
	}

	reqVer := httptest.NewRequest(http.MethodGet, "/u/releases/v0.3.6/", nil)
	recVer := httptest.NewRecorder()
	store.Handler().ServeHTTP(recVer, reqVer)
	if recVer.Code != http.StatusOK || !strings.Contains(recVer.Body.String(), "GoIM_0.3.6_windows_amd64.zip") {
		t.Fatalf("GET /u/releases/v0.3.6/ status = %d", recVer.Code)
	}
}
