//go:build vivahead

package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui/video"
	"goim/internal/domain"
)

func TestVideoAndPresenceScreenshots(t *testing.T) {
	directory := os.Getenv("GOIM_VIDEO_QA")
	if directory == "" {
		t.Skip("set GOIM_VIDEO_QA for video and presence screenshots")
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		t.Fatal(err)
	}
	path, err := filepath.Abs("../media/testdata/clip.mp4")
	if err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		state := shellTestState(t)
		state.Settings.Theme = theme
		state.Peers[0].Presence = domain.PresenceAway
		state.Peers[1].Online = false
		state.Files = append(state.Files, domain.File{ID: "video-qa", Name: "视频预览.mp4", MIME: "video/mp4", SourcePath: path, SenderID: state.Self.ID, ConversationID: "conv-alice", CreatedAt: time.Now()})
		state.Messages = append(state.Messages, domain.Message{ID: "video-qa-message", ConversationID: "conv-alice", SenderID: state.Self.ID, Kind: "file", FileID: "video-qa", CreatedAt: time.Now(), Status: "sent"})
		u := New(newShellTestBackend(state))
		u.selectConversation("conv-alice")
		u.stageChatFiles([]string{path})
		config := u.Config()
		config.Width, config.Height = 1280, 860
		s, err := headless.Open(config, nil, headless.Options{Scale: 1})
		if err != nil {
			u.Close()
			t.Fatal(err)
		}
		u.invalidator.Invalidate()
		if err := s.WaitFor(func(app.Snapshot) bool {
			ready := 0
			for _, e := range u.videoPreviews.entries {
				if e.player != nil {
					w, h := e.player.Size()
					if w > 0 && h > 0 && e.player.State() == video.Ready {
						ready++
					}
				}
			}
			return ready >= 2
		}, 5*time.Second); err != nil {
			s.Close()
			u.Close()
			t.Fatal(err)
		}
		if err := s.Expect("layout", "clean"); err != nil {
			t.Error(err)
		}
		if err := s.Screenshot(filepath.Join(directory, "video-"+theme+".png")); err != nil {
			t.Error(err)
		}
		u.setSection(sectionContacts)
		u.invalidator.Invalidate()
		if err := s.Wait(100 * time.Millisecond); err != nil {
			t.Error(err)
		}
		if err := s.Screenshot(filepath.Join(directory, "contacts-"+theme+".png")); err != nil {
			t.Error(err)
		}
		s.Close()
		u.Close()
	}
}
