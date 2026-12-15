package ipmsg

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func testPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 16, 12))
	for i := range img.Pix {
		img.Pix[i] = byte(i)
	}
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func feiqChunk(t *testing.T, total, offset, chunks, no int, data []byte) (feiqImageChunkHeader, []byte) {
	t.Helper()
	raw := fmt.Appendf(nil, "abcd|%d|%d|%d|%d|%d|1|0|0|00000000#\x00", total, offset, chunks, no, len(data))
	h, body, err := parseFeiQImagePayload(append(raw, data...))
	if err != nil {
		t.Fatalf("parse chunk at %d: %v", offset, err)
	}
	return h, body
}

// An offset near MaxInt used to wrap past the range check and panic in copy.
func TestFeiQImageRejectsOverflowingOffset(t *testing.T) {
	raw := []byte("abcd|100|9223372036854775807|1|1|1|1|0|0|00000000#\x00X")
	if _, _, err := parseFeiQImagePayload(raw); err == nil {
		t.Fatal("accepted an offset that overflows offset+chunkLen")
	}
}

// Overlapping offsets must not let one image buffer more than its size.
func TestFeiQImageCapsBufferedBytes(t *testing.T) {
	a := newFeiQImageAssembler()
	data := bytes.Repeat([]byte{1}, 60)
	for off := 0; off < 40; off++ {
		h, body := feiqChunk(t, 100, off, 1000, 1, data)
		_, _, _ = a.add("peer", h, body)
	}
	buf := a.pending["peer:abcd"]
	if buf == nil || buf.buffered > 100 || a.buffered != buf.buffered {
		t.Fatalf("buffered = %+v, pool %d; want at most the 100-byte image size", buf, a.buffered)
	}
	a.mu.Lock()
	a.drop("peer:abcd")
	a.mu.Unlock()
	if a.buffered != 0 {
		t.Fatalf("pool = %d after drop, want 0", a.buffered)
	}
}

// One chunk that claims a large image is not decoded as a zero-filled bitmap.
func TestFeiQImageRequiresEveryByte(t *testing.T) {
	a := newFeiQImageAssembler()
	h, body := feiqChunk(t, 1<<20, 0, 1, 1, bytes.Repeat([]byte{1}, 79))
	if _, ready, err := a.add("peer", h, body); ready || err == nil {
		t.Fatalf("partial image = ready %v, err %v", ready, err)
	}
}

// Chunks that cover the image exactly still reassemble.
func TestFeiQImageReassemblesContiguousChunks(t *testing.T) {
	dib, err := encodeImageToFeiQDIB(testPNG(t))
	if err != nil {
		t.Fatal(err)
	}
	a := newFeiQImageAssembler()
	chunks := (len(dib) + 99) / 100
	var ready bool
	for i := chunks - 1; i >= 0; i-- { // out of order
		end := min((i+1)*100, len(dib))
		h, body := feiqChunk(t, len(dib), i*100, chunks, i+1, dib[i*100:end])
		_, ready, err = a.add("peer", h, body)
	}
	if !ready || err != nil || a.buffered != 0 {
		t.Fatalf("ready %v, err %v, pool %d", ready, err, a.buffered)
	}
}

func TestDecodeWindowsDIBRejectsUnsupportedBitDepthEarly(t *testing.T) {
	dib := make([]byte, 40)
	dib[0] = 40
	dib[4], dib[8] = 16, 16 // 16x16
	dib[12] = 1             // planes = 1
	// bpp = 0 (unsupported)
	if _, err := decodeWindowsDIB(dib); err == nil {
		t.Fatal("accepted unsupported 0-bpp DIB")
	}
}

func TestEncodeImageToFeiQDIBCompositesPremultipliedAlpha(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	src.SetNRGBA(0, 0, color.NRGBA{R: 255, G: 0, B: 0, A: 128})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, src); err != nil {
		t.Fatal(err)
	}
	dib, err := encodeImageToFeiQDIB(encoded.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeWindowsDIB(dib)
	if err != nil {
		t.Fatal(err)
	}
	got := color.NRGBAModel.Convert(decoded.At(0, 0)).(color.NRGBA)
	// 50% red over white should be ~ (255, 127, 127), not double-premultiplied (191, 127, 127).
	if got.R < 250 || got.G < 120 || got.G > 135 || got.B < 120 || got.B > 135 {
		t.Fatalf("composited pixel = %+v, want near (255,127,127)", got)
	}
}

func TestFeiQImageAcceptsRawJPEGWithFormatFlagTwo(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 8))
	img.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
	var jpegBuf bytes.Buffer
	if err := jpeg.Encode(&jpegBuf, img, nil); err != nil {
		t.Fatal(err)
	}
	rawJPEG := jpegBuf.Bytes()
	// Stock FeiQ sends raw JPEG with rawFlag=0, lzwFlag/format=2 (not an "LZW!" stream).
	payload := fmt.Appendf(nil, "a5262559|%d|0|1|1|%d|0|2|0|00000000#\x00", len(rawJPEG), len(rawJPEG))
	h, body, err := parseFeiQImagePayload(append(payload, rawJPEG...))
	if err != nil {
		t.Fatal(err)
	}
	a := newFeiQImageAssembler()
	got, ready, err := a.add("peer", h, body)
	if err != nil || !ready {
		t.Fatalf("add raw JPEG = ready %v, err %v", ready, err)
	}
	if got.MIME != "image/jpeg" || !bytes.Equal(got.Data, rawJPEG) {
		t.Fatalf("got MIME=%q len=%d, want image/jpeg len=%d", got.MIME, len(got.Data), len(rawJPEG))
	}
}
