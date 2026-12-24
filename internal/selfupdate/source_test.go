package selfupdate

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"goim/internal/domain"
)

func TestLANMirrorTransportRetries503WithQueueCallback(t *testing.T) {
	data := "goim-lan-queued-download-payload"
	feed := fixtureFeed(data)
	key, body, sig := signedFixture(t, feed)

	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/u/latest.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"schema":1,"latest_version":"0.1.5","available_assets":["GoIM_0.1.5_windows_amd64.zip"],"notes_available":false}`))
		case "/u/releases/v0.1.5/" + FeedName:
			_, _ = w.Write([]byte(body))
		case "/u/releases/v0.1.5/" + FeedName + ".sig":
			_, _ = w.Write([]byte(sig))
		case "/u/releases/v0.1.5/assets/GoIM_0.1.5_windows_amd64.zip":
			if attempts.Add(1) == 1 {
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte(data))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client, err := newClient("0.1.4", key, t.TempDir(), Target{OS: "windows", Arch: "amd64", Kind: WindowsZIP}, nil)
	if err != nil {
		t.Fatal(err)
	}
	client.SetSource(Source{Mode: domain.UpdateSourceLANManual, BaseURL: srv.URL, Label: "Test LAN"})
	offer, err := client.Check(context.Background())
	if err != nil || !offer.Automatic || offer.Version != "0.1.5" {
		t.Fatalf("Check = %+v, %v", offer, err)
	}
	var waited []int
	ctx := WithQueueWaitCallback(context.Background(), func(sec int) {
		waited = append(waited, sec)
	})
	path, err := client.Download(ctx, offer, nil)
	if err != nil || path == "" {
		t.Fatalf("Download after 503 = %q, %v", path, err)
	}
	if attempts.Load() < 2 {
		t.Fatalf("attempts = %d, want >= 2", attempts.Load())
	}
	if len(waited) < 2 || waited[0] <= 0 || waited[len(waited)-1] != 0 {
		t.Fatalf("queue wait callbacks = %v, want [>0, ..., 0]", waited)
	}
}

func TestValidateLANBaseURLRejectsPublicAddresses(t *testing.T) {
	if _, err := validateLANBaseURL("http://8.8.8.8:8080"); err == nil {
		t.Fatal("public IP should be rejected")
	}
	if _, err := validateLANBaseURL("https://example.com"); err == nil {
		t.Fatal("public hostname should be rejected")
	}
	u, err := validateLANBaseURL("192.168.10.12:54321")
	if err != nil || u.String() != "http://192.168.10.12:54321" {
		t.Fatalf("valid LAN URL = %v, %v", u, err)
	}
}
