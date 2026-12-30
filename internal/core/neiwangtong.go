package core

import (
	"context"
	"errors"
	"fmt"
	"log"
	"mime"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

const transportNWT = domain.TransportNeiwangtong

const neiwangtongLargeFileSize = 1 << 32

func (p *persisted) neiwangtongAttachmentSizeError(conv domain.Conversation, size int64) error {
	if size < neiwangtongLargeFileSize {
		return nil
	}
	if conv.Kind == "direct" {
		peer := p.State.Peer(conv.PeerID)
		if peer.Transport == transportNWT {
			return neiwangtongLargeFileError(peer, true)
		}
	}
	if conv.Kind == "group" && p.NativeGroups[conv.GroupID].WireID != "" {
		return neiwangtongLargeFileError(domain.Peer{}, false)
	}
	return nil
}

func neiwangtongLargeFileError(peer domain.Peer, directFile bool) error {
	if !directFile {
		return errors.New("内网通仅支持在单聊中发送 4 GiB 及以上的普通文件，请拆分后重发")
	}
	if peer.Transport != transportNWT || peer.Version != "3.4.3055" {
		return errors.New("当前内网通版本的单个文件需小于 4 GiB，请拆分后重发")
	}
	return nil
}

func neiwangtongTransferSizeError(state *domain.State, t domain.Transfer, file domain.File) error {
	if file.Size < neiwangtongLargeFileSize || file.Folder {
		return nil // the directory protocol checks each entry separately
	}
	conv := state.Conversation(t.ConversationID)
	directFile := conv.Kind == "direct" && conv.PeerID == t.PeerID &&
		!t.FromShare && !file.Shared && !file.ShareFolder && !file.InlineImage
	return neiwangtongLargeFileError(state.Peer(t.PeerID), directFile)
}

var errNeedsGoIMConnection = errors.New("已发现 GoIM 设备，但尚未建立 GoIM 连接")

func (n *Node) connectNeiwangtong(address string) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil || !target.Addr().Unmap().Is4() {
		return errors.New("内网通连接需要 IPv4 地址，例如 192.168.1.20:9011")
	}
	n.mu.Lock()
	service := n.neiwangtong
	n.mu.Unlock()
	if service == nil {
		return errors.New("内网通互通服务未开启，请先在设置中启用")
	}
	peer, err := service.ProbePeer(n.ctx, target, 9012, 9013)
	if err != nil {
		return fmt.Errorf("连接内网通设备 %s 失败: %w", target, err)
	}
	n.mu.Lock()
	knownGoIM := goIMPeerForNativeID(&n.data.State, peer.ID) != ""
	n.mu.Unlock()
	if peer.GoIM || knownGoIM {
		return errNeedsGoIMConnection
	}
	if peer.ID != "" && target.Port() != 0 {
		_ = n.durable(func(p *persisted) []pending {
			if p.CompatDiscoveryPorts == nil {
				p.CompatDiscoveryPorts = make(map[string]uint16)
			}
			p.CompatDiscoveryPorts[peer.ID] = target.Port()
			return nil
		})
	}
	return nil
}

func (n *Node) newNeiwangtong(port int, live *atomic.Bool) (*neiwangtong.Service, error) {
	s := n.snapshot(false)
	name := strings.TrimSpace(s.Settings.Nickname)
	if name == "" {
		name = "GoIM"
	}
	var bind netip.Addr
	if address, ok := n.listener.Addr().(*net.TCPAddr); ok {
		ip := address.AddrPort().Addr().Unmap()
		if ip.Is4() && !ip.IsUnspecified() {
			bind = ip
		}
	}

	avatarBytes := neiwangtongStaticAvatarBytes(s.Self.Avatar)

	var trace func(string)
	if strings.TrimSpace(os.Getenv("GOIM_NWT_TRACE")) == "1" {
		trace = func(line string) {
			log.Printf("neiwangtong: %s", line)
		}
	}

	var service *neiwangtong.Service
	service, err := neiwangtong.Start(neiwangtong.Config{
		Diagnostics:      n.diag,
		ID:               nativeIDForGoIM(s.Self.ID),
		GoIM:             true,
		Profile:          nativeLocalProfile(s.Self, name, s.Settings),
		DiscoveryPort:    port,
		ControlPort:      domain.NeiwangtongControlPort,
		TransferPort:     9013,
		EnableFolders:    true,
		BindIP:           bind,
		AvatarPNG:        avatarBytes,
		DisableBroadcast: true,
		Trace:            trace,
		AllowRemote: func(remote netip.AddrPort) bool {
			return n.allowedRemote(net.UDPAddrFromAddrPort(remote))
		},
		CanServeGroupFile: func(peer, group string) bool {
			return live.Load() && n.canServeNativeGroupFile(peer, group)
		},
		Interface: func() string {
			n.mu.Lock()
			defer n.mu.Unlock()
			name := n.data.State.Settings.Network
			if name == "auto" {
				return ""
			}
			return name
		},
		Callbacks: neiwangtong.Callbacks{
			GroupAvatar: func(peer, digest string) []byte {
				if !live.Load() {
					return nil
				}
				return n.serveNativeGroupAvatar(peer, digest)
			},
			GroupPhoto: func(peer, room, digest string, version uint64) {
				if live.Load() {
					n.receiveNativeGroupPhoto(peer, room, digest, version)
				}
			},
			GroupInfo: func(peerID string, info neiwangtong.GroupInviteInfo) {
				if live.Load() {
					n.receiveNeiwangtongGroupInfo(peerID, info)
				}
			},
			Peer: func(p neiwangtong.Peer) {
				if live.Load() {
					n.receiveNeiwangtongPeer(p)
				}
			},
			Message: func(peerID string, message neiwangtong.DirectMessage) error {
				if live.Load() {
					return n.receiveNeiwangtongMessage(peerID, message)
				}
				return neiwangtong.ErrNotConnected
			},
			FlashScreen: func(peerID string, _ uint32) {
				if live.Load() {
					n.receiveNeiwangtongNudge(peerID)
				}
			},
			GroupInvite: func(peerID string, info neiwangtong.GroupInviteInfo) {
				if live.Load() {
					n.receiveNeiwangtongGroupInvite(peerID, info)
				}
			},
			GroupInviteReply: func(peerID string, reply neiwangtong.GroupInviteReply) {
				if live.Load() {
					n.receiveNeiwangtongGroupInviteReply(peerID, reply)
				}
			},
			GroupQuery: func(peerID string, kind uint32, groupID string) {
				if live.Load() {
					n.receiveNeiwangtongGroupQuery(service, peerID, kind, groupID)
				}
			},
			GroupQueryReply: func(peerID string, reply neiwangtong.GroupQueryReply) {
				if live.Load() {
					n.receiveNeiwangtongGroupQueryReply(peerID, reply)
				}
			},
			GroupRoster: func(peerID string, roster neiwangtong.GroupRoster) {
				if live.Load() {
					n.receiveNeiwangtongGroupRoster(peerID, roster)
				}
			},
			GroupDeparture: func(peerID, groupID string, kind uint32) {
				if live.Load() {
					n.receiveNeiwangtongGroupDeparture(peerID, groupID, kind)
				}
			},
			GroupText: func(peerID string, message neiwangtong.GroupMessage) error {
				if live.Load() {
					return n.receiveNeiwangtongGroupText(peerID, message)
				}
				return neiwangtong.ErrNotConnected
			},
			Files: func(peerID string, offer neiwangtong.XMLSendFile) {
				if live.Load() {
					n.receiveNeiwangtongFile(peerID, offer)
				}
			},
			FileCancelled: func(peerID string, taskID uint64) {
				if live.Load() {
					n.receiveNeiwangtongCancel(peerID, taskID)
				}
			},
			FileDirect: func(peerID string, taskID uint64) {
				if live.Load() {
					n.receiveNeiwangtongDirect(peerID, taskID)
				}
			},
			FileProgress: func(peerID string, taskID uint64, done, total int64, complete bool, err error) {
				if live.Load() {
					n.receiveNeiwangtongProgress(peerID, taskID, done, total, complete, err)
				}
			},
			Folders: func(peerID string, offer neiwangtong.FolderOffer) {
				if live.Load() {
					n.receiveNeiwangtongDirectory(peerID, offer)
				}
			},
			FolderCancelled: func(peerID, taskID string) {
				if live.Load() {
					n.receiveNeiwangtongTaskCancel(peerID, taskID)
				}
			},
			FolderProgress: func(peerID, taskID string, done, total int64, complete bool, err error) {
				if live.Load() {
					n.receiveNeiwangtongTaskProgress(peerID, taskID, done, total, complete, err)
				}
			},
			AvatarUpdated: func(peerID string, revision uint64, png []byte) {
				if live.Load() {
					n.receiveNeiwangtongAvatar(service, peerID, revision, png)
				}
			},
		},
	})
	return service, err
}

func nativeLocalProfile(p domain.Peer, name string, settings domain.Settings) neiwangtong.Peer {
	info := neiwangtong.Peer{Name: name, Sign: p.Signature, Group: p.ContactGroup,
		Gender: p.Details.Gender, Company: p.Details.Company, Department: p.Details.Department,
		Phone: p.Details.Phone, Mobile: p.Details.Mobile, Email: p.Details.Email,
		DirectReceive: !settings.DisableNativeDirectReceive}
	switch p.Presence {
	case domain.PresenceAway:
		info.Status = neiwangtong.StatusAway
	case domain.PresenceBusy:
		info.Status = neiwangtong.StatusBusy
	case domain.PresenceInvisible:
		info.Status = neiwangtong.StatusInvisible
	}
	return info
}

func (n *Node) receiveNeiwangtongPeer(peer neiwangtong.Peer) {
	name := strings.TrimSpace(peer.Name)
	if peer.ID == "" || name == "" || len(peer.Name) > 160 || !utf8.ValidString(peer.Name) {
		return
	}
	presence := domain.PresenceOnline
	switch peer.Status {
	case neiwangtong.StatusBusy:
		presence = domain.PresenceBusy
	case neiwangtong.StatusRightBack, neiwangtong.StatusAway:
		presence = domain.PresenceAway
	}
	value := domain.Peer{
		ID: peer.ID, Name: name, Address: peer.Address, Online: peer.Online,
		Signature: peer.Sign, Presence: presence, Version: peer.Version,
		NudgeSupported: peer.NudgeSupported, NativeDirectReceive: peer.DirectReceive,
		Details:   domain.ProfileDetails{Gender: peer.Gender, Company: peer.Company, Department: peer.Department, Phone: peer.Phone, Mobile: peer.Mobile, Email: peer.Email},
		Transport: transportNWT, ClientType: domain.ClientNeiwangtong,
	}
	if peer.GoIM {
		// GoIM direct chats use TLS, while native Neiwangtong groups still use
		// this wire route. Track route liveness without creating a duplicate contact.
		n.observeGoIMCompatibilityRoute(value)
		return
	}
	n.observeCompatibilityPeer(value)
}

func (n *Node) receiveNeiwangtongFile(peerID string, offer neiwangtong.XMLSendFile) {
	if offer.Size < 0 || !validFileName(offer.Name) || offer.TaskID == 0 || offer.FileID == 0 {
		return
	}
	var download string
	err := n.durableFromReader(func(p *persisted) []pending {
		s := &p.State
		peer := n.compatibilitySenderLocked(transportNWT, peerID)
		if peer.ID == "" {
			return nil
		}
		conversationID := ensureDirect(s, peer)
		taskHex, fileNumber := fmt.Sprint(offer.TaskID), fmt.Sprint(offer.FileID)
		identity := []string{peerID, taskHex, fileNumber, offer.Name, fmt.Sprint(offer.Size), fmt.Sprint(offer.LastModify)}
		fileID := legacyStableID(append([]string{"nwt-file"}, identity...)...)
		transferID := legacyStableID(append([]string{"nwt-transfer"}, identity...)...)
		receivedAt := time.Now()
		source := offer.SourcePath
		if source == "" {
			source = offer.Name
		}
		revision := legacyStableID(source, fmt.Sprint(offer.Size), fmt.Sprint(offer.LastModify))
		if t := matchingNativeOffer(s, peerID, offer, fileID, revision, receivedAt); t != nil {
			if t.Revoked || t.RemoteOfferClosed {
				return nil
			}
			// An old datagram may arrive after a renewal. Keep the current selector.
			if t.FileID != fileID || t.RemoteRevision == "" {
				if t.Status == "completed" && (t.RemotePacket != taskHex || t.RemoteFile != fileNumber) {
					t.UpdatedAt = receivedAt
				}
				t.RemotePacket, t.RemoteFile = taskHex, fileNumber
			}
			t.RemoteRevision = revision
			switch t.Status {
			case "transferring", "verifying", "completed":
				for _, item := range p.Outbox {
					if item.Envelope.Type == "file_status" && item.Envelope.TransferID == t.ID && item.Envelope.Status == "receiving" {
						return nil
					}
				}
				return []pending{{PeerID: t.PeerID, Envelope: envelope{Type: "file_status", TransferID: t.ID, Status: "receiving"}}}
			}
			return nil
		}
		if fileIndex(s, fileID) >= 0 || transferIndex(s, transferID) >= 0 {
			return nil
		}
		mediaType := mime.TypeByExtension(strings.ToLower(filepath.Ext(offer.Name)))
		file := domain.File{
			ID:             fileID,
			Name:           offer.Name,
			Size:           offer.Size,
			Hash:           strings.Repeat("0", 64),
			MIME:           mediaType,
			SenderID:       peer.ID,
			ConversationID: conversationID,
			CreatedAt:      receivedAt,
		}
		if !validFile(file) {
			return nil
		}
		status := "offered"
		if file.AutoReceiveVideo(s.Settings) {
			download = transferID
			status = "waiting"
		}
		s.Files = append(s.Files, file)
		modUnix := int64(0)
		if ts, ok := normalizeReceivedModTime(offer.LastModify); ok {
			modUnix = ts.Unix()
		}
		s.Transfers = append(s.Transfers, domain.Transfer{
			ID:                transferID,
			FileID:            fileID,
			ConversationID:    conversationID,
			PeerID:            peer.ID,
			Direction:         "receive",
			Status:            status,
			Name:              file.Name,
			Size:              file.Size,
			UpdatedAt:         receivedAt,
			LegacyTransport:   transportNWT,
			RemotePacket:      taskHex,
			RemoteRevision:    revision,
			RemoteFile:        fileNumber,
			RemoteFileModTime: modUnix,
			RemotePeerID:      peerID,
		})
		addMessageState(s, domain.Message{
			ID:             fileID,
			ConversationID: conversationID,
			SenderID:       peer.ID,
			Kind:           "file",
			FileID:         fileID,
			Text:           file.Name,
			CreatedAt:      file.CreatedAt,
			Status:         "delivered",
		})
		return nil
	})
	if err == nil && download != "" {
		n.startReceive(download, "")
	}
}

// Stock retries can change both wire IDs. A completed task only absorbs immediate
// reoffers; a later send of the same unchanged source is a new chat attachment.
const nativeFileReofferGrace = 5 * time.Minute

func matchingNativeOffer(s *domain.State, peer string, offer neiwangtong.XMLSendFile, fileID, revision string, now time.Time) *domain.Transfer {
	for i := len(s.Transfers) - 1; i >= 0; i-- {
		t := &s.Transfers[i]
		if t.LegacyTransport != transportNWT || t.RemotePeerID != peer || t.Direction != "receive" ||
			t.RemotePacket == "" || t.RemoteFile == "" || t.RemoteShareID != "" || t.RemoteImageMD5 != "" ||
			t.Name != offer.Name || t.Size != offer.Size {
			continue
		}
		if t.FileID == fileID || (t.RemoteRevision == revision && t.RemotePacket == fmt.Sprint(offer.TaskID) && t.RemoteFile == fmt.Sprint(offer.FileID)) {
			return t
		}
		if offer.LastModify <= 0 {
			continue
		}
		if t.RemoteRevision == "" {
			// Earlier versions included the source timestamp in their file ID.
			if legacyStableID("nwt-file", peer, t.RemotePacket, t.RemoteFile, t.Name, fmt.Sprint(t.Size), fmt.Sprint(offer.LastModify)) != t.FileID {
				continue
			}
		} else if t.RemoteRevision != revision {
			continue
		}
		if t.Revoked || t.RemoteOfferClosed {
			return nil
		}
		switch t.Status {
		case "offered", "waiting", "transferring", "verifying":
			return t
		case "completed":
			if now.Sub(t.UpdatedAt) <= nativeFileReofferGrace {
				return t
			}
		}
		break
	}
	return nil
}

func (n *Node) receiveNeiwangtongCancel(peerID string, taskID uint64) {
	n.receiveNeiwangtongTaskCancel(peerID, strconv.FormatUint(taskID, 10))
}

func (n *Node) requestNativeDirectSend(transferID string) error {
	n.mu.Lock()
	state := &n.data.State
	index := transferIndex(state, transferID)
	if index < 0 {
		n.mu.Unlock()
		return errors.New("找不到传输任务")
	}
	transfer := state.Transfers[index]
	service := n.neiwangtong
	allowed := state.CanRequestDirectSend(transfer, state.File(transfer.FileID)) &&
		transfer.RemotePeerID == wireCompatibilityID(&n.data, transfer.PeerID, transportNWT) &&
		!n.data.fileMessageRecalled(transfer)
	n.mu.Unlock()
	if service == nil {
		return neiwangtong.ErrNotConnected
	}
	taskID, taskErr := strconv.ParseUint(transfer.RemotePacket, 10, 32)
	fileID, fileErr := strconv.ParseUint(transfer.RemoteFile, 10, 32)
	if !allowed || taskErr != nil || fileErr != nil || taskID == 0 || fileID == 0 {
		return errors.New("该文件当前无法主动发送")
	}
	if err := service.RequestDirectSend(transfer.RemotePeerID, taskID, fileID); err != nil {
		return err
	}
	n.notice("已请求主动发送，等待对方接收")
	return nil
}

// nativeDirectLimit caps both one direct delivery and the sum of direct
// deliveries still running, so a sender cannot fill the disk unattended.
const nativeDirectLimit int64 = 2 << 30

// receiveNeiwangtongDirect saves a pending stock file offer when its sender
// asks for direct delivery. Anything unusual leaves the offer for a manual
// accept: the switch is off, the offer is not pending from this sender, the
// file or the running total exceeds the limit, or the folder is unavailable.
func (n *Node) receiveNeiwangtongDirect(peerID string, taskID uint64) {
	task := strconv.FormatUint(taskID, 10)
	s := n.snapshot(false)
	if s.Settings.DisableNativeDirectReceive || !nativeDirectFolderReady(s.Settings.DownloadDir) {
		return
	}
	var start string
	err := n.durableFromReader(func(p *persisted) []pending {
		state := &p.State
		if state.Settings.DisableNativeDirectReceive || state.Settings.DownloadDir != s.Settings.DownloadDir {
			return nil
		}
		var running int64
		var target *domain.Transfer
		for i := range state.Transfers {
			t := &state.Transfers[i]
			if t.Direction != "receive" || t.LegacyTransport != transportNWT {
				continue
			}
			if t.DirectDelivery && !terminalTransfer(t.Status) {
				running += max(t.Size-t.Done, 0)
			}
			if t.RemotePeerID == peerID && t.RemotePacket == task && t.Status == "offered" && !t.Revoked &&
				t.RemoteShareID == "" && t.RemoteImageMD5 == "" && t.PrintJobID == "" {
				target = t
			}
		}
		if target == nil || target.Size > nativeDirectLimit || running+target.Size > nativeDirectLimit {
			return nil
		}
		if f := state.File(target.FileID); f.ID == "" || f.Folder || f.Shared {
			return nil
		}
		target.Status, target.UpdatedAt, target.DirectDelivery = "waiting", time.Now(), true
		start = target.ID
		return nil
	})
	if err == nil && start != "" {
		n.startReceive(start, "")
	}
}

func nativeDirectFolderReady(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return false
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

func (n *Node) receiveNeiwangtongTaskCancel(peerID, remoteTask string) {
	_ = n.durableFromReader(func(p *persisted) []pending {
		s := &p.State
		for i := range s.Transfers {
			t := &s.Transfers[i]
			if t.LegacyTransport != transportNWT || t.RemotePeerID != peerID ||
				t.RemotePacket != remoteTask || t.Direction != "receive" {
				continue
			}
			if t.Status == "completed" && t.RemoteRevision != "" {
				t.RemoteOfferClosed = true
			}
			if terminalTransfer(t.Status) || receiveAlreadyPublished(p, t.ID) {
				continue
			}
			if stop := n.transfers[t.ID]; stop != nil {
				stop()
			}
			t.Status, t.Error = "cancelled", neiwangtong.ErrFileCancelled.Error()
			t.Speed = 0
			t.UpdatedAt = time.Now()
			p.queuePartialCleanup(*t)
		}
		return nil
	})
}

func (n *Node) receiveNeiwangtongProgress(peerID string, taskID uint64, done, total int64, complete bool, failure error) {
	n.receiveNeiwangtongTaskProgress(peerID, strconv.FormatUint(taskID, 10), done, total, complete, failure)
}

func (n *Node) receiveNeiwangtongTaskProgress(peerID, taskHex string, done, total int64, complete bool, failure error) {
	status := "transferring"
	if complete {
		status = "completed"
	}
	problem := ""
	if failure != nil {
		status, problem = "failed", failure.Error()
		switch {
		case errors.Is(failure, neiwangtong.ErrFileRejected):
			status = "rejected"
		case errors.Is(failure, neiwangtong.ErrFileCancelled):
			status = "cancelled"
		}
	}
	_ = n.change(func(s *domain.State) {
		for i := range s.Transfers {
			t := &s.Transfers[i]
			if t.LegacyTransport != transportNWT || t.RemotePacket != taskHex ||
				t.RemotePeerID != peerID || t.Direction != "send" || total != t.Size || done < 0 || done > total {
				continue
			}
			if terminalTransfer(t.Status) {
				return
			}
			updateTransferProgress(t, status, max(t.Done, done), 0, problem)
		}
	})
}

func (n *Node) receiveNeiwangtongAvatar(service *neiwangtong.Service, peerID string, revision uint64, png []byte) {
	n.async(func() {
		if !service.AvatarCurrent(peerID, revision) {
			return
		}
		path, err := n.cacheAvatar(peerID, png)
		if err != nil {
			return
		}
		n.mu.Lock()
		if n.closing || n.neiwangtong != service || !service.AvatarCurrent(peerID, revision) {
			n.mu.Unlock()
			return
		}
		canonical := n.compatibilitySenderLocked(transportNWT, peerID)
		if canonical.ID == "" {
			n.mu.Unlock()
			return
		}
		changed := false
		for i := range n.data.State.Peers {
			p := &n.data.State.Peers[i]
			if (p.ID == canonical.ID || p.CompatibilityAliasOf == canonical.ID) && p.Avatar != path {
				p.Avatar = path
				changed = true
			}
		}
		if !changed {
			n.mu.Unlock()
			return
		}
		n.data.State.Revision++
		signalNow, syncLegacyNow := n.scheduleCompatFlushLocked()
		n.mu.Unlock()
		if syncLegacyNow {
			n.syncLegacyNativePeers()
		}
		if signalNow {
			n.signal()
		}
	})
}

func (n *Node) refreshNeiwangtongAvatar(peerID string) error {
	n.mu.Lock()
	service := n.neiwangtong
	var wireID string
	if p, ok := n.data.State.LookupPeer(peerID); !ok || p.Transport != domain.TransportGoIM {
		wireID = wireCompatibilityID(&n.data, peerID, transportNWT)
	}
	n.mu.Unlock()
	if service == nil || wireID == "" {
		return errors.New("刷新头像需要内网通原生连接")
	}
	return service.FetchAvatar(wireID)
}

func (n *Node) neiwangtongPending(peer string, value pending) error {
	n.mu.Lock()
	service := n.neiwangtong
	n.mu.Unlock()
	if service == nil {
		return neiwangtong.ErrNotConnected
	}
	e := value.Envelope
	switch e.Type {
	case nativeGroupExitDelivery:
		return service.SendGroupExit(peer, e.Target)
	case nativeGroupDismissDelivery:
		return service.SendGroupDismiss(peer, e.Target)
	case nativeGroupKickDelivery:
		return service.SendGroupKick(peer, e.Target)
	case nativeGroupInviteReplyDelivery:
		action := neiwangtong.GroupInviteDecline
		if e.Status == "accepted" {
			action = neiwangtong.GroupInviteAccept
		}
		name := n.snapshot(false).Self.Name
		return service.SendGroupInviteReply(peer, e.Target, name, action)
	case nativeGroupQueryUserDelivery:
		return service.SendGroupQuery(peer, neiwangtong.CmdGroupReqUser, e.Target)
	case "message_recall":
		if groupID, ok := strings.CutPrefix(e.Message.ConversationID, "group:"); ok {
			room, err := n.activeNativeGroup(groupID, value.PeerID)
			if err != nil {
				return err
			}
			return service.SendGroupTextRecall(peer, room, nativeMessagePacket(value), e.ID, e.Message.ID)
		}
		return service.SendTextRecall(n.ctx, peer, nativeMessagePacket(value), e.ID, e.Message.ID)
	case nativeGroupRosterDelivery, nativeGroupPhotoDelivery, nativeGroupInfoDelivery:
		roster, err := n.nativeRosterForDelivery(e.Target, value.PeerID)
		if err != nil {
			return err
		}
		if e.Type == nativeGroupPhotoDelivery || e.Type == nativeGroupInfoDelivery {
			return service.SendGroupInfo(peer, roster)
		}
		if e.Status == "invite" {
			if err := service.SendGroupInvite(peer, roster.InviteInfo()); err != nil {
				return err
			}
		}
		return service.SendGroupRoster(peer, roster)
	case "message":
		wireText := formatQuoteFallbackText(e.Message)
		if groupID, ok := strings.CutPrefix(e.Message.ConversationID, "group:"); ok {
			room, err := n.activeNativeGroup(groupID, value.PeerID)
			if err != nil {
				return err
			}
			return service.SendGroupText(peer, room, nativeMessagePacket(value), e.Message.ID, wireText)
		}
		var queuedAt time.Time
		if value.QueuedOffline {
			queuedAt = e.Message.CreatedAt
		}
		return service.SendTextConfirmed(n.ctx, peer, nativeMessagePacket(value), e.Message.ID, wireText, queuedAt)
	case "file_offer", "file_retry":
		s := n.snapshot(false)
		index := transferIndex(&s, e.TransferID)
		if index < 0 {
			return nil
		}
		t := s.Transfers[index]
		if t.Revoked || terminalTransfer(t.Status) {
			return nil
		}
		f := s.File(t.FileID)
		if f.SourcePath == "" {
			n.setTransfer(t.ID, "failed", t.Done, 0, "源文件不可用")
			return nil
		}
		if f.Folder {
			return n.neiwangtongDirectoryPending(service, peer, value, t, f)
		}
		if err := neiwangtongTransferSizeError(&s, t, f); err != nil {
			n.setTransfer(t.ID, "failed", t.Done, 0, err.Error())
			return nil
		}
		var source os.FileInfo
		if !f.InlineImage {
			var err error
			source, err = n.verifiedNeiwangtongSource(f)
			if err != nil {
				return err
			}
		}
		taskID, fileID := neiwangtongOutgoingIDs(t)
		ready := false
		if err := n.change(func(st *domain.State) {
			if idx := transferIndex(st, t.ID); idx >= 0 {
				current := &st.Transfers[idx]
				if current.Revoked || terminalTransfer(current.Status) {
					return
				}
				current.RemotePacket = fmt.Sprint(taskID)
				current.RemoteFile = fmt.Sprint(fileID)
				current.Status = "offered"
				current.LegacyTransport = transportNWT
				current.RemotePeerID = peer
				ready = true
			}
		}); err != nil {
			return err
		}
		if !ready {
			return nil
		}
		if f.InlineImage {
			var room string
			if groupID, ok := strings.CutPrefix(t.ConversationID, "group:"); ok {
				var err error
				room, err = n.activeNativeGroup(groupID, value.PeerID)
				if err != nil {
					return err
				}
			}
			return n.sendNeiwangtongImage(service, peer, room, value, taskID, fileID, f)
		}
		if groupID, ok := strings.CutPrefix(t.ConversationID, "group:"); ok {
			room, err := n.activeNativeGroup(groupID, value.PeerID)
			if err != nil {
				return err
			}
			ref := neiwangtong.GroupFileRef{ID: legacyStableID("nwt-group-file", f.ID), Name: f.Name, Size: f.Size, SourceInfo: source}
			return service.SendGroupFile(peer, room, nativeMessagePacket(value), f.ID, ref, taskID, fileID, f.SourcePath)
		}
		return service.SendFileOfferWithAccess(peer, taskID, fileID, f.Name, f.Size, source.ModTime().Unix(), f.SourcePath,
			n.neiwangtongFileAccess(service, peer, t.ID, source))
	case "file_status":
		if e.Status != "rejected" && e.Status != "cancelled" && e.Status != "completed" && e.Status != "receiving" {
			return nil
		}
		s := n.snapshot(false)
		i := transferIndex(&s, e.TransferID)
		if i < 0 {
			return nil
		}
		t := s.Transfers[i]
		if e.Status == "completed" || e.Status == "receiving" {
			if t.LegacyTransport != transportNWT || t.Direction != "receive" || t.RemoteImageMD5 != "" ||
				t.RemoteShareID != "" || t.Revoked || t.RemoteOfferClosed || s.File(t.FileID).Folder {
				return nil
			}
			task, err := strconv.ParseUint(t.RemotePacket, 10, 64)
			if err != nil || task == 0 {
				return nil
			}
			if e.Status == "receiving" && (t.Status == "transferring" || t.Status == "verifying" || t.Status == "completed") {
				if err := service.AcknowledgeFileReceive(peer, task, t.Done, t.Size); err != nil {
					return err
				}
			}
			if t.Status == "completed" {
				return service.ReportFileReceived(peer, task, t.Size)
			}
			return nil
		}
		if t.LegacyTransport == transportNWT && t.RemoteShareID != "" && s.File(t.FileID).Folder {
			if t.Direction == "send" {
				return service.CancelGroupFolder(peer, t.RemoteShareID)
			}
			return nil // the local receive context closes the folder channel
		}
		if t.LegacyTransport == transportNWT && t.RemotePacket != "" && s.File(t.FileID).Folder {
			if t.Direction == "send" {
				return service.CancelDirectorySend(peer, t.RemotePacket)
			}
			return service.StopDirectoryReceive(peer, t.RemotePacket)
		}
		task, err := strconv.ParseUint(t.RemotePacket, 10, 64)
		if err != nil || t.LegacyTransport != transportNWT {
			return nil
		}
		if t.Direction == "send" {
			return service.CancelSend(peer, task)
		}
		return service.StopReceiving(peer, task)
	default:
		return nil
	}
}

// File invitations outlive the command that picked the path. Pin the verified
// revision through registration as well as verifying its original content.
func (n *Node) verifiedNeiwangtongSource(file domain.File) (os.FileInfo, error) {
	info, err := os.Lstat(file.SourcePath)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != file.Size {
		return nil, errors.New("源文件已变化，请重新发送")
	}
	source, err := os.Open(file.SourcePath)
	if err != nil {
		return nil, err
	}
	defer source.Close()
	opened, err := source.Stat()
	if err != nil {
		return nil, err
	}
	if !os.SameFile(info, opened) || opened.Size() != file.Size {
		return nil, errors.New("源文件已变化，请重新发送")
	}
	digest, err := fileReaderHashContext(n.ctx, source)
	if err != nil {
		return nil, err
	}
	if digest != file.Hash {
		return nil, errors.New("源文件已变化，请重新发送")
	}
	return opened, nil
}

func (n *Node) neiwangtongFileAccess(service *neiwangtong.Service, peer, id string, source os.FileInfo) neiwangtong.FileAccess {
	n.mu.Lock()
	index := transferIndex(&n.data.State, id)
	n.mu.Unlock()
	return neiwangtong.FileAccess{Source: source, Allowed: func() bool {
		n.mu.Lock()
		defer n.mu.Unlock()
		state := &n.data.State
		if index < 0 || index >= len(state.Transfers) || state.Transfers[index].ID != id {
			index = transferIndex(state, id)
		}
		if n.closing || n.neiwangtong != service || index < 0 {
			return false
		}
		t := state.Transfers[index]
		return t.Direction == "send" && t.LegacyTransport == transportNWT && transferWireID(&n.data, t) == peer &&
			!t.Revoked && !terminalTransfer(t.Status) && !n.data.fileMessageRecalled(t) &&
			(!t.FromShare || publicSharedFile(&n.data, state.File(t.FileID)))
	}}
}

func (n *Node) restoreNeiwangtongDirectFile(service *neiwangtong.Service, peer string, t domain.Transfer, file domain.File) {
	if file.Folder || t.RemoteFile == "" {
		return
	}
	// Restore the selectors the recipient already holds, including historical
	// invitations whose task and file selectors were identical.
	taskID, taskErr := strconv.ParseUint(t.RemotePacket, 10, 32)
	selector, fileErr := strconv.ParseUint(t.RemoteFile, 10, 32)
	if taskErr != nil || fileErr != nil || taskID == 0 || selector == 0 || service.HasFileOffer(peer, taskID, selector) {
		return
	}
	source, err := n.verifiedNeiwangtongSource(file)
	if err == nil {
		access := n.neiwangtongFileAccess(service, peer, t.ID, source)
		if !access.Allowed() {
			return
		}
		err = service.RememberFileOffer(peer, taskID, selector, file.Size, file.SourcePath, access)
	}
	if err != nil && !errors.Is(err, neiwangtong.ErrNotConnected) && n.ctx.Err() == nil {
		n.setTransfer(t.ID, "failed", t.Done, 0, err.Error())
	}
}

func neiwangtongOutgoingIDs(t domain.Transfer) (taskID, fileID uint64) {
	parse := func(value string) uint64 {
		id, err := strconv.ParseUint(value, 10, 32)
		if err != nil || id == 0 {
			return 0
		}
		return id
	}
	taskID, fileID = parse(t.RemotePacket), parse(t.RemoteFile)
	if taskID == 0 {
		taskID = neiwangtongSelector("nwt-task", t.ID)
	}
	if fileID == 0 || fileID == taskID {
		fileID = neiwangtongSelector("nwt-file", t.ID)
		if fileID == taskID {
			fileID = fileID%0x3fffffff + 65536
		}
	}
	return taskID, fileID
}

func neiwangtongSelector(kind, transferID string) uint64 {
	value, _ := strconv.ParseUint(legacyStableID(kind, transferID)[:8], 16, 32)
	value &= 0x3fffffff
	if value < 65536 {
		value += 65536
	}
	return value
}

func (n *Node) downloadNeiwangtong(ctx context.Context, t domain.Transfer, f domain.File, destination string) error {
	if terminalTransfer(t.Status) {
		return context.Canceled
	}
	n.mu.Lock()
	service := n.neiwangtong
	wireID := transferWireID(&n.data, t)
	n.mu.Unlock()
	if service == nil || wireID == "" {
		return errors.New("内网通互通服务未开启")
	}
	if t.RemoteImageMD5 != "" {
		return n.downloadNeiwangtongImage(ctx, service, wireID, t, f, destination)
	}
	if f.Folder {
		return n.downloadNeiwangtongDirectory(ctx, service, wireID, t, f, destination)
	}
	isGroupFile := t.RemoteShareID != ""
	var taskID, fileID uint64
	var err error
	if isGroupFile {
		groupID, ok := strings.CutPrefix(t.ConversationID, "group:")
		if !ok {
			return errors.New("内网通群文件引用无效")
		}
		if _, err := n.activeNativeGroup(groupID, t.PeerID); err != nil {
			return err
		}
	} else {
		taskID, err = strconv.ParseUint(t.RemotePacket, 10, 64)
		if err != nil {
			return fmt.Errorf("无效的内网通任务编号: %s", t.RemotePacket)
		}
		fileID, err = strconv.ParseUint(t.RemoteFile, 10, 32)
		if err != nil || fileID == 0 {
			return errors.New("内网通文件编号无效")
		}
	}

	s := n.snapshot(false)
	if destination == "" {
		destination = t.Path
	}
	if destination == "" {
		policy := s.Settings.DuplicatePolicy
		if t.DirectDelivery {
			policy = "rename"
		}
		baseDir := receiveBaseDir(s, s.Settings.DownloadDir, t.PeerID, time.Now())
		path, err := receiveDestination(baseDir, f.Name, policy)
		if err != nil {
			return err
		}
		destination = path
	}

	destination, err = filepath.Abs(destination)
	if err != nil {
		return err
	}
	partial, have, err := n.prepareNativeFileStage(ctx, t, destination)
	if err != nil {
		return nativeReceiveWriteError(err)
	}
	if remaining := t.Size - have; remaining > 0 {
		if free, err := availableReceiveBytes(filepath.Dir(destination)); err == nil && uint64(remaining) > free {
			return fmt.Errorf("接收目录空间不足：还需写入 %.2f GiB，当前可用 %.2f GiB。请另存到其他磁盘或释放空间后重试", float64(remaining)/(1<<30), float64(free)/(1<<30))
		}
	}
	if have == 0 || have != t.Size {
		var lastProgress time.Time
		progress := func(done int64) {
			if done == t.Size || time.Since(lastProgress) >= 150*time.Millisecond {
				n.setTransfer(t.ID, "transferring", done, 0, "")
				lastProgress = time.Now()
			}
		}
		if isGroupFile {
			err = n.resumeNeiwangtongGroupFile(ctx, service, wireID, t, partial, have, progress)
		} else {
			err = service.StageFile(ctx, wireID, taskID, fileID, t.Size, partial, progress, func() uint64 {
				n.mu.Lock()
				defer n.mu.Unlock()
				if i := transferIndex(&n.data.State, t.ID); i >= 0 {
					if current, err := strconv.ParseUint(n.data.State.Transfers[i].RemotePacket, 10, 64); err == nil {
						return current
					}
				}
				return taskID
			})
		}
		if err != nil {
			return nativeReceiveWriteError(err)
		}
	}
	return n.publishNativeFileStage(ctx, t, partial, destination)
}

func (n *Node) resumeNeiwangtongGroupFile(ctx context.Context, service *neiwangtong.Service, peer string,
	task domain.Transfer, partial string, have int64, progress func(int64)) error {
	download, err := service.RequestGroupFile(ctx, peer, task.RemoteShareID, task.Size)
	if err != nil {
		return err
	}
	// Reuse the prefix only if the same invitation still names the same
	// size and revision. The data channel can assign a different selector.
	if have > 0 && (have > task.Size || task.RemoteFileModTime <= 0 || task.RemoteFileModTime != download.ModTime) {
		if err := os.Remove(partial); err != nil {
			return err
		}
		have = 0
	}
	ready := false
	if err := n.change(func(s *domain.State) {
		i := transferIndex(s, task.ID)
		if i >= 0 && !terminalTransfer(s.Transfers[i].Status) && ctx.Err() == nil {
			s.Transfers[i].RemoteFileModTime = download.ModTime
			s.Transfers[i].Done = have
			ready = true
		}
	}); err != nil {
		return err
	}
	if !ready {
		return context.Canceled
	}
	return download.Resume(ctx, partial, func(done, _ int64) { progress(done) })
}

func (n *Node) nativePartialPath(transferID string) string {
	return filepath.Join(n.dir, "nwt-partials", transferID+".part")
}
