package desktop

import (
	"encoding/base64"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vivaheadless "github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui/video"

	"goim/internal/domain"
	"goim/internal/i18n"
)

type stubVideoDecoder struct {
	frames int
	index  int
	width  int
	height int
	step   time.Duration
	pix    []byte
}

func newStubVideoDecoder(frames int, step time.Duration, w, h int) *stubVideoDecoder {
	pix := make([]byte, w*h*4)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			off := (y*w + x) * 4
			// Premultiplied BGRA dark blue-slate gradient frame.
			pix[off+0] = byte(72 + (x*90)/max(w, 1)) // B
			pix[off+1] = byte(48 + (y*60)/max(h, 1)) // G
			pix[off+2] = byte(32 + (x*40)/max(w, 1)) // R
			pix[off+3] = 255                         // A
		}
	}
	return &stubVideoDecoder{frames: frames, width: w, height: h, step: step, pix: pix}
}

func (d *stubVideoDecoder) Next() (video.Frame, error) {
	if d.index >= d.frames {
		return video.Frame{}, io.EOF
	}
	d.index++
	return video.Frame{
		Pix:      d.pix,
		Width:    d.width,
		Height:   d.height,
		Stride:   d.width * 4,
		Duration: d.step,
	}, nil
}

func (d *stubVideoDecoder) Rewind() error {
	d.index = 0
	return nil
}

func (d *stubVideoDecoder) Duration() time.Duration {
	return time.Duration(d.frames) * d.step
}

func (d *stubVideoDecoder) Seek(to time.Duration) (time.Duration, error) {
	if to < 0 {
		to = 0
	}
	idx := int(to / d.step)
	if idx >= d.frames {
		idx = d.frames - 1
	}
	d.index = idx
	return time.Duration(idx) * d.step, nil
}

func TestHoverBarAndReactionsEmitSingleTooltipOnly(t *testing.T) {
	state := shellTestState(t)
	state.Peers[0].ReactionSupported = true
	state.Messages[0].Reactions = []domain.MessageReaction{
		{Emoji: "👍", PeerIDs: []string{state.Self.ID, "peer-a"}},
	}
	h := newShellTestHarness(t, state)
	h.ui.selected = "conv-group"
	h.ui.refresh()
	h.wake()

	// Hover the message bubble to open the hover bar.
	msgHit, ok := h.findHit(h.ui.messageIDs[state.Messages[0].ID])
	if !ok {
		t.Fatal("message-1 hit missing")
	}
	if err := h.driver.Move(msgHit.Bounds.X+msgHit.Bounds.Width/2, msgHit.Bounds.Y+msgHit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Hover the Copy button on the hover bar and advance past any Viva tooltip delay.
	copyHit, ok := h.findHit(h.ui.ids.hoverBarCopy)
	if !ok {
		t.Fatal("hoverBarCopy hit missing")
	}
	if err := h.driver.Move(copyHit.Bounds.X+copyHit.Bounds.Width/2, copyHit.Bounds.Y+copyHit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	h.driver.Advance(time.Second)
	h.settle()

	if showing := h.ui.hover.Showing(); showing != h.ui.ids.hoverBarCopy {
		t.Fatalf("u.hover.Showing() = %v, want hoverBarCopy (%v)", showing, h.ui.ids.hoverBarCopy)
	}
	snap := h.snapshot()
	copyCount := 0
	wantCopy := i18n.T("复制")
	for _, txt := range snap.Texts {
		if strings.TrimSpace(txt.Value) == wantCopy {
			copyCount++
		}
	}
	if copyCount != 1 {
		t.Fatalf("expected exactly 1 drawn tooltip %q when hovering hoverBarCopy, got %d", wantCopy, copyCount)
	}

	// Hover the 👍 reaction button and verify only 1 tooltip is drawn.
	reactHit, ok := h.findHit(h.ui.ids.collab.hoverBarReact[0])
	if !ok {
		t.Fatal("hoverBarReact[0] hit missing")
	}
	if err := h.driver.Move(reactHit.Bounds.X+reactHit.Bounds.Width/2, reactHit.Bounds.Y+reactHit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	h.driver.Advance(time.Second)
	h.settle()
	wantLike := i18n.T(quickReactionMetas[0].label)
	likeCount := 0
	for _, txt := range h.snapshot().Texts {
		if strings.TrimSpace(txt.Value) == wantLike {
			likeCount++
		}
	}
	if likeCount != 1 {
		t.Fatalf("expected exactly 1 drawn tooltip %q when hovering quick reaction, got %d", wantLike, likeCount)
	}
}

func TestDecodeBitmapCheckedSupportsWebP(t *testing.T) {
	raw, err := base64.StdEncoding.DecodeString("UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA=")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "sample.webp")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	bm, err := decodeBitmapChecked(path, 512)
	if err != nil {
		t.Fatalf("decodeBitmapChecked(webp) failed: %v", err)
	}
	if bm.Width != 1 || bm.Height != 1 {
		t.Fatalf("unexpected decoded webp size: %dx%d", bm.Width, bm.Height)
	}
}

func TestVideoFormatHelpers(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{-2 * time.Second, "00:00"},
		{0, "00:00"},
		{42 * time.Second, "00:42"},
		{125 * time.Second, "02:05"},
		{3665 * time.Second, "1:01:05"},
	}
	for _, tc := range cases {
		if got := formatVideoDuration(tc.d); got != tc.want {
			t.Errorf("formatVideoDuration(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
	wantRates := []string{"0.75x", "1.0x", "1.25x", "1.5x", "2.0x", "3.0x"}
	for i, r := range videoPlaybackRates {
		if got := formatVideoRate(r); got != wantRates[i] {
			t.Errorf("formatVideoRate(%v) = %q, want %q", r, got, wantRates[i])
		}
	}
}

func TestVideoViewerControlsSeekSpeedMuteAndBubbleDuration(t *testing.T) {
	state := shellTestState(t)
	videoPath := filepath.Join(t.TempDir(), "clip.mp4")
	if err := os.WriteFile(videoPath, []byte("stub"), 0600); err != nil {
		t.Fatal(err)
	}
	videoFile := domain.File{
		ID:             "file-video-87",
		Name:           "demo_clip.mp4",
		Size:           1024 * 1024,
		MIME:           "video/mp4",
		ConversationID: "conv-alice",
		SenderID:       "peer-a",
		SourcePath:     videoPath,
		CreatedAt:      time.Now(),
	}
	state.Files = append(state.Files, videoFile)
	state.Messages = append(state.Messages, domain.Message{
		ID:             videoFile.ID,
		ConversationID: "conv-alice",
		SenderID:       "peer-a",
		Kind:           "file",
		FileID:         videoFile.ID,
		Text:           videoFile.Name,
		CreatedAt:      videoFile.CreatedAt,
	})

	// 1. Test viewer controls with a deterministic 125-second (02:05) Go decoder.
	player := video.NewDecoder(newStubVideoDecoder(250, 500*time.Millisecond, 320, 180))
	t.Cleanup(func() { _ = player.Close() })
	deadline := time.Now().Add(3 * time.Second)
	for player.Duration() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if player.Duration() < 120*time.Second {
		t.Fatalf("stub player duration = %v, want ~125s", player.Duration())
	}

	view := newUIShell(nil, false)
	view.backend = newShellTestBackend(state)
	view.refresh()
	t.Cleanup(view.Close)
	view.surface.viewer = imageViewerState{
		open:           true,
		fileID:         videoFile.ID,
		conversationID: "conv-alice",
		fromTransfer:   true,
		images:         []domain.File{videoFile},
		video:          player,
		videoRate:      1.0,
		fit:            true,
		zoom:           1,
		fitScale:       1,
	}

	driver, err := app.NewDriver(view.imageViewerConfig(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(driver.Close)

	snap := driver.Snapshot()
	joined := strings.Join(printTexts(snap), " ")
	if !strings.Contains(joined, "02:05") {
		t.Fatalf("video viewer missing total duration 02:05 in texts: %q", joined)
	}
	if !strings.Contains(joined, "1.0x") {
		t.Fatalf("video viewer missing default speed 1.0x in texts: %q", joined)
	}

	findViewerHit := func(id gfx.ID) gfx.Hit {
		t.Helper()
		for _, hit := range driver.Snapshot().Hits {
			if hit.ID == id {
				return hit
			}
		}
		t.Fatalf("hit %v missing in video viewer", id)
		return gfx.Hit{}
	}

	// Click progress bar near 50% and verify playback seeks near ~62s.
	prog := findViewerHit(view.surface.ids.videoProgress)
	if err := driver.Click(prog.Bounds.X+prog.Bounds.Width*0.5, prog.Bounds.Y+prog.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(2 * time.Second)
	for player.Position() < 40*time.Second && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if pos := player.Position(); pos < 40*time.Second || pos > 90*time.Second {
		t.Fatalf("after clicking 50%% on progress bar, position = %v", pos)
	}

	// Open speed menu, verify all 6 rates appear, and select 1.5x (index 3).
	speedBtn := findViewerHit(view.surface.ids.videoSpeed)
	if err := driver.Click(speedBtn.Bounds.X+speedBtn.Bounds.Width/2, speedBtn.Bounds.Y+speedBtn.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if !view.surface.viewer.videoRateMenuOpen {
		t.Fatal("speed menu did not open")
	}
	menuText := strings.Join(printTexts(driver.Snapshot()), " ")
	for _, want := range []string{"0.75x", "1.0x", "1.25x", "1.5x", "2.0x", "3.0x"} {
		if !strings.Contains(menuText, want) {
			t.Fatalf("speed menu missing %q (texts=%q)", want, menuText)
		}
	}
	rate150 := findViewerHit(view.surface.ids.videoSpeedRates[3])
	if err := driver.Click(rate150.Bounds.X+rate150.Bounds.Width/2, rate150.Bounds.Y+rate150.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if view.surface.viewer.videoRate != 1.5 || view.surface.viewer.videoRateMenuOpen {
		t.Fatalf("after selecting 1.5x, rate=%v menuOpen=%v", view.surface.viewer.videoRate, view.surface.viewer.videoRateMenuOpen)
	}

	// Toggle mute via button and via keyboard 'm'.
	muteBtn := findViewerHit(view.surface.ids.videoMute)
	if err := driver.Click(muteBtn.Bounds.X+muteBtn.Bounds.Width/2, muteBtn.Bounds.Y+muteBtn.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if !view.surface.viewer.videoMuted {
		t.Fatal("clicking mute button did not mute video")
	}
	view.imageViewerKey(gfx.KeyEvent{Text: "m"})
	if view.surface.viewer.videoMuted {
		t.Fatal("pressing 'm' did not unmute video")
	}
}

func TestIssue86_87_Screenshots(t *testing.T) {
	dir := os.Getenv("GOIM_ISSUE_86_88_SHOTS")
	if dir == "" {
		t.Skip("set GOIM_ISSUE_86_88_SHOTS to capture #86 and #87 screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Prepare a WebP image file (prefer rich GOIM_SHOT_WEBP if provided).
	webpPath := os.Getenv("GOIM_SHOT_WEBP")
	if webpPath == "" {
		raw, err := base64.StdEncoding.DecodeString("UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA=")
		if err != nil {
			t.Fatal(err)
		}
		webpPath = filepath.Join(t.TempDir(), "preview.webp")
		if err := os.WriteFile(webpPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}

	videoPath := filepath.Join(t.TempDir(), "release_demo.mp4")
	if err := os.WriteFile(videoPath, []byte("stub"), 0600); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	st := shellTestState(t)
	st.Settings.Theme = "light"
	st.Self.Name = "林晓"
	st.Peers[0].Name = "陈思远"
	st.Peers[0].ReactionSupported = true
	st.Peers[0].WebPImageSupported = true
	st.Conversations[1].Title = "陈思远"
	st.Conversations[1].Opened = true

	webpInfo, _ := os.Stat(webpPath)
	webpSize := int64(0)
	if webpInfo != nil {
		webpSize = webpInfo.Size()
	}
	webpFile := domain.File{
		ID:             "file-webp-86",
		Name:           "架构示意图.webp",
		Size:           webpSize,
		MIME:           "image/webp",
		InlineImage:    true,
		ConversationID: "conv-alice",
		SenderID:       "peer-a",
		SourcePath:     webpPath,
		CreatedAt:      now.Add(-3 * time.Minute),
	}
	videoFile := domain.File{
		ID:             "file-video-87",
		Name:           "功能演示.mp4",
		Size:           18 * 1024 * 1024,
		MIME:           "video/mp4",
		ConversationID: "conv-alice",
		SenderID:       "peer-a",
		SourcePath:     videoPath,
		CreatedAt:      now.Add(-2 * time.Minute),
	}
	st.Files = append(st.Files, webpFile, videoFile)
	st.Messages = []domain.Message{
		{
			ID:             "msg-86-text",
			ConversationID: "conv-alice",
			SenderID:       "peer-a",
			Kind:           "text",
			Text:           "刚发了一张 WebP 架构图和一段演示视频，你可以直接预览看下效果。",
			CreatedAt:      now.Add(-4 * time.Minute),
			Reactions: []domain.MessageReaction{
				{Emoji: "👍", PeerIDs: []string{st.Self.ID, "peer-a"}},
			},
		},
		{
			ID:             webpFile.ID,
			ConversationID: "conv-alice",
			SenderID:       "peer-a",
			Kind:           "image",
			FileID:         webpFile.ID,
			Text:           webpFile.Name,
			CreatedAt:      webpFile.CreatedAt,
		},
		{
			ID:             videoFile.ID,
			ConversationID: "conv-alice",
			SenderID:       "peer-a",
			Kind:           "file",
			FileID:         videoFile.ID,
			Text:           videoFile.Name,
			CreatedAt:      videoFile.CreatedAt,
		},
	}

	// 1. Capture #86 + #87 chat view: inline WebP thumbnail, video bubble with 02:05 duration badge,
	// and hovering hoverBarCopy showing ONE single tooltip (no duplicate stacked tooltip).
	backend := newShellTestBackend(st)
	shell := New(backend)
	shell.selected = "conv-alice"
	shell.rebuildSelection()
	// Pre-populate deterministic video preview player so the chat video bubble renders 02:05 badge.
	bubblePlayer := video.NewDecoder(newStubVideoDecoder(250, 500*time.Millisecond, 320, 180))
	t.Cleanup(func() { _ = bubblePlayer.Close() })
	shell.videoPreviews.entries[0] = videoPreview{
		videoPreviewRequest: videoPreviewRequest{key: "message/" + videoFile.ID, path: videoPath},
		player:              bubblePlayer,
	}
	sess, err := vivaheadless.Open(shell.Config(), nil, vivaheadless.Options{Scale: 1})
	if err != nil {
		shell.Close()
		t.Fatal(err)
	}
	t.Cleanup(sess.Close)
	_ = sess.Wait(700 * time.Millisecond)

	// Hover msg-86-text to reveal hover bar, then hover hoverBarCopy to show single tooltip.
	for _, hit := range sess.Snapshot().Hits {
		if hit.ID == shell.messageIDs["msg-86-text"] {
			_ = sess.Driver().Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2)
			break
		}
	}
	_ = sess.Wait(200 * time.Millisecond)
	for _, hit := range sess.Snapshot().Hits {
		if hit.ID == shell.ids.hoverBarCopy {
			_ = sess.Driver().Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2)
			break
		}
	}
	_ = sess.Wait(900 * time.Millisecond)
	if err := sess.Screenshot(filepath.Join(dir, "issue86_tooltip_and_webp_chat.png")); err != nil {
		t.Fatal(err)
	}

	// 2. Capture #87 upgraded video viewer with seek bar at 00:48 / 02:05 and 1.5x speed menu open.
	viewerPlayer := video.NewDecoder(newStubVideoDecoder(250, 500*time.Millisecond, 640, 360))
	t.Cleanup(func() { _ = viewerPlayer.Close() })
	viewerPlayer.Seek(48 * time.Second)

	viewerShell := newUIShell(nil, false)
	viewerShell.backend = newShellTestBackend(st)
	viewerShell.refresh()
	t.Cleanup(viewerShell.Close)
	viewerShell.surface.viewer = imageViewerState{
		open:              true,
		fileID:            videoFile.ID,
		conversationID:    "conv-alice",
		fromTransfer:      true,
		images:            []domain.File{videoFile},
		video:             viewerPlayer,
		videoRate:         1.5,
		videoRateMenuOpen: true,
		fit:               true,
		zoom:              1,
		fitScale:          1,
	}
	vsess, err := vivaheadless.Open(viewerShell.imageViewerConfig(), nil, vivaheadless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vsess.Close)
	_ = vsess.Wait(350 * time.Millisecond)
	if err := vsess.Screenshot(filepath.Join(dir, "issue87_video_viewer_controls.png")); err != nil {
		t.Fatal(err)
	}
}
