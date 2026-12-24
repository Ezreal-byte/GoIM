package core

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/update"

	"goim/internal/domain"
	"goim/internal/selfupdate"
	"goim/internal/updatemirror"
)

func createTestSignedRelease(t *testing.T, version string, payload []byte) (pubBase64 string, dir string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(payload)
	digest := hex.EncodeToString(sum[:])
	feed := update.Feed{
		Schema:  update.SchemaVersion,
		App:     updatemirror.AppID,
		Channel: updatemirror.Channel,
		Latest: update.Release{
			Version:  version,
			Date:     time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC),
			NotesURL: updatemirror.ReleasesBaseURL + "/tag/v" + version,
			Assets: []update.Asset{
				{
					OS: "windows", Arch: "amd64", Format: update.FormatZIP,
					URL: updatemirror.AssetURL(version, "windows", "amd64", ".zip"), Size: int64(len(payload)), SHA256: digest,
				},
				{
					OS: "darwin", Arch: "arm64", Format: update.FormatZIP,
					URL: updatemirror.AssetURL(version, "darwin", "arm64", ".zip"), Size: int64(len(payload)), SHA256: digest,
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
		updatemirror.FeedName:          feedBytes,
		updatemirror.FeedName + ".sig": []byte(sig + "\n"),
		"RELEASE_NOTES.md":             []byte("# GoIM " + version + "\n\n- 支持局域网内网更新\n"),
		updatemirror.AssetName(version, "windows", "amd64", ".zip"): payload,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return base64.StdEncoding.EncodeToString(pub), dir
}

func waitCondition(t *testing.T, timeout time.Duration, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		if check() {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("condition not met before timeout")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func TestLANUpdateMirrorEndToEnd(t *testing.T) {
	payload := []byte(strings.Repeat("goim-lan-mirror-payload-", 512))
	pubKey, releaseDir := createTestSignedRelease(t, "0.3.5", payload)

	admin, err := New(Options{
		DataDir:              t.TempDir(),
		Listen:               "127.0.0.1:0",
		Name:                 "运维-张工",
		DisableDiscovery:     true,
		DisableCompatibility: true,
		Version:              "0.3.5",
		UpdatePublicKey:      pubKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close()

	clientNode, err := New(Options{
		DataDir:              t.TempDir(),
		Listen:               "127.0.0.1:0",
		Name:                 "员工-小李",
		DisableDiscovery:     true,
		DisableCompatibility: true,
		Version:              "0.3.4",
		UpdatePublicKey:      pubKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer clientNode.Close()

	clientNode.Submit(domain.Command{Kind: domain.Connect, Address: admin.Address()})
	waitCondition(t, 5*time.Second, func() bool {
		p, ok := clientNode.Snapshot().LookupPeer(admin.Snapshot().Self.ID)
		return ok && p.Online
	})

	// Admin enables update mirror, imports signed offline release, and sets Latest.
	adminDone := make(chan error, 1)
	admin.Submit(domain.Command{
		Kind: domain.SetUpdateMirrorConfig,
		UpdateMirrorConfig: domain.UpdateMirrorConfig{
			Enabled:       true,
			MaxConcurrent: 2,
			StorageDir:    t.TempDir(),
		},
		OnResult: func(err error) { adminDone <- err },
	})
	if err := <-adminDone; err != nil {
		t.Fatalf("enable update mirror: %v", err)
	}

	admin.Submit(domain.Command{
		Kind:     domain.ImportUpdateMirrorLocal,
		Paths:    []string{releaseDir},
		OnResult: func(err error) { adminDone <- err },
	})
	if err := <-adminDone; err != nil {
		t.Fatalf("import local release: %v", err)
	}

	admin.Submit(domain.Command{
		Kind:     domain.SetUpdateMirrorLatest,
		Value:    "0.3.5",
		OnResult: func(err error) { adminDone <- err },
	})
	if err := <-adminDone; err != nil {
		t.Fatalf("set latest: %v", err)
	}

	// Client receives authenticated Peer.UpdateMirror with derived LAN Endpoint.
	adminID := admin.Snapshot().Self.ID
	var endpoint string
	waitCondition(t, 5*time.Second, func() bool {
		p, ok := clientNode.Snapshot().LookupPeer(adminID)
		if !ok || p.UpdateMirror == nil || !p.UpdateMirror.Enabled || p.UpdateMirror.LatestVersion != "0.3.5" || p.UpdateMirror.Endpoint == "" {
			return false
		}
		endpoint = p.UpdateMirror.Endpoint
		return true
	})

	// Client saves update source pointing to Admin by PeerID.
	clientNode.Submit(domain.Command{
		Kind: domain.SetUpdateSource,
		UpdateSource: domain.UpdateSourceConfig{
			Mode:   domain.UpdateSourceLANPeer,
			PeerID: adminID,
		},
		OnResult: func(err error) { adminDone <- err },
	})
	if err := <-adminDone; err != nil {
		t.Fatalf("set update source: %v", err)
	}
	if got := clientNode.Snapshot().Settings.UpdateSource; got.Mode != domain.UpdateSourceLANPeer || got.PeerID != adminID {
		t.Fatalf("saved update source = %+v", got)
	}

	// Verify official Ed25519 signature via TestLANMirror.
	ver, assets, err := selfupdate.TestLANMirror(context.Background(), endpoint, pubKey)
	if err != nil || ver != "0.3.5" || len(assets) != 1 {
		t.Fatalf("TestLANMirror = (%q, %v, %v)", ver, assets, err)
	}

	// Verify full Check + ReleaseNotes + Download completely offline against Admin's LAN HTTP server.
	winClient, err := selfupdate.NewForTest("0.3.4", pubKey, t.TempDir(), selfupdate.Target{OS: "windows", Arch: "amd64", Kind: selfupdate.WindowsZIP})
	if err != nil {
		t.Fatal(err)
	}
	winClient.SetSource(selfupdate.Source{
		Mode:    domain.UpdateSourceLANPeer,
		BaseURL: endpoint,
		Label:   "运维-张工",
	})
	offer, err := winClient.Check(context.Background())
	if err != nil {
		t.Fatalf("LAN Check: %v", err)
	}
	if offer.Version != "0.3.5" || !offer.Automatic || offer.PlatformUncached || offer.SourceLabel != "运维-张工" {
		t.Fatalf("unexpected LAN offer: %+v", offer)
	}
	notes, err := winClient.ReleaseNotes(context.Background(), offer)
	if err != nil || !strings.Contains(notes, "支持局域网内网更新") {
		t.Fatalf("LAN notes = %q, %v", notes, err)
	}
	downloaded, err := winClient.Download(context.Background(), offer, nil)
	if err != nil {
		t.Fatalf("LAN Download: %v", err)
	}
	gotBytes, err := os.ReadFile(downloaded)
	if err != nil || string(gotBytes) != string(payload) {
		t.Fatalf("downloaded bytes mismatch: len=%d err=%v", len(gotBytes), err)
	}
	if adminSnap := admin.Snapshot().UpdateMirror; adminSnap.TotalDownloads < 1 || adminSnap.BytesServed < int64(len(payload)) {
		t.Fatalf("admin mirror stats not updated: %+v", adminSnap)
	}

	// Uncached platform (darwin/arm64) reports PlatformUncached clearly instead of 404.
	macClient, err := selfupdate.NewForTest("0.3.4", pubKey, t.TempDir(), selfupdate.Target{OS: "darwin", Arch: "arm64", Kind: selfupdate.MacApp})
	if err != nil {
		t.Fatal(err)
	}
	macClient.SetSource(selfupdate.Source{Mode: domain.UpdateSourceLANPeer, BaseURL: endpoint, Label: "运维-张工"})
	macOffer, err := macClient.Check(context.Background())
	if err != nil || !macOffer.PlatformUncached || macOffer.Automatic {
		t.Fatalf("mac uncached offer = %+v, %v", macOffer, err)
	}

	// Disabling Admin mirror clears peer broadcast and disables /u/ immediately.
	admin.Submit(domain.Command{
		Kind:               domain.SetUpdateMirrorConfig,
		UpdateMirrorConfig: domain.UpdateMirrorConfig{Enabled: false},
		OnResult:           func(err error) { adminDone <- err },
	})
	if err := <-adminDone; err != nil {
		t.Fatalf("disable mirror: %v", err)
	}
	waitCondition(t, 5*time.Second, func() bool {
		p, ok := clientNode.Snapshot().LookupPeer(adminID)
		return ok && (p.UpdateMirror == nil || !p.UpdateMirror.Enabled)
	})
	resp, err := http.Get(endpoint + "/u/latest.json")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("disabled mirror /u/latest.json status = %d, want 404", resp.StatusCode)
	}
}

func TestLANUpdateMirrorFixedPort(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fixedPort := probe.Addr().(*net.TCPAddr).Port
	_ = probe.Close()

	admin := testNode(t, "固定端口管理员")
	done := make(chan error, 1)
	admin.Submit(domain.Command{
		Kind: domain.SetUpdateMirrorConfig,
		UpdateMirrorConfig: domain.UpdateMirrorConfig{
			Enabled:       true,
			Port:          fixedPort,
			MaxConcurrent: 4,
			StorageDir:    t.TempDir(),
		},
		OnResult: func(err error) { done <- err },
	})
	if err := <-done; err != nil {
		t.Fatalf("enable fixed-port mirror: %v", err)
	}
	wantEndpoint := fmt.Sprintf("http://127.0.0.1:%d", fixedPort)
	snap := admin.Snapshot()
	if !snap.UpdateMirror.Running || snap.UpdateMirror.Endpoint != wantEndpoint {
		t.Fatalf("UpdateMirror = %+v, want endpoint %s", snap.UpdateMirror, wantEndpoint)
	}
	resp, err := http.Get(wantEndpoint + "/u/latest.json")
	if err != nil {
		t.Fatalf("GET fixed-port /u/latest.json: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("fixed-port /u/latest.json status = %d, want 200", resp.StatusCode)
	}

	// Disabling releases the fixed port cleanly.
	admin.Submit(domain.Command{
		Kind:               domain.SetUpdateMirrorConfig,
		UpdateMirrorConfig: domain.UpdateMirrorConfig{Enabled: false, Port: fixedPort},
		OnResult:           func(err error) { done <- err },
	})
	if err := <-done; err != nil {
		t.Fatalf("disable fixed-port mirror: %v", err)
	}
	rebind, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", fixedPort))
	if err != nil {
		t.Fatalf("fixed port was not released after disabling mirror: %v", err)
	}
	_ = rebind.Close()
}
