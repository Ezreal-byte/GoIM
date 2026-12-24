// Package selfupdate is GoIM's release policy. Viva owns verification,
// transport, downloads and native installation.
package selfupdate

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/vivaui/viva/update"
	"goim/internal/buildinfo"
	"goim/internal/debupdate"
)

type ed25519Key = ed25519.PublicKey

const (
	AppID    = "dev.goim.desktop"
	Channel  = "stable"
	Releases = buildinfo.RepositoryURL + "/releases"
	FeedName = "goim-update.json"
	FeedURL  = Releases + "/latest/download/" + FeedName
	// ReleaseNotesBytes bounds untrusted release-note text before it reaches
	// the UI. Notes are plain text from GitHub's JSON API.
	ReleaseNotesBytes = 512 << 10
)

var stableVersion = regexp.MustCompile("^(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)\\.(0|[1-9][0-9]*)$")

func StableVersion(value string) (string, bool) {
	version := strings.TrimPrefix(strings.TrimSpace(value), "v")
	return version, len(version) <= 32 && stableVersion.MatchString(version)
}

type Kind uint8

const (
	Unknown Kind = iota
	WindowsSetup
	WindowsMSI
	WindowsZIP
	windowsZIPManual
	MacApp
	MacDownload
	LinuxDeb
	LinuxTar
	linuxDebManual
)

type Target struct {
	OS, Arch string
	Kind     Kind
}

func (t Target) usesVivaInstaller() bool {
	return t.OS == "windows" && (t.Kind == WindowsSetup || t.Kind == WindowsZIP) || t.OS == "darwin" && t.Kind == MacApp
}

func ReleaseURL(version string) string { return Releases + "/tag/v" + version }

func ReleaseNotesURL(version string) string {
	return "https://api.github.com/repos/Ezreal-byte/GoIM/releases/tags/v" + version
}

func AssetName(version, goos, arch, suffix string) string {
	return "GoIM_" + version + "_" + goos + "_" + arch + suffix
}

func AssetURL(version, goos, arch, suffix string) string {
	return Releases + "/download/v" + version + "/" + AssetName(version, goos, arch, suffix)
}

func (t Target) downloadSuffix() string {
	switch t.Kind {
	case WindowsSetup:
		return "-Setup.exe"
	case WindowsMSI:
		return ".msi"
	case WindowsZIP, windowsZIPManual:
		return ".zip"
	case MacApp, MacDownload:
		return ".dmg"
	case LinuxDeb, linuxDebManual:
		return ".deb"
	case LinuxTar:
		return ".tar.gz"
	default:
		return ""
	}
}

// Offer was obtained from a verified GoIM stable feed.
type Offer struct {
	Version, NotesURL, DownloadURL string
	// ManualPageURL points to the release/download page suitable for opening in
	// a browser (GitHub release tag for official source, /u/releases/v<ver>/ for LAN mirror).
	ManualPageURL string
	Bytes         int64
	Automatic     bool
	// FeedUnavailable means the release was found but the signed feed could not be reached.
	FeedUnavailable bool
	// SourceLabel identifies a LAN mirror source (empty for official GitHub).
	SourceLabel string
	// PlatformUncached reports that the LAN mirror has a newer signed release,
	// but has not cached the package for this machine's OS/arch/install kind.
	PlatformUncached bool
	lanBaseURL       string
	asset            update.Asset
	deb              *debupdate.Package
}

func manualOffer(version string, target Target) Offer {
	releaseURL := ReleaseURL(version)
	offer := Offer{Version: version, NotesURL: releaseURL, DownloadURL: releaseURL, ManualPageURL: releaseURL}
	if (target.Arch == "amd64" || target.Arch == "arm64") && target.downloadSuffix() != "" {
		offer.DownloadURL = AssetURL(version, target.OS, target.Arch, target.downloadSuffix())
	}
	return offer
}

func selectOffer(feed *update.Feed, target Target) (Offer, error) {
	version, ok := StableVersion(feed.Latest.Version)
	if !ok || version != feed.Latest.Version {
		return Offer{}, fmt.Errorf("%w: release is not a stable GoIM version", update.ErrManifest)
	}
	offer := manualOffer(version, target)
	if !target.usesVivaInstaller() {
		return offer, nil
	}
	format, suffix := update.FormatZIP, ".zip"
	if target.OS == "windows" && target.Kind == WindowsSetup {
		format, suffix = update.FormatNSIS, "-Setup.exe"
	}
	for _, asset := range feed.Latest.Assets {
		if asset.OS == target.OS && asset.Arch == target.Arch && asset.Format == format {
			if asset.URL != AssetURL(version, target.OS, target.Arch, suffix) {
				return Offer{}, fmt.Errorf("%w: asset is outside the expected GoIM release", update.ErrManifest)
			}
			offer.asset, offer.Automatic, offer.Bytes = asset, true, asset.Size
			break
		}
	}
	return offer, nil
}

type Client struct {
	mu          sync.Mutex
	src         Source
	client      *update.Client
	notesClient *http.Client
	publicKey   ed25519.PublicKey
	target      Target
	cache       string
	version     string
}

// Open constructs the updater for this installation. An unconfigured build
// does not make network requests or run an installer.
func Open(version, publicKey string) (*Client, error) {
	if publicKey == "" {
		return nil, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(resolved))
	cache = filepath.Join(cache, "GoIM", "updates", fmt.Sprintf("%x", sum[:12]))
	target := Target{OS: runtime.GOOS, Arch: runtime.GOARCH, Kind: detectInstall(resolved)}
	return newClient(version, publicKey, cache, target, nil)
}

func newClient(version, publicKey, cache string, target Target, transport http.RoundTripper) (*Client, error) {
	version, ok := StableVersion(version)
	if !ok {
		return nil, errors.New("this build does not report a stable version")
	}
	key, err := update.ParsePublicKey(publicKey)
	if err != nil {
		return nil, err
	}
	if transport == nil {
		transport = updateTransport()
	}
	httpClient := &http.Client{Transport: transport, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 || !trustedUpdateHost(req.URL) {
			return fmt.Errorf("%w: update redirect is outside GitHub releases", ErrUpdateSource)
		}
		return nil
	}}
	c := &Client{notesClient: httpClient, publicKey: key, target: target, cache: cache, version: version}
	client, err := c.signedClient(FeedURL, httpClient)
	if err != nil {
		return nil, err
	}
	c.client = client
	return c, nil
}

func (c *Client) signedClient(feedURL string, httpClient *http.Client) (*update.Client, error) {
	return update.New(update.Config{FeedURL: feedURL, App: AppID, Channel: Channel, Current: c.version,
		PublicKeys: []ed25519.PublicKey{c.publicKey}, HTTP: httpClient, MaxAssetBytes: 512 << 20})
}

func trustedUpdateHost(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com",
		"github-releases.githubusercontent.com", "api.github.com":
		return true
	default:
		return false
	}
}

// ReleaseNotes returns the release-note Markdown without interpreting it. The
// UI renders supported Markdown syntax as text; HTML and unsafe links remain
// inert. The response is bounded and redirects must stay on HTTPS GitHub hosts.
func (c *Client) ReleaseNotes(ctx context.Context, offer Offer) (string, error) {
	version, ok := StableVersion(offer.Version)
	if !ok || version != offer.Version || c == nil || c.notesClient == nil {
		return "", errors.New("invalid release notes request")
	}
	if offer.lanBaseURL != "" {
		return c.releaseNotesLAN(ctx, offer)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, ReleaseNotesURL(version), nil)
	if err != nil {
		return "", err
	}
	request.Header.Set("Accept", "application/vnd.github+json")
	request.Header.Set("User-Agent", "GoIM updater")
	response, err := c.notesClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("release notes returned HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, ReleaseNotesBytes+1))
	if err != nil {
		return "", err
	}
	if len(body) > ReleaseNotesBytes {
		return "", errors.New("release notes are too large")
	}
	var payload struct {
		Body string `json:"body"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", err
	}
	return sanitizeReleaseNotes(payload.Body), nil
}

func sanitizeReleaseNotes(raw string) string {
	notes := strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			return r
		case r < 0x20 || r == 0x7f:
			return -1
		default:
			return r
		}
	}, strings.TrimSpace(raw))
	if utf8.RuneCountInString(notes) > 32_000 {
		notes = string([]rune(notes)[:32_000]) + "…"
	}
	return notes
}

func (c *Client) Download(ctx context.Context, offer Offer, progress func(done, total int64)) (string, error) {
	if offer.lanBaseURL != "" {
		base, err := validateLANBaseURL(offer.lanBaseURL)
		if err != nil {
			return "", err
		}
		lanHTTP := c.lanHTTPClient(base, offer.Version)
		if offer.Automatic && offer.deb != nil {
			return c.downloadDebWithClient(ctx, *offer.deb, lanHTTP, progress)
		}
		if !offer.Automatic || offer.asset.URL == "" {
			return "", update.ErrManagedExternally
		}
		dlClient, err := c.signedClient(Releases+"/download/v"+offer.Version+"/"+FeedName, lanHTTP)
		if err != nil {
			return "", err
		}
		return dlClient.Download(ctx, offer.asset, filepath.Join(c.cache, offer.Version), progress)
	}
	if offer.Automatic && offer.deb != nil {
		return c.downloadDeb(ctx, *offer.deb, progress)
	}
	if !offer.Automatic || offer.asset.URL == "" {
		return "", update.ErrManagedExternally
	}
	return c.client.Download(ctx, offer.asset, filepath.Join(c.cache, offer.Version), progress)
}

func (c *Client) Install(offer Offer, artifact string, args []string, quit func()) error {
	if !offer.Automatic {
		return update.ErrManagedExternally
	}
	// A moved bundle or changed installer registration must not cause the
	// helper to replace a different copy.
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil || detectInstall(exe) != c.target.Kind {
		return update.ErrNotWritable
	}
	pending := filepath.Join(c.cache, "installing")
	if err := os.WriteFile(pending, []byte(offer.Version), 0600); err != nil {
		return err
	}
	if c.target.Kind == LinuxDeb && offer.deb != nil {
		err = installDeb(*offer.deb, artifact, args, quit)
	} else if c.target.OS == "windows" && c.target.Kind == WindowsZIP {
		err = installWindowsZIP(offer, artifact, args, quit)
	} else {
		err = update.Install(update.InstallOptions{
			Artifact: artifact, Asset: offer.asset, Version: offer.Version, App: AppID, Args: args,
		}, quit)
	}
	if err != nil {
		_ = os.Remove(pending)
	}
	return err
}

// PreviousInstall consumes the restart marker. The running version, rather
// than the fact that a helper was started, determines success.
func (c *Client) PreviousInstall() (version string, succeeded bool) {
	path := filepath.Join(c.cache, "installing")
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	var data [40]byte
	n, _ := f.Read(data[:])
	_ = f.Close()
	_ = os.Remove(path)
	version, ok := StableVersion(string(data[:n]))
	if !ok {
		return "", false
	}
	return version, c.version == version
}
