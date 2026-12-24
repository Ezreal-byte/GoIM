//go:build windows

package selfupdate

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/pe"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vivaui/viva/update"
)

const (
	maxPortableEntries = 4096
	maxPortableBytes   = int64(2) << 30
)

func installWindowsZIP(offer Offer, artifact string, args []string, quit func()) error {
	if offer.asset.Format != update.FormatZIP {
		return fmt.Errorf("%w: portable windows update requires a zip archive, not %q", update.ErrManifest, offer.asset.Format)
	}
	if err := verifyPortableArtifact(artifact, offer.asset); err != nil {
		return err
	}
	extractRoot, err := os.MkdirTemp("", "goim-portable-update-")
	if err != nil {
		return fmt.Errorf("selfupdate: create portable staging dir: %w", err)
	}
	defer os.RemoveAll(extractRoot)

	payloadDir, err := extractPortableZIP(artifact, extractRoot, offer.Version, runtime.GOARCH)
	if err != nil {
		return err
	}
	if err := verifyPortablePayload(payloadDir, offer.Version, runtime.GOARCH); err != nil {
		return err
	}
	return update.Install(update.InstallOptions{
		Payload: payloadDir,
		Asset:   offer.asset,
		Version: offer.Version,
		App:     AppID,
		Args:    args,
	}, quit)
}

func verifyPortableArtifact(artifact string, asset update.Asset) error {
	info, err := os.Lstat(artifact)
	if err != nil {
		return fmt.Errorf("selfupdate: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return fmt.Errorf("%w: %s is not a regular file", update.ErrManifest, artifact)
	}
	if asset.Size > 0 && info.Size() != asset.Size {
		return fmt.Errorf("%w: %s is %d bytes, expected %d", update.ErrSize, filepath.Base(artifact), info.Size(), asset.Size)
	}
	if len(asset.SHA256) != 64 {
		return fmt.Errorf("%w: portable update asset is missing a SHA-256 digest", update.ErrManifest)
	}
	f, err := os.Open(artifact)
	if err != nil {
		return fmt.Errorf("selfupdate: %w", err)
	}
	hash := sha256.New()
	_, copyErr := io.Copy(hash, f)
	closeErr := f.Close()
	if copyErr != nil {
		return fmt.Errorf("selfupdate: %w", copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("selfupdate: %w", closeErr)
	}
	digest := hex.EncodeToString(hash.Sum(nil))
	if !strings.EqualFold(digest, asset.SHA256) {
		return fmt.Errorf("%w: %s", update.ErrChecksum, filepath.Base(artifact))
	}
	return nil
}

func extractPortableZIP(archive, dest, version, arch string) (string, error) {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return "", fmt.Errorf("%w: reading %s: %v", update.ErrUnsafeArchive, filepath.Base(archive), err)
	}
	defer reader.Close()
	if len(reader.File) == 0 {
		return "", fmt.Errorf("%w: portable archive is empty", update.ErrManifest)
	}
	if len(reader.File) > maxPortableEntries {
		return "", fmt.Errorf("%w: portable archive has too many entries (%d)", update.ErrUnsafeArchive, len(reader.File))
	}
	expectedRoot := AssetName(version, "windows", arch, "")
	payloadDir := filepath.Join(dest, expectedRoot)
	if err := os.MkdirAll(payloadDir, 0o755); err != nil {
		return "", fmt.Errorf("selfupdate: %w", err)
	}

	seenLower := make(map[string]bool, len(reader.File))
	var totalBytes int64
	for _, entry := range reader.File {
		if entry.Name == "" {
			continue
		}
		if entry.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("%w: %s is a symlink", update.ErrUnsafeArchive, entry.Name)
		}
		rel, isDir, err := portableArchiveEntryPath(entry.Name, expectedRoot)
		if err != nil {
			return "", err
		}
		if rel == "" {
			continue
		}
		if strings.EqualFold(filepath.Base(rel), "Uninstall.exe") {
			return "", fmt.Errorf("%w: portable archive must not contain %s", update.ErrUnsafeArchive, entry.Name)
		}
		key := strings.ToLower(rel)
		if seenLower[key] {
			return "", fmt.Errorf("%w: duplicate entry %s", update.ErrUnsafeArchive, entry.Name)
		}
		seenLower[key] = true

		target := filepath.Join(payloadDir, filepath.FromSlash(rel))
		if isDir || entry.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return "", fmt.Errorf("selfupdate: %w", err)
			}
			continue
		}
		if !entry.Mode().IsRegular() {
			return "", fmt.Errorf("%w: %s is not a regular file", update.ErrUnsafeArchive, entry.Name)
		}
		if err := extractPortableFile(entry, target, &totalBytes); err != nil {
			return "", err
		}
	}
	return payloadDir, nil
}

func portableArchiveEntryPath(name, expectedRoot string) (rel string, isDir bool, err error) {
	if strings.ContainsRune(name, '\\') || strings.HasPrefix(name, "/") {
		return "", false, fmt.Errorf("%w: %s has an invalid path separator or root", update.ErrUnsafeArchive, name)
	}
	isDir = strings.HasSuffix(name, "/")
	trimmed := strings.TrimSuffix(name, "/")
	if trimmed == "" {
		return "", isDir, fmt.Errorf("%w: invalid empty archive entry", update.ErrUnsafeArchive)
	}
	segments := strings.Split(trimmed, "/")
	for _, segment := range segments {
		if segment == "" || segment == "." || segment == ".." || strings.ContainsRune(segment, ':') || isWindowsReservedName(segment) {
			return "", false, fmt.Errorf("%w: unsafe path segment in %s", update.ErrUnsafeArchive, name)
		}
	}
	if segments[0] != expectedRoot {
		return "", false, fmt.Errorf("%w: unexpected top-level entry %q, want %q", update.ErrManifest, segments[0], expectedRoot)
	}
	if len(segments) == 1 {
		return "", true, nil
	}
	return strings.Join(segments[1:], "/"), isDir, nil
}

func isWindowsReservedName(segment string) bool {
	base := segment
	if dot := strings.IndexByte(base, '.'); dot >= 0 {
		base = base[:dot]
	}
	switch strings.ToUpper(strings.TrimRight(base, " .")) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

func extractPortableFile(entry *zip.File, target string, totalBytes *int64) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return fmt.Errorf("selfupdate: %w", err)
	}
	src, err := entry.Open()
	if err != nil {
		return fmt.Errorf("selfupdate: open %s: %w", entry.Name, err)
	}
	defer src.Close()
	mode := entry.Mode().Perm() & 0o777
	if mode == 0 {
		mode = 0o644
	}
	dst, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return fmt.Errorf("selfupdate: %w", err)
	}
	limit := maxPortableBytes - *totalBytes + 1
	written, copyErr := io.Copy(dst, io.LimitReader(src, limit))
	closeErr := dst.Close()
	if copyErr != nil {
		return fmt.Errorf("selfupdate: unpack %s: %w", entry.Name, copyErr)
	}
	if closeErr != nil {
		return fmt.Errorf("selfupdate: %w", closeErr)
	}
	*totalBytes += written
	if *totalBytes > maxPortableBytes {
		return fmt.Errorf("%w: portable archive exceeds %d bytes", update.ErrUnsafeArchive, maxPortableBytes)
	}
	return nil
}

func verifyPortablePayload(payloadDir, version, arch string) error {
	for _, required := range []string{"GoIM.exe", "goim-snip.exe", "build-info.json"} {
		info, err := os.Lstat(filepath.Join(payloadDir, required))
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return fmt.Errorf("%w: portable archive is missing %s", update.ErrManifest, required)
		}
	}
	rawInfo, err := os.ReadFile(filepath.Join(payloadDir, "build-info.json"))
	if err != nil {
		return fmt.Errorf("%w: read build-info.json: %v", update.ErrManifest, err)
	}
	if len(rawInfo) > maxBuildInfoBytes {
		return fmt.Errorf("%w: build-info.json is too large", update.ErrManifest)
	}
	rawInfo = bytes.TrimPrefix(rawInfo, []byte{0xEF, 0xBB, 0xBF})
	var meta struct {
		Version string `json:"version"`
		OS      string `json:"os"`
		Arch    string `json:"arch"`
	}
	if err := json.Unmarshal(rawInfo, &meta); err != nil {
		return fmt.Errorf("%w: invalid build-info.json: %v", update.ErrManifest, err)
	}
	if meta.Version != version || !strings.EqualFold(meta.OS, "windows") || !strings.EqualFold(meta.Arch, arch) {
		return fmt.Errorf("%w: portable build-info.json (%s %s/%s) does not match expected (%s windows/%s)",
			update.ErrManifest, meta.Version, meta.OS, meta.Arch, version, arch)
	}
	expectedMachine, err := expectedPEMachine(arch)
	if err != nil {
		return err
	}
	return filepath.WalkDir(payloadDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: unexpected symlink %s", update.ErrUnsafeArchive, entry.Name())
		}
		if entry.IsDir() {
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%w: non-regular file %s", update.ErrUnsafeArchive, entry.Name())
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ".exe") {
			if err := verifyPEExecutable(path, expectedMachine); err != nil {
				return err
			}
		}
		return nil
	})
}

func expectedPEMachine(arch string) (uint16, error) {
	switch arch {
	case "amd64":
		return pe.IMAGE_FILE_MACHINE_AMD64, nil
	case "arm64":
		return pe.IMAGE_FILE_MACHINE_ARM64, nil
	default:
		return 0, fmt.Errorf("%w: unsupported windows architecture %q", update.ErrUnsupported, arch)
	}
}

func verifyPEExecutable(path string, expectedMachine uint16) error {
	f, err := pe.Open(path)
	if err != nil {
		return fmt.Errorf("%w: %s is not a valid Windows executable: %v", update.ErrManifest, filepath.Base(path), err)
	}
	machine := f.Machine
	_ = f.Close()
	if machine != expectedMachine {
		return fmt.Errorf("%w: %s targets PE machine 0x%x, expected 0x%x", update.ErrManifest, filepath.Base(path), machine, expectedMachine)
	}
	return nil
}
