package desktop

import (
	"bytes"
	"image"
	"image/png"
	"time"

	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
	"goim/internal/i18n"
)

// Keep a single full-size preview, only for the current detached image. Chat
// rows retain their small thumbnails. The keyed worker coalesces fast navigation
// and rotations, and stale results cannot replace the current image.
func (u *UI) queueViewerOriginal() {
	if u.presentViewer == nil || u.media == nil {
		return
	}
	state := &u.surface.viewer
	if !state.open || u.viewerFile().Video() {
		return
	}
	path := u.viewerPath()
	if state.originalPath == path && state.originalTurn == state.rotation {
		return
	}
	state.originalPath, state.originalTurn = path, state.rotation
	state.original = gfx.Bitmap{}
	state.originalAnim = animatedBitmap{}
	u.mediaImageGen++
	state.originalGen = u.mediaImageGen
	if path != "" {
		u.media.submitOne(mediaJob{
			key: mediaJobKey{kind: mediaJobViewerImage}, kind: mediaJobViewerImage,
			path: path, generation: state.originalGen, imageLimit: maxImageDimension, imageRotation: state.rotation,
		})
	}
}

func (u *UI) applyViewerOriginal(result mediaImageResult) {
	if result.generation == 0 {
		return
	}
	state := &u.surface.viewer
	if !state.open || result.generation != state.originalGen || result.path != state.originalPath || !result.decoded {
		return
	}
	if len(result.frames) > 1 {
		frames := make([]animatedBitmapFrame, len(result.frames))
		var total time.Duration
		for i, f := range result.frames {
			u.nextImageID++
			bm := f.bitmap
			bm.ID, bm.Version = u.nextImageID, 1
			frames[i] = animatedBitmapFrame{bitmap: bm, delay: f.delay}
			total += f.delay
		}
		state.originalAnim = animatedBitmap{frames: frames, total: total}
		state.original = frames[0].bitmap
	} else {
		u.nextImageID++
		result.bitmap.ID, result.bitmap.Version = u.nextImageID, 1
		state.original = result.bitmap
		state.originalAnim = animatedBitmap{}
	}
	if u.wakeViewer != nil {
		u.wakeViewer()
	}
}

// The decoded bitmap is immutable, so copying captures the full image and its
// current rotation even if the user navigates before PNG encoding finishes.
func (u *UI) copyViewerToClipboard(bitmap gfx.Bitmap) {
	if !u.viewerCopying.CompareAndSwap(false, true) {
		return
	}
	wake := u.wakeViewer
	go func() {
		defer func() {
			u.viewerCopying.Store(false)
			if wake != nil {
				wake()
			}
		}()
		img := image.NewRGBA(image.Rect(0, 0, bitmap.Width, bitmap.Height))
		for y := 0; y < bitmap.Height; y++ {
			row := bitmap.Pix[y*bitmap.Stride:][:bitmap.Width*4]
			dst := img.Pix[y*img.Stride:]
			for i := 0; i < len(row); i += 4 {
				dst[i], dst[i+1], dst[i+2], dst[i+3] = row[i+2], row[i+1], row[i], row[i+3]
			}
		}
		var encoded bytes.Buffer
		err := png.Encode(&encoded, img)
		if err == nil {
			err = u.writeClipboardPNG("", encoded.Bytes())
		}
		if err != nil {
			u.backend.Submit(domain.Command{Kind: domain.ReportError, Text: i18n.T("复制失败：") + err.Error()})
		}
	}()
}
