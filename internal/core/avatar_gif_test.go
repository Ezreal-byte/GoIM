package core

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"goim/internal/domain"
)

func buildTestAnimatedGIF(t *testing.T, w, h, frameCount int) []byte {
	t.Helper()
	pal := color.Palette{
		color.RGBA{255, 40, 40, 255},
		color.RGBA{40, 200, 80, 255},
		color.RGBA{40, 120, 255, 255},
		color.RGBA{255, 220, 40, 255},
	}
	g := &gif.GIF{
		Image:     make([]*image.Paletted, frameCount),
		Delay:     make([]int, frameCount),
		Disposal:  make([]byte, frameCount),
		LoopCount: 0,
		Config:    image.Config{Width: w, Height: h},
	}
	for i := 0; i < frameCount; i++ {
		frame := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		cidx := uint8(i % len(pal))
		for p := range frame.Pix {
			frame.Pix[p] = cidx
		}
		g.Image[i] = frame
		g.Delay[i] = 10
		g.Disposal[i] = gif.DisposalBackground
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestGIFAvatarCropSaveSyncAndNeiwangtongPNGFallback(t *testing.T) {
	a, b := testNode(t, "Alice"), testNode(t, "Bob")
	connectNodes(t, a, b)

	gifPath := filepath.Join(t.TempDir(), "wink.gif")
	raw := buildTestAnimatedGIF(t, 120, 80, 4)
	if err := os.WriteFile(gifPath, raw, 0600); err != nil {
		t.Fatal(err)
	}

	crop := &domain.AvatarCrop{X: 0.2, Y: 0.1, W: 0.5, H: 0.75}
	if err := a.execute(domain.Command{
		Kind:       domain.SetProfile,
		Name:       "Alice",
		Value:      gifPath,
		AvatarCrop: crop,
	}); err != nil {
		t.Fatalf("SetProfile(GIF) failed: %v", err)
	}

	savedPath := a.Snapshot().Self.Avatar
	if !strings.HasSuffix(savedPath, ".gif") {
		t.Fatalf("saved avatar path = %q, want .gif", savedPath)
	}
	savedBytes, err := os.ReadFile(savedPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(savedBytes) > 1<<20 {
		t.Fatalf("saved GIF avatar exceeds 1 MiB: %d bytes", len(savedBytes))
	}
	decoded, err := gif.DecodeAll(bytes.NewReader(savedBytes))
	if err != nil || len(decoded.Image) != 4 {
		t.Fatalf("saved GIF frames = %d, err=%v", len(decoded.Image), err)
	}
	if decoded.Config.Width != 192 || decoded.Config.Height != 192 {
		t.Fatalf("saved GIF size = %dx%d, want 192x192", decoded.Config.Width, decoded.Config.Height)
	}

	// Neiwangtong fallback must always produce valid static PNG bytes.
	nwtBytes := neiwangtongStaticAvatarBytes(savedPath)
	if _, err := png.Decode(bytes.NewReader(nwtBytes)); err != nil {
		t.Fatalf("neiwangtongStaticAvatarBytes did not return valid PNG: %v", err)
	}

	// Peer B receives the animated GIF avatar over the wire and preserves animation.
	aliceID := a.Snapshot().Self.ID
	var peerAvatar string
	eventually(t, "peer B receives animated GIF avatar", func() bool {
		peerAvatar = b.Snapshot().Peer(aliceID).Avatar
		return strings.HasSuffix(peerAvatar, ".gif")
	})
	peerBytes, err := os.ReadFile(peerAvatar)
	if err != nil {
		t.Fatal(err)
	}
	peerDecoded, err := gif.DecodeAll(bytes.NewReader(peerBytes))
	if err != nil || len(peerDecoded.Image) != 4 {
		t.Fatalf("peer cached GIF frames = %d, err=%v", len(peerDecoded.Image), err)
	}
}

func TestPersonalOnlineDurationPersistsAcrossRestartAndStaysLocal(t *testing.T) {
	dir := t.TempDir()
	downloads := t.TempDir()
	n1, err := New(Options{
		DataDir: dir, DownloadDir: downloads, Listen: "127.0.0.1:0",
		Name: "OnlineUser", DisableDiscovery: true, DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate 125 seconds elapsed in session 1.
	n1.mu.Lock()
	n1.sessionStartedAt = time.Now().Add(-125 * time.Second)
	n1.mu.Unlock()
	if snap := n1.Snapshot(); snap.SessionStartedAt.IsZero() || snap.PriorOnlineSeconds != 0 {
		t.Fatalf("session 1 snapshot = start:%v prior:%d", snap.SessionStartedAt, snap.PriorOnlineSeconds)
	}
	if err := n1.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen node on same DataDir: PriorOnlineSeconds should reflect >= 125s persisted.
	n2, err := New(Options{
		DataDir: dir, DownloadDir: downloads, Listen: "127.0.0.1:0",
		Name: "OnlineUser", DisableDiscovery: true, DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer n2.Close()
	snap2 := n2.Snapshot()
	if snap2.PriorOnlineSeconds < 125 || snap2.PriorOnlineSeconds > 140 {
		t.Fatalf("persisted PriorOnlineSeconds = %d, want ~125", snap2.PriorOnlineSeconds)
	}
	if snap2.SessionStartedAt.IsZero() {
		t.Fatal("restarted node missing SessionStartedAt")
	}
}

func TestRemoteGIFAvatarRejectsOverFrameBombAndPreservesTransparency(t *testing.T) {
	// High #1: Strict remote GIF validation must reject >60 frames before DecodeAll.
	bomb := buildTestAnimatedGIF(t, 16, 16, 65)
	if _, _, err := encodeCroppedAvatarGIF(bomb, nil, true); err == nil {
		t.Fatal("remote GIF with 65 frames was not rejected")
	}

	// Medium #4: Transparent GIF must retain transparent pixels without turning opaque black.
	pal := color.Palette{color.Transparent, color.RGBA{220, 40, 40, 255}, color.RGBA{40, 120, 240, 255}}
	f1 := image.NewPaletted(image.Rect(0, 0, 20, 20), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 20, 20), pal)
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			if x >= 6 && x < 14 && y >= 6 && y < 14 {
				f1.SetColorIndex(x, y, 1)
				f2.SetColorIndex(x, y, 2)
			} else {
				f1.SetColorIndex(x, y, 0)
				f2.SetColorIndex(x, y, 0)
			}
		}
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{f1, f2}, Delay: []int{10, 10},
		Disposal: []byte{gif.DisposalBackground, gif.DisposalBackground},
		Config:   image.Config{Width: 20, Height: 20},
	}); err != nil {
		t.Fatal(err)
	}
	encoded, animated, err := encodeCroppedAvatarGIF(buf.Bytes(), nil, false)
	if err != nil || !animated {
		t.Fatalf("transparent GIF encode failed: animated=%v err=%v", animated, err)
	}
	out, err := gif.DecodeAll(bytes.NewReader(encoded))
	if err != nil || len(out.Image) != 2 {
		t.Fatalf("decoded output frames=%d err=%v", len(out.Image), err)
	}
	_, _, _, cornerA := out.Image[0].At(0, 0).RGBA()
	if cornerA != 0 {
		t.Fatalf("transparent corner turned opaque (alpha=%d)", cornerA)
	}
	_, _, _, centerA := out.Image[0].At(96, 96).RGBA()
	if centerA == 0 {
		t.Fatal("opaque center unexpectedly became transparent")
	}
}
