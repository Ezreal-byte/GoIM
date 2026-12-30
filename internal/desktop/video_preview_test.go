package desktop

import (
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/video"

	"goim/internal/domain"
)

func writeSolidTestPNG(t *testing.T, dir, name string, w, h int, c color.RGBA) string {
	t.Helper()
	path := filepath.Join(dir, name)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeMinimalTestWebP(t *testing.T, dir, name string) string {
	t.Helper()
	// 1x1 lossless VP8L WebP image.
	raw, err := base64.StdEncoding.DecodeString("UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA=")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Regression for idle chat viewport oscillation: a video wider than the 320x180
// fallback sits just above an emoji, PNG, WebP, and PNG sequence. When its
// fallback bottom edge barely intersects the top scroll clip, opening the
// preview learns its shorter real aspect ratio and moves it out of the clip.
// Evicting the offscreen decoder must keep the learned dimensions so the video
// does not snap back to 320x180 and loop open -> shrink -> evict -> grow.
func TestWideVideoAtTopViewportBoundaryDoesNotOscillate(t *testing.T) {
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "wide.mp4")
	if err := os.WriteFile(videoPath, []byte("stub-wide-video"), 0600); err != nil {
		t.Fatal(err)
	}
	img1Path := writeSolidTestPNG(t, dir, "logo.png", 320, 320, color.RGBA{0x18, 0x77, 0xd2, 0xff})
	webpPath := writeMinimalTestWebP(t, dir, "banner.webp")
	img2Path := writeSolidTestPNG(t, dir, "poster.png", 640, 220, color.RGBA{0x22, 0x22, 0x2a, 0xff})
	img3Path := writeSolidTestPNG(t, dir, "below1.png", 320, 240, color.RGBA{0x30, 0x80, 0x50, 0xff})
	img4Path := writeSolidTestPNG(t, dir, "below2.png", 320, 240, color.RGBA{0x80, 0x50, 0x30, 0xff})

	now := time.Now()
	state := shellTestState(t)
	state.Conversations[1].Opened = true
	state.Files = append(state.Files,
		domain.File{ID: "file-wide-video", Name: "wide.mp4", MIME: "video/mp4", SourcePath: videoPath, SenderID: "self", ConversationID: "conv-alice", CreatedAt: now.Add(-24 * time.Hour)},
		domain.File{ID: "file-img-1", Name: "logo.png", MIME: "image/png", SourcePath: img1Path, SenderID: "self", ConversationID: "conv-alice", CreatedAt: now.Add(-5 * time.Minute)},
		domain.File{ID: "file-webp", Name: "banner.webp", MIME: "image/webp", SourcePath: webpPath, SenderID: "self", ConversationID: "conv-alice", CreatedAt: now.Add(-4 * time.Minute)},
		domain.File{ID: "file-img-2", Name: "poster.png", MIME: "image/png", SourcePath: img2Path, SenderID: "self", ConversationID: "conv-alice", CreatedAt: now.Add(-3 * time.Minute)},
		domain.File{ID: "file-img-3", Name: "below1.png", MIME: "image/png", SourcePath: img3Path, SenderID: "self", ConversationID: "conv-alice", CreatedAt: now.Add(-2 * time.Minute)},
		domain.File{ID: "file-img-4", Name: "below2.png", MIME: "image/png", SourcePath: img4Path, SenderID: "self", ConversationID: "conv-alice", CreatedAt: now.Add(-1 * time.Minute)},
	)
	state.Messages = []domain.Message{
		{ID: "msg-wide-video", ConversationID: "conv-alice", SenderID: "self", Kind: "file", FileID: "file-wide-video", Text: "wide.mp4", CreatedAt: now.Add(-24 * time.Hour), Status: "sent"},
		{ID: "msg-emoji", ConversationID: "conv-alice", SenderID: "self", Kind: "text", Text: "😀", CreatedAt: now.Add(-6 * time.Minute), Status: "sent"},
		{ID: "msg-img-1", ConversationID: "conv-alice", SenderID: "self", Kind: "image", FileID: "file-img-1", Text: "logo.png", CreatedAt: now.Add(-5 * time.Minute), Status: "sent"},
		{ID: "msg-webp", ConversationID: "conv-alice", SenderID: "self", Kind: "image", FileID: "file-webp", Text: "banner.webp", CreatedAt: now.Add(-4 * time.Minute), Status: "sent"},
		{ID: "msg-img-2", ConversationID: "conv-alice", SenderID: "self", Kind: "image", FileID: "file-img-2", Text: "poster.png", CreatedAt: now.Add(-3 * time.Minute), Status: "sent"},
		{ID: "msg-img-3", ConversationID: "conv-alice", SenderID: "self", Kind: "image", FileID: "file-img-3", Text: "below1.png", CreatedAt: now.Add(-2 * time.Minute), Status: "sent"},
		{ID: "msg-img-4", ConversationID: "conv-alice", SenderID: "self", Kind: "image", FileID: "file-img-4", Text: "below2.png", CreatedAt: now.Add(-1 * time.Minute), Status: "sent"},
	}

	h := newShellTestHarnessAtSize(t, state, 1280, 820)
	var boundaryOpens atomic.Int32
	h.ui.videoPreviews.open = func(path string) (*video.Player, error) {
		if path != videoPath {
			return nil, fmt.Errorf("unexpected video path %q", path)
		}
		boundaryOpens.Add(1)
		// 640x240 is wider than 320x180, so chatImageThumbnail shrinks its
		// height by ~61.9px once opened (185.625 -> 123.75).
		return video.NewDecoder(newStubVideoDecoder(4, 100*time.Millisecond, 640, 240)), nil
	}
	h.ui.selectConversation("conv-alice")
	h.settle()
	// Wait for all static images and WebP to finish async decoding while the
	// timeline sits at the bottom (keeping the wide video offscreen).
	h.waitFor(func() bool {
		return bitmapReady(h.ui.imageCache[img1Path]) &&
			bitmapReady(h.ui.imageCache[webpPath]) &&
			bitmapReady(h.ui.imageCache[img2Path]) &&
			bitmapReady(h.ui.imageCache[img3Path]) &&
			bitmapReady(h.ui.imageCache[img4Path])
	})
	h.settle()
	if got := boundaryOpens.Load(); got != 0 {
		t.Fatalf("offscreen video opened before reaching boundary: count=%d", got)
	}

	// Step upward from the bottom in 8px increments until the fallback 320x180
	// video box first pokes into the top viewport clip and triggers an open.
	// That guarantees we land inside the 61.9px dead zone where shrinking to
	// 640x240 moves the video completely above the top clip.
	chatX := h.ui.lastChat.X + h.ui.lastChat.Width/2
	chatY := h.ui.lastChat.Y + chatHeaderExtent + 120
	foundBoundary := false
	for step := 0; step < 300; step++ {
		if err := h.driver.Scroll(gfx.ScrollEvent{X: chatX, Y: chatY, DeltaY: -8, Precise: true}); err != nil {
			t.Fatal(err)
		}
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if boundaryOpens.Load() > 0 {
			foundBoundary = true
			break
		}
	}
	if !foundBoundary {
		t.Fatal("failed to scroll wide video into top viewport boundary")
	}

	// Wait for the decoder to report 640x240, shrink the video above the top
	// clip, and release its offscreen decoder slot cleanly.
	h.waitFor(func() bool {
		w, hh := h.ui.videoPreviews.size("message/msg-wide-video", videoPath)
		if w != 640 || hh != 240 {
			return false
		}
		for _, entry := range h.ui.videoPreviews.entries {
			if entry.key == "message/msg-wide-video" {
				return false
			}
		}
		return true
	})
	h.settle()

	emojiHit, ok := h.findHit(h.ui.messageIDs["msg-emoji"])
	if !ok {
		t.Fatal("emoji message hit missing after boundary transition")
	}
	stableY := emojiHit.Bounds.Y
	if got := boundaryOpens.Load(); got != 1 {
		t.Fatalf("wide video reopened repeatedly at boundary: openCount=%d, want 1", got)
	}

	// Pump 20 idle frames with stationary pointer and verify zero reopen and
	// zero vertical jitter.
	for i := 0; i < 20; i++ {
		h.ui.invalidator.Invalidate()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		hit, ok := h.findHit(h.ui.messageIDs["msg-emoji"])
		if !ok {
			t.Fatalf("frame %d: emoji message hit missing", i)
		}
		if hit.Bounds.Y != stableY {
			t.Fatalf("frame %d: chat timeline jittered vertically: got Y=%v, want %v (opens=%d)", i, hit.Bounds.Y, stableY, boundaryOpens.Load())
		}
	}
	if got := boundaryOpens.Load(); got != 1 {
		t.Fatalf("idle frames triggered decoder reopen loop: openCount=%d, want 1", got)
	}
}

func TestPortraitVideoRetainsLayoutHeightAfterOffscreenEviction(t *testing.T) {
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "portrait.mp4")
	if err := os.WriteFile(videoPath, []byte("stub-portrait-video"), 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	state := shellTestState(t)
	state.Conversations[1].Opened = true
	state.Files = append(state.Files, domain.File{
		ID: "file-portrait", Name: "portrait.mp4", MIME: "video/mp4",
		SourcePath: videoPath, SenderID: "self", ConversationID: "conv-alice", CreatedAt: now.Add(-time.Hour),
	})
	msgs := []domain.Message{
		{ID: "msg-portrait", ConversationID: "conv-alice", SenderID: "self", Kind: "file", FileID: "file-portrait", Text: "portrait.mp4", CreatedAt: now.Add(-time.Hour), Status: "sent"},
	}
	for i := 0; i < 24; i++ {
		msgs = append(msgs, domain.Message{
			ID:             fmt.Sprintf("msg-pad-%d", i),
			ConversationID: "conv-alice",
			SenderID:       "self",
			Kind:           "text",
			Text:           fmt.Sprintf("padding message %d to make history tall enough to scroll offscreen", i),
			CreatedAt:      now.Add(-time.Duration(24-i) * time.Minute),
			Status:         "sent",
		})
	}
	state.Messages = msgs

	h := newShellTestHarnessAtSize(t, state, 1280, 820)
	h.ui.videoPreviews.open = func(path string) (*video.Player, error) {
		return video.NewDecoder(newStubVideoDecoder(4, 100*time.Millisecond, 360, 640)), nil
	}
	h.ui.selectConversation("conv-alice")
	h.settle()

	// Scroll to top so the portrait video opens and caches its 360x640 size.
	chatX := h.ui.lastChat.X + h.ui.lastChat.Width/2
	chatY := h.ui.lastChat.Y + chatHeaderExtent + 120
	if err := h.driver.Scroll(gfx.ScrollEvent{X: chatX, Y: chatY, DeltaY: -4000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.waitFor(func() bool {
		w, hh := h.ui.videoPreviews.size("message/msg-portrait", videoPath)
		return w == 360 && hh == 640
	})
	h.settle()
	maxWithOpenDecoder := h.ui.timeline.maxOffset

	// Scroll back to the bottom so the portrait video leaves the viewport and
	// releases its decoder slot.
	if err := h.driver.Scroll(gfx.ScrollEvent{X: chatX, Y: chatY, DeltaY: 4000, Precise: true}); err != nil {
		t.Fatal(err)
	}
	h.waitFor(func() bool {
		for _, entry := range h.ui.videoPreviews.entries {
			if entry.key == "message/msg-portrait" {
				return false
			}
		}
		return true
	})
	h.settle()

	if w, hh := h.ui.videoPreviews.size("message/msg-portrait", videoPath); w != 360 || hh != 640 {
		t.Fatalf("portrait video size reset after eviction: got %dx%d, want 360x640", w, hh)
	}
	if h.ui.timeline.maxOffset != maxWithOpenDecoder {
		t.Fatalf("timeline max scroll height shifted after video eviction: got %v, want %v", h.ui.timeline.maxOffset, maxWithOpenDecoder)
	}
}

func TestVideoPreviewSizeCacheBoundedAndClearedOnClose(t *testing.T) {
	var cache videoPreviewCache
	// Invalid inputs must not pollute the cache and must fall back cleanly.
	cache.rememberSize("", 640, 240)
	cache.rememberSize("bad-zero.mp4", 0, 240)
	cache.rememberSize("bad-neg.mp4", 640, -1)
	if len(cache.sizes) != 0 {
		t.Fatalf("invalid entries stored in size cache: %d", len(cache.sizes))
	}
	if w, h := cache.size("k", "missing.mp4"); w != videoPreviewDefaultWidth || h != videoPreviewDefaultHeight {
		t.Fatalf("missing size = %dx%d, want %dx%d", w, h, videoPreviewDefaultWidth, videoPreviewDefaultHeight)
	}

	// Fill cache to capacity, touch path-0 so path-1 becomes least recently used,
	// then insert one more entry and verify path-1 is evicted while path-0 stays.
	for i := 0; i < videoPreviewSizeLimit; i++ {
		cache.rememberSize(fmt.Sprintf("video-%d.mp4", i), 640+i, 240)
	}
	if len(cache.sizes) != videoPreviewSizeLimit {
		t.Fatalf("size cache length = %d, want %d", len(cache.sizes), videoPreviewSizeLimit)
	}
	cache.rememberSize("video-0.mp4", 640, 240)
	cache.rememberSize("video-overflow.mp4", 1280, 500)
	if len(cache.sizes) != videoPreviewSizeLimit {
		t.Fatalf("size cache exceeded bound: len=%d, limit=%d", len(cache.sizes), videoPreviewSizeLimit)
	}
	if w, h := cache.size("k", "video-0.mp4"); w != 640 || h != 240 {
		t.Fatalf("recently touched video-0 evicted: got %dx%d", w, h)
	}
	if w, h := cache.size("k", "video-1.mp4"); w != videoPreviewDefaultWidth || h != videoPreviewDefaultHeight {
		t.Fatalf("oldest video-1 was not evicted: got %dx%d", w, h)
	}
	if w, h := cache.size("k", "video-overflow.mp4"); w != 1280 || h != 500 {
		t.Fatalf("new video-overflow not retained: got %dx%d", w, h)
	}

	// While an active player has not decoded its first frame yet (Size() == 0,0),
	// keep the cached dimensions instead of snapping back to 320x180. Once a
	// paint advances the first frame and reports a new size, override the cache
	// and persist it after eviction.
	p := video.NewDecoder(newStubVideoDecoder(2, 100*time.Millisecond, 800, 300))
	defer p.Close()
	cache.entries[0] = videoPreview{
		videoPreviewRequest: videoPreviewRequest{key: "message/v", path: "video-0.mp4"},
		player:              p,
	}
	if w, h := cache.size("message/v", "video-0.mp4"); w != 640 || h != 240 {
		t.Fatalf("loading player snapped away from cached size: got %dx%d, want 640x240", w, h)
	}
	theme := ui.LightTheme()
	var inv app.Invalidator
	page := ui.NewPage(ui.PageConfig{Theme: &theme, Invalidator: &inv})
	driver, err := app.NewDriver(app.Config{
		Width: 160, Height: 90,
		Invalidator: &inv,
		Paint: func(c *gfx.Canvas, size gfx.Size) {
			page.Draw(c, gfx.Rect{Width: size.Width, Height: size.Height}, func() {
				video.View("", p).Fill()
			})
		},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	deadline := time.Now().Add(2 * time.Second)
	for {
		inv.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if pw, ph := p.Size(); pw == 800 && ph == 300 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for stub video decoder initial size")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if w, h := cache.size("message/v", "video-0.mp4"); w != 800 || h != 300 {
		t.Fatalf("active player size did not override cache: got %dx%d, want 800x300", w, h)
	}
	cache.entries[0] = videoPreview{}
	if w, h := cache.size("message/v", "video-0.mp4"); w != 800 || h != 300 {
		t.Fatalf("updated size was not persisted after player cleared: got %dx%d, want 800x300", w, h)
	}

	cache.close()
	if len(cache.sizes) != 0 {
		t.Fatalf("close did not clear size cache: len=%d", len(cache.sizes))
	}
	// Remember after close must be a no-op.
	cache.rememberSize("after-close.mp4", 640, 240)
	if len(cache.sizes) != 0 {
		t.Fatalf("rememberSize wrote after close: len=%d", len(cache.sizes))
	}
}
