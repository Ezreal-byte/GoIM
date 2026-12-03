package desktop

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"goim/internal/domain"
)

func TestContactDoubleClickStartsChatAndReusesDetachedWindow(t *testing.T) {
	h := newShellTestHarness(t, shellTestState(t))
	h.clickID(h.ui.ids.navContacts)
	hit, ok := h.findHit(h.ui.peerRowIDs["peer-a"])
	if !ok {
		t.Fatal("contact row missing")
	}
	if err := h.driver.DoubleClick(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if h.ui.section != sectionMessages || h.ui.selected != "conv-alice" {
		t.Fatalf("double click did not open chat: %s %s", h.ui.section, h.ui.selected)
	}
	h.ui.detached["conv-alice"] = true
	opened := ""
	h.ui.presentDetached = func(id string) bool { opened = id; return true }
	h.clickID(h.ui.ids.navContacts)
	hit, ok = h.findHit(h.ui.peerRowIDs["peer-a"])
	if !ok {
		t.Fatal("contact row missing")
	}
	if err := h.driver.DoubleClick(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if opened != "conv-alice" {
		t.Fatal("contact did not focus its existing detached chat")
	}
}

func TestQueuedDetachedFailureRestoresMainChat(t *testing.T) {
	h := newShellTestHarness(t, shellTestState(t))
	h.ui.selectConversation("conv-alice")
	var posted func()
	r := &desktopRuntime{ui: h.ui, application: &app.Application{}, post: func(fn func()) { posted = fn }}
	h.ui.presentDetached = r.presentDetachedConversation
	if !h.ui.requestDetachedConversation("conv-alice") || posted == nil {
		t.Fatal("window request was not queued")
	}
	r.application = nil // The application stopped before its queued request ran.
	posted()
	if h.ui.selected != "conv-alice" || h.ui.detached["conv-alice"] {
		t.Fatal("failed child creation left the main chat blank")
	}
}

func TestVideoPreviewsFollowVisibleHistory(t *testing.T) {
	state := shellTestState(t)
	path, err := filepath.Abs("../media/testdata/clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		id := fmt.Sprintf("history-video-%d", i)
		state.Files = append(state.Files, domain.File{ID: id, Name: "clip.mp4", MIME: "video/mp4", SourcePath: path, SenderID: "self", ConversationID: "conv-alice"})
		state.Messages = append(state.Messages, domain.Message{ID: id, Kind: "file", FileID: id, SenderID: "self", ConversationID: "conv-alice", CreatedAt: time.Now().Add(time.Duration(i) * time.Second)})
	}
	h := newShellTestHarness(t, state)
	h.ui.selectConversation("conv-alice")
	h.settle()
	h.waitFor(func() bool {
		for _, e := range h.ui.videoPreviews.entries {
			if e.key == "message/history-video-19" {
				return true
			}
		}
		return false
	})
	for _, e := range h.ui.videoPreviews.entries {
		if e.key == "message/history-video-0" {
			t.Fatal("offscreen history consumed the preview budget")
		}
	}
}

func TestVisiblePresenceDoesNotExposeInvisiblePeer(t *testing.T) {
	for _, presence := range []domain.Presence{domain.PresenceOnline, domain.PresenceAway, domain.PresenceBusy, domain.PresenceInvisible, domain.PresenceOffline} {
		peer := domain.Peer{ID: "p", Online: true, Presence: presence}
		want := presence
		if presence == domain.PresenceInvisible {
			want = domain.PresenceOffline
		}
		if got := visiblePeerPresence(peer); got != want {
			t.Fatalf("visible %s = %s", presence, got)
		}
		peer.Online = false
		if visiblePeerPresence(peer) != domain.PresenceOffline {
			t.Fatal("disconnected peer retained an online icon")
		}
	}
}

func TestDraftVideoPreviewKeepsAttachmentSelectionAndReleasesDecoder(t *testing.T) {
	h := newShellTestHarness(t, shellTestState(t))
	h.ui.selectConversation("conv-alice")
	path, err := filepath.Abs("../media/testdata/clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	h.ui.stageChatFiles([]string{path})
	h.settle()
	draft := h.ui.mixedDraft("conv-alice")
	if len(draft.files) != 1 {
		t.Fatal("video was not staged")
	}
	h.clickID(draft.files[0].id)
	h.settle()
	if !h.ui.imageViewerOpen() || h.ui.viewerPath() != path || draft.selectedFile() != 0 {
		t.Fatalf("click did not preview the selected draft video: open=%v path=%q selected=%d", h.ui.imageViewerOpen(), h.ui.viewerPath(), draft.selectedFile())
	}
	h.waitFor(func() bool { return !h.ui.surface.viewer.videoPending })
	h.ui.closeImageViewer()
	h.settle()
	if err := h.driver.Key(gfx.KeyBackspace, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if d := h.ui.mixedDraft("conv-alice"); d != nil && len(d.files) != 0 {
		t.Fatal("preview lost the selected attachment's deletion behavior")
	}
	if h.ui.surface.viewer.video != nil {
		t.Fatal("closing viewer retained its decoder")
	}
	for _, entry := range h.ui.videoPreviews.entries {
		if entry.player != nil {
			t.Fatal("removed attachment retained a preview decoder")
		}
	}
}
