package desktop

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"io"
	"os"
	"time"

	"github.com/vivaui/viva/gfx"
)

const (
	maxAnimatedGIFFrames    = 120
	maxAnimatedGIFPixels    = int64(8_000_000)  // ~32 MB max BGRA decoded budget per GIF
	maxAnimatedGIFRawPixels = int64(24_000_000) // pre-decode frame*W*H guard against GIF decompression bombs
	maxCachedAnimatedGIFs   = 16
	minGIFDelay             = 40 * time.Millisecond
	defaultGIFDelay         = 100 * time.Millisecond
)

type animatedBitmapFrame struct {
	bitmap gfx.Bitmap
	delay  time.Duration
}

type animatedBitmap struct {
	frames []animatedBitmapFrame
	total  time.Duration
}

func (a animatedBitmap) frameAt(now time.Time) (gfx.Bitmap, time.Duration) {
	if len(a.frames) == 0 {
		return gfx.Bitmap{}, 0
	}
	if len(a.frames) == 1 || a.total <= 0 {
		return a.frames[0].bitmap, 0
	}
	pos := time.Duration(now.UnixNano() % int64(a.total))
	if pos < 0 {
		pos += a.total
	}
	var elapsed time.Duration
	for _, f := range a.frames {
		next := elapsed + f.delay
		if pos < next {
			rem := next - pos
			if rem < 16*time.Millisecond {
				rem = 16 * time.Millisecond
			}
			return f.bitmap, rem
		}
		elapsed = next
	}
	return a.frames[0].bitmap, a.frames[0].delay
}

func hasGIFHeader(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var hdr [6]byte
	n, _ := io.ReadFull(f, hdr[:])
	if n < 6 {
		return false
	}
	return bytes.Equal(hdr[:], []byte("GIF87a")) || bytes.Equal(hdr[:], []byte("GIF89a"))
}

// countGIFFramesBounded scans GIF binary block headers up to maxCount+1 frames
// without decoding pixel data, preventing OOM in gif.DecodeAll on crafted GIFs.
func countGIFFramesBounded(data []byte, maxCount int) int {
	if len(data) < 13 || (!bytes.HasPrefix(data, []byte("GIF87a")) && !bytes.HasPrefix(data, []byte("GIF89a"))) {
		return 0
	}
	pos := 13
	if packed := data[10]; packed&0x80 != 0 {
		pos += 3 * (1 << ((packed & 0x07) + 1))
	}
	frames := 0
	for pos < len(data) {
		switch data[pos] {
		case 0x3B:
			return frames
		case 0x2C:
			frames++
			if frames > maxCount {
				return frames
			}
			if pos+10 > len(data) {
				return frames
			}
			packed := data[pos+9]
			pos += 10
			if packed&0x80 != 0 {
				pos += 3 * (1 << ((packed & 0x07) + 1))
			}
			if pos >= len(data) {
				return frames
			}
			pos++ // LZW minimum code size
			pos = skipGIFSubBlocksDesktop(data, pos)
		case 0x21:
			if pos+2 > len(data) {
				return frames
			}
			pos += 2
			pos = skipGIFSubBlocksDesktop(data, pos)
		default:
			return frames
		}
	}
	return frames
}

func skipGIFSubBlocksDesktop(data []byte, pos int) int {
	for pos < len(data) {
		n := int(data[pos])
		pos++
		if n == 0 {
			return pos
		}
		if pos+n > len(data) {
			return len(data)
		}
		pos += n
	}
	return len(data)
}

func decodeAnimatedGIFChecked(path string, limit int) ([]animatedBitmapFrame, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("无法读取图片，请检查文件是否存在或有读取权限。")
	}
	defer f.Close()
	info, err := f.Stat()
	maxBytes := maxImageFileBytes
	if limit <= 192 {
		maxBytes = 8 << 20
	}
	if err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("无法读取图片，请检查文件是否存在或有读取权限。")
	}
	if info.Size() > maxBytes {
		return nil, errors.New("图片文件太大，请选择不超过 32 MB 的图片。")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || int64(len(raw)) > maxBytes {
		return nil, errors.New("图片文件太大，请选择不超过 32 MB 的图片。")
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || format != "gif" {
		return nil, errors.New("图片已损坏或无法解码，请选择其他图片。")
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxImageDimension || cfg.Height > maxImageDimension ||
		int64(cfg.Width)*int64(cfg.Height) > 8_000_000 {
		return nil, errors.New("图片尺寸太大：最长边不超过 8192 像素，总像素不超过 1600 万（GIF 为 800 万）。")
	}
	rawFrames := countGIFFramesBounded(raw, maxAnimatedGIFFrames)
	if rawFrames <= 1 {
		return nil, nil // Single-frame GIF: caller uses standard static decode.
	}
	// Guard against GIF bombs before gif.DecodeAll allocates every paletted frame.
	if rawFrames > maxAnimatedGIFFrames || int64(cfg.Width)*int64(cfg.Height)*int64(rawFrames) > maxAnimatedGIFRawPixels {
		return nil, nil // Too many raw pixels to decode all frames safely; fall back to static first frame.
	}
	g, err := gif.DecodeAll(bytes.NewReader(raw))
	if err != nil || len(g.Image) == 0 {
		return nil, errors.New("图片已损坏或无法解码，请选择其他图片。")
	}
	if len(g.Image) == 1 {
		return nil, nil
	}

	canvasW, canvasH := g.Config.Width, g.Config.Height
	if canvasW <= 0 || canvasH <= 0 {
		b := g.Image[0].Bounds()
		canvasW, canvasH = b.Dx(), b.Dy()
	}
	if canvasW <= 0 || canvasH <= 0 {
		return nil, errors.New("图片已损坏或无法解码，请选择其他图片。")
	}

	outW, outH := canvasW, canvasH
	animLimit := limit
	if animLimit > 512 {
		animLimit = 512
	}
	if animLimit > 0 && (outW > animLimit || outH > animLimit) {
		scale := min(float64(animLimit)/float64(outW), float64(animLimit)/float64(outH))
		outW = max(1, int(float64(outW)*scale))
		outH = max(1, int(float64(outH)*scale))
	}

	frameCount := min(len(g.Image), maxAnimatedGIFFrames)
	if int64(outW)*int64(outH)*int64(frameCount) > maxAnimatedGIFPixels {
		allowed := int(maxAnimatedGIFPixels / max(int64(1), int64(outW)*int64(outH)))
		if allowed < 2 {
			return nil, nil
		}
		frameCount = min(frameCount, allowed)
	}

	canvasRect := image.Rect(0, 0, canvasW, canvasH)
	composite := image.NewRGBA(canvasRect)
	var previous *image.RGBA
	frames := make([]animatedBitmapFrame, 0, frameCount)

	for i := 0; i < frameCount; i++ {
		src := g.Image[i]
		disposal := byte(gif.DisposalNone)
		if i < len(g.Disposal) {
			disposal = g.Disposal[i]
		}
		if disposal == gif.DisposalPrevious {
			if previous == nil {
				previous = image.NewRGBA(canvasRect)
			}
			copy(previous.Pix, composite.Pix)
		}

		draw.Draw(composite, src.Bounds(), src, src.Bounds().Min, draw.Over)

		bitmap := rgbaToBGRABitmap(composite, outW, outH)
		delay := defaultGIFDelay
		if i < len(g.Delay) {
			rawDelay := time.Duration(g.Delay[i]) * 10 * time.Millisecond
			if rawDelay >= 20*time.Millisecond {
				delay = max(rawDelay, minGIFDelay)
			}
		}
		frames = append(frames, animatedBitmapFrame{bitmap: bitmap, delay: delay})

		switch disposal {
		case gif.DisposalBackground:
			draw.Draw(composite, src.Bounds(), image.NewUniform(color.Transparent), image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			if previous != nil {
				copy(composite.Pix, previous.Pix)
			}
		}
	}
	return frames, nil
}

func rgbaToBGRABitmap(src *image.RGBA, width, height int) gfx.Bitmap {
	bounds := src.Bounds()
	if width == bounds.Dx() && height == bounds.Dy() {
		pix := make([]byte, len(src.Pix))
		copy(pix, src.Pix)
		for i := 0; i < len(pix); i += 4 {
			pix[i], pix[i+2] = pix[i+2], pix[i]
		}
		return gfx.Bitmap{Pix: pix, Width: width, Height: height, Stride: src.Stride}
	}
	pix := resamplePremultipliedBGRA(src, width, height)
	return gfx.Bitmap{Pix: pix, Width: width, Height: height, Stride: width * 4}
}
