package desktop

import (
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
)

func TestDetachedViewerLoadsFull4KScreenshotAndKeepsChatThumbnailSmall(t *testing.T) {
	state := shellTestState(t)
	path := filepath.Join(t.TempDir(), "4k.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 3840, 2160))
	img.SetRGBA(2000, 1000, color.RGBA{R: 50, G: 90, B: 200, A: 255})
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	file := domain.File{ID: "photo-4k", Name: "4k.png", MIME: "image/png", InlineImage: true, ConversationID: "conv-group", SenderID: "peer-a", SourcePath: path, CreatedAt: time.Now()}
	state.Files = append(state.Files, file)
	state.Messages = append(state.Messages, domain.Message{
		ID: "4k-message", ConversationID: "conv-group", FileID: file.ID, SenderID: "peer-a", Kind: "image", CreatedAt: file.CreatedAt,
	})
	h := newShellTestHarness(t, state)
	h.ui.presentViewer = func() {}
	h.ui.openImageViewer(file.ID)
	viewer := &h.ui.surface.viewer
	// Full-resolution decode and rotation are much slower under the race detector.
	const mediaTimeout = 20 * time.Second
	h.waitForWithin(mediaTimeout, func() bool { return bitmapReady(viewer.original) && bitmapReady(h.ui.fileBitmap(path)) })
	if viewer.original.Width != 3840 || viewer.original.Height != 2160 {
		t.Fatalf("viewer decoded %d × %d", viewer.original.Width, viewer.original.Height)
	}
	pixel := 1000*viewer.original.Stride + 2000*4
	if got := viewer.original.Pix[pixel : pixel+4]; got[0] != 200 || got[1] != 90 || got[2] != 50 || got[3] != 255 {
		t.Fatalf("viewer pixel: %v", got)
	}
	if thumb := h.ui.fileBitmap(path); thumb.Width > 512 || thumb.Height > 512 {
		t.Fatal("original leaked into the conversation thumbnail cache")
	}
	h.ui.rotateImageViewer(1)
	h.waitForWithin(mediaTimeout, func() bool { return bitmapReady(viewer.original) })
	if viewer.original.Width != 2160 || viewer.original.Height != 3840 {
		t.Fatal("rotating selected the low-resolution thumbnail")
	}
	h.ui.closeImageViewer()
	if bitmapReady(viewer.original) {
		t.Fatal("closing the preview retained the full-size bitmap")
	}
}

func writeTwoFrameTestGIF(t *testing.T, dir, name string, w, h int) string {
	t.Helper()
	palette := color.Palette{
		color.RGBA{R: 220, G: 20, B: 20, A: 255},
		color.RGBA{R: 20, G: 20, B: 220, A: 255},
	}
	frame0 := image.NewPaletted(image.Rect(0, 0, w, h), palette)
	frame1 := image.NewPaletted(image.Rect(0, 0, w, h), palette)
	for i := range frame0.Pix {
		frame0.Pix[i] = 0
		frame1.Pix[i] = 1
	}
	path := filepath.Join(dir, name)
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	err = gif.EncodeAll(f, &gif.GIF{
		Image: []*image.Paletted{frame0, frame1},
		Delay: []int{5, 5}, // 50ms per frame
		Config: image.Config{
			ColorModel: palette,
			Width:      w,
			Height:     h,
		},
	})
	closeErr := f.Close()
	if err != nil {
		t.Fatal(err)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	return path
}

func TestDetachedViewerAnimatesGIFAndPreservesAnimationWhenRotated(t *testing.T) {
	state := shellTestState(t)
	gifPath := writeTwoFrameTestGIF(t, t.TempDir(), "anim.gif", 40, 20)
	file := domain.File{
		ID: "gif-viewer-1", Name: "anim.gif", MIME: "image/gif", InlineImage: true,
		ConversationID: "conv-group", SenderID: "peer-a", SourcePath: gifPath, CreatedAt: time.Now(),
	}
	state.Files = append(state.Files, file)
	state.Messages = append(state.Messages, domain.Message{
		ID: "gif-viewer-msg", ConversationID: "conv-group", FileID: file.ID,
		SenderID: "peer-a", Kind: "image", CreatedAt: file.CreatedAt,
	})

	h := newShellTestHarness(t, state)
	var woken atomic.Int32
	h.ui.presentViewer = func() {}
	h.ui.wakeViewer = func() { woken.Add(1) }
	h.ui.openImageViewer(file.ID)

	viewer := &h.ui.surface.viewer
	h.waitFor(func() bool {
		return len(viewer.originalAnim.frames) == 2 && bitmapReady(viewer.original)
	})
	if woken.Load() == 0 {
		t.Fatal("applyViewerOriginal did not wake the detached viewer window")
	}
	if viewer.originalAnim.frames[0].bitmap.Width != 40 || viewer.originalAnim.frames[0].bitmap.Height != 20 {
		t.Fatalf("unexpected initial GIF frame size: %dx%d", viewer.originalAnim.frames[0].bitmap.Width, viewer.originalAnim.frames[0].bitmap.Height)
	}

	// Paint the detached viewer window across >120ms and verify both frames are
	// drawn and the canvas keeps requesting the next animation frame.
	var inv app.Invalidator
	cfg := h.ui.imageViewerConfig()
	cfg.Invalidator = &inv
	var sawDelay atomic.Bool
	origPaint := cfg.Paint
	cfg.Paint = func(c *gfx.Canvas, size gfx.Size) {
		origPaint(c, size)
		if delay, ok := c.NextFrame(); ok && delay > 0 {
			sawDelay.Store(true)
		}
	}
	driver, err := app.NewDriver(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()

	seenIDs := make(map[uint64]bool)
	deadline := time.Now().Add(1500 * time.Millisecond)
	for len(seenIDs) < 2 && time.Now().Before(deadline) {
		inv.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		for _, label := range driver.Snapshot().Labels {
			if label.BitmapID != 0 {
				seenIDs[label.BitmapID] = true
			}
		}
		if len(seenIDs) < 2 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	if len(seenIDs) < 2 {
		t.Fatalf("detached viewer stayed static on GIF: observed %d distinct bitmap ID(s)", len(seenIDs))
	}
	if !sawDelay.Load() {
		t.Fatal("detached viewer did not schedule NextFrame for animated GIF")
	}

	// Rotate clockwise 90° and verify multi-frame animation survives rotation
	// with swapped 20x40 dimensions.
	h.ui.rotateImageViewer(1)
	h.waitFor(func() bool {
		return viewer.originalTurn == 1 && len(viewer.originalAnim.frames) == 2 &&
			viewer.originalAnim.frames[0].bitmap.Width == 20 &&
			viewer.originalAnim.frames[0].bitmap.Height == 40
	})
	if viewer.original.Width != 20 || viewer.original.Height != 40 {
		t.Fatalf("rotated viewer.original size = %dx%d, want 20x40", viewer.original.Width, viewer.original.Height)
	}
	rotatedIDs := make(map[uint64]bool)
	deadline = time.Now().Add(1500 * time.Millisecond)
	for len(rotatedIDs) < 2 && time.Now().Before(deadline) {
		inv.Invalidate()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		for _, label := range driver.Snapshot().Labels {
			if label.BitmapID != 0 && label.BitmapWidth == 20 && label.BitmapHeight == 40 {
				rotatedIDs[label.BitmapID] = true
			}
		}
		if len(rotatedIDs) < 2 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	if len(rotatedIDs) < 2 {
		t.Fatalf("rotated detached viewer stopped animating GIF: observed %d distinct rotated frame(s)", len(rotatedIDs))
	}

	h.ui.closeImageViewer()
	if len(viewer.originalAnim.frames) != 0 || bitmapReady(viewer.original) {
		t.Fatal("closing the detached viewer retained decoded GIF frames")
	}
}

func TestOverlayViewerAnimatesGIF(t *testing.T) {
	state := shellTestState(t)
	gifPath := writeTwoFrameTestGIF(t, t.TempDir(), "overlay.gif", 32, 32)
	file := domain.File{
		ID: "gif-overlay-1", Name: "overlay.gif", MIME: "image/gif", InlineImage: true,
		ConversationID: "conv-group", SenderID: "peer-a", SourcePath: gifPath, CreatedAt: time.Now(),
	}
	state.Files = append(state.Files, file)
	state.Messages = append(state.Messages, domain.Message{
		ID: "gif-overlay-msg", ConversationID: "conv-group", FileID: file.ID,
		SenderID: "peer-a", Kind: "image", CreatedAt: file.CreatedAt,
	})

	h := newChatSurfaceHarness(t, state, 1440, 960)
	h.waitFor(func() bool { return len(h.ui.gifCache[gifPath].frames) == 2 })
	h.clickID(h.ui.fileButtonIDs[file.ID])
	h.settle()
	if !h.ui.imageViewerOpen() {
		t.Fatal("overlay viewer did not open for GIF")
	}
	frameIDs := map[uint64]bool{
		h.ui.gifCache[gifPath].frames[0].bitmap.ID: true,
		h.ui.gifCache[gifPath].frames[1].bitmap.ID: true,
	}
	seen := make(map[uint64]bool)
	deadline := time.Now().Add(1500 * time.Millisecond)
	for len(seen) < 2 && time.Now().Before(deadline) {
		h.ui.invalidator.Invalidate()
		if err := h.driver.Pump(); err != nil {
			t.Fatal(err)
		}
		for _, label := range h.snapshot().Labels {
			if label.BitmapID != 0 && frameIDs[label.BitmapID] {
				seen[label.BitmapID] = true
			}
		}
		if len(seen) < 2 {
			time.Sleep(25 * time.Millisecond)
		}
	}
	if len(seen) < 2 {
		t.Fatalf("overlay viewer did not animate GIF: observed %d distinct frame(s)", len(seen))
	}
}
