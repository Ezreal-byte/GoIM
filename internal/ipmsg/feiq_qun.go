package ipmsg

import (
	"fmt"
	"strings"
)

const feiqQunMarkPrefix = "QUNMSGMARK#"

// QunMessage represents a basic FeiQ group chat message carried via QUNMSGMARK.
type QunMessage struct {
	QunID        string
	SenderPeerID string
	SenderName   string
	Packet       uint64
	Text         string
}

// parseFeiQQunPayload parses "QUNMSGMARK#<8-hex-qunID>#<message>{/font;...;}".
func parseFeiQQunPayload(raw string, utf8Flag bool) (qunID, text string, ok bool) {
	decoded, _ := decodeMessage(raw, utf8Flag)
	rest, found := strings.CutPrefix(decoded, feiqQunMarkPrefix)
	if !found {
		return "", "", false
	}
	id, body, hasBody := strings.Cut(rest, "#")
	id = strings.ToLower(strings.TrimSpace(id))
	if !hasBody || len(id) == 0 || len(id) > 16 || !isHexString(id) {
		return "", "", false
	}
	body = stripFeiQFont(body)
	body = FeiQEmoticonsToUnicode(body)
	body = normalizeLegacyLineEndings(body)
	return id, body, true
}

func encodeFeiQQunPayload(qunID, text string) (string, error) {
	id := strings.ToLower(strings.TrimSpace(qunID))
	if id == "" || len(id) > 16 || !isHexString(id) {
		return "", fmt.Errorf("invalid FeiQ group ID %q", qunID)
	}
	wire := UnicodeToFeiQEmoticons(text)
	return fmt.Sprintf("%s%s#%s", feiqQunMarkPrefix, id, encodeGBKBestEffort(wire)), nil
}
