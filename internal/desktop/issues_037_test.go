package desktop

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
)

func TestComposeSelectAllOnlineContacts(t *testing.T) {
	state := shellTestState(t)
	state.Peers = []domain.Peer{
		{ID: "peer-1", Name: "Alice", Online: true, Transport: domain.TransportGoIM, ContactGroup: "研发部"},
		{ID: "peer-2", Name: "Bob", Online: true, Transport: domain.TransportGoIM, ContactGroup: "研发部"},
		{ID: "peer-3", Name: "Carol", Online: false, Transport: domain.TransportGoIM, ContactGroup: "研发部"},
		{ID: "peer-4", Name: "DaveNWT", Online: true, Transport: domain.TransportNeiwangtong, ContactGroup: "外部"},
	}
	h := newShellTestHarness(t, state)
	h.ui.openCompose("create", "")
	h.settle()

	if !h.hasHit(h.ui.ids.composeSelectAll) {
		t.Fatal("compose dialog missing select-all button")
	}
	// Click select-all: should select all online GoIM peers (Alice & Bob), not offline Carol or mixed DaveNWT.
	h.clickID(h.ui.ids.composeSelectAll)
	selected := h.ui.selectedPeersForCompose()
	if len(selected) != 2 || !h.ui.compose.selected["peer-1"] || !h.ui.compose.selected["peer-2"] {
		t.Fatalf("selected after select-all = %v, want peer-1 and peer-2", selected)
	}
	if h.ui.compose.selected["peer-3"] || h.ui.compose.selected["peer-4"] {
		t.Fatalf("offline or mismatched transport peer was selected: %+v", h.ui.compose.selected)
	}
	// Clicking again toggles off ("取消全选").
	h.clickID(h.ui.ids.composeSelectAll)
	if got := h.ui.selectedPeersForCompose(); len(got) != 0 {
		t.Fatalf("selected after deselect-all = %v, want empty", got)
	}
}

func TestChatJumpToBottomAndUnreadPills(t *testing.T) {
	state := shellTestState(t)
	convID := state.Conversations[0].ID
	state.Messages = nil
	now := time.Now().Add(-time.Hour)
	for i := 0; i < 60; i++ {
		sender := "peer-a"
		if i%3 == 0 {
			sender = state.Self.ID
		}
		state.Messages = append(state.Messages, domain.Message{
			ID:             fmt.Sprintf("m-%02d", i),
			ConversationID: convID,
			SenderID:       sender,
			Kind:           "text",
			Text:           fmt.Sprintf("这是第 %d 条测试消息，用于撑高聊天记录滚动区域。", i),
			CreatedAt:      now.Add(time.Duration(i) * time.Minute),
			Status:         "delivered",
		})
	}
	state.Conversations[0].Unread = 0
	h := newShellTestHarness(t, state)
	h.settle()

	if !h.ui.timeline.atEnd {
		t.Fatal("initial chat timeline should start at the bottom")
	}
	if h.hasHit(h.ui.ids.chatJumpBottom) {
		t.Fatal("jump-to-bottom pill should be hidden when already at bottom")
	}

	// Scroll up away from the bottom.
	chatBounds := h.ui.lastChat
	if err := h.driver.Scroll(gfx.ScrollEvent{
		X: chatBounds.X + chatBounds.Width/2, Y: chatBounds.Y + 300, DeltaY: -800, Precise: true,
	}); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.ui.timeline.atEnd {
		t.Fatal("timeline should be scrolled away from bottom")
	}
	if !h.hasHit(h.ui.ids.chatJumpBottom) || !h.hasText("回到底部") {
		t.Fatal("jump-to-bottom pill did not appear after scrolling up")
	}

	// Simulate incoming unread messages while scrolled away -> pill upgrades to "N 条新消息".
	state.Conversations[0].Unread = 5
	state.Revision++
	h.publish(state)
	if !h.hasText("5 条新消息") {
		t.Fatal("scrolled-up unread pill did not show '5 条新消息'")
	}

	// Clicking the pill scrolls back to the bottom.
	h.clickID(h.ui.ids.chatJumpBottom)
	h.settle()
	if !h.ui.timeline.atEnd {
		t.Fatal("clicking jump-to-bottom pill did not return timeline to bottom")
	}
}

func TestStickerPickerTabsSendAndRightClickFavorite(t *testing.T) {
	state := shellTestState(t)
	convID := state.Conversations[0].ID
	tmp := t.TempDir()
	stickerPath := filepath.Join(tmp, "cat.png")
	img := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 12; x++ {
			img.SetRGBA(x, y, color.RGBA{240, 140, 60, 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stickerPath, pngBuf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	state.Stickers = []domain.Sticker{
		{ID: "stk-1", Name: "cat", Path: stickerPath, Hash: "abc", MIME: "image/png", AddedAt: time.Now()},
	}
	// Also attach an image message from peer-a to verify right-click "添加到表情包".
	state.Files = append(state.Files, domain.File{
		ID: "img-1", Name: "meme.png", MIME: "image/png", InlineImage: true,
		ConversationID: convID, SenderID: "peer-a", SourcePath: stickerPath, Size: int64(pngBuf.Len()),
	})
	state.Transfers = append(state.Transfers, domain.Transfer{
		ID: "tr-img-1", FileID: "img-1", ConversationID: convID, PeerID: "peer-a",
		Direction: "receive", Status: "completed", Path: stickerPath,
	})
	state.Messages = append(state.Messages, domain.Message{
		ID: "msg-img-1", ConversationID: convID, SenderID: "peer-a",
		Kind: "image", FileID: "img-1", Text: "[图片]", CreatedAt: time.Now(), Status: "delivered",
	})

	h := newShellTestHarness(t, state)
	h.waitFor(func() bool { return h.ui.fileAvailable["img-1"] && bitmapReady(h.ui.fileBitmap(stickerPath)) })

	// Open emoji picker -> switch to Stickers tab -> click sticker -> submits SendFiles.
	h.clickID(h.ui.ids.chatEmoji)
	if !h.hasHit(h.ui.ids.emojiTabDefault) || !h.hasHit(h.ui.ids.emojiTabStickers) {
		t.Fatal("emoji picker missing default/stickers bottom tabs")
	}
	h.clickID(h.ui.ids.emojiTabStickers)
	tileID := h.ui.stickerTileIDs["stk-1"]
	if tileID.IsZero() || !h.hasHit(tileID) {
		t.Fatal("sticker tile not rendered in favorites tab")
	}
	h.clickID(tileID)
	if cmd := h.lastCommand(); cmd.Kind != domain.SendFiles || len(cmd.Paths) != 1 || cmd.Paths[0] != stickerPath {
		t.Fatalf("clicking sticker submitted %+v, want SendFiles(%s)", cmd, stickerPath)
	}

	// Right-click peer's image message -> "添加到表情包" submits ImportStickers.
	hit, ok := h.findHit(h.ui.fileButtonIDs["img-1"])
	if !ok {
		t.Fatal("missing image message hit")
	}
	if err := h.driver.ClickButton(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !h.hasHit(h.ui.ids.messageMenuFavoriteSticker) {
		t.Fatal("message context menu missing '添加到表情包'")
	}
	h.clickID(h.ui.ids.messageMenuFavoriteSticker)
	if cmd := h.lastCommand(); cmd.Kind != domain.ImportStickers || len(cmd.Paths) != 1 || cmd.Paths[0] != stickerPath {
		t.Fatalf("favorite sticker submitted %+v, want ImportStickers(%s)", cmd, stickerPath)
	}
}

func TestDecodeAnimatedGIFProducesMultipleFrames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "anim.gif")
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}}
	f1 := image.NewPaletted(image.Rect(0, 0, 10, 10), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 10, 10), pal)
	for i := range f1.Pix {
		f1.Pix[i] = 0
		f2.Pix[i] = 1
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{f1, f2},
		Delay: []int{8, 12},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	frames, err := decodeAnimatedGIFChecked(path, 256)
	if err != nil {
		t.Fatalf("decodeAnimatedGIFChecked failed: %v", err)
	}
	if len(frames) != 2 {
		t.Fatalf("decoded %d GIF frames, want 2", len(frames))
	}
	if frames[0].delay != 80*time.Millisecond || frames[1].delay != 120*time.Millisecond {
		t.Fatalf("unexpected frame delays: %v, %v", frames[0].delay, frames[1].delay)
	}
}

func TestProcessMediaJobOpensDirectoryWithDirectoryOpener(t *testing.T) {
	dir := t.TempDir()
	orig := openDirectoryFunc
	var opened string
	openDirectoryFunc = func(path string) error {
		opened = path
		return nil
	}
	defer func() { openDirectoryFunc = orig }()

	res := processMediaJob(mediaJob{
		kind:      mediaJobLocalAction,
		actionID:  42,
		path:      dir,
		directory: true,
		reveal:    false,
	})
	if res.action.err != "" || !res.action.available {
		t.Fatalf("opening local directory failed: %+v", res.action)
	}
	if opened != dir {
		t.Fatalf("openDirectoryFunc got %q, want %q", opened, dir)
	}
}

func TestChatFolderAvailableForGoIMChatsAndScreenshotDelays(t *testing.T) {
	state := shellTestState(t)
	h := newShellTestHarness(t, state)
	// First conversation in shellTestState is a GoIM group; find a GoIM direct conversation too.
	if !h.ui.chatFolderAvailable(state.Conversations[0]) {
		t.Fatal("chatFolderAvailable should be true for GoIM group conversation")
	}
	for _, conv := range state.Conversations {
		if conv.Kind == "direct" && state.Peer(conv.PeerID).Transport == domain.TransportGoIM {
			if !h.ui.chatFolderAvailable(conv) {
				t.Fatal("chatFolderAvailable should be true for GoIM direct conversation")
			}
		}
	}
	if d := screenshotCaptureDelay(true); d > 30*time.Millisecond {
		t.Fatalf("keepWindows screenshot delay = %v, want <= 30ms", d)
	}
	if d := screenshotCaptureDelay(false); d >= 200*time.Millisecond {
		t.Fatalf("hideWindows screenshot delay = %v, want < 200ms", d)
	}
}

func TestStickerSendAfterPickerCloseReDecodesWithoutStaleStampPoison(t *testing.T) {
	state := shellTestState(t)
	convID := state.Conversations[0].ID
	gifPath := filepath.Join(t.TempDir(), "1ba30aabd55ea310.gif")
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}}
	f1 := image.NewPaletted(image.Rect(0, 0, 16, 16), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 16, 16), pal)
	for i := range f1.Pix {
		f1.Pix[i] = 0
		f2.Pix[i] = 1
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{f1, f2}, Delay: []int{8, 8}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gifPath, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	state.Stickers = []domain.Sticker{
		{ID: "stk-gif", Name: "spin", Path: gifPath, Hash: "abc", MIME: "image/gif", Animated: true, AddedAt: time.Now()},
	}
	h := newShellTestHarness(t, state)

	// Open stickers tab -> wait for GIF to decode -> click sticker to send & close picker.
	h.clickID(h.ui.ids.chatEmoji)
	h.clickID(h.ui.ids.emojiTabStickers)
	h.waitFor(func() bool { return bitmapReady(h.ui.fileBitmap(gifPath)) && len(h.ui.gifCache[gifPath].frames) == 2 })

	// Simulate an in-flight unchanged stat result arriving after closeEmojiPicker() evicts cache.
	staleStamp := h.ui.imageStamps[gifPath]
	h.ui.queueImage(gifPath)
	staleGen := h.ui.mediaImageQueued[gifPath]
	h.clickID(h.ui.stickerTileIDs["stk-gif"]) // sends and closes picker (evicts gifPath)
	h.ui.applyMediaBatch(mediaResultBatch{images: []mediaImageResult{{
		path: gifPath, generation: staleGen, stamp: staleStamp, unchanged: true,
	}}})

	// Now core publishes the sent inline GIF message pointing to the same sticker path.
	state.Files = append(state.Files, domain.File{
		ID: "sent-stk", Name: filepath.Base(gifPath), MIME: "image/gif", InlineImage: true,
		ConversationID: convID, SenderID: state.Self.ID, SourcePath: gifPath, Size: int64(buf.Len()),
	})
	state.Messages = append(state.Messages, domain.Message{
		ID: "msg-sent-stk", ConversationID: convID, SenderID: state.Self.ID,
		Kind: "image", FileID: "sent-stk", Text: filepath.Base(gifPath), CreatedAt: time.Now(), Status: "sent",
	})
	state.Revision++
	h.publish(state)
	h.waitFor(func() bool { return bitmapReady(h.ui.fileBitmap(gifPath)) && len(h.ui.gifCache[gifPath].frames) == 2 })

	// Reopening the sticker picker must also show the decoded sticker thumbnail immediately.
	h.clickID(h.ui.ids.chatEmoji)
	if !bitmapReady(h.ui.fileBitmap(gifPath)) {
		t.Fatal("reopened sticker picker lost decoded sticker preview")
	}
}

func TestStickerPickerLazyLoadsOnlyViewportWindowAndRespectsGIFLRU(t *testing.T) {
	state := shellTestState(t)
	tmp := t.TempDir()
	// H3: Create 100 stickers, open sticker tab, and verify only viewport+prefetch window is desired.
	var stickers []domain.Sticker
	for i := 0; i < 100; i++ {
		p := filepath.Join(tmp, fmt.Sprintf("stk-%03d.png", i))
		stickers = append(stickers, domain.Sticker{
			ID: fmt.Sprintf("stk-%03d", i), Name: fmt.Sprintf("s%d", i), Path: p,
			Hash: fmt.Sprintf("h%d", i), MIME: "image/png", AddedAt: time.Now(),
		})
	}
	state.Stickers = stickers
	h := newShellTestHarness(t, state)
	h.clickID(h.ui.ids.chatEmoji)
	h.clickID(h.ui.ids.emojiTabStickers)
	if got := len(h.ui.stickerDesiredPaths); got == 0 || got > 40 {
		t.Fatalf("stickerDesiredPaths = %d, want bounded viewport+prefetch window (1..40), not all 100", got)
	}

	// H2: Fill gifCache beyond maxCachedAnimatedGIFs and verify LRU victim is tracked in gifEvicted and re-queued on liveBitmap.
	dummyBM := gfx.Bitmap{Width: 4, Height: 4, Stride: 16, Pix: make([]byte, 64), Version: 1}
	frames := []animatedBitmapFrame{
		{bitmap: dummyBM, delay: 80 * time.Millisecond},
		{bitmap: dummyBM, delay: 80 * time.Millisecond},
	}
	for i := 0; i <= maxCachedAnimatedGIFs; i++ {
		p := filepath.Join(tmp, fmt.Sprintf("anim-%02d.gif", i))
		h.ui.mediaDesiredImages[p] = true
		h.ui.mediaImageQueued[p] = uint64(i + 100)
		h.ui.applyMediaBatch(mediaResultBatch{images: []mediaImageResult{{
			path: p, generation: uint64(i + 100), stamp: imageStamp{modified: int64(i + 1), size: 100},
			bitmap: dummyBM, frames: frames, decoded: true,
		}}})
	}
	oldestPath := filepath.Join(tmp, "anim-00.gif")
	if !h.ui.gifEvicted[oldestPath] {
		t.Fatal("oldest GIF should be marked gifEvicted after LRU eviction")
	}
	// Viewing the evicted GIF via liveBitmap clears gifEvicted and queues a fresh decode (not unchanged).
	_ = h.ui.liveBitmap(nil, oldestPath)
	if h.ui.gifEvicted[oldestPath] {
		t.Fatal("liveBitmap should clear gifEvicted and re-queue decode")
	}
	if _, queued := h.ui.mediaImageQueued[oldestPath]; !queued {
		t.Fatal("liveBitmap did not re-queue evicted GIF for animation decode")
	}
}

func TestCorruptImageNegativeCachePreventsDecodeLoopAndShareFolderSuffix(t *testing.T) {
	// L1: ShareFolder uses " · 文件夹" suffix even when name has an extension.
	if got := fileTypeSuffix(domain.File{Name: "目录.png", ShareFolder: true, Size: 3200}); got != " · 文件夹" {
		t.Fatalf("fileTypeSuffix(ShareFolder) = %q, want ' · 文件夹'", got)
	}

	// M2: Corrupt PNG fails once, stays in imageFailed across refresh/queue/unchanged cycles, and decodes after file changes.
	state := shellTestState(t)
	convID := state.Conversations[0].ID
	badPath := filepath.Join(t.TempDir(), "corrupt.png")
	if err := os.WriteFile(badPath, []byte("not a valid png"), 0600); err != nil {
		t.Fatal(err)
	}
	state.Files = append(state.Files, domain.File{
		ID: "bad-img", Name: "corrupt.png", MIME: "image/png", InlineImage: true,
		ConversationID: convID, SenderID: "peer-a", SourcePath: badPath, Size: 15,
	})
	state.Messages = append(state.Messages, domain.Message{
		ID: "msg-bad-img", ConversationID: convID, SenderID: "peer-a",
		Kind: "image", FileID: "bad-img", Text: "[图片]", CreatedAt: time.Now(), Status: "delivered",
	})
	h := newShellTestHarness(t, state)
	h.waitFor(func() bool {
		_, failed := h.ui.imageFailed[badPath]
		return failed
	})
	failedStamp := h.ui.imageFailed[badPath]

	// Simulating repeated unchanged stat results must NOT re-queue a fresh decode loop.
	h.ui.mediaImageQueued[badPath] = 999
	h.ui.applyMediaBatch(mediaResultBatch{images: []mediaImageResult{{
		path: badPath, generation: 999, stamp: failedStamp, unchanged: true,
	}}})
	if _, requeued := h.ui.mediaImageQueued[badPath]; requeued {
		t.Fatal("corrupt image triggered a re-decode loop on unchanged result")
	}

	// Replacing the file with a valid PNG (new size/mtime) must clear imageFailed and decode cleanly.
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	var validBuf bytes.Buffer
	if err := png.Encode(&validBuf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(badPath, validBuf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	nextTime := time.Now().Add(5 * time.Second)
	_ = os.Chtimes(badPath, nextTime, nextTime)
	h.ui.queueImage(badPath)
	h.waitFor(func() bool { return bitmapReady(h.ui.fileBitmap(badPath)) })
	if _, stillFailed := h.ui.imageFailed[badPath]; stillFailed {
		t.Fatal("imageFailed was not cleared after replacing corrupt file with valid PNG")
	}
}

func TestOffscreenChatGIFDoesNotAdvanceLRUOrSpinFrames(t *testing.T) {
	// M1: GIF scrolled above the viewport must not be touched by scheduleVisibleChatGIFs.
	state := shellTestState(t)
	convID := state.Conversations[0].ID
	gifPath := filepath.Join(t.TempDir(), "top.gif")
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.RGBA{0, 0, 255, 255}}
	f1 := image.NewPaletted(image.Rect(0, 0, 12, 12), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, 12, 12), pal)
	for i := range f1.Pix {
		f1.Pix[i] = 0
		f2.Pix[i] = 1
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{Image: []*image.Paletted{f1, f2}, Delay: []int{8, 8}}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gifPath, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Hour)
	state.Files = append(state.Files, domain.File{
		ID: "top-gif", Name: "top.gif", MIME: "image/gif", InlineImage: true,
		ConversationID: convID, SenderID: "peer-a", SourcePath: gifPath, Size: int64(buf.Len()),
	})
	state.Messages = []domain.Message{{
		ID: "msg-top-gif", ConversationID: convID, SenderID: "peer-a",
		Kind: "image", FileID: "top-gif", Text: "[图片]", CreatedAt: now, Status: "delivered",
	}}
	for i := 0; i < 45; i++ {
		state.Messages = append(state.Messages, domain.Message{
			ID: fmt.Sprintf("pad-%02d", i), ConversationID: convID, SenderID: "peer-a",
			Kind: "text", Text: fmt.Sprintf("填充消息 %d，用于将顶部的 GIF 推离当前可视区域。", i),
			CreatedAt: now.Add(time.Duration(i+1) * time.Minute), Status: "delivered",
		})
	}
	h := newShellTestHarness(t, state)
	h.waitFor(func() bool { return len(h.ui.gifCache[gifPath].frames) == 2 })
	beforeSeq := h.ui.gifLastUsed[gifPath]
	h.settle()
	if afterSeq := h.ui.gifLastUsed[gifPath]; afterSeq != beforeSeq {
		t.Fatalf("offscreen GIF had gifLastUsed updated (%d -> %d); expected zero scheduling offscreen", beforeSeq, afterSeq)
	}
}

func TestStickerImportButtonOpensFilePickerAndSubmitsCommand(t *testing.T) {
	state := shellTestState(t)
	h := newShellTestHarness(t, state)
	h.clickID(h.ui.ids.chatEmoji)
	h.settle()
	h.clickID(h.ui.ids.emojiTabStickers)
	h.settle()

	sample := writeShellTestPNG(t, "sticker-import.png", 32, 32)
	if err := h.driver.QueueOpenFiles([]string{sample}, nil); err != nil {
		t.Fatal(err)
	}
	h.clickID(h.ui.ids.stickerImport)
	h.settle()

	var imported []string
	for _, cmd := range h.backend.commandLog() {
		if cmd.Kind == domain.ImportStickers {
			imported = append(imported, cmd.Paths...)
		}
	}
	if len(imported) != 1 || imported[0] != sample {
		t.Fatalf("clicking 批量导入 submitted ImportStickers=%v, want [%s] (filePickerOpen=%v)", imported, sample, h.ui.filePickerOpen)
	}
	if h.ui.filePickerOpen {
		t.Fatal("filePickerOpen remained true after sticker import picker closed")
	}
}
