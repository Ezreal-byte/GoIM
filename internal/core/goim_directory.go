package core

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"goim/internal/domain"
)

const (
	maxGoIMFolderItems       = 50_000
	maxGoIMFolderPathBytes   = 4096
	maxGoIMFolderFileBytes   = int64(64 << 30)  // 64 GiB per file
	maxGoIMFolderTotalBytes  = int64(256 << 30) // 256 GiB total per folder transfer
	minGoIMFolderFreeMargin  = uint64(64 << 20) // keep 64 MiB free space margin on target volume
	goimDirDiskRecheckStride = int64(32 << 20)  // re-verify free space every 32 MiB written
)

// Overridable hooks for deterministic unit tests (disk-full and mid-transfer TOCTOU).
var (
	goimDirAvailableBytes = availableReceiveBytes
	goimDirBeforeReadHook func(rel string)
)

type goimDirectoryItem struct {
	relative  string
	directory bool
	size      int64
	modified  time.Time
}

type goimDirectory struct {
	path  string
	name  string
	size  int64
	stamp string
	items []goimDirectoryItem
}

func inspectGoIMDirectory(dirPath string) (goimDirectory, error) {
	abs, err := filepath.Abs(dirPath)
	if err != nil {
		return goimDirectory{}, err
	}
	name := filepath.Base(abs)
	if !validFileName(name) {
		return goimDirectory{}, errors.New("文件夹名称不适合跨平台传输")
	}
	info, err := os.Lstat(abs)
	if err != nil || !info.IsDir() {
		return goimDirectory{}, errors.New("请选择普通文件夹")
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return goimDirectory{}, err
	}
	defer root.Close()

	dir := goimDirectory{path: abs, name: name}
	h := sha256.New()
	err = fs.WalkDir(root.FS(), ".", func(relative string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || relative == "." {
			return walkErr
		}
		if err := validateGoIMRelPath(relative); err != nil {
			return err
		}
		itemInfo, err := entry.Info()
		if err != nil {
			return err
		}
		if !itemInfo.IsDir() && !itemInfo.Mode().IsRegular() {
			return errors.New("文件夹中含有符号链接或特殊文件")
		}
		if len(dir.items) >= maxGoIMFolderItems {
			return errors.New("文件夹包含过多条目")
		}
		if itemInfo.IsDir() {
			dir.items = append(dir.items, goimDirectoryItem{
				relative:  relative,
				directory: true,
				modified:  itemInfo.ModTime(),
			})
			fmt.Fprintf(h, "d %q\n", relative)
			return nil
		}
		size := itemInfo.Size()
		if size < 0 || size > maxGoIMFolderFileBytes || dir.size > math.MaxInt64-size || dir.size+size > maxGoIMFolderTotalBytes {
			return errors.New("文件夹或单文件体积超出传输上限")
		}
		dir.items = append(dir.items, goimDirectoryItem{
			relative: relative,
			size:     size,
			modified: itemInfo.ModTime(),
		})
		dir.size += size
		fmt.Fprintf(h, "f %q %d %d\n", relative, size, itemInfo.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return goimDirectory{}, err
	}
	dir.stamp = hex.EncodeToString(h.Sum(nil))
	return dir, nil
}

func validateGoIMRelPath(relative string) error {
	if relative == "" || len(relative) > maxGoIMFolderPathBytes {
		return errors.New("文件夹包含无效的相对路径")
	}
	if strings.HasPrefix(relative, "/") || strings.HasSuffix(relative, "/") || strings.Contains(relative, "\\") {
		return errors.New("文件夹包含无效的相对路径")
	}
	if path.Clean(relative) != relative {
		return errors.New("文件夹包含无效的相对路径")
	}
	for _, seg := range strings.Split(relative, "/") {
		if !validFileName(seg) {
			return errors.New("文件夹包含无效的文件名")
		}
	}
	return nil
}

func (n *Node) sendGoIMDirectory(convID, dirPath, target string, draft chatDraftStep) error {
	dir, err := inspectGoIMDirectory(dirPath)
	if err != nil {
		return err
	}
	now := time.Now()
	f := domain.File{
		ID:             newID(),
		Name:           dir.name,
		Size:           dir.size,
		Hash:           dir.stamp,
		Folder:         true,
		SourcePath:     dir.path,
		ConversationID: convID,
		CreatedAt:      now,
	}
	var denied error
	err = n.durable(func(p *persisted) []pending {
		s := &p.State
		c := s.Conversation(convID)
		if denied = draft.check(s, c); denied != nil {
			return nil
		}
		targets, err := attachmentRecipients(*s, c, target)
		if err != nil {
			denied = err
			return nil
		}
		for _, id := range targets {
			peer := s.Peer(id)
			if peer.Transport != domain.TransportGoIM {
				denied = errors.New("当前会话不支持该客户端的文件夹直传")
				return nil
			}
			if c.Kind == "direct" && peer.Online && !peer.FolderSupported {
				denied = errors.New("对方 GoIM 版本低于 0.3.7，暂不支持文件夹直传")
				return nil
			}
		}
		f.SenderID = s.Self.ID
		s.Files = append(s.Files, f)
		p.MessageTargets[f.ID] = targets
		s.Messages = append(s.Messages, domain.Message{
			ID:             f.ID,
			ConversationID: convID,
			SenderID:       s.Self.ID,
			Kind:           "file",
			FileID:         f.ID,
			Text:           attachmentPreview(f),
			CreatedAt:      now,
			Status:         "sent",
		})
		if i := convIndex(s, convID); i >= 0 {
			s.Conversations[i].Hidden = false
			s.Conversations[i].Preview = attachmentPreview(f)
			s.Conversations[i].UpdatedAt = now
		}
		draft.advance(s, convID)
		var out []pending
		for _, id := range targets {
			out = append(out, appendFileOffer(s, id, convID, f, "", false))
		}
		return out
	})
	return errors.Join(err, denied)
}

func (n *Node) serveGoIMDirectory(ctx context.Context, conn *tls.Conn, t domain.Transfer, f domain.File) {
	dir, err := inspectGoIMDirectory(f.SourcePath)
	if err != nil || dir.stamp != f.Hash || dir.size != f.Size || dir.name != f.Name {
		_ = writeFileControlFrame(conn, envelope{
			Type:   "file_error",
			Status: "源文件夹已变化，请重新发送",
			Error:  "源文件夹已变化，请重新发送",
		})
		n.setTransfer(t.ID, "failed", 0, 0, "源文件夹已变化，请重新发送")
		return
	}
	root, err := os.OpenRoot(dir.path)
	if err != nil {
		_ = writeFileControlFrame(conn, envelope{
			Type:   "file_error",
			Status: "无法读取源文件夹",
			Error:  "无法读取源文件夹",
		})
		n.setTransfer(t.ID, "failed", 0, 0, "无法读取源文件夹")
		return
	}
	defer root.Close()

	_ = conn.SetWriteDeadline(time.Now().Add(15 * time.Second))
	if err := writeFrame(conn, envelope{
		Type:   "file_ready",
		File:   domain.File{ID: f.ID, Hash: f.Hash, Size: f.Size, Folder: true},
		Offset: int64(len(dir.items)),
	}); err != nil {
		return
	}

	buf := make([]byte, 256<<10)
	var done int64
	start := time.Now()
	last := start
	n.setTransfer(t.ID, "transferring", 0, 0, "")
	isGroup := strings.HasPrefix(t.ConversationID, "group:")

	for _, item := range dir.items {
		if ctx.Err() != nil {
			return
		}
		if isGroup {
			cur := n.snapshot(false)
			g := cur.Group(strings.TrimPrefix(t.ConversationID, "group:"))
			if g.Dissolved || !contains(g.Members, t.PeerID) || !contains(g.Members, cur.Self.ID) {
				n.setTransfer(t.ID, "cancelled", done, 0, "群文件权限已失效")
				return
			}
		}
		kind := "file"
		if item.directory {
			kind = "dir"
		}
		modUnix := item.modified.Unix()
		if modUnix < 0 {
			modUnix = 0
		}
		_ = conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
		if err := writeFrame(conn, envelope{
			Type:   "dir_entry",
			Target: item.relative,
			Status: kind,
			Offset: item.size,
			File:   domain.File{ModTime: modUnix},
		}); err != nil {
			n.setTransfer(t.ID, "waiting", done, 0, "")
			return
		}
		if item.directory {
			continue
		}
		file, err := root.Open(item.relative)
		if err != nil {
			n.setTransfer(t.ID, "failed", done, 0, "读取源文件夹子文件失败")
			return
		}
		finfo, statErr := file.Stat()
		if statErr != nil || !finfo.Mode().IsRegular() || finfo.Size() != item.size || finfo.ModTime().UnixNano() != item.modified.UnixNano() {
			file.Close()
			_ = writeFileControlFrame(conn, envelope{
				Type:   "file_error",
				Status: "源文件夹已变化，请重新发送",
				Error:  "源文件夹已变化，请重新发送",
			})
			n.setTransfer(t.ID, "failed", done, 0, "源文件夹已变化，请重新发送")
			return
		}
		h := sha256.New()
		var sent int64
		firstChunk := true
		for sent < item.size {
			if ctx.Err() != nil {
				file.Close()
				return
			}
			want := int64(len(buf))
			if remain := item.size - sent; remain < want {
				want = remain
			}
			nr, rerr := file.Read(buf[:want])
			if nr > 0 {
				if firstChunk && goimDirBeforeReadHook != nil {
					firstChunk = false
					goimDirBeforeReadHook(item.relative)
				}
				_ = conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
				if _, werr := conn.Write(buf[:nr]); werr != nil {
					file.Close()
					n.setTransfer(t.ID, "waiting", done, 0, "")
					return
				}
				_, _ = h.Write(buf[:nr])
				sent += int64(nr)
				done += int64(nr)
				if time.Since(last) >= 200*time.Millisecond {
					elapsed := time.Since(start).Seconds()
					speed := 0.0
					if elapsed > 0 {
						speed = float64(done) / elapsed
					}
					n.setTransfer(t.ID, "transferring", done, speed, "")
					last = time.Now()
				}
			}
			if rerr != nil {
				file.Close()
				n.setTransfer(t.ID, "failed", done, 0, "读取源文件夹子文件失败")
				return
			}
		}
		afterInfo, afterErr := file.Stat()
		file.Close()
		if afterErr != nil || !afterInfo.Mode().IsRegular() || afterInfo.Size() != item.size || afterInfo.ModTime().UnixNano() != item.modified.UnixNano() {
			_ = writeFileControlFrame(conn, envelope{
				Type:   "file_error",
				Status: "源文件夹已变化，请重新发送",
				Error:  "源文件夹已变化，请重新发送",
			})
			n.setTransfer(t.ID, "failed", done, 0, "源文件夹已变化，请重新发送")
			return
		}
		_ = conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
		if err := writeFrame(conn, envelope{
			Type:   "dir_entry_done",
			Status: hex.EncodeToString(h.Sum(nil)),
		}); err != nil {
			n.setTransfer(t.ID, "waiting", done, 0, "")
			return
		}
	}

	_ = conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
	if err := writeFrame(conn, envelope{
		Type: "dir_done",
		File: domain.File{Hash: dir.stamp, Size: dir.size},
	}); err != nil {
		n.setTransfer(t.ID, "waiting", done, 0, "")
		return
	}
	n.setTransfer(t.ID, "verifying", done, 0, "")
}

func (n *Node) downloadGoIMDirectory(ctx context.Context, t domain.Transfer, f domain.File, destination string) error {
	s := n.snapshot(false)
	p := s.Peer(t.PeerID)
	if destination == "" {
		destination = t.Path
	}
	if !p.Online {
		n.setTransfer(t.ID, "waiting", t.Done, 0, "")
		return nil
	}
	if destination == "" {
		var err error
		baseDir := receiveBaseDir(s, s.Settings.DownloadDir, t.PeerID, time.Now())
		destination, err = receiveDestination(baseDir, f.Name, s.Settings.DuplicatePolicy)
		if err != nil {
			return err
		}
	}
	destination, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	if f.Size < 0 || f.Size > maxGoIMFolderTotalBytes {
		return errors.New("文件夹体积超出传输上限")
	}
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return err
	}
	if err := checkGoIMFolderDiskSpace(parent, f.Size); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(parent, directoryStagePrefix+t.ID+"-")
	if err != nil {
		return err
	}
	keepStage := false
	defer func() {
		if !keepStage {
			_ = os.RemoveAll(stage)
		}
	}()

	ready := false
	if err := n.durable(func(st *persisted) []pending {
		if i := transferIndex(&st.State, t.ID); i >= 0 {
			tr := &st.State.Transfers[i]
			if canPublishReceive(st, *tr) && ctx.Err() == nil {
				tr.Path, tr.Status, tr.Error = destination, "transferring", ""
				tr.Done, tr.Speed, tr.UpdatedAt = 0, 0, time.Now()
				st.rememberReceiveScratch(t.ID, receiveScratch{Stage: stage, Destination: destination, Directory: true})
				ready = true
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if !ready {
		return context.Canceled
	}

	d := net.Dialer{Timeout: 5 * time.Second, KeepAlive: 15 * time.Second}
	raw, err := d.DialContext(ctx, "tcp", p.Address)
	if err != nil {
		return err
	}
	conn := tls.Client(raw, n.tls.Clone())
	defer conn.Close()
	stop := watchConnection(ctx, conn)
	defer stop()

	handshakeLimit := n.receiveHandshakeTimeout
	if handshakeLimit <= 0 {
		handshakeLimit = 15 * time.Second
	}
	_ = conn.SetDeadline(time.Now().Add(handshakeLimit))
	if err = conn.HandshakeContext(ctx); err != nil {
		return err
	}
	server, err := readFrame(conn)
	if err != nil {
		return err
	}
	certKey, ok := conn.ConnectionState().PeerCertificates[0].PublicKey.(ed25519.PublicKey)
	if !ok || server.Type != "hello" || server.Peer.ID != p.ID || keyID(certKey) != p.ID {
		return errors.New("文件来源身份不匹配")
	}

	request := n.hello()
	request.Type = "file_request"
	request.TransferID = t.ID
	request.File = domain.File{ID: f.ID}
	if err = writeFrame(conn, request); err != nil {
		return err
	}

	readyLimit := n.receiveReadyTimeout
	if readyLimit <= 0 {
		readyLimit = fileReadyTimeout(f.Size)
	}
	_ = conn.SetDeadline(time.Time{})
	_ = conn.SetReadDeadline(time.Now().Add(readyLimit))
	readyFrame, err := readFrame(conn)
	if err != nil {
		return err
	}
	if readyFrame.Type == "file_error" {
		msg := strings.TrimSpace(readyFrame.Error)
		if msg == "" {
			msg = strings.TrimSpace(readyFrame.Status)
		}
		if msg != "" {
			return errors.New(msg)
		}
		return errSourceChanged
	}
	if readyFrame.Type != "file_ready" || !readyFrame.File.Folder || readyFrame.File.Hash != f.Hash || readyFrame.File.Size != f.Size ||
		readyFrame.Offset < 0 || readyFrame.Offset > maxGoIMFolderItems {
		return errSourceChanged
	}
	expectedEntries := int(readyFrame.Offset)

	stageRoot, err := os.OpenRoot(stage)
	if err != nil {
		return err
	}
	defer stageRoot.Close()

	buf := make([]byte, 256<<10)
	var done int64
	receivedEntries := 0
	seenExact := make(map[string]bool)
	seenFold := make(map[string]bool)
	start := time.Now()
	last := start

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
		frame, err := readFrame(conn)
		if err != nil {
			return err
		}
		if frame.Type == "dir_done" {
			if frame.File.Hash != f.Hash || frame.File.Size != f.Size {
				return errInvalidPrefix
			}
			break
		}
		if frame.Type != "dir_entry" {
			return errors.New("文件夹传输协议异常")
		}
		receivedEntries++
		if receivedEntries > expectedEntries {
			return errors.New("文件夹条目数量不匹配")
		}
		if err := validateGoIMRelPath(frame.Target); err != nil {
			return err
		}
		folded := strings.ToLower(frame.Target)
		if seenExact[frame.Target] || seenFold[folded] {
			return errors.New("文件夹包含重复或大小写冲突的路径")
		}
		seenExact[frame.Target] = true
		seenFold[folded] = true

		if frame.Status == "dir" {
			if err := mkdirAllInRoot(stageRoot, frame.Target); err != nil {
				return err
			}
			continue
		}
		if frame.Status != "file" || frame.Offset < 0 || frame.Offset > maxGoIMFolderFileBytes || frame.Offset > f.Size-done {
			return errors.New("文件夹文件大小异常")
		}
		if parentRel := path.Dir(frame.Target); parentRel != "." && parentRel != "" {
			if err := mkdirAllInRoot(stageRoot, parentRel); err != nil {
				return err
			}
		}
		outFile, err := stageRoot.OpenFile(frame.Target, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		h := sha256.New()
		var got int64
		nextDiskCheck := done + goimDirDiskRecheckStride
		for got < frame.Offset {
			if ctx.Err() != nil {
				outFile.Close()
				return ctx.Err()
			}
			_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
			want := int64(len(buf))
			if remain := frame.Offset - got; remain < want {
				want = remain
			}
			nr, rerr := conn.Read(buf[:want])
			if nr > 0 {
				nw, werr := outFile.Write(buf[:nwCount(nr)])
				if werr != nil {
					outFile.Close()
					if receiveDiskFull(werr) {
						return errors.New("目标磁盘空间不足，请清理空间或另存到其他磁盘后重试")
					}
					return werr
				}
				_, _ = h.Write(buf[:nw])
				got += int64(nw)
				done += int64(nw)
				if done >= nextDiskCheck {
					if derr := checkGoIMFolderDiskSpace(parent, f.Size-done); derr != nil {
						outFile.Close()
						return derr
					}
					nextDiskCheck = done + goimDirDiskRecheckStride
				}
				if time.Since(last) >= 200*time.Millisecond {
					elapsed := time.Since(start).Seconds()
					speed := 0.0
					if elapsed > 0 {
						speed = float64(done) / elapsed
					}
					n.setTransfer(t.ID, "transferring", done, speed, "")
					last = time.Now()
				}
			}
			if rerr != nil {
				outFile.Close()
				return rerr
			}
		}
		if err := outFile.Close(); err != nil {
			return err
		}
		if mt, ok := normalizeReceivedModTime(frame.File.ModTime); ok {
			_ = os.Chtimes(filepath.Join(stage, filepath.FromSlash(frame.Target)), mt, mt)
		}
		_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
		endFrame, err := readFrame(conn)
		if err != nil {
			return err
		}
		if endFrame.Type == "file_error" {
			msg := strings.TrimSpace(endFrame.Error)
			if msg == "" {
				msg = strings.TrimSpace(endFrame.Status)
			}
			if msg != "" {
				return errors.New(msg)
			}
			return errSourceChanged
		}
		if endFrame.Type != "dir_entry_done" || endFrame.Status != hex.EncodeToString(h.Sum(nil)) {
			return errInvalidPrefix
		}
	}

	if receivedEntries != expectedEntries || done != f.Size {
		return errInvalidPrefix
	}
	if err := stageRoot.Close(); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	n.setTransfer(t.ID, "verifying", done, 0, "")
	digest, size, err := receiveDirectoryDigest(ctx, stage)
	if err != nil {
		return err
	}
	if size != f.Size {
		return errInvalidPrefix
	}
	err = n.publishReceive(ctx, t.ID, receivePublication{
		Stage:       stage,
		Destination: destination,
		Digest:      digest,
		Size:        size,
		Directory:   true,
	})
	if pending, ok := n.receivePublication(t.ID); ok && pending.Stage == stage {
		keepStage = true
	}
	return err
}

func nwCount(nr int) int { return nr }

func checkGoIMFolderDiskSpace(dir string, remaining int64) error {
	if remaining <= 0 {
		return nil
	}
	free, err := goimDirAvailableBytes(dir)
	if err != nil {
		return nil
	}
	need := uint64(remaining)
	if need > math.MaxUint64-minGoIMFolderFreeMargin || need+minGoIMFolderFreeMargin > free {
		return fmt.Errorf("接收目录空间不足：还需写入 %.2f GiB，当前可用 %.2f GiB。请另存到其他磁盘或释放空间后重试",
			float64(remaining)/(1<<30), float64(free)/(1<<30))
	}
	return nil
}

func mkdirAllInRoot(root *os.Root, rel string) error {
	parts := strings.Split(rel, "/")
	cur := ""
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		if cur == "" {
			cur = part
		} else {
			cur = cur + "/" + part
		}
		if err := root.Mkdir(cur, 0700); err != nil {
			if errors.Is(err, os.ErrExist) {
				info, statErr := root.Stat(cur)
				if statErr == nil && info.IsDir() {
					continue
				}
				return errors.New("文件夹路径与文件冲突")
			}
			return err
		}
	}
	return nil
}
