package core

import (
	"bytes"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"

	"golang.org/x/image/riff"
	"golang.org/x/image/vp8"
	"golang.org/x/image/vp8l"
	_ "golang.org/x/image/webp"

	"goim/internal/domain"
)

const maxInlineImageBytes = 24 << 20

var (
	webpFourCCWEBP = riff.FourCC{'W', 'E', 'B', 'P'}
	webpFourCCVP8  = riff.FourCC{'V', 'P', '8', ' '}
	webpFourCCVP8L = riff.FourCC{'V', 'P', '8', 'L'}
	webpFourCCVP8X = riff.FourCC{'V', 'P', '8', 'X'}
	webpFourCCANIM = riff.FourCC{'A', 'N', 'I', 'M'}
	webpFourCCANMF = riff.FourCC{'A', 'N', 'M', 'F'}
)

func imageSuffix(mediaType string) string {
	switch mediaType {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	default:
		return ""
	}
}

func validInlineImage(file domain.File) bool {
	return file.Size > 0 && file.Size <= maxInlineImageBytes && imageSuffix(file.MIME) != ""
}

// Only actual images with bounded dimensions can take the automatic path.
// Unsupported or oversized content goes through ordinary file confirmation.
func inlineImageType(path string, size int64) string {
	if size <= 0 || size > maxInlineImageBytes {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	return inspectInlineImage(io.LimitReader(f, size))
}

func inspectInlineImage(data io.Reader) string {
	var head [12]byte
	n, err := io.ReadFull(data, head[:])
	if err != nil && err != io.ErrUnexpectedEOF {
		return ""
	}
	stream := io.MultiReader(bytes.NewReader(head[:n]), data)
	if n == 12 && string(head[0:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		if inspectStaticWebP(stream) {
			return "image/webp"
		}
		return ""
	}
	config, format, err := image.DecodeConfig(stream)
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 8192 || config.Height > 8192 {
		return ""
	}
	maxPixels := int64(16_000_000)
	// Allow full 4K PNG screenshots without making them ordinary file offers.
	if format == "gif" {
		maxPixels = 8_000_000
	}
	if int64(config.Width)*int64(config.Height) > maxPixels || imageSuffix("image/"+format) == "" {
		return ""
	}
	return "image/" + format
}

// inspectStaticWebP ensures a WebP stream is a bounded static image (VP8 or VP8L)
// decodable by golang.org/x/image/webp, rejecting animated VP8X/ANIM WebP files
// so they cleanly fall back to ordinary downloadable files.
func inspectStaticWebP(r io.Reader) bool {
	formType, rr, err := riff.NewReader(r)
	if err != nil || formType != webpFourCCWEBP {
		return false
	}
	var (
		seenVP8X bool
		vp8xW    int
		vp8xH    int
		buf      [10]byte
	)
	validBounds := func(w, h int) bool {
		return w >= 1 && h >= 1 && w <= 8192 && h <= 8192 && int64(w)*int64(h) <= 16_000_000
	}
	for {
		chunkID, chunkLen, chunkData, err := rr.Next()
		if err != nil {
			return false
		}
		switch chunkID {
		case webpFourCCVP8X:
			if seenVP8X || chunkLen != 10 {
				return false
			}
			if _, err := io.ReadFull(chunkData, buf[:10]); err != nil {
				return false
			}
			// Reject animated WebP (animation flag bit 1).
			if buf[0]&0x02 != 0 {
				return false
			}
			vp8xW = 1 + (int(buf[4]) | int(buf[5])<<8 | int(buf[6])<<16)
			vp8xH = 1 + (int(buf[7]) | int(buf[8])<<8 | int(buf[9])<<16)
			if !validBounds(vp8xW, vp8xH) {
				return false
			}
			seenVP8X = true
		case webpFourCCANIM, webpFourCCANMF:
			return false
		case webpFourCCVP8:
			if int32(chunkLen) < 0 {
				return false
			}
			d := vp8.NewDecoder()
			d.Init(chunkData, int(chunkLen))
			fh, err := d.DecodeFrameHeader()
			if err != nil || !validBounds(fh.Width, fh.Height) {
				return false
			}
			if seenVP8X && (fh.Width != vp8xW || fh.Height != vp8xH) {
				return false
			}
			return true
		case webpFourCCVP8L:
			cfg, err := vp8l.DecodeConfig(chunkData)
			if err != nil || !validBounds(cfg.Width, cfg.Height) {
				return false
			}
			if seenVP8X && (cfg.Width != vp8xW || cfg.Height != vp8xH) {
				return false
			}
			return true
		}
	}
}

func attachmentPreview(file domain.File) string {
	if file.Folder {
		return "[文件夹] " + file.Name
	}
	if file.InlineImage {
		return "[图片]"
	}
	return "[文件] " + file.Name
}
