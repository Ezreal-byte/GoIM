package ipmsg

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

type Peer struct {
	ID            string
	Name          string
	Host          string
	Address       string
	Online        bool
	Away          bool
	Busy          bool
	Neiwangtong   bool
	FeiQ          bool
	Group         string
	Signature     string
	MAC           string
	ClientVersion string
}

type Callbacks struct {
	Peer          func(Peer)
	Message       func(peerID string, packetNumber uint64, text string, files []Attachment) error
	InlineImage   func(InlineImage)
	Nudge         func(peerID string)
	Typing        func(peerID string, active bool)
	FileReleased  func(peerID string, packetNumber uint64)
	QunMessage    func(QunMessage)
	FileRequested func(transferID string)
	FileProgress  func(packetNumber uint64, fileID uint32, done, total int64, complete bool, err error)
	AllowFile     func(transferID string) bool
	Error         func(error)
}

type Config struct {
	Host             string
	User             string // stable logon identity; Name is the display nickname
	Name             string
	Group            string // optional FeiQ group/department name
	Signature        string // optional FeiQ absence/signature text
	MAC              string // optional 12-hex MAC for FeiQ extended header
	Version          string
	Port             int
	BindIP           netip.Addr // optional explicit IPv4 address
	Hidden           bool
	Away             bool
	Busy             bool
	DisableBroadcast bool
	RequireFiles     bool
	Callbacks        Callbacks
	Trace            func(string)
}

type peerState struct {
	peer          Peer
	addr          *net.UDPAddr
	seen          time.Time
	lastKeepalive time.Time
	classic       bool
	feiq          bool
	probed        bool
	manualProbed  bool
}

type servingFile struct {
	path       string
	name       string
	size       int64
	source     os.FileInfo
	digest     string
	recipient  net.IP
	peerID     string
	transferID string
	directory  bool
}

type fileKey struct {
	packet uint64
	file   uint32
}

type localProfile struct {
	name, group, signature string
	hidden, away, busy     bool
}

const goIMDiscoveryMarker = "\nGOIM:1"

type Service struct {
	ctx         context.Context
	cancel      context.CancelFunc
	cfg         Config
	feiqVersion string
	udp         *net.UDPConn
	tcp         net.Listener
	packet      atomic.Uint64
	profile     atomic.Pointer[localProfile]
	broadcast   atomic.Bool
	presenceMu  sync.Mutex // orders native preference changes with presence writes
	images      *feiqImageAssembler

	mu                  sync.Mutex
	peers               map[string]*peerState
	byAddr              map[netip.AddrPort]string
	nativePeers         map[netip.Addr]bool
	recentUnicastProbes map[netip.Addr]time.Time
	localSubnets        []netip.Prefix
	localSubnetsAt      time.Time
	files               map[fileKey]servingFile
	probes              map[netip.AddrPort][]chan Peer
	receipts            map[messageReceiptKey]messageReceipt
	// pendingAnswers holds peers whose delayed entry reply is scheduled.
	pendingAnswers map[string]bool
	wg             sync.WaitGroup
	active         sync.Map // accepted file connections, closed during shutdown
	slots          chan struct{}
}

func Start(cfg Config) (*Service, error) {
	if cfg.Port == 0 {
		cfg.Port = DefaultPort
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return nil, errors.New("IPMSG port must be between 1 and 65535")
	}
	cfg.Host = hostField(cfg.Host)
	cfg.Name = displayNickname(cfg.Name)
	if strings.TrimSpace(cfg.User) == "" {
		cfg.User = cfg.Name
	}
	cfg.User = headerField(cfg.User)
	if cfg.BindIP.IsValid() && !cfg.BindIP.Is4() {
		return nil, errors.New("IPMSG bind address must be IPv4")
	}
	bind := netip.IPv4Unspecified()
	if cfg.BindIP.IsValid() {
		bind = cfg.BindIP
	}
	endpoint := netip.AddrPortFrom(bind, uint16(cfg.Port)).String()
	packet, err := listenUDP("udp4", endpoint)
	if err != nil {
		return nil, fmt.Errorf("IPMSG UDP %d: %w", cfg.Port, err)
	}
	// Many classic clients answer one broadcast at once; keep their replies.
	_ = packet.SetReadBuffer(2 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	mac := cfg.MAC
	if mac == "" {
		mac = deriveFeiQMAC(cfg.User + ":" + cfg.Host)
	}
	service := &Service{
		ctx: ctx, cancel: cancel, cfg: cfg, feiqVersion: feiqVersionHeader(mac),
		udp: packet, images: newFeiQImageAssembler(),
		peers: make(map[string]*peerState), byAddr: make(map[netip.AddrPort]string), files: make(map[fileKey]servingFile),
		probes:   make(map[netip.AddrPort][]chan Peer),
		receipts: make(map[messageReceiptKey]messageReceipt),
		slots:    make(chan struct{}, 16),
	}
	service.packet.Store(uint64(time.Now().Unix()))
	service.profile.Store(&localProfile{
		name: cfg.Name, group: strings.TrimSpace(cfg.Group), signature: strings.TrimSpace(cfg.Signature),
		hidden: cfg.Hidden, away: cfg.Away, busy: cfg.Busy,
	})
	service.broadcast.Store(!cfg.DisableBroadcast)
	service.tcp, err = net.Listen("tcp4", endpoint)
	if err != nil && cfg.RequireFiles {
		cancel()
		_ = packet.Close()
		return nil, fmt.Errorf("IPMSG TCP %d: %w", cfg.Port, err)
	}
	service.wg.Add(1)
	go service.readUDP()
	if service.tcp != nil {
		service.wg.Add(1)
		go service.acceptFiles()
	} else {
		service.report(fmt.Errorf("IPMSG file listener is unavailable; text remains active"))
	}
	service.wg.Add(1)
	go service.heartbeat()
	service.announce(commandEntry)
	return service, nil
}

func (s *Service) FilesAvailable() bool { return s != nil && s.tcp != nil }

func (s *Service) SetBroadcastEnabled(enabled bool) {
	previous := s.broadcast.Swap(enabled)
	if enabled && !previous {
		s.announce(commandEntry)
	}
}

func (s *Service) UpdateProfile(name string, hidden, away bool) {
	old := s.profile.Load()
	s.UpdateProfileFull(name, old.group, old.signature, hidden, away, false)
}

func (s *Service) UpdateProfileFull(name, group, signature string, hidden, away, busy bool) {
	next := &localProfile{
		name:      displayNickname(name),
		group:     strings.TrimSpace(strings.ReplaceAll(group, "\x00", "")),
		signature: strings.TrimSpace(strings.ReplaceAll(signature, "\x00", "")),
		hidden:    hidden,
		away:      away,
		busy:      busy,
	}
	old := s.profile.Swap(next)
	if hidden {
		if !old.hidden {
			s.announce(commandExit)
		}
		return
	}
	if !old.hidden && (old.away != away || old.busy != busy) {
		s.announce(commandAbsence)
		return
	}
	s.announce(commandEntry)
}

func (s *Service) Close() {
	if s == nil {
		return
	}
	s.cancel()
	if !s.profile.Load().hidden {
		s.announce(commandExit)
	}
	_ = s.udp.Close()
	if s.tcp != nil {
		_ = s.tcp.Close()
	}
	s.active.Range(func(key, _ any) bool { _ = key.(net.Conn).Close(); return true })
	s.wg.Wait()
}

func (s *Service) SendText(peerID, text string) error {
	state := s.peer(peerID)
	if state == nil {
		return errors.New("IPMSG peer is offline")
	}
	return s.sendFileMessage(state, s.nextPacket(), text, "")
}

// FileOffer identifies one attachment across receipt retries and restarts.
type FileOffer struct {
	Packet                 uint64
	ID                     uint32
	TransferID, Path, Name string
	Size                   int64
	Source                 os.FileInfo // handle-based metadata retained from hashing the source
	Digest                 string
}

// RememberFile restores a verified outgoing attachment without repeating the
// invitation. The core persists its identifiers before calling this method.
func (s *Service) RememberFile(peer string, offer FileOffer) error {
	if !s.FilesAvailable() {
		return errors.New("IPMSG TCP file listener is unavailable")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.peers[peer]
	if state == nil || !state.peer.Online {
		return ErrPeerOffline
	}
	key := fileKey{packet: offer.Packet, file: offer.ID}
	if old, ok := s.files[key]; ok && (old.transferID != offer.TransferID || old.peerID != peer) {
		return errors.New("IPMSG file invitation identifiers already in use")
	}
	s.files[key] = servingFile{
		path: offer.Path, size: offer.Size, source: offer.Source, digest: offer.Digest,
		recipient: append(net.IP(nil), state.addr.IP...), peerID: peer, transferID: offer.TransferID,
	}
	return nil
}

// VerifiedFile can reuse the digest only for this same transfer, path, and
// version of the file that was previously opened and hashed in this process.
func (s *Service) VerifiedFile(peer string, offer FileOffer) bool {
	s.mu.Lock()
	entry, ok := s.files[fileKey{packet: offer.Packet, file: offer.ID}]
	s.mu.Unlock()
	return ok && entry.transferID == offer.TransferID && entry.peerID == peer && entry.path == offer.Path &&
		entry.digest == offer.Digest && sameFileVersion(entry.source, offer.Source)
}

func sameFileVersion(a, b os.FileInfo) bool {
	return a != nil && b != nil && a.Mode() == b.Mode() && a.Size() == b.Size() && a.ModTime().Equal(b.ModTime()) && os.SameFile(a, b)
}

func (s *Service) SendFileOffer(ctx context.Context, peer string, offer FileOffer, caption string) error {
	if err := s.RememberFile(peer, offer); err != nil {
		return err
	}
	if caption == "" {
		caption = offer.Name
	}
	attachment := Attachment{ID: offer.ID, Name: offer.Name, Size: offer.Size, ModTime: offer.Source.ModTime().Unix(), Kind: fileRegular}
	return s.sendConfirmed(ctx, peer, offer.Packet, caption, encodeAttachments([]Attachment{attachment}), offer.TransferID)
}

// DownloadFile requests a visible attachment and streams its remaining bytes
// into dst. The caller owns destination creation, validation and durable state.
func (s *Service) DownloadFile(ctx context.Context, peerID string, packetNumber uint64, fileID uint32,
	size, offset int64, dst io.Writer, progress func(done int64)) (string, error) {
	state := s.peer(peerID)
	if state == nil {
		return "", errors.New("IPMSG peer is offline")
	}
	if size < 0 || offset < 0 || offset > size {
		return "", errors.New("invalid IPMSG transfer range")
	}
	dialer := net.Dialer{Timeout: 8 * time.Second}
	if ip := s.cfg.BindIP; ip.IsValid() && !ip.IsUnspecified() {
		dialer.LocalAddr = &net.TCPAddr{IP: net.IP(ip.AsSlice())}
	}
	conn, err := dialer.DialContext(ctx, "tcp4", state.addr.String())
	if err != nil {
		return "", err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	request := s.buildPacket(state, s.nextPacket(), commandGetFile,
		fmt.Sprintf("%x:%x:%x:", packetNumber, fileID, offset))
	_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
	if _, err := conn.Write(request); err != nil {
		return "", err
	}
	hash := sha256.New()
	done := offset
	buffer := make([]byte, 256<<10)
	last := time.Now()
	for done < size {
		count := int64(len(buffer))
		if remain := size - done; remain < count {
			count = remain
		}
		_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
		n, readErr := conn.Read(buffer[:count])
		if n > 0 {
			if _, writeErr := dst.Write(buffer[:n]); writeErr != nil {
				return "", writeErr
			}
			_, _ = hash.Write(buffer[:n])
			done += int64(n)
			if progress != nil && time.Since(last) >= 200*time.Millisecond {
				progress(done)
				last = time.Now()
			}
		}
		if readErr != nil {
			if readErr == io.EOF && done == size {
				break
			}
			return "", readErr
		}
	}
	if progress != nil {
		progress(done)
	}
	// RELEASEFILES applies to the whole offer, which can have more attachments.
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

func (s *Service) SendFileMessage(peerID, path, text, transferID string) error {
	state := s.peer(peerID)
	if state == nil {
		return errors.New("IPMSG peer is offline")
	}
	return s.sendFileMessage(state, s.nextPacket(), text, "")
}

func (s *Service) sendFileMessage(state *peerState, number uint64, text, attachments string) error {
	data, err := s.messagePacket(state, number, text, attachments)
	if err != nil {
		return err
	}
	return s.sendToLogin(state, data)
}

// A route can change after an offer or retry was prepared. Check and send
// together with respect to the endpoint changes in the receive loop.
func (s *Service) sendToLogin(state *peerState, data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	current := s.peers[state.peer.ID]
	if current == nil || !current.peer.Online || current.addr.Port != state.addr.Port || !current.addr.IP.Equal(state.addr.IP) {
		return ErrPeerOffline
	}
	return s.sendPacket(state, data)
}

func (s *Service) buildPacket(state *peerState, number uint64, command uint32, extra string) []byte {
	version := "1"
	classic := false
	if state != nil {
		classic = state.classic
		if state.feiq {
			version = s.feiqVersion
		}
	}
	return packetStringWithVersion(version, number, s.wireUser(classic), s.cfg.Host, command, extra)
}

func (s *Service) messagePacket(state *peerState, number uint64, text, attachments string) ([]byte, error) {
	wireText := text
	if state.feiq {
		wireText = UnicodeToFeiQEmoticons(wireText)
	}
	extra := wireText
	command := uint32(commandSend) | optionUTF8 | optionSendCheck
	if attachments != "" {
		extra += "\x00" + attachments
		command |= optionFile
	}
	if state.classic {
		// Older Chinese clients do not advertise UTF-8, or explicitly use GBK/GB18030.
		if state.feiq {
			extra = encodeGBKBestEffort(extra)
		} else {
			var err error
			extra, err = simplifiedchinese.GBK.NewEncoder().String(extra)
			if err != nil {
				return nil, errors.New("旧版兼容编码不支持此消息中的部分字符")
			}
		}
		command &^= optionUTF8
	}
	return s.buildPacket(state, number, command, extra), nil
}

// SendNudge sends a FeiQ window shake (command 209 = 0xD1) to an online FeiQ peer.
func (s *Service) SendNudge(peerID string) error {
	state := s.peer(peerID)
	if state == nil {
		return ErrPeerOffline
	}
	if !state.feiq {
		return errors.New("对方客户端不支持飞秋窗口抖动")
	}
	return s.sendToLogin(state, s.buildPacket(state, s.nextPacket(), commandFeiQKnock, ""))
}

// SendTyping sends FeiQ typing state (0x79 start / 0x7a stop) to an online FeiQ
// peer. Non-FeiQ classic IPMSG peers and offline peers are silently skipped.
func (s *Service) SendTyping(peerID string, active bool) error {
	state := s.peer(peerID)
	if state == nil || !state.feiq {
		return nil
	}
	cmd := uint32(commandFeiQTypingStop)
	if active {
		cmd = commandFeiQTypingStart
	}
	return s.sendToLogin(state, s.buildPacket(state, s.nextPacket(), cmd, ""))
}

// ReleaseFiles notifies the sender that an offered file or folder was rejected/cancelled.
func (s *Service) ReleaseFiles(peerID string, packetNumber uint64) error {
	state := s.peer(peerID)
	if state == nil {
		return ErrPeerOffline
	}
	return s.sendToLogin(state, s.buildPacket(state, s.nextPacket(), commandReleaseFiles, strconv.FormatUint(packetNumber, 10)))
}

// SendInlineImage delivers an inline chat image to a FeiQ peer via text token
// "/~#><id><B~" followed by 512-byte 0x2000C0 DIB chunks.
func (s *Service) SendInlineImage(ctx context.Context, peerID string, packetNumber uint64, caption string, imgBytes []byte) error {
	state := s.peer(peerID)
	if state == nil {
		return ErrPeerOffline
	}
	if !state.feiq {
		return errors.New("对方客户端不支持飞秋内联图片")
	}
	dib, err := encodeImageToFeiQDIB(imgBytes)
	if err != nil {
		return err
	}
	sum := sha256.Sum256(dib)
	imgID := fmt.Sprintf("%08x", uint32(sum[0])<<24|uint32(sum[1])<<16|uint32(sum[2])<<8|uint32(sum[3]))
	if imgID == "00000000" {
		imgID = "00000001"
	}
	token := fmt.Sprintf("/~#>%s<B~", imgID)
	text := token
	if strings.TrimSpace(caption) != "" {
		text = caption + "\r\n" + token
	}
	if err := s.sendConfirmed(ctx, peerID, packetNumber, text, "", ""); err != nil {
		return err
	}
	total := len(dib)
	totalChunks := (total + feiqImageChunkBytes - 1) / feiqImageChunkBytes
	for i := 0; i < totalChunks; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		off := i * feiqImageChunkBytes
		end := min(off+feiqImageChunkBytes, total)
		chunk := dib[off:end]
		header := fmt.Sprintf("%s|%d|%d|%d|%d|%d|1|0|0|00000000#\x00",
			imgID, total, off, totalChunks, i+1, len(chunk))
		payload := make([]byte, len(header)+len(chunk))
		copy(payload, header)
		copy(payload[len(header):], chunk)
		wire := packetBytesWithVersion(s.feiqVersion, s.nextPacket(), s.wireUser(true), s.cfg.Host,
			commandFeiQImage|optionFile, payload)
		if err := s.sendToLogin(state, wire); err != nil {
			return err
		}
		if i+1 < totalChunks && (i+1)%8 == 0 {
			time.Sleep(2 * time.Millisecond)
		}
	}
	return nil
}

// SendQunMessage broadcasts a basic FeiQ QUNMSGMARK message to target online FeiQ peers.
func (s *Service) SendQunMessage(peerIDs []string, qunID, text string) error {
	extra, err := encodeFeiQQunPayload(qunID, text)
	if err != nil {
		return err
	}
	sent := 0
	for _, peerID := range peerIDs {
		state := s.peer(peerID)
		if state == nil || !state.feiq {
			continue
		}
		pkt := packetStringWithVersion(s.feiqVersion, s.nextPacket(), s.wireUser(true), s.cfg.Host, commandFeiQQunMsg, extra)
		if err := s.sendToLogin(state, pkt); err == nil {
			sent++
		}
	}
	if sent == 0 {
		return ErrPeerOffline
	}
	return nil
}

func (s *Service) wireUser(classic bool) string {
	name := s.cfg.User
	if !classic {
		return name
	}
	encoded, err := simplifiedchinese.GBK.NewEncoder().String(name)
	if err != nil {
		return "GoIM"
	}
	return encoded
}

func (s *Service) readUDP() {
	defer s.wg.Done()
	buffer := make([]byte, 128<<10)
	for {
		count, from, err := s.udp.ReadFromUDP(buffer)
		if err != nil {
			return
		}
		payload := append([]byte(nil), buffer[:count]...)
		s.handleDatagram(payload, from)
	}
}

func (s *Service) handleDatagram(data []byte, from *net.UDPAddr) {
	message, err := parsePacket(data)
	if err != nil {
		if s.cfg.Trace != nil {
			s.cfg.Trace(fmt.Sprintf("rx invalid from=%v len=%d err=%v", from, len(data), err))
		}
		return
	}
	if strings.EqualFold(message.Host, s.cfg.Host) && message.Sender == s.cfg.User {
		return
	}
	if s.cfg.Trace != nil {
		extraPreview := message.Extra
		if len(extraPreview) > 120 {
			extraPreview = extraPreview[:120]
		}
		s.cfg.Trace(fmt.Sprintf("rx from=%v ver=%q num=%d sender=%q host=%q cmd=0x%x base=0x%x len=%d extra=%q",
			from, message.rawVersion, message.Number, message.Sender, message.Host, message.Command, message.baseCommand(), len(data), extraPreview))
	}
	if strings.Contains(message.Extra, goIMDiscoveryMarker) &&
		(message.baseCommand() == commandEntry || message.baseCommand() == commandAnswer || message.baseCommand() == commandExit || message.baseCommand() == commandAbsence || message.baseCommand() == commandGetInfo || message.baseCommand() == commandSendInfo) {
		return
	}
	base := message.baseCommand()
	if base == commandGetInfo || base == commandSendInfo {
		s.handleInfo(message, from)
		return
	}
	if base == commandReceived {
		s.receiveMessageReceipt(message, from)
		return
	}
	if base == commandGetAbsenceInfo {
		s.handleGetAbsenceInfo(message, from)
		return
	}
	if base == commandSendAbsence {
		s.handleSendAbsenceInfo(message, from)
		return
	}
	if base == commandFeiQImage {
		s.handleFeiQImage(message, data, from)
		return
	}
	if base == commandFeiQTypingStart || base == commandFeiQTypingStop {
		id := peerID(message.Host, message.Sender)
		s.mu.Lock()
		state := s.peers[id]
		ok := state != nil && state.peer.Online && state.feiq && state.addr != nil && state.addr.IP.Equal(from.IP)
		if ok {
			state.seen = time.Now()
		}
		s.mu.Unlock()
		if ok && s.cfg.Callbacks.Typing != nil {
			s.cfg.Callbacks.Typing(id, base == commandFeiQTypingStart)
		}
		return
	}
	if base == commandFeiQImageAck || base == commandFeiQAnsKnock ||
		base == commandNoop || message.Command == commandFeiQUserInfo {
		s.touchPeer(peerID(message.Host, message.Sender), from)
		return
	}
	if base == commandReadMsg {
		s.handleReadReceipt(message, from)
		return
	}
	if base == commandReleaseFiles {
		s.handleReleaseFiles(message, from)
		return
	}
	// FeiQ's 616 (0x268) uses base 0x68 with bit 0x200 set; option flags in
	// either word (e.g. optionSendCheck 0x100, optionUTF8 0x800000) must not
	// hide a group message.
	isQunCmd := (base == commandFeiQQunMsg&0xff && message.Command&0x200 != 0) || base == commandFeiQQunMsgAlt
	switch {
	case base == commandEntry || base == commandAnswer || base == commandAbsence || base == commandExit || base == commandSend:
	case base == commandFeiQKnock:
	case isQunCmd:
	default:
		return
	}
	id := peerID(message.Host, message.Sender)
	peer := Peer{
		ID: id, Name: message.Sender, Host: message.Host,
		Address: from.String(), Online: true,
		Away: message.has(optionAbsence), Neiwangtong: message.isNeiwangtong(),
		FeiQ: message.isFeiQ(), MAC: message.feiq.MAC, ClientVersion: message.feiq.Version,
	}
	presence := base == commandEntry || base == commandAnswer || base == commandAbsence
	if presence {
		nickname, group, away, busy := parsePresenceExtra(message.Extra, message.has(optionUTF8), message.has(optionAbsence))
		if strings.TrimSpace(nickname) != "" {
			peer.Name = nickname
		}
		if group != "" {
			peer.Group = group
		}
		peer.Away, peer.Busy = away, busy
		if _, _, extra := strings.Cut(message.Extra, "\x00"); extra && message.has(optionCapUTF8) {
			for line := range strings.SplitSeq(message.Extra, "\n") {
				if name, ok := strings.CutPrefix(line, "NN:"); ok && utf8.ValidString(name) && strings.TrimSpace(name) != "" {
					peer.Name = name
					break
				}
			}
		}
	}
	s.mu.Lock()
	address := from.AddrPort()
	address = netip.AddrPortFrom(address.Addr().Unmap(), address.Port())
	if s.byAddr == nil {
		s.byAddr = make(map[netip.AddrPort]string)
	}
	var previous []Peer
	if base != commandExit {
		if otherID := s.byAddr[address]; otherID != "" && otherID != id {
			if other := s.peers[otherID]; other != nil && other.peer.Online &&
				other.addr.Port == from.Port && other.addr.IP.Equal(from.IP) {
				other.peer.Online = false
				previous = append(previous, other.peer)
			}
			delete(s.byAddr, address)
		}
	}
	state := s.peers[id]
	wasOnline := state != nil && state.peer.Online
	manualProbe := len(s.probes[address]) != 0
	probing := manualProbe
	if state == nil {
		state = &peerState{addr: new(net.UDPAddr)}
		s.peers[id] = state
	} else {
		if state.addr != nil && state.addr.IP != nil {
			oldAddr := state.addr.AddrPort()
			oldAddr = netip.AddrPortFrom(oldAddr.Addr().Unmap(), oldAddr.Port())
			if oldAddr != address && s.byAddr[oldAddr] == id {
				delete(s.byAddr, oldAddr)
			}
		}
		if !presence {
			// A text/knock/qun packet names the login, not necessarily the display nickname.
			peer.Name, peer.Away, peer.Busy = state.peer.Name, state.peer.Away, state.peer.Busy
			peer.Group, peer.Signature = state.peer.Group, state.peer.Signature
			peer.Neiwangtong = peer.Neiwangtong || state.peer.Neiwangtong
			peer.FeiQ = peer.FeiQ || state.peer.FeiQ
		} else {
			if peer.Group == "" {
				peer.Group = state.peer.Group
			}
			peer.Signature = state.peer.Signature
		}
		if peer.MAC == "" {
			peer.MAC = state.peer.MAC
		}
		if peer.ClientVersion == "" {
			peer.ClientVersion = state.peer.ClientVersion
		}
	}
	if base == commandExit {
		peer.Online = false
		if s.byAddr[address] == id {
			delete(s.byAddr, address)
		}
	} else {
		s.byAddr[address] = id
	}
	state.peer = peer
	state.addr.IP = append(net.IP(nil), from.IP...)
	state.addr.Port = from.Port
	state.seen = time.Now()
	if manualProbe {
		state.manualProbed = true
		state.probed = true
	} else if s.recentUnicastProbes != nil {
		if fromAddr, ok := netip.AddrFromSlice(from.IP); ok {
			fromAddr = fromAddr.Unmap()
			if probedAt, found := s.recentUnicastProbes[fromAddr]; found && time.Since(probedAt) <= 30*time.Second {
				// Only treat unicast-probed peers outside local broadcast subnets
				// (or on a non-default port) as cross-subnet probed peers; local-LAN
				// peers already receive broadcasts and must keep staggered answers.
				if from.Port != s.cfg.Port || !s.isLocalBroadcastIPLocked(fromAddr) {
					probing = true
					state.probed = true
				}
			}
		}
	}
	if base == commandEntry || base == commandAnswer || base == commandAbsence {
		state.classic = !message.has(optionCapUTF8) && !message.has(optionUTF8)
	}
	state.feiq = state.feiq || message.isFeiQ()
	state.classic = state.classic || state.feiq || message.isNeiwangtong()
	s.mu.Unlock()
	if s.cfg.Callbacks.Peer != nil {
		for _, peer := range previous {
			s.cfg.Callbacks.Peer(peer)
		}
		s.cfg.Callbacks.Peer(peer)
	}
	// Keep discovery requests flag-free for classic peers. Advertise file
	// support in the reply, including when a peer first answers our discovery.
	nativePresence := presence && peer.Neiwangtong && s.prefersNative(address.Addr())
	if base == commandEntry && !nativePresence && !probing {
		s.answerLater(id)
	} else if nativePresence || base == commandEntry || base == commandAnswer && (!wasOnline || probing) && s.FilesAvailable() {
		s.answer(s.peer(id))
	}
	if presence {
		s.notifyProbes(address, peer)
	}

	if isQunCmd {
		if qunID, body, ok := parseFeiQQunPayload(message.Extra, message.has(optionUTF8)); ok {
			if body != "" && s.cfg.Callbacks.QunMessage != nil {
				s.cfg.Callbacks.QunMessage(QunMessage{QunID: qunID, SenderPeerID: id, SenderName: peer.Name, Packet: message.Number, Text: body})
			}
			if message.has(optionSendCheck) {
				if st := s.peer(id); st != nil {
					_ = s.sendPacket(st, s.buildPacket(st, s.nextPacket(), commandReceived, strconv.FormatUint(message.Number, 10)))
				}
			}
		}
		return
	}

	switch base {
	case commandFeiQKnock:
		if st := s.peer(id); st != nil {
			_ = s.sendPacket(st, s.buildPacket(st, s.nextPacket(), commandFeiQAnsKnock, ""))
		}
		if cb := s.cfg.Callbacks.Nudge; cb != nil {
			cb(id)
		}
	case commandSend:
		if qunID, body, ok := parseFeiQQunPayload(message.Extra, message.has(optionUTF8)); ok {
			if body != "" && s.cfg.Callbacks.QunMessage != nil {
				s.cfg.Callbacks.QunMessage(QunMessage{QunID: qunID, SenderPeerID: id, SenderName: peer.Name, Packet: message.Number, Text: body})
			}
			if message.has(optionSendCheck) {
				if st := s.peer(id); st != nil {
					_ = s.sendPacket(st, s.buildPacket(st, s.nextPacket(), commandReceived, strconv.FormatUint(message.Number, 10)))
				}
			}
			return
		}
		if s.cfg.Callbacks.Message == nil {
			return
		}
		text, files := decodeMessage(message.Extra, message.has(optionUTF8))
		var imageTokens []string
		if peer.FeiQ || message.isFeiQ() {
			text = stripFeiQFont(text)
			text, imageTokens = extractFeiQImageTokens(text)
			text = FeiQEmoticonsToUnicode(text)
		}
		text = normalizeLegacyLineEndings(text)
		var attachments []Attachment
		if files != "" && message.has(optionFile) {
			attachments = decodeAttachments(files)
			if len(attachments) == 0 && text == "" && len(imageTokens) == 0 {
				return
			}
		}
		if text == "" && len(attachments) == 0 {
			// Image-only message: still acknowledge receipt so FeiQ knows delivery succeeded.
			if len(imageTokens) > 0 && message.has(optionSendCheck) {
				if st := s.peer(id); st != nil {
					_ = s.sendPacket(st, s.buildPacket(st, s.nextPacket(), commandReceived, strconv.FormatUint(message.Number, 10)))
				}
			}
			return
		}
		if s.cfg.Callbacks.Message(id, message.Number, text, attachments) != nil {
			return
		}
		if message.has(optionSendCheck) {
			state := s.peer(id)
			if state == nil {
				return
			}
			_ = s.sendPacket(state, s.buildPacket(state, s.nextPacket(),
				commandReceived, strconv.FormatUint(message.Number, 10)))
		}
	}
}

func (s *Service) touchPeer(id string, from *net.UDPAddr) {
	s.mu.Lock()
	if state := s.peers[id]; state != nil && state.peer.Online && state.addr.IP.Equal(from.IP) {
		state.seen = time.Now()
	}
	s.mu.Unlock()
}

func (s *Service) handleGetAbsenceInfo(message packet, from *net.UDPAddr) {
	profile := s.profile.Load()
	if profile.hidden {
		return
	}
	text := profile.signature
	if text == "" {
		if profile.busy {
			text = "忙碌中"
		} else if profile.away {
			text = "暂时离开"
		} else {
			text = "在线"
		}
	}
	id := peerID(message.Host, message.Sender)
	state := s.peer(id)
	// Answer only known contacts at their own address, so a forged request
	// cannot reflect replies at a third host.
	if state == nil || from == nil || !state.addr.IP.Equal(from.IP) {
		return
	}
	version := "1"
	command := uint32(commandSendAbsence)
	classic := true
	switch {
	case message.isFeiQ() || state.feiq:
		version = s.feiqVersion
		text = encodeGBKBestEffort(text)
	case state.classic:
		text = encodeGBKBestEffort(text)
	default:
		classic = false
		command |= optionUTF8
	}
	pkt := packetStringWithVersion(version, s.nextPacket(), s.wireUser(classic), s.cfg.Host, command, text)
	_, _ = s.udp.WriteToUDP(pkt, from)
}

func (s *Service) handleSendAbsenceInfo(message packet, from *net.UDPAddr) {
	text, _ := decodeMessage(message.Extra, message.has(optionUTF8))
	text = strings.TrimSpace(normalizeLegacyLineEndings(text))
	if text == "" || text == "无离开模式" || len(text) > 512 {
		return
	}
	id := peerID(message.Host, message.Sender)
	s.mu.Lock()
	state := s.peers[id]
	if state == nil || !state.peer.Online || !state.addr.IP.Equal(from.IP) || state.peer.Signature == text {
		s.mu.Unlock()
		return
	}
	state.peer.Signature = text
	state.seen = time.Now()
	updated := state.peer
	s.mu.Unlock()
	if s.cfg.Callbacks.Peer != nil {
		s.cfg.Callbacks.Peer(updated)
	}
}

func (s *Service) handleReadReceipt(message packet, from *net.UDPAddr) {
	id := peerID(message.Host, message.Sender)
	s.touchPeer(id, from)
	if message.has(optionSendCheck) || message.has(optionSecret) {
		if st := s.peer(id); st != nil {
			_ = s.sendPacket(st, s.buildPacket(st, s.nextPacket(), commandAnsReadMsg, strconv.FormatUint(message.Number, 10)))
		}
	}
}

func (s *Service) handleReleaseFiles(message packet, from *net.UDPAddr) {
	value, _, _ := strings.Cut(message.Extra, "\x00")
	value = strings.TrimSpace(value)
	pktNum, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		pktNum, err = strconv.ParseUint(value, 16, 64)
		if err != nil || pktNum == 0 {
			return
		}
	}
	id := peerID(message.Host, message.Sender)
	s.mu.Lock()
	if state := s.peers[id]; state != nil && state.addr.IP.Equal(from.IP) {
		state.seen = time.Now()
	}
	removed := false
	for key, entry := range s.files {
		if key.packet == pktNum && entry.peerID == id && entry.recipient.Equal(from.IP) {
			delete(s.files, key)
			removed = true
		}
	}
	s.mu.Unlock()
	if removed && s.cfg.Callbacks.FileReleased != nil {
		s.cfg.Callbacks.FileReleased(id, pktNum)
	}
}

func (s *Service) answer(state *peerState) {
	s.presenceMu.Lock()
	defer s.presenceMu.Unlock()
	profile := s.profile.Load()
	if profile.hidden || state == nil {
		return
	}
	if state.peer.Neiwangtong && s.prefersNative(state.addr.AddrPort().Addr()) {
		_ = s.sendPacket(state, s.presencePacket(profile, commandExit))
		return
	}
	if state.feiq {
		_ = s.sendPacket(state, s.feiqPresencePacket(profile, s.feiqStatusCommand(commandAnswer, profile)))
		return
	}
	_ = s.sendPacket(state, s.presencePacket(profile, s.statusCommand(commandAnswer, profile)))
}

func (s *Service) announce(command uint32) {
	if s == nil || s.udp == nil {
		return
	}
	s.presenceMu.Lock()
	defer s.presenceMu.Unlock()
	s.announcePresence(command)
}

func (s *Service) announcePresence(command uint32) {
	profile := s.profile.Load()
	if profile.hidden && command != commandExit {
		return
	}
	// Some classic clients only answer an entry with no capability flags.
	if command == commandAbsence {
		command = s.statusCommand(command, profile)
	}
	packet := s.presencePacket(profile, command)
	selective := s.hasNativePeers()
	baseCmd := command & 0xff
	if baseCmd == commandAbsence || command == commandExit || selective {
		// A known peer can be on another subnet or a non-default port.
		now := time.Now()
		s.mu.Lock()
		type targetPeer struct {
			addr netip.AddrPort
			feiq bool
		}
		onlineCount := 0
		for _, state := range s.peers {
			if state.peer.Online {
				onlineCount++
			}
		}
		skipRecent := baseCmd == commandEntry && onlineCount > 32
		var targets []targetPeer
		for _, state := range s.peers {
			if !state.peer.Online {
				continue
			}
			addr := state.addr.AddrPort()
			addr = netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port())
			if command != commandExit && state.peer.Neiwangtong && s.nativePeers[addr.Addr()] {
				continue
			}
			if skipRecent && now.Sub(state.seen) < 45*time.Second {
				continue
			}
			if baseCmd == commandEntry {
				state.lastKeepalive = now
			}
			targets = append(targets, targetPeer{addr: addr, feiq: state.feiq})
		}
		s.mu.Unlock()
		for i, target := range targets {
			if baseCmd == commandEntry && s.ctx.Err() != nil {
				return
			}
			pkt := packet
			if target.feiq {
				feiqCmd := baseCmd
				if feiqCmd != commandExit {
					feiqCmd = s.feiqStatusCommand(feiqCmd, profile)
				}
				pkt = s.feiqPresencePacket(profile, feiqCmd)
			}
			_, _ = s.udp.WriteToUDPAddrPort(pkt, target.addr)
			if baseCmd == commandEntry && (i+1)%32 == 0 && i+1 < len(targets) {
				timer := time.NewTimer(25 * time.Millisecond)
				select {
				case <-s.ctx.Done():
					timer.Stop()
					return
				case <-timer.C:
				}
			}
		}
	}
	if !s.broadcast.Load() {
		return
	}
	packet = s.discoveryPacket(profile, command)
	var withFiles []byte
	if !selective && command == commandEntry && s.FilesAvailable() {
		withFiles = s.presencePacket(profile, s.statusCommand(command, profile))
	}
	for _, address := range broadcastAddresses(s.cfg.Port, s.cfg.BindIP) {
		_, _ = s.udp.WriteToUDP(packet, address)
		if withFiles != nil {
			_, _ = s.udp.WriteToUDP(withFiles, address)
		}
	}
}

func (s *Service) statusCommand(command uint32, profile *localProfile) uint32 {
	command |= optionCapUTF8
	if s.FilesAvailable() {
		command |= optionFile
	}
	if profile.away || profile.busy {
		command |= optionAbsence
	}
	return command
}

func (s *Service) feiqStatusCommand(command uint32, profile *localProfile) uint32 {
	// Advertise file attachment capability without ENCRYPTOPT (0x400000) so FeiQ
	// sends plaintext/images/knocks directly without requiring RSA key exchange.
	if s.FilesAvailable() {
		command |= optionFile
	}
	if profile.away || profile.busy {
		command |= optionAbsence
	}
	return command
}

func (s *Service) feiqPresencePacket(profile *localProfile, command uint32) []byte {
	display := profile.name
	if profile.busy {
		display += "[忙碌]"
	} else if profile.away {
		display += "[暂离]"
	}
	name := encodeGBKBestEffort(display)
	group := encodeGBKBestEffort(profile.group)
	return packetStringWithVersion(s.feiqVersion, s.nextPacket(), s.wireUser(true), s.cfg.Host, command, name+"\x00"+group+"\x00")
}

func (s *Service) presencePacket(profile *localProfile, command uint32) []byte {
	name, err := simplifiedchinese.GBK.NewEncoder().String(profile.name)
	if err != nil {
		name = "GoIM"
	}
	// Optional legacy group, followed by the UTF-8 nickname extension. The
	// marker keeps native GoIM peers out of the legacy contact list.
	group := ""
	if profile.group != "" {
		group = encodeGBKBestEffort(profile.group)
	}
	user := s.wireUser(true)
	return packetString(s.nextPacket(), user, s.cfg.Host, command, name+"\x00"+group+"\x00\nNN:"+profile.name+goIMDiscoveryMarker)
}

// Probe sends a unicast entry from the actual legacy service port. Some
// clients ignore otherwise valid discovery packets from an ephemeral port.
func (s *Service) Probe(ctx context.Context, address netip.AddrPort) (Peer, error) {
	ip := address.Addr().Unmap()
	if !ip.Is4() || ip.IsUnspecified() || ip.IsMulticast() || ip == netip.AddrFrom4([4]byte{255, 255, 255, 255}) || address.Port() == 0 {
		return Peer{}, errors.New("IPMSG requires a unicast IPv4 address")
	}
	address = netip.AddrPortFrom(ip, address.Port())
	s.mu.Lock()
	if s.nativePeers[ip] {
		for _, state := range s.peers {
			if state.peer.Online && state.peer.Neiwangtong && state.addr.Port == int(address.Port()) && state.addr.IP.Equal(ip.AsSlice()) {
				peer := state.peer
				s.mu.Unlock()
				return peer, ErrNativePreferred
			}
		}
	}
	s.mu.Unlock()
	profile := s.profile.Load()
	if profile.hidden {
		return Peer{}, errors.New("IPMSG discovery is unavailable while invisible")
	}
	done := make(chan Peer, 1)
	s.mu.Lock()
	s.probes[address] = append(s.probes[address], done)
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		waiters := slices.DeleteFunc(s.probes[address], func(ch chan Peer) bool { return ch == done })
		if len(waiters) == 0 {
			delete(s.probes, address)
		} else {
			s.probes[address] = waiters
		}
		s.mu.Unlock()
	}()
	for range 3 {
		s.presenceMu.Lock()
		command := uint32(commandEntry)
		if s.prefersNative(address.Addr()) {
			command = commandGetInfo
		}
		_, err := s.udp.WriteToUDPAddrPort(s.presencePacket(profile, command), address)
		s.presenceMu.Unlock()
		if err != nil {
			return Peer{}, err
		}
		timer := time.NewTimer(700 * time.Millisecond)
		select {
		case peer := <-done:
			timer.Stop()
			if peer.Neiwangtong && s.prefersNative(address.Addr()) {
				return peer, ErrNativePreferred
			}
			return peer, nil
		case <-ctx.Done():
			timer.Stop()
			return Peer{}, ctx.Err()
		case <-s.ctx.Done():
			timer.Stop()
			return Peer{}, s.ctx.Err()
		case <-timer.C:
		}
	}
	return Peer{}, context.DeadlineExceeded
}

func (s *Service) heartbeat() {
	defer s.wg.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			s.announce(commandEntry)
			s.keepaliveCrossSubnetPeers()
			s.markStalePeersOffline()
		case <-s.ctx.Done():
			return
		}
	}
}

// ProbeUnicast sends a single non-blocking unicast BR_ENTRY packet to a
// persisted cross-subnet peer so it can reply with ANSENTRY and come back
// online after a restart without waiting for local-subnet broadcasts.
func (s *Service) ProbeUnicast(address netip.AddrPort, feiq bool) {
	if s.ctx.Err() != nil || !address.IsValid() || !address.Addr().Unmap().Is4() || address.Port() == 0 {
		return
	}
	ip := address.Addr().Unmap()
	if ip.IsUnspecified() || ip.IsMulticast() {
		return
	}
	s.presenceMu.Lock()
	defer s.presenceMu.Unlock()
	profile := s.profile.Load()
	if profile.hidden {
		return
	}
	target := netip.AddrPortFrom(ip, address.Port())
	now := time.Now()
	s.mu.Lock()
	if s.recentUnicastProbes == nil {
		s.recentUnicastProbes = make(map[netip.Addr]time.Time)
	}
	if len(s.recentUnicastProbes) >= 4096 {
		for k, ts := range s.recentUnicastProbes {
			if now.Sub(ts) > 30*time.Second {
				delete(s.recentUnicastProbes, k)
			}
		}
		if len(s.recentUnicastProbes) >= 4096 {
			clear(s.recentUnicastProbes)
		}
	}
	s.recentUnicastProbes[ip] = now
	s.mu.Unlock()
	var pkt []byte
	if feiq {
		pkt = s.feiqPresencePacket(profile, s.feiqStatusCommand(commandEntry, profile))
	} else {
		pkt = s.presencePacket(profile, commandEntry)
	}
	_, _ = s.udp.WriteToUDPAddrPort(pkt, target)
}

// keepaliveCrossSubnetPeers sends unicast keepalive probes to manually-connected
// or non-broadcast peers so cross-subnet FeiQ/IPMSG contacts stay online past 3m.
func (s *Service) keepaliveCrossSubnetPeers() {
	s.presenceMu.Lock()
	defer s.presenceMu.Unlock()
	profile := s.profile.Load()
	if profile.hidden {
		return
	}
	broadcastOff := !s.broadcast.Load()
	now := time.Now()
	s.mu.Lock()
	type target struct {
		addr netip.AddrPort
		feiq bool
	}
	var targets []target
	onlineCount := 0
	for _, state := range s.peers {
		if state.peer.Online {
			onlineCount++
		}
	}
	for _, state := range s.peers {
		if !state.peer.Online {
			continue
		}
		addr := state.addr.AddrPort()
		addr = netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port())
		if state.peer.Neiwangtong && s.nativePeers[addr.Addr()] {
			continue
		}
		needsUnicast := state.manualProbed || broadcastOff || addr.Port() != uint16(s.cfg.Port) ||
			(state.probed && !s.isLocalBroadcastIPLocked(addr.Addr()))
		if !needsUnicast {
			continue
		}
		// Skip peers already probed by announcePresence in the same heartbeat tick.
		if !state.lastKeepalive.IsZero() && now.Sub(state.lastKeepalive) < 20*time.Second {
			continue
		}
		// Stale threshold is 3m; skip peers that already spoke very recently
		// unless there are only a few online peers.
		if onlineCount > 32 && now.Sub(state.seen) < 45*time.Second {
			continue
		}
		state.lastKeepalive = now
		targets = append(targets, target{addr: addr, feiq: state.feiq})
	}
	s.mu.Unlock()
	for i, t := range targets {
		if s.ctx.Err() != nil {
			return
		}
		var pkt []byte
		if t.feiq {
			pkt = s.feiqPresencePacket(profile, s.feiqStatusCommand(commandEntry, profile))
		} else {
			pkt = s.presencePacket(profile, commandEntry)
		}
		_, _ = s.udp.WriteToUDPAddrPort(pkt, t.addr)
		if (i+1)%32 == 0 && i+1 < len(targets) {
			timer := time.NewTimer(25 * time.Millisecond)
			select {
			case <-s.ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
		}
	}
}

func (s *Service) isLocalBroadcastIPLocked(ip netip.Addr) bool {
	if !s.broadcast.Load() || !ip.Is4() || ip.IsLoopback() {
		return false
	}
	now := time.Now()
	if now.Sub(s.localSubnetsAt) > 15*time.Second {
		s.localSubnets = localBroadcastPrefixes(s.cfg.BindIP)
		s.localSubnetsAt = now
	}
	for _, prefix := range s.localSubnets {
		if prefix.Contains(ip) {
			return true
		}
	}
	return false
}

func localBroadcastPrefixes(bind netip.Addr) []netip.Prefix {
	var prefixes []netip.Prefix
	interfaces, _ := net.Interfaces()
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 || iface.Flags&net.FlagBroadcast == 0 {
			continue
		}
		addresses, _ := iface.Addrs()
		for _, address := range addresses {
			prefix, err := netip.ParsePrefix(address.String())
			if err != nil || !prefix.Addr().Is4() || prefix.Bits() >= 31 {
				continue
			}
			if bind.IsValid() && !bind.IsUnspecified() && prefix.Addr() != bind {
				continue
			}
			prefixes = append(prefixes, prefix.Masked())
		}
	}
	return prefixes
}

func (s *Service) markStalePeersOffline() {
	now := time.Now()
	var offline []Peer
	s.mu.Lock()
	for id, state := range s.peers {
		if state.peer.Online && now.Sub(state.seen) > 3*time.Minute {
			state.peer.Online = false
			if state.addr != nil && state.addr.IP != nil {
				addr := state.addr.AddrPort()
				addr = netip.AddrPortFrom(addr.Addr().Unmap(), addr.Port())
				if s.byAddr[addr] == id {
					delete(s.byAddr, addr)
				}
			}
			offline = append(offline, state.peer)
		}
	}
	s.mu.Unlock()
	if s.cfg.Callbacks.Peer != nil {
		for _, peer := range offline {
			s.cfg.Callbacks.Peer(peer)
		}
	}
}

func (s *Service) peer(id string) *peerState {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.peers[id]
	if state == nil || !state.peer.Online {
		return nil
	}
	return &peerState{peer: state.peer, classic: state.classic, feiq: state.feiq, probed: state.probed, manualProbed: state.manualProbed, addr: &net.UDPAddr{
		IP: append(net.IP(nil), state.addr.IP...), Port: state.addr.Port,
	}}
}

func (s *Service) sendPacket(state *peerState, data []byte) error {
	if state == nil || state.addr == nil || state.addr.IP == nil {
		return errors.New("IPMSG peer address is unavailable")
	}
	_, err := s.udp.WriteToUDP(data, state.addr)
	return err
}

func (s *Service) nextPacket() uint64 {
	for {
		number := s.packet.Add(1)
		if number != 0 {
			return number
		}
	}
}

func (s *Service) acceptFiles() {
	defer s.wg.Done()
	for {
		conn, err := s.tcp.Accept()
		if err != nil {
			return
		}
		select {
		case s.slots <- struct{}{}:
			s.active.Store(conn, struct{}{})
			s.wg.Add(1)
			go func() {
				defer s.wg.Done()
				defer func() { s.active.Delete(conn); <-s.slots }()
				defer conn.Close()
				if s.ctx.Err() == nil {
					s.serveFile(conn)
				}
			}()
		default:
			_ = conn.Close()
		}
	}
}

func (s *Service) serveFile(conn net.Conn) {
	_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	request, err := readRequest(conn)
	if err != nil {
		return
	}
	packet, err := parsePacket(request)
	if err != nil {
		return
	}
	base := packet.baseCommand()
	if base != commandGetFile && base != commandGetDirFiles {
		return
	}
	var number uint64
	var fileID uint32
	var offset int64
	if base == commandGetDirFiles {
		number, fileID, err = parseDirRequest(packet.Extra)
	} else {
		number, fileID, offset, err = parseFileRequest(packet.Extra)
	}
	if err != nil {
		return
	}
	s.mu.Lock()
	entry, ok := s.files[fileKey{packet: number, file: fileID}]
	s.mu.Unlock()
	address, isTCP := conn.RemoteAddr().(*net.TCPAddr)
	if !ok || !isTCP || !entry.recipient.Equal(address.IP) || !s.fileRecipientOnline(entry) {
		return
	}
	if s.cfg.Callbacks.AllowFile != nil && !s.cfg.Callbacks.AllowFile(entry.transferID) {
		return
	}
	if base == commandGetDirFiles {
		if !entry.directory {
			return
		}
		s.serveDirectory(conn, number, fileID, entry)
		return
	}
	if entry.directory || offset > entry.size {
		return
	}
	progress := s.cfg.Callbacks.FileProgress
	report := func(done int64, complete bool, err error) {
		if progress != nil {
			progress(number, fileID, done, entry.size, complete, err)
		}
	}
	file, err := os.Open(entry.path)
	if err != nil {
		report(offset, false, errors.New("无法打开兼容传输的源文件"))
		return
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !sameFileVersion(entry.source, info) {
		report(offset, false, errors.New("源文件已变化，请重新发送"))
		return
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		report(offset, false, errors.New("无法定位兼容传输的文件偏移"))
		return
	}
	// Some clients start downloading without sending the UDP delivery receipt.
	s.confirmFileRequest(number, entry)
	if requested := s.cfg.Callbacks.FileRequested; requested != nil {
		requested(entry.transferID)
	}
	done := offset
	if done < entry.size {
		report(done, false, nil)
	}
	last := time.Now()
	for done < entry.size {
		if s.ctx.Err() != nil || !s.fileRecipientOnline(entry) || s.cfg.Callbacks.AllowFile != nil && !s.cfg.Callbacks.AllowFile(entry.transferID) {
			return
		}
		// Limit idle writes, not total duration: a large file can take minutes.
		_ = conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
		written, err := io.CopyN(conn, file, min(256<<10, entry.size-done))
		done += written
		if err != nil {
			report(done, false, errors.New("对方断开了文件连接，可重新接收"))
			return
		}
		if done < entry.size && time.Since(last) >= 200*time.Millisecond {
			report(done, false, nil)
			last = time.Now()
		}
	}
	report(done, true, nil)
}

func (s *Service) fileRecipientOnline(entry servingFile) bool {
	peer := s.peer(entry.peerID)
	return peer != nil && entry.recipient.Equal(peer.addr.IP)
}

func readRequest(conn net.Conn) ([]byte, error) {
	buffer := make([]byte, 0, 512)
	chunk := make([]byte, 512)
	for len(buffer) < 64<<10 {
		count, err := conn.Read(chunk)
		if count > 0 {
			buffer = append(buffer, chunk[:count]...)
			if i := bytes.IndexAny(buffer, "\x00\n\r"); i >= 0 {
				return buffer[:i], nil
			}
			// Some legacy clients (including FeiQ 2013 and Neiwangtong 3.4) omit
			// the NUL after the trailing colon and leave the socket open for the data.
			if buffer[len(buffer)-1] == ':' || buffer[len(buffer)-1] == '<' {
				if p, err := parsePacket(buffer); err == nil {
					switch p.baseCommand() {
					case commandGetFile:
						if _, _, _, err := parseFileRequest(p.Extra); err == nil {
							return buffer, nil
						}
					case commandGetDirFiles:
						if _, _, err := parseDirRequest(p.Extra); err == nil {
							return buffer, nil
						}
					}
				}
			}
		}
		if err != nil {
			return buffer, err
		}
	}
	return nil, errors.New("IPMSG file request is too large")
}

func (s *Service) report(err error) {
	if err != nil && s.cfg.Callbacks.Error != nil {
		s.cfg.Callbacks.Error(err)
	}
}

func broadcastAddresses(port int, bind netip.Addr) []*net.UDPAddr {
	byHost := make(map[string]*net.UDPAddr)
	if !bind.IsValid() || bind.IsUnspecified() {
		byHost["255.255.255.255"] = &net.UDPAddr{IP: net.IPv4bcast, Port: port}
	}
	interfaces, _ := net.Interfaces()
	for _, network := range interfaces {
		if network.Flags&net.FlagUp == 0 || network.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, _ := network.Addrs()
		for _, address := range addresses {
			ip, network4, err := net.ParseCIDR(address.String())
			if err != nil || ip.To4() == nil {
				continue
			}
			if bind.IsValid() && !bind.IsUnspecified() && !ip.Equal(net.IP(bind.AsSlice())) {
				continue
			}
			broadcast := make(net.IP, len(network4.IP))
			for i := range network4.IP {
				broadcast[i] = network4.IP[i] | ^network4.Mask[i]
			}
			byHost[broadcast.String()] = &net.UDPAddr{IP: broadcast, Port: port}
		}
	}
	out := make([]*net.UDPAddr, 0, len(byHost))
	for _, address := range byHost {
		out = append(out, address)
	}
	return out
}
