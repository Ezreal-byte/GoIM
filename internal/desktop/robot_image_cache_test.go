package desktop

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

func makeTestPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 37, G: 99, B: 235, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestRobotImageCacheBlocksSSRFByDefault(t *testing.T) {
	// Verify IP blocklist helper covers loopback, metadata/link-local, unspecified, multicast.
	for _, blocked := range []string{"127.0.0.1", "::1", "169.254.169.254", "fe80::1", "0.0.0.0", "224.0.0.1"} {
		addr := netip.MustParseAddr(blocked)
		if !isBlockedRobotImageIP(addr, false) {
			t.Fatalf("expected %s to be blocked by SSRF guard", blocked)
		}
	}
	if isBlockedRobotImageIP(netip.MustParseAddr("192.168.1.20"), false) {
		t.Fatal("private LAN IP 192.168.1.20 should be allowed")
	}

	// Default cache must refuse loopback httptest server (SSRF protection).
	pngBytes := makeTestPNG(t, 24, 24)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	defer srv.Close()

	ready := make(chan struct{}, 4)
	cache := newRobotImageCache(func() {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	defer cache.Close()

	_, _ = cache.Request(srv.URL + "/ok.png")
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for SSRF rejection")
	}
	if _, st := cache.Request(srv.URL + "/ok.png"); st != robotImageFailed {
		t.Fatalf("expected default cache to block loopback SSRF, got status=%v", st)
	}
}

func TestRobotImageCacheFetchSuccessSafetyLimitsAndNoEvictionLoop(t *testing.T) {
	pngBytes := makeTestPNG(t, 48, 48)
	hugeBody := bytes.Repeat([]byte("A"), robotImageMaxBytes+128)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/html":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write(pngBytes)
		case "/huge.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(hugeBody)
		case "/bad-redirect":
			http.Redirect(w, r, "file:///C:/Windows/win.ini", http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ready := make(chan struct{}, 8)
	cache := newRobotImageCache(func() {
		select {
		case ready <- struct{}{}:
		default:
		}
	})
	cache.allowLoopbackForTest = true
	defer cache.Close()

	// Unsafe schemes & userinfo spoofing rejected synchronously.
	for _, bad := range []string{"javascript:alert(1)", "http://user@example.com/a.png", "http://:80/a.png"} {
		if _, st := cache.Request(bad); st != robotImageFailed {
			t.Fatalf("unsafe URL %q status = %v, want failed", bad, st)
		}
	}

	// Valid PNG fetched asynchronously and cached.
	if _, st := cache.Request(srv.URL + "/ok.png"); st != robotImageLoading {
		t.Fatalf("initial status = %v, want loading", st)
	}
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for PNG fetch")
	}
	bm, st := cache.Request(srv.URL + "/ok.png")
	if st != robotImageReady || !bitmapReady(bm) || bm.Width != 48 || bm.Height != 48 {
		t.Fatalf("expected ready 48x48 bitmap, got st=%v bm=%dx%d", st, bm.Width, bm.Height)
	}

	// Non-image Content-Type rejected.
	_, _ = cache.Request(srv.URL + "/html")
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for html rejection")
	}
	if _, st := cache.Request(srv.URL + "/html"); st != robotImageFailed {
		t.Fatalf("non-image Content-Type status = %v, want failed", st)
	}

	// Oversized image rejected.
	_, _ = cache.Request(srv.URL + "/huge.png")
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for huge image rejection")
	}
	if _, st := cache.Request(srv.URL + "/huge.png"); st != robotImageFailed {
		t.Fatalf("huge image status = %v, want failed", st)
	}

	// Non-HTTP redirect rejected.
	_, _ = cache.Request(srv.URL + "/bad-redirect")
	select {
	case <-ready:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for redirect rejection")
	}
	if _, st := cache.Request(srv.URL + "/bad-redirect"); st != robotImageFailed {
		t.Fatalf("bad redirect status = %v, want failed", st)
	}

	// Evicted URL must not trigger refetch storm until ResetEvicted is called.
	cache.mu.Lock()
	cache.evicted[srv.URL+"/evicted.png"] = true
	cache.mu.Unlock()
	if _, st := cache.Request(srv.URL + "/evicted.png"); st != robotImageFailed {
		t.Fatalf("evicted URL should not re-queue in same view, got %v", st)
	}
	cache.ResetEvicted()
	if _, st := cache.Request(srv.URL + "/evicted.png"); st != robotImageLoading {
		t.Fatalf("after ResetEvicted, expected loading, got %v", st)
	}
}
