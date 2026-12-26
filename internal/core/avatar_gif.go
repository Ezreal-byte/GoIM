package core

import (
	"bytes"
	"errors"
	"goim/internal/domain"
	"image"
	"image/color"
	"image/color/palette"
	"image/draw"
	"image/gif"
	"math"
	"strings"
)

const (
	avatarGIFMaxWireBytes   = (1 << 20) - 4096 // keep safely beneath 1 MiB envelope limit
	avatarGIFMaxFrames      = 60
	avatarGIFLocalMaxFrames = 240
	avatarGIFRemoteMaxSide  = 256
	avatarGIFMaxRawPixels   = 48_000_000
	avatarGIFRemotePixels   = 8_000_000
)

var avatarGIFTargetSizes = [...]int{192, 160, 128, 96}

// avatarGIFTransparentPalette keeps black (index 0), white (index 255), and
// places color.Transparent at index 1 so transparent GIF avatars never render
// with solid black backgrounds or delta-frame palette corruption.
var avatarGIFTransparentPalette = func() color.Palette {
	p := make(color.Palette, len(palette.Plan9))
	copy(p, palette.Plan9)
	p[1] = color.Transparent
	return p
}()

func hasGIFSignature(data []byte) bool {
	return len(data) >= 6 && (bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")))
}

// countGIFAvatarFramesBounded scans GIF binary block headers up to maxCount+1
// without allocating decoded pixel frames.
func countGIFAvatarFramesBounded(data []byte, maxCount int) int {
	if len(data) < 13 || !hasGIFSignature(data) {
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
			pos = skipGIFAvatarSubBlocks(data, pos)
		case 0x21:
			if pos+2 > len(data) {
				return frames
			}
			pos += 2
			pos = skipGIFAvatarSubBlocks(data, pos)
		default:
			pos++
		}
	}
	return frames
}

func skipGIFAvatarSubBlocks(data []byte, pos int) int {
	for pos < len(data) {
		size := int(data[pos])
		pos++
		if size == 0 {
			return pos
		}
		if pos+size > len(data) {
			return len(data)
		}
		pos += size
	}
	return len(data)
}

func isAnimatedGIFBytes(data []byte) bool {
	return hasGIFSignature(data) && countGIFAvatarFramesBounded(data, 2) > 1
}

// encodeCroppedAvatarGIF validates, composites, crops, scales, and re-encodes
// a multi-frame GIF into a square animated avatar strictly below 1 MiB.
// When strictRemote is true (untrusted peer avatar over the wire), tighter
// dimension and frame bounds are enforced before gif.DecodeAll to prevent OOM.
// Returns (nil, false, nil) when data is not a multi-frame GIF.
func encodeCroppedAvatarGIF(raw []byte, crop *domain.AvatarCrop, strictRemote bool) ([]byte, bool, error) {
	if !hasGIFSignature(raw) {
		return nil, false, nil
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, false, errors.New("无法读取图片，支持 PNG、JPEG 和 GIF")
	}
	maxSide := 4096
	hardMaxFrames := avatarGIFLocalMaxFrames
	pixelBudget := int64(avatarGIFMaxRawPixels)
	if strictRemote {
		maxSide = avatarGIFRemoteMaxSide
		hardMaxFrames = avatarGIFMaxFrames
		pixelBudget = avatarGIFRemotePixels
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxSide || cfg.Height > maxSide {
		return nil, false, errors.New("图片像素过多，请选择尺寸更小的图片")
	}
	framePixels := int64(cfg.Width) * int64(cfg.Height)
	maxAllowedFrames := int(pixelBudget / max(int64(1), framePixels))
	if maxAllowedFrames > hardMaxFrames {
		maxAllowedFrames = hardMaxFrames
	}
	if maxAllowedFrames < 2 {
		return nil, false, errors.New("动态头像像素过多，请选择尺寸更小的 GIF")
	}
	rawFrames := countGIFAvatarFramesBounded(raw, maxAllowedFrames+1)
	if rawFrames <= 1 {
		return nil, false, nil
	}
	if rawFrames > maxAllowedFrames {
		return nil, false, errors.New("动态头像帧数或尺寸过大，请选择更小的 GIF")
	}

	decoded, err := gif.DecodeAll(bytes.NewReader(raw))
	if err != nil || len(decoded.Image) == 0 {
		return nil, false, errors.New("GIF 动图已损坏或无法解码")
	}
	if len(decoded.Image) <= 1 {
		return nil, false, nil
	}

	canvasW, canvasH := decoded.Config.Width, decoded.Config.Height
	if canvasW <= 0 || canvasH <= 0 {
		b := decoded.Image[0].Bounds()
		canvasW, canvasH = b.Dx(), b.Dy()
	}
	if canvasW <= 0 || canvasH <= 0 || canvasW > maxSide || canvasH > maxSide {
		return nil, false, errors.New("GIF 动图尺寸无效")
	}

	// Subsample during compositing so at most avatarGIFMaxFrames RGBA snapshots
	// ever live in memory at once while preserving accurate delta compositing.
	stride := 1
	if len(decoded.Image) > avatarGIFMaxFrames {
		stride = (len(decoded.Image) + avatarGIFMaxFrames - 1) / avatarGIFMaxFrames
	}
	canvasRect := image.Rect(0, 0, canvasW, canvasH)
	composite := image.NewRGBA(canvasRect)
	var previous *image.RGBA
	type compFrame struct {
		rgba  *image.RGBA
		delay int
	}
	frames := make([]compFrame, 0, min(len(decoded.Image), avatarGIFMaxFrames))
	for i, src := range decoded.Image {
		disposal := byte(gif.DisposalNone)
		if i < len(decoded.Disposal) {
			disposal = decoded.Disposal[i]
		}
		if disposal == gif.DisposalPrevious {
			if previous == nil {
				previous = image.NewRGBA(canvasRect)
			}
			copy(previous.Pix, composite.Pix)
		}
		draw.Draw(composite, src.Bounds(), src, src.Bounds().Min, draw.Over)
		delay := 10
		if i < len(decoded.Delay) && decoded.Delay[i] > 0 {
			delay = decoded.Delay[i]
		}
		if delay < 2 {
			delay = 2
		}
		if i%stride == 0 {
			snap := image.NewRGBA(canvasRect)
			copy(snap.Pix, composite.Pix)
			frames = append(frames, compFrame{rgba: snap, delay: delay})
		} else if len(frames) > 0 {
			frames[len(frames)-1].delay += delay
		}

		switch disposal {
		case gif.DisposalBackground:
			draw.Draw(composite, src.Bounds(), image.Transparent, image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			if previous != nil {
				copy(composite.Pix, previous.Pix)
			}
		}
	}
	if len(frames) <= 1 {
		return nil, false, nil
	}

	// Determine square crop region in source pixels.
	cropX, cropY, cropW, cropH := resolveGIFAvatarCrop(canvasW, canvasH, crop)

	// Try target sizes from 192 down to 96; if still above 1 MiB, thin frames by 2x.
	for thin := 1; thin <= 2; thin++ {
		subset := frames
		if thin > 1 && len(frames) >= 4 {
			subset = make([]compFrame, 0, (len(frames)+1)/2)
			for i := 0; i < len(frames); i += 2 {
				f := frames[i]
				if i+1 < len(frames) {
					f.delay += frames[i+1].delay
				}
				subset = append(subset, f)
			}
		}
		for _, targetSize := range avatarGIFTargetSizes {
			out := &gif.GIF{
				Image:     make([]*image.Paletted, len(subset)),
				Delay:     make([]int, len(subset)),
				Disposal:  make([]byte, len(subset)),
				LoopCount: 0,
				Config:    image.Config{Width: targetSize, Height: targetSize},
			}
			for i, f := range subset {
				scaled, hasAlpha := cropScaleRGBA(f.rgba, cropX, cropY, cropW, cropH, targetSize)
				pal := color.Palette(palette.Plan9)
				if hasAlpha {
					pal = avatarGIFTransparentPalette
				}
				palImg := image.NewPaletted(image.Rect(0, 0, targetSize, targetSize), pal)
				draw.FloydSteinberg.Draw(palImg, palImg.Bounds(), scaled, image.Point{})
				if hasAlpha {
					// Preserve crisp transparent pixels where alpha was thresholded to 0.
					for y := 0; y < targetSize; y++ {
						row := y * scaled.Stride
						pRow := y * palImg.Stride
						for x := 0; x < targetSize; x++ {
							if scaled.Pix[row+x*4+3] == 0 {
								palImg.Pix[pRow+x] = 1 // index of color.Transparent
							}
						}
					}
				}
				out.Image[i] = palImg
				out.Delay[i] = f.delay
				out.Disposal[i] = gif.DisposalBackground
			}
			var buf bytes.Buffer
			if err := gif.EncodeAll(&buf, out); err != nil {
				return nil, true, err
			}
			if buf.Len() <= avatarGIFMaxWireBytes {
				return buf.Bytes(), true, nil
			}
		}
	}
	return nil, true, errors.New("动态头像体积超过 1 MB，请选择帧数更少或尺寸更小的 GIF")
}

func resolveGIFAvatarCrop(w, h int, crop *domain.AvatarCrop) (x, y, cw, ch float64) {
	if crop != nil && crop.W > 0 && crop.H > 0 {
		x = max(0, min(float64(w), crop.X*float64(w)))
		y = max(0, min(float64(h), crop.Y*float64(h)))
		cw = max(1, min(float64(w)-x, crop.W*float64(w)))
		ch = max(1, min(float64(h)-y, crop.H*float64(h)))
		return x, y, cw, ch
	}
	edge := float64(min(w, h))
	return (float64(w) - edge) / 2, (float64(h) - edge) / 2, edge, edge
}

// cropScaleRGBA area-averages the crop region into a square RGBA image,
// thresholding alpha cleanly for GIF encoding and reporting whether any pixel
// is transparent.
func cropScaleRGBA(src *image.RGBA, left, top, width, height float64, size int) (*image.RGBA, bool) {
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	hasTransparent := false
	for dy := 0; dy < size; dy++ {
		sy0 := top + float64(dy)*height/float64(size)
		sy1 := top + float64(dy+1)*height/float64(size)
		iy0 := max(0, min(srcH-1, int(math.Floor(sy0))))
		iy1 := max(iy0+1, min(srcH, int(math.Ceil(sy1))))
		for dx := 0; dx < size; dx++ {
			sx0 := left + float64(dx)*width/float64(size)
			sx1 := left + float64(dx+1)*width/float64(size)
			ix0 := max(0, min(srcW-1, int(math.Floor(sx0))))
			ix1 := max(ix0+1, min(srcW, int(math.Ceil(sx1))))
			var sr, sg, sb, sa, count uint64
			for y := iy0; y < iy1; y++ {
				row := y * src.Stride
				for x := ix0; x < ix1; x++ {
					off := row + x*4
					sr += uint64(src.Pix[off])
					sg += uint64(src.Pix[off+1])
					sb += uint64(src.Pix[off+2])
					sa += uint64(src.Pix[off+3])
					count++
				}
			}
			if count > 0 {
				avgA := sa / count
				off := dy*dst.Stride + dx*4
				if avgA < 128 {
					hasTransparent = true
					dst.Pix[off] = 0
					dst.Pix[off+1] = 0
					dst.Pix[off+2] = 0
					dst.Pix[off+3] = 0
				} else {
					// Un-premultiply RGB so semi-transparent edges do not darken.
					r := min(uint64(255), (sr*255+sa/2)/sa)
					g := min(uint64(255), (sg*255+sa/2)/sa)
					bl := min(uint64(255), (sb*255+sa/2)/sa)
					dst.Pix[off] = uint8(r)
					dst.Pix[off+1] = uint8(g)
					dst.Pix[off+2] = uint8(bl)
					dst.Pix[off+3] = 255
				}
			}
		}
	}
	return dst, hasTransparent
}

// neiwangtongStaticAvatarBytes returns static PNG bytes for Neiwangtong profile
// sync even when the local user's avatar is an animated GIF.
func neiwangtongStaticAvatarBytes(path string) []byte {
	if strings.TrimSpace(path) == "" {
		return nil
	}
	raw, err := readAvatar(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	if !hasGIFSignature(raw) {
		if len(raw) <= 1<<20 {
			return raw
		}
		return nil
	}
	img, err := decodePersonalImage(bytes.NewReader(raw), 512*512)
	if err != nil {
		return nil
	}
	pngBytes, err := avatarPNG(img)
	if err != nil || len(pngBytes) > 1<<20 {
		return nil
	}
	return pngBytes
}
