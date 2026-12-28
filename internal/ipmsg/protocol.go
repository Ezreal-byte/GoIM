package ipmsg

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/simplifiedchinese"
)

const DefaultPort = 2425

const (
	commandNoop           = 0x00000000
	commandEntry          = 0x00000001
	commandExit           = 0x00000002
	commandAnswer         = 0x00000003
	commandAbsence        = 0x00000004
	commandGetList        = 0x00000018
	commandAnsList        = 0x00000019
	commandSend           = 0x00000020
	commandReceived       = 0x00000021
	commandReadMsg        = 0x00000030
	commandDelMsg         = 0x00000031
	commandAnsReadMsg     = 0x00000032
	commandGetInfo        = 0x00000040
	commandSendInfo       = 0x00000041
	commandGetAbsenceInfo = 0x00000050
	commandSendAbsence    = 0x00000051
	commandGetFile        = 0x00000060
	commandReleaseFiles   = 0x00000061
	commandGetDirFiles    = 0x00000062

	// FeiQ 2013 (3.0.0.2 / 3.1.1.1) protocol extensions verified against stock binary.
	commandFeiQTypingStart = 0x00000079 // 121
	commandFeiQTypingStop  = 0x0000007a // 122
	commandFeiQQunMsgAlt   = 0x000000ac // 172
	commandFeiQImage       = 0x000000c0 // 192 (typically sent with optionFile -> 2097344)
	commandFeiQImageAck    = 0x000000c1 // 193
	commandFeiQKnock       = 0x000000d1 // 209: window shake / nudge
	commandFeiQAnsKnock    = 0x000000d2 // 210: knock acknowledgement
	commandFeiQUserInfo    = 0x000001d8 // 472: extended user info query
	commandFeiQQunMsg      = 0x00000268 // 616: QUNMSGMARK group message

	optionAbsence   = 0x00000100
	optionSendCheck = 0x00000100
	optionSecret    = 0x00000200
	optionBroadcast = 0x00000400
	optionMulticast = 0x00000800
	optionFile      = 0x00200000
	optionEncrypt   = 0x00400000
	optionUTF8      = 0x00800000
	optionCapUTF8   = 0x01000000

	fileRegular   = 0x00000001
	fileDir       = 0x00000002
	fileRetParent = 0x00000003
	fileClipboard = 0x00000020
)

type feiqHeader struct {
	IsFeiQ  bool
	MAC     string
	Version string
}

type packet struct {
	Version    int
	Number     uint64
	Sender     string
	Host       string
	Command    uint32
	Extra      string
	rawVersion string
	feiq       feiqHeader
}

func (p packet) isNeiwangtong() bool { return strings.EqualFold(p.rawVersion, "1@shiyeline") }
func (p packet) isFeiQ() bool        { return p.feiq.IsFeiQ }

func parseFeiQHeader(raw string) feiqHeader {
	if !strings.HasPrefix(raw, "1_lbt") || len(raw) > 512 {
		return feiqHeader{}
	}
	// Format verified from FeiQ 3.0.0.2:
	// 1_lbt<proto>_<icon>#<level>#<MAC>#<imgPort1>#<imgPort2>#<reserved>#<verHex>#<enc>
	fields := strings.Split(raw, "#")
	out := feiqHeader{IsFeiQ: true}
	if len(fields) >= 3 {
		mac := strings.ToUpper(strings.TrimSpace(fields[2]))
		if len(mac) == 12 && isHexString(mac) {
			out.MAC = mac
		}
	}
	if len(fields) >= 7 {
		ver := strings.TrimSpace(fields[6])
		if ver != "" && len(ver) <= 32 {
			out.Version = ver
		}
	}
	return out
}

func isHexString(s string) bool {
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
			return false
		}
	}
	return s != ""
}

// feiqVersionHeader builds a FeiQ-compatible extended version prefix with a
// stable locally-administered MAC derived from the GoIM identity.
func feiqVersionHeader(mac string) string {
	mac = strings.ToUpper(strings.TrimSpace(mac))
	if len(mac) != 12 || !isHexString(mac) {
		mac = "02474F494D01"
	}
	return "1_lbt6_0#128#" + mac + "#0#0#0#4001#9"
}

func deriveFeiQMAC(seed string) string {
	sum := sha256.Sum256([]byte("goim-feiq-mac:" + seed))
	var b [6]byte
	copy(b[:], sum[:6])
	// Locally administered, unicast MAC address.
	b[0] = (b[0] | 0x02) &^ 0x01
	return strings.ToUpper(hex.EncodeToString(b[:]))
}

func parsePacket(data []byte) (packet, error) {
	// NUL terminates the datagram. Line breaks belong to the message and
	// must survive, including an empty last line in a multiline message.
	trimmed := bytes.TrimRight(data, "\x00")
	parts := bytes.SplitN(trimmed, []byte{':'}, 6)
	if len(parts) != 5 && len(parts) != 6 {
		return packet{}, fmt.Errorf("IPMSG packet has %d fields", len(parts))
	}
	rawVersion := string(parts[0])
	versionText := rawVersion
	feiq := parseFeiQHeader(rawVersion)
	if strings.EqualFold(rawVersion, "1@shiyeline") || feiq.IsFeiQ {
		versionText = "1"
	}
	version, err := strconv.Atoi(versionText)
	if err != nil || version < 1 {
		return packet{}, fmt.Errorf("invalid IPMSG version")
	}
	number, err := strconv.ParseUint(string(parts[1]), 10, 64)
	if err != nil {
		return packet{}, fmt.Errorf("invalid IPMSG packet number")
	}
	command, err := parseCommand(string(parts[4]))
	if err != nil {
		return packet{}, err
	}
	extra := ""
	if len(parts) == 6 {
		extra = string(parts[5])
	}
	return packet{
		Version: version, Number: number,
		Sender: decodeLegacyString(parts[2]), Host: decodeLegacyString(parts[3]),
		Command: command, Extra: extra, rawVersion: rawVersion, feiq: feiq,
	}, nil
}

func parseCommand(value string) (uint32, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("invalid IPMSG command")
	}
	// IP Messenger writes the packet command in decimal form (for example,
	// SENDMSG is "32"), while the command constants in protocol headers are
	// hexadecimal. Accept an explicit hexadecimal form as a compatibility
	// fallback for uncommon clients, but never interpret the standard decimal
	// packet as hexadecimal.
	explicitHex := strings.HasPrefix(value, "0x") || strings.HasPrefix(value, "0X")
	if explicitHex || strings.ContainsAny(strings.ToLower(value), "abcdef") {
		number, err := strconv.ParseUint(strings.TrimPrefix(strings.TrimPrefix(value, "0x"), "0X"), 16, 32)
		if err != nil {
			return 0, fmt.Errorf("invalid IPMSG command")
		}
		return uint32(number), nil
	}
	number, err := strconv.ParseUint(value, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid IPMSG command")
	}
	return uint32(number), nil
}

func (p packet) baseCommand() uint32    { return p.Command & 0xff }
func (p packet) has(option uint32) bool { return p.Command&option != 0 }

func packetString(number uint64, sender, host string, command uint32, extra string) []byte {
	return packetStringWithVersion("1", number, sender, host, command, extra)
}

func packetStringWithVersion(version string, number uint64, sender, host string, command uint32, extra string) []byte {
	if version == "" {
		version = "1"
	}
	base := fmt.Sprintf("%s:%d:%s:%s:%d:", version, number, headerField(sender), headerField(host), command)
	return []byte(base + extra + "\x00")
}

// packetBytesWithVersion constructs a packet carrying raw binary payload bytes
// without stripping or altering embedded NULs inside payload.
func packetBytesWithVersion(version string, number uint64, sender, host string, command uint32, payload []byte) []byte {
	if version == "" {
		version = "1"
	}
	head := fmt.Sprintf("%s:%d:%s:%s:%d:", version, number, headerField(sender), headerField(host), command)
	out := make([]byte, len(head)+len(payload))
	copy(out, head)
	copy(out[len(head):], payload)
	return out
}

// stripFeiQFont strips FeiQ's trailing font descriptor such as
// "{/font;-18 0 0 0 400 0 0 0 134 0 0 2 32 宋体 8404992;}".
func stripFeiQFont(text string) string {
	idx := strings.LastIndex(text, "{/font;")
	if idx < 0 {
		return text
	}
	tail := text[idx:]
	if strings.HasSuffix(strings.TrimRight(tail, "\x00"), ";}") {
		return text[:idx]
	}
	return text
}

// normalizeLegacyLineEndings converts Windows CRLF, bare CR, RichEdit soft
// line breaks (VT '\v' / U+000B), form feed (U+000C), and Unicode line/paragraph
// breaks (U+0085, U+2028, U+2029) into LF so chat bubbles never clip lines or
// render control-character hex boxes ([000D], [000B]).
func normalizeLegacyLineEndings(text string) string {
	if !strings.ContainsAny(text, "\r\v\f\u0085\u2028\u2029") {
		return text
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.ReplaceAll(text, "\v", "\n")
	text = strings.ReplaceAll(text, "\f", "\n")
	text = strings.ReplaceAll(text, "\u0085", "\n")
	text = strings.ReplaceAll(text, "\u2028", "\n")
	return strings.ReplaceAll(text, "\u2029", "\n")
}

// parsePresenceExtra extracts display nickname, optional group/department, and
// away/busy markers from BR_ENTRY/ANSENTRY/BR_ABSENCE extra payloads.
func parsePresenceExtra(extra string, utf8Flag, awayFlag bool) (name, group string, away, busy bool) {
	away = awayFlag
	rawName, rest, hasRest := strings.Cut(extra, "\x00")
	if utf8Flag && utf8.ValidString(rawName) {
		name = rawName
	} else {
		name = decodeLegacyString([]byte(rawName))
	}
	if hasRest {
		rawGroup, _, _ := strings.Cut(rest, "\x00")
		if rawGroup != "" && !strings.HasPrefix(rawGroup, "\n") {
			if utf8Flag && utf8.ValidString(rawGroup) {
				group = strings.TrimSpace(rawGroup)
			} else {
				group = strings.TrimSpace(decodeLegacyString([]byte(rawGroup)))
			}
		}
	}
	name, tagAway, tagBusy := parseFeiQStatusSuffix(name)
	if tagBusy {
		busy = true
		away = false
	} else if tagAway {
		away = true
	}
	return name, group, away, busy
}

func parseFeiQStatusSuffix(name string) (clean string, away, busy bool) {
	trimmed := strings.TrimSpace(name)
	for _, entry := range []struct {
		suffix string
		away   bool
		busy   bool
	}{
		{"[忙碌]", false, true},
		{"[请勿打扰]", false, true},
		{"[暂离]", true, false},
		{"[离开]", true, false},
		{"[外出]", true, false},
		{"[吃饭]", true, false},
		{"[开会]", false, true},
	} {
		if base, ok := strings.CutSuffix(trimmed, entry.suffix); ok && strings.TrimSpace(base) != "" {
			return strings.TrimSpace(base), entry.away, entry.busy
		}
	}
	return name, false, false
}

// encodeGBKBestEffort encodes UTF-8 text to GBK (CP936) for classic/FeiQ peers,
// replacing any unrepresentable runes with '?' rather than failing the whole
// message. GB18030 is not used: it encodes every rune, and its 4-byte
// sequences (emoji, rare CJK) show as garbage in CP936-only clients.
func encodeGBKBestEffort(text string) string {
	if encoded, err := simplifiedchinese.GBK.NewEncoder().String(text); err == nil {
		return encoded
	}
	var b strings.Builder
	enc := simplifiedchinese.GBK.NewEncoder()
	for _, r := range text {
		if s, err := enc.String(string(r)); err == nil {
			b.WriteString(s)
		} else {
			b.WriteByte('?')
		}
	}
	return b.String()
}

func headerField(value string) string {
	value = strings.ReplaceAll(value, ":", "；")
	value = strings.ReplaceAll(value, "\x00", "")
	value = strings.TrimSpace(value)
	if value == "" {
		return "unknown"
	}
	return value
}

// maxHostField is the longest host name classic clients accept in a packet
// header. Longer names made peers reject every discovery packet.
const maxHostField = 64

// hostField is headerField limited to maxHostField characters, cut on a
// character boundary so a multi-byte name stays valid.
func hostField(value string) string {
	value = headerField(value)
	count := 0
	for index := range value {
		if count == maxHostField {
			return strings.TrimSpace(value[:index])
		}
		count++
	}
	return value
}

func displayNickname(value string) string {
	value = strings.TrimSpace(strings.ReplaceAll(value, "\x00", ""))
	if value == "" {
		return "GoIM"
	}
	return value
}

func peerID(host, logon string) string {
	host = strings.ToLower(decodeLegacyString([]byte(host)))
	logon = decodeLegacyString([]byte(logon))
	sum := sha256.Sum256([]byte(host + "\x00" + logon))
	return "ipmsg-" + hex.EncodeToString(sum[:16])
}

func decodeMessage(extra string, utf8Flag bool) (string, string) {
	message, attachments, _ := strings.Cut(extra, "\x00")
	if utf8Flag && utf8.ValidString(message) {
		return message, attachments
	}
	return decodeLegacyString([]byte(message)), attachments
}

func decodeLegacyString(data []byte) string {
	if len(data) == 0 {
		return ""
	}
	if utf8.Valid(data) {
		return string(data)
	}
	candidates := []string{string(data)}
	for _, decoder := range []interface{ Bytes([]byte) ([]byte, error) }{
		simplifiedchinese.GB18030.NewDecoder(),
		japanese.ShiftJIS.NewDecoder(),
	} {
		if decoded, err := decoder.Bytes(data); err == nil && utf8.Valid(decoded) {
			candidates = append(candidates, string(decoded))
		}
	}
	best, bestScore := candidates[0], legacyTextScore(candidates[0])
	for _, candidate := range candidates[1:] {
		if score := legacyTextScore(candidate); score < bestScore {
			best, bestScore = candidate, score
		}
	}
	return best
}

func legacyTextScore(value string) int {
	score := 0
	for _, r := range value {
		switch {
		case r == utf8.RuneError:
			score += 100
		case r == 0:
			score += 50
		case unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t':
			score += 20
		}
	}
	return score
}
