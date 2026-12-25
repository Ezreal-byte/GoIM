package core

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"goim/internal/domain"
)

func writeTestPNG(t *testing.T, path string, fill color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.SetRGBA(x, y, fill)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func writeTestAnimatedGIF(t *testing.T, path string) {
	t.Helper()
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	f1 := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 8, 8), pal)
	for i := range f1.Pix {
		f1.Pix[i] = 0
		f2.Pix[i] = 1
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{f1, f2},
		Delay: []int{10, 10},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestStickersBatchImportOrderDedupMoveDeleteAndReload(t *testing.T) {
	n := testNode(t, "测试")
	tmp := t.TempDir()
	png1 := filepath.Join(tmp, "first.png")
	gif1 := filepath.Join(tmp, "anim.gif")
	bad := filepath.Join(tmp, "not-an-image.txt")
	writeTestPNG(t, png1, color.RGBA{10, 120, 220, 255})
	writeTestAnimatedGIF(t, gif1)
	if err := os.WriteFile(bad, []byte("plain text"), 0600); err != nil {
		t.Fatal(err)
	}

	// Batch import PNG + animated GIF + invalid file.
	if err := n.execute(domain.Command{
		Kind:  domain.ImportStickers,
		Paths: []string{png1, gif1, bad},
	}); err != nil {
		t.Fatalf("importStickers failed: %v", err)
	}
	snap := n.Snapshot()
	if len(snap.Stickers) != 2 {
		t.Fatalf("stickers count = %d, want 2", len(snap.Stickers))
	}
	if snap.Stickers[0].Name != "first" || snap.Stickers[0].Animated {
		t.Fatalf("first sticker = %+v, want static 'first'", snap.Stickers[0])
	}
	if snap.Stickers[1].Name != "anim" || !snap.Stickers[1].Animated || snap.Stickers[1].MIME != "image/gif" {
		t.Fatalf("second sticker = %+v, want animated gif 'anim'", snap.Stickers[1])
	}
	for _, stk := range snap.Stickers {
		if _, err := os.Stat(stk.Path); err != nil {
			t.Fatalf("managed sticker file missing: %v", err)
		}
	}

	// Importing a newer sticker places it at index 0 (newest -> oldest).
	png2 := filepath.Join(tmp, "newest.png")
	writeTestPNG(t, png2, color.RGBA{220, 40, 80, 255})
	if err := n.execute(domain.Command{Kind: domain.ImportStickers, Paths: []string{png2}}); err != nil {
		t.Fatal(err)
	}
	snap = n.Snapshot()
	if len(snap.Stickers) != 3 || snap.Stickers[0].Name != "newest" {
		t.Fatalf("newest sticker should be at top: %+v", snap.Stickers)
	}

	// Re-importing existing GIF deduplicates and moves it to the top.
	if err := n.execute(domain.Command{Kind: domain.ImportStickers, Paths: []string{gif1}}); err != nil {
		t.Fatal(err)
	}
	snap = n.Snapshot()
	if len(snap.Stickers) != 3 || snap.Stickers[0].Name != "anim" {
		t.Fatalf("re-imported sticker should deduplicate and move to top: %+v", snap.Stickers)
	}

	// MoveStickerToTop promotes the oldest item to index 0.
	oldestID := snap.Stickers[2].ID
	if err := n.execute(domain.Command{Kind: domain.MoveStickerToTop, Value: oldestID}); err != nil {
		t.Fatal(err)
	}
	snap = n.Snapshot()
	if snap.Stickers[0].ID != oldestID {
		t.Fatalf("MoveStickerToTop did not move %s to index 0: %+v", oldestID, snap.Stickers)
	}

	// DeleteSticker removes metadata and deletes the managed file.
	deletedPath := snap.Stickers[0].Path
	if err := n.execute(domain.Command{Kind: domain.DeleteSticker, Value: oldestID}); err != nil {
		t.Fatal(err)
	}
	snap = n.Snapshot()
	if len(snap.Stickers) != 2 {
		t.Fatalf("stickers after delete = %d, want 2", len(snap.Stickers))
	}
	if _, err := os.Stat(deletedPath); !os.IsNotExist(err) {
		t.Fatalf("deleted managed sticker file still exists: %s", deletedPath)
	}
}
