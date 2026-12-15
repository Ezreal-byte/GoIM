package shotlet

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeHelper answers the self-test, then dies with SIGSEGV unless it runs on
// the CPU renderer, as Shotlet does on the Phytium D3000 driver (issue #26).
// Each capture attempt appends its renderer to runs.
func fakeHelper(t *testing.T) (helper, runs string) {
	t.Helper()
	dir := t.TempDir()
	helper, runs = filepath.Join(dir, "shotlet-capture"), filepath.Join(dir, "runs")
	script := `#!/bin/sh
frame() { printf 'ZMSHOT1\n\001\000\000\000\001\000\000\000\377\000\000\377'; }
[ "$1" = --self-test ] && { frame; exit 0; }
echo "${SHOTLET_RENDERER:-auto}" >> "` + runs + `"
[ "$SHOTLET_RENDERER" = software ] && { frame; exit 0; }
echo '[     1] Use prim blt' >&2
kill -SEGV $$
`
	if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return helper, runs
}

func TestCaptureRetriesOnCPUAfterDriverCrash(t *testing.T) {
	helper, runs := fakeHelper(t)
	t.Setenv("SHOTLET_RENDERER", "")
	t.Setenv("VIVA_SOFTWARE_RENDERING", "")
	frame, err := Capture(context.Background(), helper, "zh-CN", "light")
	if err != nil || frame == nil || frame.Bounds().Dx() != 1 {
		t.Fatalf("capture after a driver crash = %v, %v", frame, err)
	}
	if got, _ := os.ReadFile(runs); string(got) != "auto\nsoftware\n" {
		t.Fatalf("renderer attempts = %q, want one GPU try then CPU", got)
	}
}

// GoIM's own software mode already says the GPU driver is unusable, so the
// helper must not touch Vulkan at all.
func TestCaptureUsesCPUWhenGoIMRendersInSoftware(t *testing.T) {
	helper, runs := fakeHelper(t)
	t.Setenv("SHOTLET_RENDERER", "")
	t.Setenv("VIVA_SOFTWARE_RENDERING", "1")
	if frame, err := Capture(context.Background(), helper, "zh-CN", "light"); err != nil || frame == nil {
		t.Fatalf("software capture = %v, %v", frame, err)
	}
	if got, _ := os.ReadFile(runs); string(got) != "software\n" {
		t.Fatalf("renderer attempts = %q, want CPU only", got)
	}
}

// A helper stopped on purpose (SIGTERM, the OOM killer's SIGKILL) or one that
// exits with an error is not a driver crash and must not reopen the overlay.
func TestCaptureDoesNotRetryAfterNonCrashExit(t *testing.T) {
	for name, ending := range map[string]string{
		"sigterm": "kill -TERM $$",
		"sigkill": "kill -KILL $$",
		"error":   "exit 1",
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			helper, runs := filepath.Join(dir, "shotlet-capture"), filepath.Join(dir, "runs")
			script := `#!/bin/sh
[ "$1" = --self-test ] && { printf 'ZMSHOT1\n\001\000\000\000\001\000\000\000\377\000\000\377'; exit 0; }
echo "${SHOTLET_RENDERER:-auto}" >> "` + runs + `"
` + ending + "\n"
			if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("SHOTLET_RENDERER", "")
			t.Setenv("VIVA_SOFTWARE_RENDERING", "")
			if _, err := Capture(context.Background(), helper, "zh-CN", "light"); err == nil {
				t.Fatal("a failed capture reported success")
			}
			if got, _ := os.ReadFile(runs); string(got) != "auto\n" {
				t.Fatalf("renderer attempts = %q, want a single try", got)
			}
		})
	}
}

// When the CPU retry fails too, the GPU crash is still reported.
func TestCaptureKeepsGPUCrashWhenRetryFails(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "shotlet-capture")
	script := `#!/bin/sh
[ "$1" = --self-test ] && { printf 'ZMSHOT1\n\001\000\000\000\001\000\000\000\377\000\000\377'; exit 0; }
[ "$SHOTLET_RENDERER" = software ] && { echo 'no cpu renderer' >&2; exit 1; }
echo 'vulkan died' >&2
kill -SEGV $$
`
	if err := os.WriteFile(helper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHOTLET_RENDERER", "")
	t.Setenv("VIVA_SOFTWARE_RENDERING", "")
	_, err := Capture(context.Background(), helper, "zh-CN", "light")
	if err == nil || !strings.Contains(err.Error(), "no cpu renderer") || !strings.Contains(err.Error(), "vulkan died") {
		t.Fatalf("error = %v, want both the CPU and GPU failures", err)
	}
}

// A renderer the user chose explicitly is never overridden by the retry.
func TestCaptureKeepsExplicitRenderer(t *testing.T) {
	helper, runs := fakeHelper(t)
	t.Setenv("SHOTLET_RENDERER", "vulkan")
	if _, err := Capture(context.Background(), helper, "zh-CN", "light"); err == nil {
		t.Fatal("a crashing explicit Vulkan renderer reported success")
	}
	if got, _ := os.ReadFile(runs); string(got) != "vulkan\n" {
		t.Fatalf("renderer attempts = %q, want the explicit renderer only", got)
	}
}

func TestLinuxCaptureRequiresAnX11Desktop(t *testing.T) {
	for _, test := range []struct {
		session, display, wayland string
		want                      bool
	}{
		{"x11", ":1", "", true}, {"", ":2", "", true},
		{"wayland", ":1", "wayland-0", false}, {"wayland", ":1", "", false},
		{"", ":1", "wayland-0", false}, {"x11", "", "", false},
	} {
		t.Run(test.session+test.display+test.wayland, func(t *testing.T) {
			t.Setenv("XDG_SESSION_TYPE", test.session)
			t.Setenv("DISPLAY", test.display)
			t.Setenv("WAYLAND_DISPLAY", test.wayland)
			if Supported() != test.want {
				t.Fatal("incorrect desktop capability")
			}
		})
	}
}
