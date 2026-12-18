package desktop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	vivaheadless "github.com/vivaui/viva/headless"
)

// TestTitlebarScreenshotQA writes the main window with the titlebar search and
// actions, then with the Ctrl+K quick switcher open and filtered, in the light
// and dark themes. Set GOIM_TITLEBAR_QA_SCREENSHOTS to a directory to run it.
func TestTitlebarScreenshotQA(t *testing.T) {
	directory := os.Getenv("GOIM_TITLEBAR_QA_SCREENSHOTS")
	if directory == "" {
		t.Skip("set GOIM_TITLEBAR_QA_SCREENSHOTS to write titlebar screenshots")
	}
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []string{"light", "dark"} {
		state := shellTestState(t)
		state.Settings.Theme = theme
		state.Peers[3].Address = "18.49.2.5:47842"
		u := New(newShellTestBackend(state))
		config := u.Config()
		config.Width, config.Height = 1280, 760
		session, err := vivaheadless.Open(config, nil, vivaheadless.Options{Scale: 1})
		if err != nil {
			u.Close()
			t.Fatal(err)
		}
		shot := func(name string) {
			t.Helper()
			if err := session.Wait(400 * time.Millisecond); err != nil {
				t.Fatal(err)
			}
			picture, err := session.Image()
			if err != nil {
				t.Fatal(err)
			}
			writeQAScreenshot(t, filepath.Join(directory, theme+"-"+name+".png"), picture)
			writeQAScreenshot(t, filepath.Join(directory, theme+"-"+name+"-titlebar.png"),
				screenshotRegion(picture, gfx.Rect{Width: 1280, Height: titlebarHeight}, 1, 0))
		}
		shot("main")
		if _, err := session.Driver().ShortcutChord(gfx.ModifierControl, 'k'); err != nil {
			t.Fatal(err)
		}
		shot("quick-switch")
		if err := session.Type("a"); err != nil {
			t.Fatal(err)
		}
		shot("quick-switch-query")
		session.Close()
		u.Close()
	}
}
