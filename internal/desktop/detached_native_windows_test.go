package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui/video"
	"goim/internal/domain"
)

// Opt in: this regression opens real windows, with an in-memory backend.
func TestNativeDetachedWindowKeepsMainWindow(t *testing.T) {
	if os.Getenv("GOIM_NATIVE_WINDOW_TEST") != "1" {
		t.Skip("set GOIM_NATIVE_WINDOW_TEST=1 to open isolated native windows")
	}
	u := newUIShell(newShellTestBackend(shellTestState(t)), false)
	defer u.Close()
	r := &desktopRuntime{ui: u, backend: u.backend, conversationWindows: make(map[string]*detachedConversationWindow)}
	var failure error
	mainClosed, opened, trigger, painting := false, false, false, false
	app.SetFaultHandler(func(f app.Fault) { t.Logf("native fault %s: %s\n%s", f.Where, f.Message, f.Stack) })
	defer app.SetFaultHandler(nil)
	err := app.RunApplication(func(a *app.Application) error {
		r.application = a
		r.post = func(fn func()) { a.Delivery().Post(fn) }
		u.presentDetached = r.presentDetachedConversation
		cfg := u.Config()
		paint := cfg.Paint
		deactivate := cfg.OnDeactivate
		cfg.OnDeactivate = func() gfx.EventResult {
			if painting {
				failure = fmt.Errorf("opening a child reentered the main window during Paint")
			}
			if deactivate != nil {
				return deactivate()
			}
			return gfx.EventResult{}
		}
		cfg.Paint = func(c *gfx.Canvas, size gfx.Size) {
			painting = true
			defer func() { painting = false }()
			paint(c, size)
			if trigger {
				trigger = false
				opened = u.requestDetachedConversation("conv-alice")
				a.Delivery().Post(func() {
					entry := r.conversationWindows["conv-alice"]
					if !opened || mainClosed || entry == nil {
						failure = fmt.Errorf("open: opened=%v mainClosed=%v child=%v", opened, mainClosed, entry != nil)
						a.Quit()
						return
					}
					entry.window.Close()
				})
			}
		}
		closed := cfg.OnClosed
		cfg.OnClosed = func() { mainClosed = true; closed() }
		var canvas gfx.Canvas
		w, err := a.OpenWindow(cfg, &canvas)
		if err != nil {
			return err
		}
		r.window = w
		u.attachNativeWindow(w)
		a.Delivery().Post(func() { trigger = true; u.invalidator.Invalidate() })
		go func() {
			time.Sleep(2 * time.Second)
			a.Delivery().Post(func() {
				_, mainAlive := w.Frame()
				if mainClosed || !mainAlive || len(r.conversationWindows) != 0 {
					failure = fmt.Errorf("after child close: mainClosed=%v mainAlive=%v children=%d", mainClosed, mainAlive, len(r.conversationWindows))
				}
				a.Quit()
			})
		}()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if failure != nil {
		t.Fatal(failure)
	}
	if !opened {
		t.Fatal("test did not open a detached window")
	}
}

func TestNativeVideoPreviewAndViewerKeepsMainWindow(t *testing.T) {
	if os.Getenv("GOIM_NATIVE_WINDOW_TEST") != "1" {
		t.Skip("set GOIM_NATIVE_WINDOW_TEST=1 for isolated native windows")
	}
	state := shellTestState(t)
	state.Settings.VoiceSpeakerVolume = 0
	path, err := filepath.Abs("../media/testdata/clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	state.Files = append(state.Files, domain.File{ID: "native-video", Name: "clip.mp4", MIME: "video/mp4", SourcePath: path, SenderID: "self", ConversationID: "conv-alice"})
	state.Messages = append(state.Messages, domain.Message{ID: "native-video", Kind: "file", FileID: "native-video", SenderID: "self", ConversationID: "conv-alice", CreatedAt: time.Now()})
	u := newUIShell(newShellTestBackend(state), false)
	defer u.Close()
	u.selectConversation("conv-alice")
	u.stageChatFiles([]string{path})
	r := &desktopRuntime{ui: u, backend: u.backend}
	u.wakeViewer = r.viewerWake.Invalidate
	u.presentViewer = func() { r.viewerPending = true; u.invalidator.Invalidate() }
	u.dismissViewer = r.closeViewer
	var failure error
	err = app.RunApplication(func(a *app.Application) error {
		r.application = a
		cfg := u.Config()
		wake := cfg.OnWake
		cfg.OnWake = func() { wake(); r.syncViewer() }
		var canvas gfx.Canvas
		w, err := a.OpenWindow(cfg, &canvas)
		if err != nil {
			return err
		}
		r.window = w
		u.attachNativeWindow(w)
		deadline := time.Now().Add(15 * time.Second)
		var check func()
		check = func() {
			ready := 0
			for _, entry := range u.videoPreviews.entries {
				if entry.player != nil {
					if entry.player.Err() != nil {
						failure = entry.player.Err()
						a.Quit()
						return
					}
					if entry.player.State() == video.Ready {
						ready++
					}
				}
			}
			if ready < 2 {
				if time.Now().After(deadline) {
					failure = fmt.Errorf("only %d native previews became ready", ready)
					a.Quit()
				} else {
					a.PostAfter(100*time.Millisecond, check)
				}
				return
			}
			u.openConversationMedia("native-video", "conv-alice")
			viewerDeadline := time.Now().Add(15 * time.Second)
			var checkViewer func()
			checkViewer = func() {
				p := u.surface.viewer.video
				if p != nil && p.Err() != nil {
					failure = p.Err()
					a.Quit()
					return
				}
				if r.viewerWindow == nil || p == nil || p.State() != video.Ready || p.Position() == 0 {
					if time.Now().After(viewerDeadline) {
						failure = fmt.Errorf("native viewer did not render and play: window=%v player=%v", r.viewerWindow != nil, p != nil)
						a.Quit()
					} else {
						a.PostAfter(100*time.Millisecond, checkViewer)
					}
					return
				}
				u.closeImageViewer()
				a.PostAfter(100*time.Millisecond, func() {
					if _, ok := w.Frame(); !ok {
						failure = fmt.Errorf("closing media viewer closed the main window")
					}
					a.Quit()
				})
			}
			a.PostAfter(100*time.Millisecond, checkViewer)
		}
		a.PostAfter(200*time.Millisecond, check)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if failure != nil {
		t.Fatal(failure)
	}
}
