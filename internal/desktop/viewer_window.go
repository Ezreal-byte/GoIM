package desktop

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func (r *desktopRuntime) syncViewer() {
	u := r.ui
	if u.lockVisible() {
		u.closeImageViewer()
		return
	}
	if !r.viewerPending {
		if r.viewerWindow != nil {
			r.viewerWake.Invalidate()
		}
		return
	}
	r.viewerPending = false
	if r.viewerWindow != nil {
		u.surface.viewer.pinned = r.viewerWindow.AlwaysOnTop()
		u.surface.viewer.fullscreen = r.viewerWindow.Fullscreen()
		r.viewerWindow.Show()
		r.viewerWake.Invalidate()
		return
	}
	var window *app.Window
	var canvas gfx.Canvas
	config := u.imageViewerConfig()
	u.viewerVideoPage.SetInvalidator(&r.viewerWake)
	config.Invalidator = &r.viewerWake
	config.OnWake = r.saveViewerOriginal
	config.OnClosed = func() {
		if r.viewerWindow == window {
			r.viewerWindow = nil
			r.viewerSavePath = ""
			u.closeImageViewer()
		}
	}
	r.geometry.remember("image", &config)
	var err error
	window, err = r.application.OpenWindow(config, &canvas)
	if err != nil {
		u.closeImageViewer()
		r.reportViewerError(i18n.T("无法打开图片窗口"), err)
		return
	}
	r.viewerWindow = window
	window.Show()
}

func (r *desktopRuntime) closeViewer() {
	r.viewerPending = false
	r.viewerSavePath = ""
	if window := r.viewerWindow; window != nil {
		r.viewerWindow = nil
		window.Close()
	}
}

func (r *desktopRuntime) pinViewer(enabled bool) bool {
	if r.viewerWindow == nil {
		return false
	}
	if err := r.viewerWindow.SetAlwaysOnTop(enabled); err != nil {
		r.reportViewerError(i18n.T("无法更改图片窗口置顶"), err)
		return false
	}
	return true
}

func (r *desktopRuntime) fullscreenViewer(enabled bool) bool {
	if r.viewerWindow == nil {
		return false
	}
	if err := r.viewerWindow.SetFullscreen(enabled); err != nil {
		r.reportViewerError(i18n.T("无法切换全屏"), err)
		return false
	}
	return true
}

func (r *desktopRuntime) requestSaveViewer(path string) {
	if path == "" || r.viewerSaving || r.viewerSavePath != "" {
		return
	}
	r.viewerSavePath = path
	r.viewerWake.Invalidate()
}

func (r *desktopRuntime) saveViewerOriginal() {
	path := r.viewerSavePath
	r.viewerSavePath = ""
	if path == "" || r.viewerSaving {
		return
	}
	r.viewerSaving = true
	defer func() { r.viewerSaving = false }()
	filename := filepath.Base(path)
	file := r.ui.viewerFile()
	// Use the original filename even when the received file was renamed locally.
	if file.Name != "" && r.ui.viewerPath() == path {
		filename = filepath.Base(file.Name)
	}
	title, problem := "保存原图", "无法保存图片"
	if file.Video() {
		title, problem = "视频另存为", "无法保存视频"
	}
	dest, err := app.SaveFile(app.SaveFileOptions{
		Title: i18n.T(title), SuggestedName: filename, DefaultExtension: strings.TrimPrefix(filepath.Ext(filename), "."),
	})
	if errors.Is(err, app.ErrCanceled) || (err == nil && dest == "") {
		return
	}
	if err != nil {
		r.reportViewerError(i18n.T(problem), errors.New(filePickerProblem(err)))
		return
	}
	go func() {
		if err := copyViewerImage(path, dest); err != nil {
			r.reportViewerError(i18n.T(problem), err)
		}
	}()
}

func (r *desktopRuntime) reportViewerError(label string, err error) {
	r.backend.Submit(domain.Command{Kind: domain.ReportError, Text: label + ": " + err.Error()})
}

func copyViewerImage(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	original, err := input.Stat()
	if err != nil {
		return err
	}
	if existing, err := os.Stat(destination); err == nil {
		if os.SameFile(original, existing) {
			return nil
		}
	}
	output, err := os.CreateTemp(filepath.Dir(destination), ".goim-image-*")
	if err != nil {
		return err
	}
	defer os.Remove(output.Name())
	_, copyErr := io.Copy(output, input)
	mode := original.Mode().Perm() | 0o600
	chmodErr := output.Chmod(mode)
	if err := errors.Join(copyErr, chmodErr, output.Close()); err != nil {
		return err
	}
	return os.Rename(output.Name(), destination)
}
