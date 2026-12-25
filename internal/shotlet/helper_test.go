package shotlet

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLinuxHelperPathMatchesTarAndDeb(t *testing.T) {
	root := t.TempDir()
	for _, executable := range []string{filepath.Join(root, "GoIM"), filepath.Join(root, "bin", "GoIM")} {
		if got, want := helperPath(executable, "linux"), filepath.Join(root, "lib", "goim", "shotlet", "shotlet-capture"); got != want {
			t.Fatalf("helper for %s = %s, want %s", executable, got, want)
		}
	}
	portable := filepath.Join(root, "bin", "lib", "goim", "shotlet", "shotlet-capture")
	if err := os.MkdirAll(filepath.Dir(portable), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(portable, []byte("helper"), 0700); err != nil {
		t.Fatal(err)
	}
	if got := helperPath(filepath.Join(root, "bin", "GoIM"), "linux"); got != portable {
		t.Fatalf("portable extraction named bin resolved %s", got)
	}
}

func TestReadShotletFramePreservesRGBA(t *testing.T) {
	pixels := []byte{210, 100, 54, 128, 20, 90, 185, 255}
	frame, err := readFrame(bytes.NewReader(shotletFrame(2, 1, pixels)))
	if err != nil {
		t.Fatal(err)
	}
	if got := frame.Bounds(); got != image.Rect(0, 0, 2, 1) {
		t.Fatalf("decoded bounds = %v", got)
	}
	if !bytes.Equal(frame.Pix, pixels) {
		t.Fatalf("decoded pixels = %v, want %v", frame.Pix, pixels)
	}
}

func TestReadShotletFrameRejectsInvalidOutput(t *testing.T) {
	for name, data := range map[string][]byte{
		"empty":         nil,
		"bad magic":     append([]byte("OTHER1\n\n"), shotletFrame(1, 1, make([]byte, 4))[len(resultMagic):]...),
		"empty image":   shotletFrame(0, 1, nil),
		"oversized":     shotletFrame(1<<20, 1<<20, nil),
		"short payload": shotletFrame(1, 1, make([]byte, 3)),
		"extra payload": shotletFrame(1, 1, make([]byte, 5)),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := readFrame(bytes.NewReader(data)); err == nil {
				t.Fatal("invalid helper output was accepted")
			}
		})
	}
}

func shotletFrame(width, height uint32, pixels []byte) []byte {
	frame := binary.LittleEndian.AppendUint32([]byte(resultMagic), width)
	frame = binary.LittleEndian.AppendUint32(frame, height)
	return append(frame, pixels...)
}

func TestHelperVerificationCacheTracksStatAndInvalidates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shotlet-capture.exe")
	if err := os.WriteFile(path, []byte("v1"), 0700); err != nil {
		t.Fatal(err)
	}
	invalidateHelperVerification(path)
	if isHelperVerified(path) {
		t.Fatal("fresh path should not be marked verified")
	}
	markHelperVerified(path)
	if !isHelperVerified(path) {
		t.Fatal("marked path should be cached as verified")
	}
	// Modifying binary size invalidates the cached fingerprint automatically.
	if err := os.WriteFile(path, []byte("v2-updated"), 0700); err != nil {
		t.Fatal(err)
	}
	if isHelperVerified(path) {
		t.Fatal("modified helper binary should not reuse stale verification cache")
	}
	markHelperVerified(path)
	invalidateHelperVerification(path)
	if isHelperVerified(path) {
		t.Fatal("explicit invalidation should clear cached verification")
	}
}

func TestEnsureHelperVerifiedDecouplesFirstCallerCancel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shotlet-capture.exe")
	if err := os.WriteFile(path, []byte("helper-bin"), 0700); err != nil {
		t.Fatal(err)
	}
	invalidateHelperVerification(path)

	started := make(chan struct{})
	release := make(chan struct{})
	origCheck := checkHelperFunc
	checkHelperFunc = func(ctx context.Context, _ string) error {
		close(started)
		select {
		case <-release:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	defer func() { checkHelperFunc = origCheck }()

	ctx1, cancel1 := context.WithCancel(context.Background())
	err1Ch := make(chan error, 1)
	go func() {
		err1Ch <- ensureHelperVerified(ctx1, path)
	}()
	<-started

	err2Ch := make(chan error, 1)
	go func() {
		err2Ch <- ensureHelperVerified(context.Background(), path)
	}()
	time.Sleep(20 * time.Millisecond)

	// Cancel caller 1 while the probe is mid-flight.
	cancel1()
	if err := <-err1Ch; !errors.Is(err, context.Canceled) {
		t.Fatalf("caller 1 err = %v, want context.Canceled", err)
	}

	// Release the shared probe: caller 2 must succeed and cache must be marked verified.
	close(release)
	if err := <-err2Ch; err != nil {
		t.Fatalf("caller 2 failed after caller 1 canceled: %v", err)
	}
	if !isHelperVerified(path) {
		t.Fatal("helper should be marked verified after shared probe succeeded")
	}
}
