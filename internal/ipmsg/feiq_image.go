package ipmsg

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"net"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	feiqImageMaxBytes     = 16 << 20
	feiqImageMaxDimension = 4096
	feiqImageSendMaxEdge  = 1280
	feiqImageChunkBytes   = 512
	feiqImageMaxPending   = 16
	feiqImagePendingBytes = 32 << 20 // all pending images together
	feiqImageTTL          = 30 * time.Second
)

var feiqImageTokenRE = regexp.MustCompile(`/\~#>([0-9a-fA-F]{1,16})<[BG]\~`)

// InlineImage is a fully reassembled and validated inline image received from FeiQ.
type InlineImage struct {
	PeerID  string
	ImageID string
	MIME    string
	Data    []byte
	QunID   string
}

type feiqImageBuffer struct {
	peerID      string
	imageID     string
	qunID       string
	totalSize   int
	totalChunks int
	chunks      map[int][]byte
	received    int
	buffered    int // bytes held in chunks, never more than totalSize
	updatedAt   time.Time
}

type feiqImageAssembler struct {
	mu       sync.Mutex
	pending  map[string]*feiqImageBuffer
	buffered int // bytes held across all pending images
}

func newFeiQImageAssembler() *feiqImageAssembler {
	return &feiqImageAssembler{pending: make(map[string]*feiqImageBuffer)}
}

// extractFeiQImageTokens removes FeiQ inline image placeholders ("/~#><hex><B~" or "<G~")
// from text and returns the remaining text and referenced image IDs.
func extractFeiQImageTokens(text string) (string, []string) {
	if !strings.Contains(text, "/~#>") {
		return text, nil
	}
	matches := feiqImageTokenRE.FindAllStringSubmatch(text, 16)
	if len(matches) == 0 {
		return text, nil
	}
	ids := make([]string, 0, len(matches))
	seen := make(map[string]bool, len(matches))
	for _, m := range matches {
		id := strings.ToLower(m[1])
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	clean := feiqImageTokenRE.ReplaceAllString(text, "")
	return clean, ids
}

type feiqImageChunkHeader struct {
	ImageID     string
	TotalSize   int
	Offset      int
	TotalChunks int
	ChunkNo     int
	ChunkLen    int
	RawFlag     int
	LZWFlag     int
	QunFlag     int
	QunID       string
}

// parseFeiQImagePayload parses FeiQ 0x2000C0 inline image packet extra bytes:
// "<id>|<totalSize>|<offset>|<totalChunks>|<chunkNo>|<chunkLen>|<rawFlag>|<lzwFlag>|<qunFlag>|<qunID>#\x00<bytes>"
func parseFeiQImagePayload(raw []byte) (feiqImageChunkHeader, []byte, error) {
	sep := bytes.Index(raw, []byte("#\x00"))
	if sep <= 0 {
		return feiqImageChunkHeader{}, nil, errors.New("invalid FeiQ image chunk header")
	}
	fields := strings.Split(string(raw[:sep]), "|")
	if len(fields) < 8 {
		return feiqImageChunkHeader{}, nil, errors.New("incomplete FeiQ image chunk header")
	}
	imgID := strings.ToLower(strings.TrimSpace(fields[0]))
	if imgID == "" || len(imgID) > 16 || !isHexString(imgID) {
		return feiqImageChunkHeader{}, nil, errors.New("invalid FeiQ image id")
	}
	totalSize, err1 := strconv.Atoi(fields[1])
	offset, err2 := strconv.Atoi(fields[2])
	totalChunks, err3 := strconv.Atoi(fields[3])
	chunkNo, err4 := strconv.Atoi(fields[4])
	chunkLen, err5 := strconv.Atoi(fields[5])
	rawFlag, err6 := strconv.Atoi(fields[6])
	lzwFlag, err7 := strconv.Atoi(fields[7])
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || err5 != nil || err6 != nil || err7 != nil {
		return feiqImageChunkHeader{}, nil, errors.New("malformed FeiQ image numbers")
	}
	if totalSize <= 0 || totalSize > feiqImageMaxBytes ||
		// Compare without adding so a huge offset cannot wrap past the check.
		offset < 0 || chunkLen <= 0 || chunkLen > totalSize || offset > totalSize-chunkLen ||
		totalChunks <= 0 || totalChunks > 65535 || chunkNo < 1 || chunkNo > totalChunks {
		return feiqImageChunkHeader{}, nil, errors.New("out-of-range FeiQ image chunk")
	}
	body := raw[sep+2:]
	if len(body) < chunkLen {
		return feiqImageChunkHeader{}, nil, errors.New("truncated FeiQ image chunk payload")
	}
	var qunFlag int
	var qunID string
	if len(fields) >= 10 {
		qunFlag, _ = strconv.Atoi(fields[8])
		q := strings.ToLower(strings.TrimSpace(fields[9]))
		if q != "" && q != "00000000" && q != "0" && isHexString(q) {
			qunID = q
		}
	}
	return feiqImageChunkHeader{
		ImageID:     imgID,
		TotalSize:   totalSize,
		Offset:      offset,
		TotalChunks: totalChunks,
		ChunkNo:     chunkNo,
		ChunkLen:    chunkLen,
		RawFlag:     rawFlag,
		LZWFlag:     lzwFlag,
		QunFlag:     qunFlag,
		QunID:       qunID,
	}, append([]byte(nil), body[:chunkLen]...), nil
}

func (a *feiqImageAssembler) add(peerID string, h feiqImageChunkHeader, chunk []byte) (InlineImage, bool, error) {
	now := time.Now()
	a.mu.Lock()
	for k, v := range a.pending {
		if now.Sub(v.updatedAt) > feiqImageTTL {
			a.drop(k)
		}
	}
	key := peerID + ":" + h.ImageID
	buf := a.pending[key]
	if buf == nil || buf.totalSize != h.TotalSize || buf.totalChunks != h.TotalChunks {
		if buf != nil {
			a.drop(key)
		}
		if len(a.pending) >= feiqImageMaxPending {
			// Evict oldest entry.
			var oldestKey string
			var oldestTime time.Time
			for k, v := range a.pending {
				if oldestKey == "" || v.updatedAt.Before(oldestTime) {
					oldestKey, oldestTime = k, v.updatedAt
				}
			}
			a.drop(oldestKey)
		}
		buf = &feiqImageBuffer{
			peerID:      peerID,
			imageID:     h.ImageID,
			qunID:       h.QunID,
			totalSize:   h.TotalSize,
			totalChunks: h.TotalChunks,
			chunks:      make(map[int][]byte, h.TotalChunks),
		}
		a.pending[key] = buf
	}
	if _, exists := buf.chunks[h.Offset]; !exists {
		// Chunks of one image add up to its size, so overlapping offsets
		// cannot buffer more than totalSize. The pool across images is capped
		// too; a chunk past either limit is dropped.
		if buf.buffered+len(chunk) > buf.totalSize || a.buffered+len(chunk) > feiqImagePendingBytes {
			a.mu.Unlock()
			return InlineImage{}, false, errors.New("FeiQ image chunk exceeds buffer limit")
		}
		buf.chunks[h.Offset] = chunk
		buf.received++
		buf.buffered += len(chunk)
		a.buffered += len(chunk)
	}
	buf.updatedAt = now
	if buf.received < buf.totalChunks {
		a.mu.Unlock()
		return InlineImage{}, false, nil
	}
	a.drop(key)
	a.mu.Unlock()

	// Every byte must have arrived: a few chunks claiming a large size
	// would otherwise make a mostly zero image that is costly to decode.
	if buf.buffered != buf.totalSize {
		return InlineImage{}, false, errors.New("incomplete FeiQ image data")
	}
	assembled := make([]byte, buf.totalSize)
	offsets := make([]int, 0, len(buf.chunks))
	for off := range buf.chunks {
		offsets = append(offsets, off)
	}
	slices.Sort(offsets)
	next := 0
	for _, off := range offsets {
		data := buf.chunks[off]
		// With buffered == totalSize, contiguous chunks leave no gap.
		if off != next || off > len(assembled)-len(data) {
			return InlineImage{}, false, errors.New("corrupt FeiQ image offsets")
		}
		copy(assembled[off:], data)
		next = off + len(data)
	}
	// FeiQ 0x2000C0 uses fields[6]/fields[7] to indicate payload encoding
	// (e.g. 1|1 for LZW-compressed DIB, 0|2 for raw JPEG). Only decompress
	// when the assembled stream actually starts with the "LZW!" magic header.
	if len(assembled) > 12 && string(assembled[:4]) == "LZW!" {
		var err error
		assembled, err = decompressFeiQLZW(assembled)
		if err != nil {
			return InlineImage{}, false, err
		}
	}
	pngData, mimeType, err := normalizeFeiQImageBytes(assembled)
	if err != nil {
		return InlineImage{}, false, err
	}
	return InlineImage{
		PeerID:  peerID,
		ImageID: buf.imageID,
		MIME:    mimeType,
		Data:    pngData,
		QunID:   buf.qunID,
	}, true, nil
}

// drop removes a pending image and releases its bytes. Callers hold a.mu.
func (a *feiqImageAssembler) drop(key string) {
	if buf := a.pending[key]; buf != nil {
		a.buffered -= buf.buffered
		delete(a.pending, key)
	}
}

// decompressFeiQLZW decompresses FeiQ 2013's "LZW!" stream format:
//
//	[0:4]   "LZW!"
//	[4:8]   uint32 LE uncompressed byte length
//	[8:12]  uint32 LE IEEE CRC-32 of uncompressed payload
//	[12:]   9..12-bit circular-dictionary LZW stream (MSB-first bits per byte, LSB-first code bits)
func decompressFeiQLZW(src []byte) ([]byte, error) {
	if len(src) <= 12 || string(src[:4]) != "LZW!" {
		return nil, errors.New("invalid FeiQ LZW header")
	}
	origLen := int(binary.LittleEndian.Uint32(src[4:8]))
	wantCRC := binary.LittleEndian.Uint32(src[8:12])
	if origLen <= 0 || origLen > feiqImageMaxBytes {
		return nil, fmt.Errorf("invalid FeiQ LZW size %d", origLen)
	}
	out := make([]byte, origLen)
	type dictEntry struct{ off, length int }
	var dict [4096]dictEntry
	for i := 0; i < 256; i++ {
		dict[i] = dictEntry{length: 1}
	}

	remBits := (len(src) - 12) * 8
	tmpCount := 0x100
	tmpW := 9
	for remBits >= tmpW {
		if tmpCount == (1<<tmpW) && tmpW < 12 {
			tmpW++
		}
		tmpCount++
		remBits -= tmpW
	}
	maxCodeCount := tmpCount

	bytePos := 12
	bitIdx := 0
	width := 9
	codeCount := 0x100
	dictHead := 0x100
	dictLen := 0
	outPos := 0

	for outPos < origLen && codeCount < maxCodeCount {
		code := 0
		for i := 0; i < width; i++ {
			if bytePos >= len(src) {
				return nil, errors.New("truncated FeiQ LZW bitstream")
			}
			if src[bytePos]&(1<<uint(7-bitIdx)) != 0 {
				code |= 1 << uint(i)
			}
			bitIdx++
			if bitIdx == 8 {
				bitIdx = 0
				bytePos++
			}
		}
		if code <= 0xff {
			out[outPos] = byte(code)
		} else {
			if dictLen < 0xf00 && code > dictLen+0xff {
				return nil, fmt.Errorf("invalid FeiQ LZW code %d", code)
			}
			e := dict[code]
			if e.length <= 0 || e.off < 0 || e.off+e.length > origLen || outPos+e.length > origLen {
				return nil, errors.New("FeiQ LZW dictionary out of bounds")
			}
			for j := 0; j < e.length; j++ {
				out[outPos+j] = out[e.off+j]
			}
		}
		if dictLen == 0xf00 {
			dictHead++
			if dictHead >= 0x1000 {
				dictHead = 0x100
			}
		}
		var slot int
		if dictLen < 0xf00 {
			slot = dictHead + dictLen
		} else {
			slot = dictHead - 1
			if slot == 0xff {
				slot += 0xf00
			}
		}
		dict[slot] = dictEntry{off: outPos, length: dict[code].length + 1}
		if dictLen < 0xf00 {
			dictLen++
		}
		outPos += dict[slot].length - 1
		codeCount++
		if (1<<uint(width)) == codeCount && width < 12 {
			width++
		}
	}
	if outPos < origLen {
		return nil, errors.New("incomplete FeiQ LZW output")
	}
	if got := crc32.ChecksumIEEE(out); got != wantCRC {
		return nil, fmt.Errorf("FeiQ LZW CRC mismatch: got %08x want %08x", got, wantCRC)
	}
	return out, nil
}

// normalizeFeiQImageBytes validates raw image bytes from FeiQ (GIF/PNG/JPEG, BMP, or raw Windows DIB)
// and returns GoIM-safe PNG/JPEG/GIF bytes with its MIME type.
func normalizeFeiQImageBytes(raw []byte) ([]byte, string, error) {
	if len(raw) < 16 {
		return nil, "", errors.New("FeiQ image payload too small")
	}
	// Pass through valid PNG, JPEG, or GIF directly.
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil &&
		cfg.Width >= 1 && cfg.Height >= 1 && cfg.Width <= feiqImageMaxDimension && cfg.Height <= feiqImageMaxDimension {
		switch format {
		case "png", "jpeg", "gif":
			return raw, "image/" + format, nil
		}
	}
	// Strip 14-byte BITMAPFILEHEADER if present ("BM").
	dib := raw
	if len(raw) > 54 && raw[0] == 'B' && raw[1] == 'M' {
		dib = raw[14:]
	}
	img, err := decodeWindowsDIB(dib)
	if err != nil {
		return nil, "", err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "image/png", nil
}

// decodeWindowsDIB decodes uncompressed 8/24/32-bit Windows BITMAPINFOHEADER DIBs.
func decodeWindowsDIB(dib []byte) (image.Image, error) {
	if len(dib) < 40 {
		return nil, errors.New("DIB header too small")
	}
	hdrSize := int(binary.LittleEndian.Uint32(dib[0:4]))
	if hdrSize < 40 || hdrSize > len(dib) {
		return nil, errors.New("unsupported DIB header size")
	}
	width := int(int32(binary.LittleEndian.Uint32(dib[4:8])))
	rawHeight := int(int32(binary.LittleEndian.Uint32(dib[8:12])))
	planes := binary.LittleEndian.Uint16(dib[12:14])
	bpp := binary.LittleEndian.Uint16(dib[14:16])
	compression := binary.LittleEndian.Uint32(dib[16:20])
	colorsUsed := int(binary.LittleEndian.Uint32(dib[32:36]))

	topDown := rawHeight < 0
	height := rawHeight
	if topDown {
		height = -height
	}
	if width < 1 || height < 1 || width > feiqImageMaxDimension || height > feiqImageMaxDimension || planes != 1 {
		return nil, errors.New("invalid DIB dimensions")
	}
	if bpp != 8 && bpp != 24 && bpp != 32 {
		return nil, fmt.Errorf("unsupported DIB bit depth %d", bpp)
	}
	if compression != 0 && !(compression == 3 && bpp == 32) {
		return nil, fmt.Errorf("unsupported DIB compression %d", compression)
	}
	pixelOff := hdrSize
	var palette []color.NRGBA
	if bpp == 8 {
		nColors := colorsUsed
		if nColors == 0 {
			nColors = 256
		}
		if nColors > 256 || pixelOff+nColors*4 > len(dib) {
			return nil, errors.New("invalid DIB palette")
		}
		palette = make([]color.NRGBA, nColors)
		for i := 0; i < nColors; i++ {
			off := pixelOff + i*4
			palette[i] = color.NRGBA{R: dib[off+2], G: dib[off+1], B: dib[off], A: 255}
		}
		pixelOff += nColors * 4
	} else if compression == 3 && hdrSize == 40 {
		pixelOff += 12 // BI_BITFIELDS masks
	}
	rowStride := ((width*int(bpp) + 31) / 32) * 4
	if pixelOff > len(dib) || rowStride*height > len(dib)-pixelOff {
		return nil, errors.New("truncated DIB pixel data")
	}
	pixels := dib[pixelOff:]
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		srcY := height - 1 - y
		if topDown {
			srcY = y
		}
		row := pixels[srcY*rowStride:]
		for x := 0; x < width; x++ {
			switch bpp {
			case 24:
				o := x * 3
				dst.SetNRGBA(x, y, color.NRGBA{R: row[o+2], G: row[o+1], B: row[o], A: 255})
			case 32:
				o := x * 4
				dst.SetNRGBA(x, y, color.NRGBA{R: row[o+2], G: row[o+1], B: row[o], A: 255})
			case 8:
				idx := int(row[x])
				if idx < len(palette) {
					dst.SetNRGBA(x, y, palette[idx])
				}
			default:
				return nil, fmt.Errorf("unsupported DIB bit depth %d", bpp)
			}
		}
	}
	return dst, nil
}

// encodeImageToFeiQDIB converts a standard Go image (PNG/JPEG/GIF) into an
// uncompressed 24-bit bottom-up Windows DIB suitable for FeiQ 0x2000C0 inline delivery.
func encodeImageToFeiQDIB(srcBytes []byte) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(srcBytes))
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w < 1 || h < 1 {
		return nil, errors.New("empty image")
	}
	// Downscale large images with nearest-neighbor sampling to keep UDP delivery bounded.
	dstW, dstH := w, h
	if dstW > feiqImageSendMaxEdge || dstH > feiqImageSendMaxEdge {
		if dstW >= dstH {
			dstH = max(1, dstH*feiqImageSendMaxEdge/dstW)
			dstW = feiqImageSendMaxEdge
		} else {
			dstW = max(1, dstW*feiqImageSendMaxEdge/dstH)
			dstH = feiqImageSendMaxEdge
		}
	}
	rowStride := (dstW*3 + 3) &^ 3
	pixelBytes := rowStride * dstH
	dib := make([]byte, 40+pixelBytes)
	binary.LittleEndian.PutUint32(dib[0:4], 40)
	binary.LittleEndian.PutUint32(dib[4:8], uint32(dstW))
	binary.LittleEndian.PutUint32(dib[8:12], uint32(dstH))
	binary.LittleEndian.PutUint16(dib[12:14], 1)
	binary.LittleEndian.PutUint16(dib[14:16], 24)
	binary.LittleEndian.PutUint32(dib[20:24], uint32(pixelBytes))
	binary.LittleEndian.PutUint32(dib[24:28], 2835)
	binary.LittleEndian.PutUint32(dib[28:32], 2835)

	pix := dib[40:]
	for y := 0; y < dstH; y++ {
		srcY := bounds.Min.Y + y*h/dstH
		dstRow := (dstH - 1 - y) * rowStride
		for x := 0; x < dstW; x++ {
			srcX := bounds.Min.X + x*w/dstW
			r, g, b, a := img.At(srcX, srcY).RGBA()
			// RGBA() returns alpha-premultiplied 16-bit channels; composite over white.
			inv := 255 - uint32(a>>8)
			rb := byte(min(255, uint32(r>>8)+inv))
			gb := byte(min(255, uint32(g>>8)+inv))
			bb := byte(min(255, uint32(b>>8)+inv))
			o := dstRow + x*3
			pix[o] = bb
			pix[o+1] = gb
			pix[o+2] = rb
		}
	}
	return dib, nil
}

func (s *Service) handleFeiQImage(message packet, raw []byte, from *net.UDPAddr) {
	// Extract the raw extra bytes from the original datagram so binary NULs survive.
	rawExtra := rawPacketExtra(raw)
	header, chunk, err := parseFeiQImagePayload(rawExtra)
	if err != nil {
		if s.cfg.Trace != nil {
			head := rawExtra
			if len(head) > 120 {
				head = head[:120]
			}
			s.cfg.Trace(fmt.Sprintf("feiq-image parse err from=%v: %v head=%q", from, err, head))
		}
		return
	}
	id := peerID(message.Host, message.Sender)
	// Only an online FeiQ contact sends inline images, from its own address;
	// chunks from anyone else would just fill the reassembly buffers.
	state := s.peer(id)
	if state == nil || from == nil || !state.addr.IP.Equal(from.IP) {
		if s.cfg.Trace != nil {
			s.cfg.Trace(fmt.Sprintf("feiq-image dropped from=%v id=%s online=%v", from, id, state != nil))
		}
		return
	}
	// Send FeiQ image chunk acknowledgement (command 193 = 0xC1).
	ackExtra := fmt.Sprintf("%s|%d#", header.ImageID, header.ChunkNo)
	_ = s.sendPacket(state, s.buildPacket(state, s.nextPacket(), commandFeiQImageAck, ackExtra))
	img, ready, err := s.images.add(id, header, chunk)
	if err != nil {
		if s.cfg.Trace != nil {
			s.cfg.Trace(fmt.Sprintf("feiq-image add err id=%s img=%s chunk=%d/%d off=%d len=%d total=%d lzw=%d: %v",
				id, header.ImageID, header.ChunkNo, header.TotalChunks, header.Offset, header.ChunkLen, header.TotalSize, header.LZWFlag, err))
		}
		return
	}
	if !ready {
		return
	}
	if s.cfg.Trace != nil {
		s.cfg.Trace(fmt.Sprintf("feiq-image ready id=%s img=%s mime=%s bytes=%d qun=%q",
			id, img.ImageID, img.MIME, len(img.Data), img.QunID))
	}
	if cb := s.cfg.Callbacks.InlineImage; cb != nil {
		cb(img)
	}
}

func rawPacketExtra(data []byte) []byte {
	colons := 0
	for i, b := range data {
		if b == ':' {
			colons++
			if colons == 5 {
				return data[i+1:]
			}
		}
	}
	return nil
}
