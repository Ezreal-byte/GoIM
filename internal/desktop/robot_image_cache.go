package desktop

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/gfx"
)

type robotImageStatus uint8

const (
	robotImageIdle robotImageStatus = iota
	robotImageLoading
	robotImageReady
	robotImageFailed
)

const (
	robotImageMaxBytes      = 2 << 20 // 2 MiB
	robotImageMaxDimension  = 2048
	robotImageMaxPixels     = 4_000_000
	robotImageTargetMaxDim  = 512
	robotImageMaxEntries    = 64
	robotImageMaxTotalBytes = 16 << 20 // 16 MiB decoded BGRA budget
	robotImageFailCooldown  = 60 * time.Second
	robotImageTimeout       = 5 * time.Second
	robotImageWorkerCount   = 4
	robotImageQueueLimit    = 16
	robotImageMaxRedirects  = 3
	robotImageIDBase        = uint64(0x524f424f00000000) // "ROBO" disjoint GPU texture ID namespace
)

type robotImageEntry struct {
	bitmap   gfx.Bitmap
	bytes    int
	failed   bool
	failedAt time.Time
}

// robotImageCache asynchronously fetches, validates, decodes, and caches remote
// HTTP(S) thumbnails for robot Link cards and Markdown images without blocking Paint.
//
// Security & Viva invariants:
//   - Custom DialContext blocks loopback, link-local/metadata, unspecified, and multicast IPs (SSRF protection).
//   - Fixed worker pool + bounded queue prevents unbounded goroutine spawning.
//   - LRU eviction paired with a per-view evicted set guarantees an idle window never enters an
//     eviction -> repaint -> refetch loop when a chat contains more images than the cache budget.
type robotImageCache struct {
	mu                   sync.Mutex
	ctx                  context.Context
	cancel               context.CancelFunc
	transport            *http.Transport
	client               *http.Client
	onReady              func()
	entries              map[string]robotImageEntry
	order                []string // LRU order: oldest at index 0, newest at end
	evicted              map[string]bool
	totalBytes           int
	inflight             map[string]bool
	queue                chan string
	wg                   sync.WaitGroup
	nextID               atomic.Uint64
	closed               bool
	allowLoopbackForTest bool
}

func newRobotImageCache(onReady func()) *robotImageCache {
	ctx, cancel := context.WithCancel(context.Background())
	c := &robotImageCache{
		ctx:      ctx,
		cancel:   cancel,
		onReady:  onReady,
		entries:  make(map[string]robotImageEntry),
		evicted:  make(map[string]bool),
		inflight: make(map[string]bool),
		queue:    make(chan string, robotImageQueueLimit),
	}
	c.nextID.Store(robotImageIDBase)

	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: 15 * time.Second}
	c.transport = &http.Transport{
		Proxy:               nil,
		MaxIdleConns:        8,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     20 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return c.safeDialContext(ctx, dialer, network, addr)
		},
	}
	c.client = &http.Client{
		Timeout:   robotImageTimeout,
		Transport: c.transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= robotImageMaxRedirects {
				return errors.New("too many redirects")
			}
			if !isSafeRobotHTTPURL(req.URL.String()) {
				return errors.New("unsafe redirect target")
			}
			return nil
		},
	}

	for range robotImageWorkerCount {
		c.wg.Add(1)
		go c.workerLoop()
	}
	return c
}

func isBlockedRobotImageIP(addr netip.Addr, allowLoopback bool) bool {
	if !addr.IsValid() {
		return true
	}
	addr = addr.Unmap()
	if addr.IsUnspecified() || addr.IsMulticast() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() {
		return true
	}
	if addr.IsLoopback() && !allowLoopback {
		return true
	}
	return false
}

func (c *robotImageCache) safeDialContext(ctx context.Context, dialer *net.Dialer, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	allowLoopback := c.allowLoopbackForTest
	c.mu.Unlock()

	if ip, err := netip.ParseAddr(host); err == nil {
		if isBlockedRobotImageIP(ip, allowLoopback) {
			return nil, errors.New("blocked remote image IP")
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
	}

	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("failed to resolve image host")
	}
	for _, ip := range ips {
		if isBlockedRobotImageIP(ip, allowLoopback) {
			return nil, errors.New("blocked resolved image IP")
		}
	}
	return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].Unmap().String(), port))
}

func (c *robotImageCache) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	c.mu.Unlock()
	c.cancel()
	if c.transport != nil {
		c.transport.CloseIdleConnections()
	}
	c.wg.Wait()
}

// ResetEvicted clears the per-view eviction suppression map (called on conversation switch).
func (c *robotImageCache) ResetEvicted() {
	if c == nil {
		return
	}
	c.mu.Lock()
	clear(c.evicted)
	c.mu.Unlock()
}

// Request returns the cached bitmap immediately if ready, or enqueues a bounded
// asynchronous fetch and returns robotImageLoading. Never blocks Paint.
func (c *robotImageCache) Request(rawURL string) (gfx.Bitmap, robotImageStatus) {
	if c == nil || !isSafeRobotHTTPURL(rawURL) {
		return gfx.Bitmap{}, robotImageFailed
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return gfx.Bitmap{}, robotImageFailed
	}
	if entry, ok := c.entries[rawURL]; ok {
		if !entry.failed && bitmapReady(entry.bitmap) {
			c.touchLocked(rawURL)
			c.mu.Unlock()
			return entry.bitmap, robotImageReady
		}
		if entry.failed && time.Since(entry.failedAt) < robotImageFailCooldown {
			c.mu.Unlock()
			return gfx.Bitmap{}, robotImageFailed
		}
	}
	// Do not re-fetch entries already evicted during the same view; prevents
	// infinite Paint -> Miss -> Fetch -> Invalidate -> Evict storms while idle.
	if c.evicted[rawURL] {
		c.mu.Unlock()
		return gfx.Bitmap{}, robotImageFailed
	}
	if c.inflight[rawURL] {
		c.mu.Unlock()
		return gfx.Bitmap{}, robotImageLoading
	}
	select {
	case c.queue <- rawURL:
		c.inflight[rawURL] = true
		c.mu.Unlock()
		return gfx.Bitmap{}, robotImageLoading
	default:
		// Queue saturated; stay silent rather than spawning unbounded goroutines.
		c.mu.Unlock()
		return gfx.Bitmap{}, robotImageLoading
	}
}

func (c *robotImageCache) workerLoop() {
	defer c.wg.Done()
	for {
		select {
		case <-c.ctx.Done():
			return
		case rawURL := <-c.queue:
			c.fetchOne(rawURL)
		}
	}
}

func (c *robotImageCache) fetchOne(rawURL string) {
	bitmap, ok := c.downloadAndDecode(rawURL)

	c.mu.Lock()
	delete(c.inflight, rawURL)
	if c.closed {
		c.mu.Unlock()
		return
	}
	if !ok {
		c.putLocked(rawURL, robotImageEntry{failed: true, failedAt: time.Now()})
	} else {
		bitmap.ID = c.nextID.Add(1)
		bitmap.Version = 1
		c.putLocked(rawURL, robotImageEntry{bitmap: bitmap, bytes: len(bitmap.Pix)})
	}
	fn := c.onReady
	c.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (c *robotImageCache) touchLocked(key string) {
	if len(c.order) <= 1 || c.order[len(c.order)-1] == key {
		return
	}
	for i, k := range c.order {
		if k == key {
			c.order = append(c.order[:i], c.order[i+1:]...)
			c.order = append(c.order, key)
			return
		}
	}
}

func (c *robotImageCache) putLocked(key string, entry robotImageEntry) {
	if prev, existed := c.entries[key]; existed {
		c.totalBytes -= prev.bytes
		c.entries[key] = entry
		c.totalBytes += entry.bytes
		c.touchLocked(key)
	} else {
		c.entries[key] = entry
		c.order = append(c.order, key)
		c.totalBytes += entry.bytes
	}
	for len(c.order) > robotImageMaxEntries || c.totalBytes > robotImageMaxTotalBytes {
		if len(c.order) <= 1 {
			break
		}
		evict := c.order[0]
		c.order = c.order[1:]
		if old, ok := c.entries[evict]; ok {
			c.totalBytes -= old.bytes
			delete(c.entries, evict)
			if len(c.evicted) < 1024 {
				c.evicted[evict] = true
			}
		}
	}
}

func (c *robotImageCache) downloadAndDecode(rawURL string) (gfx.Bitmap, bool) {
	req, err := http.NewRequestWithContext(c.ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return gfx.Bitmap{}, false
	}
	req.Header.Set("User-Agent", "GoIM-Robot-Preview/1.0")
	resp, err := c.client.Do(req)
	if err != nil {
		return gfx.Bitmap{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return gfx.Bitmap{}, false
	}
	if ct := strings.ToLower(strings.TrimSpace(resp.Header.Get("Content-Type"))); ct != "" && !strings.HasPrefix(ct, "image/") {
		return gfx.Bitmap{}, false
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, robotImageMaxBytes+1))
	if err != nil || len(data) == 0 || len(data) > robotImageMaxBytes {
		return gfx.Bitmap{}, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > robotImageMaxDimension || cfg.Height > robotImageMaxDimension ||
		int64(cfg.Width)*int64(cfg.Height) > robotImageMaxPixels {
		return gfx.Bitmap{}, false
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return gfx.Bitmap{}, false
	}
	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return gfx.Bitmap{}, false
	}
	if w > robotImageTargetMaxDim || h > robotImageTargetMaxDim {
		scale := min(float64(robotImageTargetMaxDim)/float64(w), float64(robotImageTargetMaxDim)/float64(h))
		w = max(1, int(float64(w)*scale))
		h = max(1, int(float64(h)*scale))
		pix := resamplePremultipliedBGRA(src, w, h)
		return gfx.Bitmap{Pix: pix, Width: w, Height: h, Stride: w * 4}, true
	}
	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(rgba, rgba.Bounds(), src, bounds.Min, draw.Src)
	for i := 0; i < len(rgba.Pix); i += 4 {
		rgba.Pix[i], rgba.Pix[i+2] = rgba.Pix[i+2], rgba.Pix[i]
	}
	return gfx.Bitmap{Pix: rgba.Pix, Width: w, Height: h, Stride: rgba.Stride}, true
}
