package ipmsg

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	maxDirEntries = 20000
	maxDirDepth   = 64
	maxDirHeader  = 64 << 10
)

// DirectorySnapshot describes a validated local folder ready for IPMSG/FeiQ transfer.
type DirectorySnapshot struct {
	Path      string
	Name      string
	Size      int64
	FileCount int
	ModTime   time.Time
	Stamp     string
}

// InspectDirectory validates a folder tree (rejecting symlinks and special files)
// and computes its total byte size and deterministic metadata stamp.
func InspectDirectory(root string) (DirectorySnapshot, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return DirectorySnapshot{}, err
	}
	info, err := os.Lstat(abs)
	if err != nil {
		return DirectorySnapshot{}, err
	}
	if !info.IsDir() {
		return DirectorySnapshot{}, errors.New("所选路径不是文件夹")
	}
	name := filepath.Base(abs)
	if name == "" || name == "." || name == ".." || name == string(filepath.Separator) {
		return DirectorySnapshot{}, errors.New("文件夹名称无效")
	}
	hash := sha256.New()
	var total int64
	var files, entries int
	err = filepath.WalkDir(abs, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == abs {
			return nil
		}
		entries++
		if entries > maxDirEntries {
			return errors.New("文件夹内项目数量超出限制")
		}
		rel, err := filepath.Rel(abs, path)
		if err != nil {
			return err
		}
		if depth := strings.Count(filepath.ToSlash(rel), "/") + 1; depth > maxDirDepth {
			return errors.New("文件夹层级过深")
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		mode := fi.Mode()
		if mode&os.ModeSymlink != 0 {
			return errors.New("文件夹内暂不支持符号链接")
		}
		if d.IsDir() {
			fmt.Fprintf(hash, "D %s\n", filepath.ToSlash(rel))
			return nil
		}
		if !mode.IsRegular() {
			return errors.New("文件夹内包含不支持的特殊文件")
		}
		files++
		total += fi.Size()
		fmt.Fprintf(hash, "F %s %d %d\n", filepath.ToSlash(rel), fi.Size(), fi.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return DirectorySnapshot{}, err
	}
	return DirectorySnapshot{
		Path:      abs,
		Name:      name,
		Size:      total,
		FileCount: files,
		ModTime:   info.ModTime(),
		Stamp:     hex.EncodeToString(hash.Sum(nil)),
	}, nil
}

// RememberDir registers a verified outgoing directory offer so IPMSG_GETDIRFILES can stream it.
func (s *Service) RememberDir(peer string, offer FileOffer) error {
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
		return errors.New("IPMSG directory invitation identifiers already in use")
	}
	s.files[key] = servingFile{
		path: offer.Path, size: offer.Size, source: offer.Source, digest: offer.Digest,
		recipient: append(net.IP(nil), state.addr.IP...), peerID: peer, transferID: offer.TransferID,
		directory: true, name: offer.Name,
	}
	return nil
}

// SendDirOffer sends a folder invitation (IPMSG_FILE_DIR = 2) and waits for delivery receipt.
func (s *Service) SendDirOffer(ctx context.Context, peer string, offer FileOffer, caption string) error {
	if err := s.RememberDir(peer, offer); err != nil {
		return err
	}
	if caption == "" {
		caption = offer.Name
	}
	var modTime int64
	if offer.Source != nil {
		modTime = offer.Source.ModTime().Unix()
	} else {
		modTime = time.Now().Unix()
	}
	attachment := Attachment{ID: offer.ID, Name: offer.Name, Size: offer.Size, ModTime: modTime, Kind: fileDir}
	return s.sendConfirmed(ctx, peer, offer.Packet, caption, encodeAttachments([]Attachment{attachment}), offer.TransferID)
}

func formatDirEntryHeader(name string, size int64, attr uint32, modTime int64, classic bool) []byte {
	wireName := strings.ReplaceAll(name, ":", "::")
	if classic {
		wireName = encodeGBKBestEffort(wireName)
	}
	body := fmt.Sprintf(":%s:%x:%x:14=%x:", wireName, size, attr, modTime)
	// Header length is the 4-digit hex total length including the 4 length digits themselves.
	total := len(body) + 4
	return []byte(fmt.Sprintf("%04x%s", total, body))
}

func (s *Service) serveDirectory(conn net.Conn, number uint64, fileID uint32, entry servingFile) {
	progress := s.cfg.Callbacks.FileProgress
	report := func(done int64, complete bool, err error) {
		if progress != nil {
			progress(number, fileID, done, entry.size, complete, err)
		}
	}
	snap, err := InspectDirectory(entry.path)
	if err != nil || (entry.digest != "" && snap.Stamp != entry.digest) {
		report(0, false, errors.New("源文件夹已变化，请重新发送"))
		return
	}
	s.confirmFileRequest(number, entry)
	if requested := s.cfg.Callbacks.FileRequested; requested != nil {
		requested(entry.transferID)
	}
	classic := true
	if p := s.peer(entry.peerID); p != nil {
		classic = p.classic
	}
	var done int64
	last := time.Now()
	report(0, false, nil)

	writeAll := func(b []byte) error {
		_ = conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
		_, werr := conn.Write(b)
		return werr
	}

	var walkDir func(dirPath, dirName string, depth int) error
	walkDir = func(dirPath, dirName string, depth int) error {
		if depth > maxDirDepth {
			return errors.New("文件夹层级过深")
		}
		if s.ctx.Err() != nil || !s.fileRecipientOnline(entry) || (s.cfg.Callbacks.AllowFile != nil && !s.cfg.Callbacks.AllowFile(entry.transferID)) {
			return context.Canceled
		}
		info, err := os.Lstat(dirPath)
		if err != nil {
			return err
		}
		if err := writeAll(formatDirEntryHeader(dirName, 0, fileDir, info.ModTime().Unix(), classic)); err != nil {
			return err
		}
		entries, err := os.ReadDir(dirPath)
		if err != nil {
			return err
		}
		for _, de := range entries {
			if s.ctx.Err() != nil || !s.fileRecipientOnline(entry) || (s.cfg.Callbacks.AllowFile != nil && !s.cfg.Callbacks.AllowFile(entry.transferID)) {
				return context.Canceled
			}
			childPath := filepath.Join(dirPath, de.Name())
			ci, err := os.Lstat(childPath)
			if err != nil {
				return err
			}
			if ci.Mode()&os.ModeSymlink != 0 {
				continue
			}
			if ci.IsDir() {
				if err := walkDir(childPath, de.Name(), depth+1); err != nil {
					return err
				}
				continue
			}
			if !ci.Mode().IsRegular() {
				continue
			}
			if err := writeAll(formatDirEntryHeader(de.Name(), ci.Size(), fileRegular, ci.ModTime().Unix(), classic)); err != nil {
				return err
			}
			f, err := os.Open(childPath)
			if err != nil {
				return err
			}
			var sent int64
			for sent < ci.Size() {
				if s.ctx.Err() != nil || !s.fileRecipientOnline(entry) || (s.cfg.Callbacks.AllowFile != nil && !s.cfg.Callbacks.AllowFile(entry.transferID)) {
					_ = f.Close()
					return context.Canceled
				}
				_ = conn.SetWriteDeadline(time.Now().Add(20 * time.Second))
				n, cerr := io.CopyN(conn, f, min(256<<10, ci.Size()-sent))
				sent += n
				done += n
				if cerr != nil {
					_ = f.Close()
					return cerr
				}
				if time.Since(last) >= 200*time.Millisecond {
					report(done, false, nil)
					last = time.Now()
				}
			}
			_ = f.Close()
		}
		return writeAll(formatDirEntryHeader(".", 0, fileRetParent, info.ModTime().Unix(), classic))
	}

	rootName := entry.name
	if rootName == "" {
		rootName = filepath.Base(entry.path)
	}
	if err := walkDir(entry.path, rootName, 0); err != nil {
		if !errors.Is(err, context.Canceled) {
			report(done, false, errors.New("对方断开了文件夹传输连接，可重新接收"))
		}
		return
	}
	report(done, true, nil)
}

// DownloadDirectory requests an IPMSG/FeiQ folder via IPMSG_GETDIRFILES (0x62)
// and writes its contents safely under stageRoot.
func (s *Service) DownloadDirectory(ctx context.Context, peerID string, packetNumber uint64, fileID uint32,
	stageRoot string, progress func(done int64)) (int64, int, error) {
	state := s.peer(peerID)
	if state == nil {
		return 0, 0, errors.New("IPMSG peer is offline")
	}
	dialer := net.Dialer{Timeout: 8 * time.Second}
	if ip := s.cfg.BindIP; ip.IsValid() && !ip.IsUnspecified() {
		dialer.LocalAddr = &net.TCPAddr{IP: net.IP(ip.AsSlice())}
	}
	conn, err := dialer.DialContext(ctx, "tcp4", state.addr.String())
	if err != nil {
		return 0, 0, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	extra := fmt.Sprintf("%x:%x:", packetNumber, fileID)
	request := s.buildPacket(state, s.nextPacket(), commandGetDirFiles, extra)
	_ = conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
	if _, err := conn.Write(request); err != nil {
		return 0, 0, err
	}
	return readDirectoryStream(ctx, conn, stageRoot, progress)
}

func readDirectoryStream(ctx context.Context, conn net.Conn, stageRoot string, progress func(done int64)) (int64, int, error) {
	if err := os.MkdirAll(stageRoot, 0700); err != nil {
		return 0, 0, err
	}
	reader := bufio.NewReaderSize(conn, 256<<10)
	var stack []string
	var totalBytes int64
	var fileCount, entryCount int
	rootEntered := false
	last := time.Now()
	buf := make([]byte, 256<<10)

	for {
		if err := ctx.Err(); err != nil {
			return totalBytes, fileCount, err
		}
		_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
		hdrLenHex := make([]byte, 4)
		_, err := io.ReadFull(reader, hdrLenHex)
		if err != nil {
			if (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) && rootEntered && len(stack) == 0 {
				break
			}
			if errors.Is(err, io.EOF) && !rootEntered {
				return 0, 0, io.EOF
			}
			return totalBytes, fileCount, err
		}
		hdrLen, err := strconv.ParseInt(string(hdrLenHex), 16, 32)
		if err != nil || hdrLen < 8 || hdrLen > maxDirHeader {
			return totalBytes, fileCount, errors.New("无效的文件夹传输头长度")
		}
		rest := make([]byte, hdrLen-4)
		if _, err := io.ReadFull(reader, rest); err != nil {
			return totalBytes, fileCount, err
		}
		name, size, attr, err := parseDirEntryHeader(rest)
		if err != nil {
			return totalBytes, fileCount, err
		}
		entryCount++
		if entryCount > maxDirEntries {
			return totalBytes, fileCount, errors.New("接收文件夹项目数量超出限制")
		}
		kind := attr & 0xff
		switch kind {
		case fileRetParent:
			if len(stack) == 0 {
				// A parent entry before the root folder is a malformed stream,
				// not an empty folder.
				return totalBytes, fileCount, errors.New("无效的文件夹传输顺序")
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				// Root directory closed cleanly.
				if progress != nil {
					progress(totalBytes)
				}
				return totalBytes, fileCount, nil
			}
		case fileDir:
			if !rootEntered {
				// First directory header is the offered root folder itself; place its
				// contents directly inside stageRoot so stageRoot publishes as the folder.
				rootEntered = true
				stack = append(stack, "")
				continue
			}
			safe := safeDirEntryName(name)
			if len(stack) >= maxDirDepth {
				return totalBytes, fileCount, errors.New("接收文件夹层级过深")
			}
			stack = append(stack, safe)
			rel := joinDirStack(stack)
			if err := os.MkdirAll(filepath.Join(stageRoot, rel), 0700); err != nil {
				return totalBytes, fileCount, err
			}
		case fileRegular, fileClipboard:
			if !rootEntered {
				return totalBytes, fileCount, errors.New("无效的文件夹传输顺序")
			}
			if size < 0 {
				return totalBytes, fileCount, errors.New("无效的子文件大小")
			}
			safe := safeDirEntryName(name)
			relDir := joinDirStack(stack)
			dir := filepath.Join(stageRoot, relDir)
			if err := os.MkdirAll(dir, 0700); err != nil {
				return totalBytes, fileCount, err
			}
			f, err := createUniqueFile(dir, safe)
			if err != nil {
				return totalBytes, fileCount, err
			}
			var remain = size
			for remain > 0 {
				if err := ctx.Err(); err != nil {
					_ = f.Close()
					return totalBytes, fileCount, err
				}
				_ = conn.SetReadDeadline(time.Now().Add(20 * time.Second))
				chunk := int64(len(buf))
				if remain < chunk {
					chunk = remain
				}
				n, rerr := reader.Read(buf[:chunk])
				if n > 0 {
					if _, werr := f.Write(buf[:n]); werr != nil {
						_ = f.Close()
						return totalBytes, fileCount, werr
					}
					remain -= int64(n)
					totalBytes += int64(n)
					if progress != nil && time.Since(last) >= 200*time.Millisecond {
						progress(totalBytes)
						last = time.Now()
					}
				}
				if rerr != nil {
					_ = f.Close()
					return totalBytes, fileCount, rerr
				}
			}
			if err := f.Close(); err != nil {
				return totalBytes, fileCount, err
			}
			fileCount++
		default:
			// Skip unknown non-file entry payload if any.
			if size > 0 {
				if _, err := io.CopyN(io.Discard, reader, size); err != nil {
					return totalBytes, fileCount, err
				}
			}
		}
	}
	if progress != nil {
		progress(totalBytes)
	}
	return totalBytes, fileCount, nil
}

// safeDirEntryName also avoids Windows device names (CON, NUL, COM1, ...),
// which would otherwise be written to the device instead of a file.
func safeDirEntryName(name string) string {
	safe := safeLegacyName(name)
	stem := strings.ToUpper(strings.TrimRight(strings.SplitN(safe, ".", 2)[0], " "))
	switch {
	case stem == "CON" || stem == "PRN" || stem == "AUX" || stem == "NUL",
		len(stem) == 4 && (strings.HasPrefix(stem, "COM") || strings.HasPrefix(stem, "LPT")) && stem[3] >= '0' && stem[3] <= '9':
		return "_" + safe
	}
	return safe
}

// createUniqueFile never replaces an earlier entry: two names that clean to
// the same file get "name (2).ext" and so on.
func createUniqueFile(dir, name string) (*os.File, error) {
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	candidate := name
	for i := 2; ; i++ {
		f, err := os.OpenFile(filepath.Join(dir, candidate), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if !errors.Is(err, os.ErrExist) || i > maxDirEntries {
			return f, err
		}
		candidate = fmt.Sprintf("%s (%d)%s", base, i, ext)
	}
}

func joinDirStack(stack []string) string {
	var parts []string
	for _, s := range stack {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return filepath.Join(parts...)
}

func parseDirEntryHeader(rest []byte) (name string, size int64, attr uint32, err error) {
	// Expected: :<name>:<hex-size>:<hex-attr>[:ext=val...]:
	if len(rest) < 4 || rest[0] != ':' {
		return "", 0, 0, errors.New("malformed directory entry header")
	}
	// Replace escaped "::" in filename before splitting.
	escaped := strings.ReplaceAll(string(rest[1:]), "::", "\x01")
	fields := strings.Split(escaped, ":")
	if len(fields) < 3 {
		return "", 0, 0, errors.New("incomplete directory entry header")
	}
	name = decodeLegacyString([]byte(strings.ReplaceAll(fields[0], "\x01", ":")))
	size, err = strconv.ParseInt(strings.TrimSpace(fields[1]), 16, 64)
	if err != nil || size < 0 {
		return "", 0, 0, errors.New("invalid directory entry size")
	}
	attr64, err := strconv.ParseUint(strings.TrimSpace(fields[2]), 16, 32)
	if err != nil {
		return "", 0, 0, errors.New("invalid directory entry attribute")
	}
	return name, size, uint32(attr64), nil
}
