package selfupdate

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/vivaui/viva/update"

	"goim/internal/debupdate"
	"goim/internal/domain"
)

var (
	ErrLANMirrorOffline = errors.New("selected LAN update mirror is offline")
	ErrLANMirrorInvalid = errors.New("invalid LAN update mirror address")
)

// Source selects where a selfupdate.Client checks for and downloads releases.
// The zero value keeps official GitHub Releases as the default.
type Source struct {
	Mode    domain.UpdateSourceMode
	BaseURL string // normalized http(s)://ip:port for LAN modes
	Label   string // human-readable label shown in the update dialog
}

func (s Source) IsLAN() bool {
	return s.Mode == domain.UpdateSourceLANPeer || s.Mode == domain.UpdateSourceLANManual
}

type queueWaitKey struct{}

// WithQueueWaitCallback attaches a callback invoked when a LAN update mirror
// returns HTTP 503 with Retry-After and the client waits before retrying.
// waitSeconds == 0 signals that queueing ended and transfer resumed.
func WithQueueWaitCallback(ctx context.Context, fn func(waitSeconds int)) context.Context {
	if fn == nil {
		return ctx
	}
	return context.WithValue(ctx, queueWaitKey{}, fn)
}

func notifyQueueWait(ctx context.Context, seconds int) {
	if fn, ok := ctx.Value(queueWaitKey{}).(func(int)); ok && fn != nil {
		fn(seconds)
	}
}

type lanLatestResponse struct {
	Schema          int      `json:"schema"`
	LatestVersion   string   `json:"latest_version"`
	AvailableAssets []string `json:"available_assets"`
	NotesAvailable  bool     `json:"notes_available"`
}

func validateLANBaseURL(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, ErrLANMirrorInvalid
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, ErrLANMirrorInvalid
	}
	ip, err := netip.ParseAddr(u.Hostname())
	if err != nil {
		return nil, ErrLANMirrorInvalid
	}
	ip = ip.Unmap()
	if !ip.IsLoopback() && !ip.IsPrivate() {
		return nil, ErrLANMirrorInvalid
	}
	u.Path, u.RawQuery, u.Fragment = "", "", ""
	return u, nil
}

// SetSource updates the active update source without restarting the client.
func (c *Client) SetSource(src Source) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.src = src
	c.mu.Unlock()
}

func (c *Client) currentSource() Source {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.src
}

// lanHTTPClient returns an HTTP client for direct LAN mirror communication
// (bypassing any internet proxy that cannot reach private LAN hosts).
func (c *Client) lanHTTPClient(base *url.URL, version string) *http.Client {
	inner := &http.Transport{
		Proxy:                 nil,
		ResponseHeaderTimeout: 15 * time.Second,
	}
	return &http.Client{
		Transport: &lanMirrorTransport{
			base:    base,
			version: version,
			inner:   inner,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fmt.Errorf("%w: unexpected redirect from LAN update mirror", ErrUpdateSource)
		},
	}
}

// lanMirrorTransport maps official HTTPS GitHub release URLs used by Viva's
// signed updater onto the LAN admin mirror's /u/ endpoints while preserving
// Range resume headers and transparently backing off on HTTP 503 Retry-After.
type lanMirrorTransport struct {
	base    *url.URL
	version string
	inner   http.RoundTripper
}

func (t *lanMirrorTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	mappedPath, err := t.mapPath(req.URL)
	if err != nil {
		return nil, err
	}
	targetURL := *t.base
	targetURL.Path = mappedPath

	const maxQueueRetries = 20
	for attempt := 0; attempt <= maxQueueRetries; attempt++ {
		cloned := req.Clone(req.Context())
		cloned.URL = &targetURL
		cloned.Host = targetURL.Host
		cloned.RequestURI = ""
		resp, err := t.inner.RoundTrip(cloned)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusServiceUnavailable {
			if attempt > 0 {
				notifyQueueWait(req.Context(), 0)
			}
			resp.Request = req
			return resp, nil
		}
		retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"))
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if attempt == maxQueueRetries {
			return nil, fmt.Errorf("%w: HTTP 503", ErrUpdateHTTP)
		}
		wait := retryAfter + lanJitterSeconds(4)
		if wait < 1 {
			wait = 1
		}
		notifyQueueWait(req.Context(), wait)
		timer := time.NewTimer(time.Duration(wait) * time.Second)
		select {
		case <-req.Context().Done():
			timer.Stop()
			notifyQueueWait(req.Context(), 0)
			return nil, req.Context().Err()
		case <-timer.C:
		}
	}
	return nil, ErrUpdateHTTP
}

func (t *lanMirrorTransport) mapPath(u *url.URL) (string, error) {
	prefix := Releases + "/download/v" + t.version + "/"
	raw := u.String()
	name, ok := strings.CutPrefix(raw, prefix)
	if !ok || name == "" || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("%w: unexpected LAN mirror request %s", ErrUpdateSource, raw)
	}
	switch name {
	case FeedName, FeedName + ".sig", debupdate.MetadataName("amd64"), debupdate.MetadataName("arm64"):
		return "/u/releases/v" + t.version + "/" + name, nil
	default:
		return "/u/releases/v" + t.version + "/assets/" + name, nil
	}
}

func parseRetryAfter(value string) int {
	n, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil || n <= 0 {
		return 5
	}
	if n > 60 {
		return 60
	}
	return n
}

func lanJitterSeconds(maxExtra int) int {
	if maxExtra <= 0 {
		return 0
	}
	var b [1]byte
	_, _ = rand.Read(b[:])
	return int(binary.LittleEndian.Uint16([]byte{b[0], 0}) % uint16(maxExtra+1))
}

func (c *Client) checkLANMirror(ctx context.Context, src Source) (Offer, error) {
	if strings.TrimSpace(src.BaseURL) == "" {
		return Offer{}, ErrLANMirrorOffline
	}
	base, err := validateLANBaseURL(src.BaseURL)
	if err != nil {
		return Offer{}, err
	}
	latest, err := fetchLANLatest(ctx, base)
	if err != nil {
		return Offer{}, err
	}
	if latest.LatestVersion == "" {
		return Offer{}, nil
	}
	ver, ok := StableVersion(latest.LatestVersion)
	if !ok || ver != latest.LatestVersion {
		return Offer{}, fmt.Errorf("%w: LAN mirror reported invalid version %q", update.ErrManifest, latest.LatestVersion)
	}
	order, err := update.Compare(ver, c.version)
	if err != nil || order <= 0 {
		return Offer{}, err
	}

	httpClient := c.lanHTTPClient(base, ver)
	feedURL := Releases + "/download/v" + ver + "/" + FeedName
	verifier, err := c.signedClient(feedURL, httpClient)
	if err != nil {
		return Offer{}, err
	}
	feed, err := verifier.Check(ctx)
	if err != nil {
		return Offer{}, err
	}
	if feed == nil || feed.Latest.Version != ver {
		return Offer{}, fmt.Errorf("%w: signed feed does not match LAN mirror version v%s", update.ErrManifest, ver)
	}
	offer, err := selectOffer(feed, c.target)
	if err != nil {
		return Offer{}, err
	}
	if c.target.OS == "linux" && c.target.Kind == LinuxDeb && (c.target.Arch == "amd64" || c.target.Arch == "arm64") {
		offer, err = c.debOfferWithClient(ctx, offer, httpClient)
		if err != nil {
			return Offer{}, err
		}
	}
	offer.SourceLabel = src.Label
	if offer.SourceLabel == "" {
		offer.SourceLabel = base.Host
	}
	offer.lanBaseURL = base.String()
	offer.ManualPageURL = base.String() + "/u/releases/v" + ver + "/"
	if offer.NotesURL != "" {
		offer.NotesURL = base.String() + "/u/releases/v" + ver + "/notes.md"
	}

	// Determine the expected filename for this machine and verify whether the
	// LAN mirror actually cached it. Never leave DownloadURL pointing to GitHub
	// when operating against a LAN update mirror.
	expectedFile := expectedOfferAssetName(offer, c.target)
	available := make(map[string]bool, len(latest.AvailableAssets))
	for _, name := range latest.AvailableAssets {
		available[name] = true
	}
	switch {
	case expectedFile != "" && available[expectedFile]:
		offer.DownloadURL = base.String() + "/u/releases/v" + ver + "/assets/" + expectedFile
	case expectedFile != "":
		offer.Automatic = false
		offer.Bytes = 0
		offer.PlatformUncached = true
		offer.DownloadURL = offer.ManualPageURL
	default:
		// Unknown install kind: cannot auto-install, fall back to the LAN
		// mirror's built-in browser download page.
		offer.Automatic = false
		offer.DownloadURL = offer.ManualPageURL
	}
	return offer, nil
}

func expectedOfferAssetName(offer Offer, target Target) string {
	if offer.deb != nil {
		return AssetName(offer.Version, "linux", target.Arch, ".deb")
	}
	if offer.asset.URL != "" {
		return path.Base(offer.asset.URL)
	}
	if (target.Arch == "amd64" || target.Arch == "arm64") && target.downloadSuffix() != "" {
		return AssetName(offer.Version, target.OS, target.Arch, target.downloadSuffix())
	}
	return ""
}

func fetchLANLatest(ctx context.Context, base *url.URL) (lanLatestResponse, error) {
	client := &http.Client{
		Timeout: 6 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
		},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fmt.Errorf("%w: unexpected redirect from LAN update mirror", ErrUpdateSource)
		},
	}
	target := *base
	target.Path = "/u/latest.json"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return lanLatestResponse{}, err
	}
	req.Header.Set("User-Agent", "GoIM updater")
	resp, err := client.Do(req)
	if err != nil {
		return lanLatestResponse{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return lanLatestResponse{}, updateHTTPError(resp)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return lanLatestResponse{}, err
	}
	var latest lanLatestResponse
	if err := json.Unmarshal(raw, &latest); err != nil {
		return lanLatestResponse{}, fmt.Errorf("%w: invalid LAN latest.json: %v", ErrUpdateSource, err)
	}
	return latest, nil
}

func (c *Client) releaseNotesLAN(ctx context.Context, offer Offer) (string, error) {
	base, err := validateLANBaseURL(offer.lanBaseURL)
	if err != nil {
		return "", err
	}
	target := *base
	target.Path = "/u/releases/v" + offer.Version + "/notes.md"
	client := &http.Client{
		Timeout:   6 * time.Second,
		Transport: &http.Transport{Proxy: nil},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return fmt.Errorf("%w: unexpected redirect from LAN update mirror", ErrUpdateSource)
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("LAN release notes returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, ReleaseNotesBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > ReleaseNotesBytes {
		return "", errors.New("release notes are too large")
	}
	return sanitizeReleaseNotes(string(data)), nil
}

// NewForTest constructs a Client with an explicit target for cross-package tests.
func NewForTest(version, publicKey, cache string, target Target) (*Client, error) {
	return newClient(version, publicKey, cache, target, nil)
}

// TestLANMirror verifies connectivity and official Ed25519 signature of a
// manual LAN mirror URL for the settings UI's "Test connection" action.
func TestLANMirror(ctx context.Context, rawURL, publicKey string) (version string, assets []string, err error) {
	base, err := validateLANBaseURL(rawURL)
	if err != nil {
		return "", nil, errors.New("请输入有效的局域网私网或本机地址（例如 http://192.168.10.12:54321）")
	}
	latest, err := fetchLANLatest(ctx, base)
	if err != nil {
		return "", nil, fmt.Errorf("无法连接该内网更新源: %w", err)
	}
	if latest.LatestVersion == "" {
		return "", nil, nil
	}
	ver, ok := StableVersion(latest.LatestVersion)
	if !ok || ver != latest.LatestVersion {
		return "", nil, errors.New("内网更新源返回了无效的版本号")
	}
	if strings.TrimSpace(publicKey) != "" {
		key, parseErr := update.ParsePublicKey(publicKey)
		if parseErr != nil {
			return "", nil, parseErr
		}
		httpClient := &http.Client{
			Timeout: 8 * time.Second,
			Transport: &lanMirrorTransport{
				base:    base,
				version: ver,
				inner:   &http.Transport{Proxy: nil, ResponseHeaderTimeout: 6 * time.Second},
			},
		}
		verifier, newErr := update.New(update.Config{
			FeedURL:    Releases + "/download/v" + ver + "/" + FeedName,
			App:        AppID,
			Channel:    Channel,
			Current:    "0.0.0",
			PublicKeys: []ed25519Key{key},
			HTTP:       httpClient,
		})
		if newErr != nil {
			return "", nil, newErr
		}
		if _, checkErr := verifier.Check(ctx); checkErr != nil {
			return "", nil, fmt.Errorf("连接成功，但官方签名校验失败: %w", checkErr)
		}
	}
	return ver, latest.AvailableAssets, nil
}
