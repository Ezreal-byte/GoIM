// Package shotlet runs the pinned Shotlet capture helper outside GoIM's UI process.
package shotlet

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

type helperFingerprint struct {
	size    int64
	modTime int64
}

type verifyCall struct {
	done chan struct{}
	err  error
}

var (
	verifiedMu      sync.Mutex
	verifiedHelpers = make(map[string]helperFingerprint)
	verifyInflight  = make(map[string]*verifyCall)
)

func helperStatFingerprint(path string) (string, helperFingerprint, bool) {
	clean := filepath.Clean(path)
	info, err := os.Stat(clean)
	if err != nil || !info.Mode().IsRegular() {
		return clean, helperFingerprint{}, false
	}
	return clean, helperFingerprint{
		size:    info.Size(),
		modTime: info.ModTime().UnixNano(),
	}, true
}

func isHelperVerified(path string) bool {
	clean, fp, ok := helperStatFingerprint(path)
	if !ok {
		return false
	}
	verifiedMu.Lock()
	cached, exists := verifiedHelpers[clean]
	verifiedMu.Unlock()
	return exists && cached == fp
}

func markHelperVerified(path string) {
	clean, fp, ok := helperStatFingerprint(path)
	if !ok {
		return
	}
	verifiedMu.Lock()
	verifiedHelpers[clean] = fp
	verifiedMu.Unlock()
}

func invalidateHelperVerification(path string) {
	clean := filepath.Clean(path)
	verifiedMu.Lock()
	delete(verifiedHelpers, clean)
	verifiedMu.Unlock()
}

// Warmup verifies the Shotlet helper in advance so the first user-triggered
// screenshot does not pay the extra --self-test process startup latency.
func Warmup(ctx context.Context, path string) {
	if strings.TrimSpace(path) == "" {
		return
	}
	_ = ensureHelperVerified(ctx, path)
}

var checkHelperFunc = checkHelper

func ensureHelperVerified(ctx context.Context, path string) error {
	clean, beforeFP, beforeOK := helperStatFingerprint(path)
	verifiedMu.Lock()
	if beforeOK {
		if cached, exists := verifiedHelpers[clean]; exists && cached == beforeFP {
			verifiedMu.Unlock()
			return nil
		}
	}
	call, exists := verifyInflight[clean]
	if !exists {
		call = &verifyCall{done: make(chan struct{})}
		verifyInflight[clean] = call
		go func() {
			// Decouple the shared probe from the first caller's cancellation so
			// other concurrent waiters are not aborted if caller 1 cancels.
			probeErr := checkHelperFunc(context.Background(), path)
			verifiedMu.Lock()
			if probeErr == nil && beforeOK {
				if _, afterFP, afterOK := helperStatFingerprint(path); afterOK && afterFP == beforeFP {
					verifiedHelpers[clean] = afterFP
				}
			}
			call.err = probeErr
			close(call.done)
			delete(verifyInflight, clean)
			verifiedMu.Unlock()
		}()
	}
	verifiedMu.Unlock()

	select {
	case <-call.done:
		return call.err
	case <-ctx.Done():
		return ctx.Err()
	}
}

const (
	resultMagic = "ZMSHOT1\n"
	maxPixels   = 67_108_864 // SHOTLET_CAPTURE_MAX_PIXELS in shotlet/capture.h
)

var ErrScreenRecordingPermission = errors.New("Shotlet needs macOS screen recording permission")

// ErrUnavailable is returned before capture when the installed helper cannot
// provide its protocol. Capture errors and a user's cancellation are distinct.
var ErrUnavailable = errors.New("Shotlet capture helper is unavailable")

// HelperPath is relative to the installed GoIM executable, including inside its app bundle.
func HelperPath(goExecutable string) string {
	return helperPath(goExecutable, runtime.GOOS)
}

func helperPath(goExecutable, platform string) string {
	dir := filepath.Dir(goExecutable)
	switch platform {
	case "windows":
		return filepath.Join(dir, "shotlet", "shotlet-capture.exe")
	case "darwin":
		return filepath.Join(dir, "..", "Helpers", "ShotletCapture.app", "Contents", "MacOS", "ShotletCapture")
	case "linux":
		// Tarballs keep GoIM at their root; DEBs install it in /usr/bin.
		portable := filepath.Join(dir, "lib", "goim", "shotlet", "shotlet-capture")
		if info, err := os.Stat(portable); err == nil && info.Mode().IsRegular() {
			return portable // The extraction directory itself may be named bin.
		}
		if filepath.Base(dir) == "bin" {
			dir = filepath.Dir(dir)
		}
		return filepath.Join(dir, "lib", "goim", "shotlet", "shotlet-capture")
	default:
		return ""
	}
}

// Capture returns nil without an error when the user cancels or completes an
// action that Shotlet handles itself, such as saving or pinning.
func Capture(ctx context.Context, path, language, theme string) (*image.NRGBA, error) {
	wasCached := isHelperVerified(path)
	if !wasCached {
		if err := ensureHelperVerified(ctx, path); err != nil {
			return nil, err
		}
	}
	args := []string{"--language", language, "--theme", theme}
	if runtime.GOOS == "darwin" {
		if err := authorizeScreenRecording(ctx, path); err != nil {
			return nil, err
		}
		args = append(args, "--screen-recording", "1")
	}
	// An explicit SHOTLET_RENDERER is the user's choice; otherwise GoIM's own
	// software mode means this desktop's GPU driver is unusable for Shotlet too.
	chooseRenderer := runtime.GOOS == "linux" && os.Getenv("SHOTLET_RENDERER") == ""
	software := chooseRenderer && os.Getenv("VIVA_SOFTWARE_RENDERING") == "1"
	result, err := captureFrame(ctx, path, software, args...)
	// A broken driver can crash Shotlet's Vulkan setup before its own CPU
	// fallback runs (issue #26). Retry once on the CPU renderer.
	if chooseRenderer && !software && crashed(err) {
		gpuErr := err
		result, err = captureFrame(ctx, path, true, args...)
		if err != nil && !isExitCode(err, 2, 3, 4) {
			err = errors.Join(err, fmt.Errorf("GPU renderer: %w", gpuErr))
		}
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		switch exit.ExitCode() {
		case 2, 4: // SHOTLET_CAPTURE_CANCELLED, SHOTLET_CAPTURE_ACTION_DONE
			return nil, nil
		case 3: // SHOTLET_CAPTURE_PERMISSION_REQUIRED
			return nil, ErrScreenRecordingPermission
		}
	}
	if err != nil {
		invalidateHelperVerification(path)
		if wasCached && ctx.Err() == nil {
			if probeErr := checkHelper(ctx, path); probeErr != nil {
				return nil, probeErr
			}
		}
	}
	return result, err
}

// SelfTest verifies the actual packaged executable and wire format with a
// synthetic pixel. It never starts a desktop capture or requests permission.
func SelfTest(path string) error {
	return checkHelper(context.Background(), path)
}

func checkHelper(ctx context.Context, path string) error {
	probe, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result, err := captureFrame(probe, path, false, "--self-test")
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// Do not use another executable to bypass an execution policy refusal.
	if errors.Is(err, os.ErrPermission) {
		return err
	}
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	if result.Bounds() != image.Rect(0, 0, 1, 1) || result.NRGBAAt(0, 0) != (color.NRGBA{R: 255, A: 255}) {
		return fmt.Errorf("%w: unexpected self-test image", ErrUnavailable)
	}
	return nil
}

func authorizeScreenRecording(ctx context.Context, path string) error {
	check, cancel := context.WithTimeout(ctx, 5*time.Second)
	granted, err := screenRecordingPermission(check, path, "--permissions")
	cancel()
	if err != nil || granted {
		return err
	}
	// Capture is initiated by the user. Run the request using the same signed
	// helper as the permission check and the real capture.
	granted, err = screenRecordingPermission(ctx, path, "--request-permission", "screen")
	if err == nil && !granted {
		return ErrScreenRecordingPermission
	}
	return err
}

func screenRecordingPermission(ctx context.Context, path string, args ...string) (bool, error) {
	output, err := helperCommand(ctx, path, args...).Output()
	if err != nil {
		if ctx.Err() != nil {
			return false, ctx.Err()
		}
		return false, fmt.Errorf("Shotlet permission check: %w", err)
	}
	var status struct {
		Version         int   `json:"version"`
		ScreenRecording *bool `json:"screen_recording"`
	}
	if json.Unmarshal(output, &status) != nil || status.Version != 1 || status.ScreenRecording == nil {
		return false, errors.New("invalid Shotlet permission response")
	}
	return *status.ScreenRecording, nil
}

func helperCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	command := exec.CommandContext(ctx, path, args...)
	hideConsole(command)
	return command
}

// crashed reports a helper that died of a fault signal, such as a driver
// segfault. SIGTERM, SIGKILL (including the OOM killer) and other signals
// mean the helper was stopped on purpose, so they never trigger a retry.
func crashed(err error) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	status, ok := exit.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() {
		return false
	}
	switch status.Signal() {
	case syscall.SIGSEGV, syscall.SIGBUS, syscall.SIGILL, syscall.SIGABRT, syscall.SIGFPE:
		return true
	}
	return false
}

func isExitCode(err error, codes ...int) bool {
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		return false
	}
	for _, code := range codes {
		if exit.ExitCode() == code {
			return true
		}
	}
	return false
}

func captureFrame(ctx context.Context, path string, software bool, args ...string) (*image.NRGBA, error) {
	command := helperCommand(ctx, path, args...)
	if software {
		command.Env = append(os.Environ(), "SHOTLET_RENDERER=software")
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		return nil, err
	}
	defer stdout.Close()
	var stderr diagnostic
	command.Stderr = &stderr
	if err := command.Start(); err != nil {
		return nil, err
	}
	result, readErr := readFrame(stdout)
	// Closing also unblocks the producer if a malformed frame was rejected.
	_ = stdout.Close()
	waitErr := command.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if waitErr != nil {
		if detail := strings.TrimSpace(string(stderr.data[:stderr.used])); detail != "" {
			return nil, fmt.Errorf("Shotlet: %s (%w)", detail, waitErr)
		}
		return nil, fmt.Errorf("Shotlet: %w", waitErr)
	}
	return result, readErr
}

type diagnostic struct {
	data [4096]byte
	used int
}

func (d *diagnostic) Write(p []byte) (int, error) {
	d.used += copy(d.data[d.used:], p)
	return len(p), nil
}

func readFrame(reader io.Reader) (*image.NRGBA, error) {
	var header [len(resultMagic) + 8]byte
	if _, err := io.ReadFull(reader, header[:]); err != nil {
		return nil, fmt.Errorf("read Shotlet header: %w", err)
	}
	if string(header[:len(resultMagic)]) != resultMagic {
		return nil, errors.New("invalid Shotlet result header")
	}
	width := binary.LittleEndian.Uint32(header[len(resultMagic):])
	height := binary.LittleEndian.Uint32(header[len(resultMagic)+4:])
	if width == 0 || height == 0 || uint64(width)*uint64(height) > maxPixels {
		return nil, fmt.Errorf("invalid Shotlet image dimensions %dx%d", width, height)
	}
	result := image.NewNRGBA(image.Rect(0, 0, int(width), int(height)))
	if _, err := io.ReadFull(reader, result.Pix); err != nil {
		return nil, fmt.Errorf("read Shotlet pixels: %w", err)
	}
	var extra [1]byte
	if _, err := io.ReadFull(reader, extra[:]); err != io.EOF {
		return nil, errors.New("unexpected data after Shotlet image")
	}
	return result, nil
}
