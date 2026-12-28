package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"goim/internal/domain"
)

const maxSavedStickers = 500

func (n *Node) stickersDir() string {
	return filepath.Join(n.dir, "stickers")
}

func (n *Node) importStickers(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	dir := n.stickersDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return fmt.Errorf("无法创建表情包目录：%w", err)
	}

	type preparedSticker struct {
		sticker domain.Sticker
	}
	var prepared []preparedSticker
	seenBatch := make(map[string]bool, len(paths))
	skipped := 0
	var lastErr error

	for _, rawPath := range paths {
		clean := strings.TrimSpace(rawPath)
		if clean == "" {
			continue
		}
		stk, err := prepareStickerFile(clean, dir)
		if err != nil {
			skipped++
			lastErr = err
			continue
		}
		if seenBatch[stk.Hash] {
			continue
		}
		seenBatch[stk.Hash] = true
		prepared = append(prepared, preparedSticker{sticker: stk})
	}

	if len(prepared) == 0 {
		if lastErr != nil {
			return lastErr
		}
		return errors.New("未找到受支持的图片文件（支持 PNG、JPEG、GIF 和 WebP）")
	}

	added, moved := 0, 0
	var evicted []string
	err := n.change(func(s *domain.State) {
		now := time.Now()
		// Process in reverse order when batch importing so the first selected item
		// lands at the very top (newest-first) while preserving relative order,
		// and each newly imported/favorited item always sits ahead of older ones.
		for i := len(prepared) - 1; i >= 0; i-- {
			stk := prepared[i].sticker
			stk.AddedAt = now.Add(time.Duration(len(prepared)-i) * time.Nanosecond)
			existingIdx := -1
			for idx, old := range s.Stickers {
				if old.Hash == stk.Hash {
					existingIdx = idx
					break
				}
			}
			if existingIdx >= 0 {
				existing := s.Stickers[existingIdx]
				existing.Path = stk.Path
				existing.MIME = stk.MIME
				existing.Animated = stk.Animated
				existing.AddedAt = stk.AddedAt
				if existing.Name == "" {
					existing.Name = stk.Name
				}
				s.Stickers = append(s.Stickers[:existingIdx], s.Stickers[existingIdx+1:]...)
				s.Stickers = append([]domain.Sticker{existing}, s.Stickers...)
				moved++
			} else {
				s.Stickers = append([]domain.Sticker{stk}, s.Stickers...)
				added++
			}
		}
		if len(s.Stickers) > maxSavedStickers {
			kept := make(map[string]bool, maxSavedStickers)
			for _, stk := range s.Stickers[:maxSavedStickers] {
				kept[stk.Path] = true
			}
			for _, f := range s.Files {
				if f.SourcePath != "" {
					kept[f.SourcePath] = true
				}
			}
			for _, old := range s.Stickers[maxSavedStickers:] {
				if !kept[old.Path] {
					evicted = append(evicted, old.Path)
				}
			}
			s.Stickers = s.Stickers[:maxSavedStickers]
		}
		s.Error = ""
		s.Notice = stickerImportNotice(added, moved, skipped)
	})
	if err != nil {
		return err
	}
	for _, oldPath := range evicted {
		n.removeManagedStickerFile(oldPath)
	}
	return nil
}

func stickerImportNotice(added, moved, skipped int) string {
	switch {
	case added == 1 && moved == 0 && skipped == 0:
		return "已添加到表情包"
	case added == 0 && moved == 1 && skipped == 0:
		return "已在表情包中，已移到最前"
	case added > 0 && skipped == 0:
		return fmt.Sprintf("已导入 %d 个表情包", added)
	case added > 0 && skipped > 0:
		return fmt.Sprintf("已导入 %d 个表情包，跳过 %d 个不支持的文件", added, skipped)
	case moved > 0 && skipped == 0:
		return fmt.Sprintf("%d 个表情包已在收藏中，已移到最前", moved)
	case moved > 0 && skipped > 0:
		return fmt.Sprintf("%d 个已在收藏中，跳过 %d 个不支持的文件", moved, skipped)
	default:
		return "已更新表情包"
	}
}

func prepareStickerFile(srcPath, destDir string) (domain.Sticker, error) {
	info, err := os.Stat(srcPath)
	if err != nil || info == nil || !info.Mode().IsRegular() {
		return domain.Sticker{}, errors.New("无法读取图片文件")
	}
	if info.Size() <= 0 || info.Size() > maxInlineImageBytes {
		return domain.Sticker{}, errors.New("表情包图片大小需在 24 MB 以内")
	}
	f, err := os.Open(srcPath)
	if err != nil {
		return domain.Sticker{}, errors.New("无法打开图片文件")
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, maxInlineImageBytes+1))
	if err != nil {
		return domain.Sticker{}, errors.New("无法读取图片内容")
	}
	if len(data) == 0 || int64(len(data)) > maxInlineImageBytes {
		return domain.Sticker{}, errors.New("表情包图片大小需在 24 MB 以内")
	}

	mime := inspectInlineImage(bytes.NewReader(data))
	ext := imageSuffix(mime)
	if mime == "" || ext == "" {
		return domain.Sticker{}, errors.New("不支持的图片格式，请选择 PNG、JPEG、GIF 或 WebP 图片")
	}

	animated := false
	if mime == "image/gif" {
		animated = gifHasMultipleFrames(data)
	}

	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	destPath := filepath.Join(destDir, hash+ext)
	if _, statErr := os.Stat(destPath); statErr != nil {
		tmp, tmpErr := os.CreateTemp(destDir, "sticker-*.tmp")
		if tmpErr != nil {
			return domain.Sticker{}, fmt.Errorf("无法保存表情包：%w", tmpErr)
		}
		tmpName := tmp.Name()
		_, writeErr := tmp.Write(data)
		closeErr := tmp.Close()
		if writeErr != nil || closeErr != nil {
			_ = os.Remove(tmpName)
			return domain.Sticker{}, errors.New("无法写入表情包文件")
		}
		if renameErr := os.Rename(tmpName, destPath); renameErr != nil {
			// On Windows, Rename fails if another goroutine created destPath concurrently.
			if _, existsErr := os.Stat(destPath); existsErr != nil {
				_ = os.Remove(tmpName)
				return domain.Sticker{}, fmt.Errorf("无法保存表情包：%w", renameErr)
			}
			_ = os.Remove(tmpName)
		}
	}

	name := strings.TrimSuffix(filepath.Base(srcPath), filepath.Ext(srcPath))
	if len([]rune(name)) > 48 {
		name = string([]rune(name)[:48])
	}
	return domain.Sticker{
		ID:       "stk-" + hash[:16],
		Name:     name,
		Path:     destPath,
		Hash:     hash,
		MIME:     mime,
		Animated: animated,
	}, nil
}

func (n *Node) deleteSticker(id string) error {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	var removedPath string
	var stillReferenced bool
	err := n.change(func(s *domain.State) {
		idx := -1
		for i, stk := range s.Stickers {
			if stk.ID == id {
				idx = i
				removedPath = stk.Path
				break
			}
		}
		if idx < 0 {
			return
		}
		s.Stickers = append(s.Stickers[:idx], s.Stickers[idx+1:]...)
		for _, stk := range s.Stickers {
			if stk.Path == removedPath {
				stillReferenced = true
				break
			}
		}
		if !stillReferenced {
			for _, f := range s.Files {
				if f.SourcePath == removedPath {
					stillReferenced = true
					break
				}
			}
		}
		s.Error = ""
		s.Notice = "已删除表情包"
	})
	if err != nil {
		return err
	}
	if removedPath != "" && !stillReferenced {
		n.removeManagedStickerFile(removedPath)
	}
	return nil
}

func (n *Node) moveStickerToTop(id string) error {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	return n.change(func(s *domain.State) {
		idx := -1
		for i, stk := range s.Stickers {
			if stk.ID == id {
				idx = i
				break
			}
		}
		if idx <= 0 {
			return
		}
		stk := s.Stickers[idx]
		stk.AddedAt = time.Now()
		s.Stickers = append(s.Stickers[:idx], s.Stickers[idx+1:]...)
		s.Stickers = append([]domain.Sticker{stk}, s.Stickers...)
		s.Error = ""
		s.Notice = "已移到最前"
	})
}

func (n *Node) removeManagedStickerFile(filePath string) {
	if filePath == "" {
		return
	}
	dir := filepath.Clean(n.stickersDir())
	clean := filepath.Clean(filePath)
	rel, err := filepath.Rel(dir, clean)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return
	}
	_ = os.Remove(clean)
}

// gifHasMultipleFrames scans GIF binary block headers without decoding pixels,
// preventing OOM on high-resolution or high-frame-count GIFs.
func gifHasMultipleFrames(data []byte) bool {
	if len(data) < 13 || (!bytes.HasPrefix(data, []byte("GIF87a")) && !bytes.HasPrefix(data, []byte("GIF89a"))) {
		return false
	}
	pos := 13
	if packed := data[10]; packed&0x80 != 0 {
		gctSize := 3 * (1 << ((packed & 0x07) + 1))
		pos += gctSize
	}
	frames := 0
	for pos < len(data) {
		switch data[pos] {
		case 0x3B: // Trailer
			return frames > 1
		case 0x2C: // Image Descriptor
			frames++
			if frames > 1 {
				return true
			}
			if pos+10 > len(data) {
				return false
			}
			packed := data[pos+9]
			pos += 10
			if packed&0x80 != 0 {
				lctSize := 3 * (1 << ((packed & 0x07) + 1))
				pos += lctSize
			}
			if pos >= len(data) {
				return false
			}
			pos++ // LZW minimum code size
			pos = skipGIFSubBlocks(data, pos)
		case 0x21: // Extension Introducer
			if pos+2 > len(data) {
				return false
			}
			pos += 2 // 0x21 + label
			pos = skipGIFSubBlocks(data, pos)
		default:
			return frames > 1
		}
	}
	return frames > 1
}

func skipGIFSubBlocks(data []byte, pos int) int {
	for pos < len(data) {
		n := int(data[pos])
		pos++
		if n == 0 {
			return pos
		}
		if pos+n > len(data) {
			return len(data)
		}
		pos += n
	}
	return len(data)
}
