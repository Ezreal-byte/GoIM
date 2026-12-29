package core

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"goim/internal/domain"
)

// Minimal valid 1x1 lossless VP8L WebP image (decoded by golang.org/x/image/webp).
var sampleWebPBytes = func() []byte {
	raw, err := base64.StdEncoding.DecodeString("UklGRh4AAABXRUJQVlA4TBEAAAAvAAAAAAfQ//73v/+BiOh/AAA=")
	if err != nil {
		panic(err)
	}
	return raw
}()

func buildVP8XWebP(flags byte, width, height int, extraChunks ...struct {
	id   [4]byte
	data []byte
}) []byte {
	var body bytes.Buffer
	body.WriteString("WEBP")
	body.WriteString("VP8X")
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], 10)
	body.Write(lenBuf[:])
	w := uint32(width - 1)
	h := uint32(height - 1)
	vp8x := [10]byte{
		flags, 0, 0, 0,
		byte(w), byte(w >> 8), byte(w >> 16),
		byte(h), byte(h >> 8), byte(h >> 16),
	}
	body.Write(vp8x[:])
	for _, ch := range extraChunks {
		body.Write(ch.id[:])
		binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(ch.data)))
		body.Write(lenBuf[:])
		body.Write(ch.data)
		if len(ch.data)%2 == 1 {
			body.WriteByte(0)
		}
	}
	var out bytes.Buffer
	out.WriteString("RIFF")
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(body.Len()))
	out.Write(lenBuf[:])
	out.Write(body.Bytes())
	return out.Bytes()
}

func TestWebPQualifiesAsInlineImageAndSticker(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "photo.webp")
	if err := os.WriteFile(path, sampleWebPBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if got := inlineImageType(path, int64(len(sampleWebPBytes))); got != "image/webp" {
		t.Fatalf("inlineImageType(webp) = %q, want image/webp", got)
	}
	if got := inspectInlineImage(bytes.NewReader([]byte("RIFFxxxxWEBPVP8Xcorrupt"))); got != "" {
		t.Fatalf("corrupt webp returned %q, want empty", got)
	}
	// Animated VP8X WebP must be rejected from inline images & stickers so it falls back to ordinary file transfer.
	animWebP := buildVP8XWebP(0x02, 64, 64, struct {
		id   [4]byte
		data []byte
	}{id: [4]byte{'A', 'N', 'I', 'M'}, data: make([]byte, 6)})
	if got := inspectInlineImage(bytes.NewReader(animWebP)); got != "" {
		t.Fatalf("animated VP8X webp returned %q, want empty", got)
	}
	// Bare VP8X without a static VP8/VP8L frame chunk must also be rejected.
	bareVP8X := buildVP8XWebP(0x00, 64, 64)
	if got := inspectInlineImage(bytes.NewReader(bareVP8X)); got != "" {
		t.Fatalf("bare VP8X webp returned %q, want empty", got)
	}
	// Static VP8X WebP whose dimensions are multiples of 512 (e.g. 512x512, 1024x512)
	// must parse 24-bit (width-1)/(height-1) before adding 1 without bit-carry corruption.
	for _, dim := range [][2]int{{512, 512}, {1024, 512}, {2048, 1536}} {
		w, h := dim[0], dim[1]
		bits := uint32(w-1) | (uint32(h-1) << 14)
		vp8lHeader := []byte{0x2f, byte(bits), byte(bits >> 8), byte(bits >> 16), byte(bits >> 24)}
		staticVP8X := buildVP8XWebP(0x00, w, h, struct {
			id   [4]byte
			data []byte
		}{id: [4]byte{'V', 'P', '8', 'L'}, data: vp8lHeader})
		if got := inspectInlineImage(bytes.NewReader(staticVP8X)); got != "image/webp" {
			t.Fatalf("static VP8X %dx%d webp returned %q, want image/webp", w, h, got)
		}
	}
	animPath := filepath.Join(dir, "anim.webp")
	if err := os.WriteFile(animPath, animWebP, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := prepareStickerFile(animPath, dir); err == nil {
		t.Fatal("prepareStickerFile(animated webp) succeeded, want rejection")
	}

	stk, err := prepareStickerFile(path, dir)
	if err != nil {
		t.Fatalf("prepareStickerFile(webp) failed: %v", err)
	}
	if stk.MIME != "image/webp" || filepath.Ext(stk.Path) != ".webp" {
		t.Fatalf("unexpected sticker metadata: %+v", stk)
	}
}

func TestWebPInlineImageDeliveryAndLegacyDowngrade(t *testing.T) {
	a, b := testNode(t, "发送方"), testNode(t, "接收方")
	connectNodes(t, a, b)

	eventually(t, "peer advertises WebPImageSupported", func() bool {
		return a.Snapshot().Peer(b.Snapshot().Self.ID).WebPImageSupported
	})

	webpPath := filepath.Join(t.TempDir(), "preview.webp")
	if err := os.WriteFile(webpPath, sampleWebPBytes, 0600); err != nil {
		t.Fatal(err)
	}

	bID := b.Snapshot().Self.ID
	convID := direct(t, a, b)

	// 1. Capable GoIM peer receives WebP as an inline image and auto-downloads it.
	if err := a.sendFile(convID, webpPath, false, ""); err != nil {
		t.Fatalf("sendFile(webp) failed: %v", err)
	}
	eventually(t, "receiver completes inline webp image", func() bool {
		st := b.Snapshot()
		for _, f := range st.Files {
			if f.Name == "preview.webp" && f.InlineImage && f.MIME == "image/webp" {
				for _, tr := range st.Transfers {
					if tr.FileID == f.ID && tr.Direction == "receive" && tr.Status == "completed" {
						return true
					}
				}
			}
		}
		return false
	})

	// 2. Legacy GoIM peer (!WebPImageSupported) receives a degraded file_offer (InlineImage == false)
	// at delivery time in flushPeer so <= 0.4.0 clients accept it as an ordinary file instead of
	// rejecting "无效聊天图片".
	if err := a.change(func(s *domain.State) {
		i := peerIndex(s, bID)
		s.Peers[i].WebPImageSupported = false
	}); err != nil {
		t.Fatal(err)
	}
	legacyPath := filepath.Join(t.TempDir(), "legacy.webp")
	if err := os.WriteFile(legacyPath, sampleWebPBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.sendFile(convID, legacyPath, false, ""); err != nil {
		t.Fatalf("sendFile(legacy webp) failed: %v", err)
	}
	eventually(t, "legacy GoIM peer receives downgraded file offer", func() bool {
		st := b.Snapshot()
		for _, f := range st.Files {
			if f.Name == "legacy.webp" {
				if f.InlineImage {
					t.Errorf("expected InlineImage=false on receiver when WebPImageSupported=false")
				}
				return true
			}
		}
		return false
	})

	// 3. Neiwangtong / FeiQ peers must never receive InlineImage=true for WebP.
	for _, tc := range []struct {
		name      string
		transport string
		client    domain.ClientType
	}{
		{"neiwangtong", domain.TransportNeiwangtong, domain.ClientNeiwangtong},
		{"feiq", domain.TransportIPMSG, domain.ClientFeiQ},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n := testNode(t, tc.name)
			peerID := "compat-" + tc.name
			cid := directID(n.Snapshot().Self.ID, peerID)
			if err := n.change(func(s *domain.State) {
				s.Peers = append(s.Peers, domain.Peer{
					ID: peerID, Name: tc.name, Online: true,
					Transport: tc.transport, ClientType: tc.client,
				})
				s.Conversations = append(s.Conversations, domain.Conversation{
					ID: cid, Kind: "direct", PeerID: peerID, Opened: true,
				})
			}); err != nil {
				t.Fatal(err)
			}
			if err := n.sendFile(cid, webpPath, false, ""); err != nil {
				t.Fatalf("sendFile(%s, webp) failed: %v", tc.name, err)
			}
			got := n.Snapshot()
			if len(got.Files) == 0 || got.Files[len(got.Files)-1].InlineImage {
				t.Fatalf("%s WebP file should degrade InlineImage=false, got %+v", tc.name, got.Files)
			}
		})
	}
}
