// Package updatemirror manages an administrator's verified local cache of
// official GoIM releases and serves them over the LAN with concurrency limits.
package updatemirror

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/update"

	"goim/internal/buildinfo"
	"goim/internal/debupdate"
	"goim/internal/domain"
)

const (
	AppID           = "dev.goim.desktop"
	Channel         = "stable"
	FeedName        = "goim-update.json"
	ReleasesBaseURL = buildinfo.RepositoryURL + "/releases"
	MaxFeedBytes    = 1 << 20
	MaxNotesBytes   = 512 << 10
	MaxAssetBytes   = 512 << 20
)

var stableVersionRe = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

func StableVersion(value string) (string, bool) {
	v := strings.TrimPrefix(strings.TrimSpace(value), "v")
	return v, len(v) <= 32 && stableVersionRe.MatchString(v)
}

func AssetName(version, goos, arch, suffix string) string {
	return "GoIM_" + version + "_" + goos + "_" + arch + suffix
}

func AssetURL(version, goos, arch, suffix string) string {
	return ReleasesBaseURL + "/download/v" + version + "/" + AssetName(version, goos, arch, suffix)
}

type storedAsset struct {
	Name      string `json:"name"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
	Format    string `json:"format"`
	Size      int64  `json:"size"`
	SHA256    string `json:"sha256"`
	Downloads uint64 `json:"downloads,omitempty"`
}

type storedVersion struct {
	Version      string        `json:"version"`
	Date         time.Time     `json:"date"`
	ImportedAt   time.Time     `json:"imported_at"`
	NotesSummary string        `json:"notes_summary,omitempty"`
	HasNotes     bool          `json:"has_notes,omitempty"`
	Assets       []storedAsset `json:"assets"`
	Downloads    uint64        `json:"downloads,omitempty"`
}

type mirrorIndex struct {
	LatestVersion  string                   `json:"latest_version,omitempty"`
	TotalDownloads uint64                   `json:"total_downloads,omitempty"`
	BytesServed    int64                    `json:"bytes_served,omitempty"`
	Versions       map[string]storedVersion `json:"versions,omitempty"`
}

// Store holds verified official GoIM release files on the administrator's host.
type Store struct {
	mu            sync.Mutex
	ioMu          sync.Mutex
	dir           string
	publicKey     ed25519.PublicKey
	maxConcurrent int
	active        int
	index         mirrorIndex
	onChange      func()
	pullCancel    func()
	pull          domain.UpdateMirrorPullTask
	catalog       []domain.UpdateMirrorReleaseOption
	catalogLoad   bool
	catalogErr    string
	lastErr       string
}

// DefaultDir returns the default cache location for the LAN update mirror.
func DefaultDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "GoIM", "update-mirror"), nil
}

// Open initializes or loads a verified mirror store at dir.
func Open(dir, publicKey string, maxConcurrent int, onChange func()) (*Store, error) {
	if strings.TrimSpace(dir) == "" {
		var err error
		dir, err = DefaultDir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	var parsedKey ed25519.PublicKey
	if strings.TrimSpace(publicKey) != "" {
		var err error
		parsedKey, err = update.ParsePublicKey(publicKey)
		if err != nil {
			return nil, fmt.Errorf("invalid update public key: %w", err)
		}
	}
	cfg := domain.UpdateMirrorConfig{MaxConcurrent: maxConcurrent}
	s := &Store{
		dir:           dir,
		publicKey:     parsedKey,
		maxConcurrent: cfg.EffectiveMaxConcurrent(),
		index:         mirrorIndex{Versions: make(map[string]storedVersion)},
		onChange:      onChange,
	}
	_ = s.loadIndex()
	return s, nil
}

func (s *Store) Dir() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dir
}

func (s *Store) SetMaxConcurrent(n int) {
	s.mu.Lock()
	cfg := domain.UpdateMirrorConfig{MaxConcurrent: n}
	s.maxConcurrent = cfg.EffectiveMaxConcurrent()
	s.mu.Unlock()
	s.notify()
}

func (s *Store) SetPublicKey(key ed25519.PublicKey) {
	s.mu.Lock()
	s.publicKey = append(ed25519.PublicKey(nil), key...)
	s.mu.Unlock()
}

func (s *Store) notify() {
	if s.onChange != nil {
		s.onChange()
	}
}

func (s *Store) indexPath() string {
	return filepath.Join(s.dir, "index.json")
}

func (s *Store) versionDir(version string) string {
	return filepath.Join(s.dir, "v"+version)
}

func (s *Store) assetPath(version, name string) string {
	return filepath.Join(s.versionDir(version), "assets", name)
}

func (s *Store) loadIndex() error {
	raw, err := os.ReadFile(s.indexPath())
	if err != nil {
		return err
	}
	var idx mirrorIndex
	if err := json.Unmarshal(raw, &idx); err != nil {
		return err
	}
	if idx.Versions == nil {
		idx.Versions = make(map[string]storedVersion)
	}
	// Prune entries whose signed manifest disappeared on disk.
	for ver := range idx.Versions {
		if !fileExists(filepath.Join(s.versionDir(ver), FeedName)) ||
			!fileExists(filepath.Join(s.versionDir(ver), FeedName+".sig")) {
			delete(idx.Versions, ver)
		}
	}
	if idx.LatestVersion != "" {
		if _, ok := idx.Versions[idx.LatestVersion]; !ok {
			idx.LatestVersion = ""
		}
	}
	s.index = idx
	return nil
}

// Caller holds s.mu.
func (s *Store) saveIndexLocked() error {
	raw, err := json.MarshalIndent(s.index, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := s.indexPath() + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.indexPath())
}

// VerifyFeed checks the official Ed25519 signature and structure of goim-update.json.
func VerifyFeed(pubKey ed25519.PublicKey, feedBytes []byte, sigText string) (*update.Feed, error) {
	if len(pubKey) != ed25519.PublicKeySize {
		return nil, errors.New("当前构建未内置官方更新公钥，无法校验版本签名")
	}
	if len(feedBytes) == 0 || len(feedBytes) > MaxFeedBytes {
		return nil, fmt.Errorf("%w: invalid feed size", update.ErrManifest)
	}
	sigBytes, err := decodeSignature(sigText)
	if err != nil || !ed25519.Verify(pubKey, feedBytes, sigBytes) {
		return nil, fmt.Errorf("%w: goim-update.json 官方签名校验失败", update.ErrSignature)
	}
	var feed update.Feed
	if err := json.Unmarshal(feedBytes, &feed); err != nil {
		return nil, fmt.Errorf("%w: %v", update.ErrManifest, err)
	}
	if feed.Schema != update.SchemaVersion || feed.App != AppID || feed.Channel != Channel {
		return nil, fmt.Errorf("%w: 清单应用或通道不匹配", update.ErrManifest)
	}
	ver, ok := StableVersion(feed.Latest.Version)
	if !ok || ver != feed.Latest.Version {
		return nil, fmt.Errorf("%w: 清单版本号非法", update.ErrManifest)
	}
	for _, a := range feed.Latest.Assets {
		suffix, ok := assetSuffix(a.OS, a.Format)
		if !ok {
			return nil, fmt.Errorf("%w: 清单包含未识别的包格式 %s/%s", update.ErrManifest, a.OS, a.Format)
		}
		if a.URL != AssetURL(ver, a.OS, a.Arch, suffix) {
			return nil, fmt.Errorf("%w: 清单资产地址与官方发布路径不匹配", update.ErrManifest)
		}
		if a.Size <= 0 || a.Size > MaxAssetBytes || len(a.SHA256) != 64 {
			return nil, fmt.Errorf("%w: 清单资产大小或校验和无效", update.ErrManifest)
		}
	}
	return &feed, nil
}

func decodeSignature(text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if raw, err := base64.StdEncoding.DecodeString(text); err == nil && len(raw) == ed25519.SignatureSize {
		return raw, nil
	}
	if raw, err := base64.RawStdEncoding.DecodeString(text); err == nil && len(raw) == ed25519.SignatureSize {
		return raw, nil
	}
	if raw, err := hex.DecodeString(text); err == nil && len(raw) == ed25519.SignatureSize {
		return raw, nil
	}
	return nil, errors.New("invalid ed25519 signature encoding")
}

func assetSuffix(goos, format string) (string, bool) {
	switch {
	case goos == "windows" && format == update.FormatNSIS:
		return "-Setup.exe", true
	case goos == "windows" && format == update.FormatZIP:
		return ".zip", true
	case goos == "darwin" && format == update.FormatZIP:
		return ".zip", true
	case goos == "linux" && format == update.FormatTarGz:
		return ".tar.gz", true
	default:
		return "", false
	}
}

func buildStoredAssets(feed *update.Feed, debMeta map[string]debupdate.Package) []storedAsset {
	ver := feed.Latest.Version
	out := make([]storedAsset, 0, len(feed.Latest.Assets)+len(debMeta))
	seen := make(map[string]bool)
	for _, a := range feed.Latest.Assets {
		suffix, ok := assetSuffix(a.OS, a.Format)
		if !ok {
			continue
		}
		name := AssetName(ver, a.OS, a.Arch, suffix)
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, storedAsset{
			Name:   name,
			OS:     a.OS,
			Arch:   a.Arch,
			Format: a.Format,
			Size:   a.Size,
			SHA256: strings.ToLower(a.SHA256),
		})
	}
	for _, arch := range []string{"amd64", "arm64"} {
		p, ok := debMeta[arch]
		if !ok {
			continue
		}
		name := AssetName(ver, "linux", arch, ".deb")
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, storedAsset{
			Name:   name,
			OS:     "linux",
			Arch:   arch,
			Format: "deb",
			Size:   p.Size,
			SHA256: strings.ToLower(p.SHA256),
		})
	}
	return out
}

// StoreSignedMetadata verifies and persists goim-update.json, its .sig,
// optional signed DEB descriptors, and optional release notes for one version.
func (s *Store) StoreSignedMetadata(feedBytes []byte, sigText string, debFiles map[string][]byte, notes string) (string, error) {
	s.ioMu.Lock()
	defer s.ioMu.Unlock()

	s.mu.Lock()
	pubKey := append(ed25519.PublicKey(nil), s.publicKey...)
	s.mu.Unlock()

	feed, err := VerifyFeed(pubKey, feedBytes, sigText)
	if err != nil {
		return "", err
	}
	ver := feed.Latest.Version

	verifiedDeb := make(map[string]debupdate.Package)
	verifiedDebRaw := make(map[string][]byte)
	for arch, raw := range debFiles {
		if len(raw) == 0 {
			continue
		}
		var pkg debupdate.Package
		if err := json.Unmarshal(raw, &pkg); err != nil {
			return "", fmt.Errorf("Debian 元数据(%s)格式无效: %w", arch, err)
		}
		if err := pkg.Verify(pubKey, ver, arch); err != nil {
			return "", fmt.Errorf("Debian 元数据(%s)官方签名校验失败: %w", arch, err)
		}
		verifiedDeb[arch] = pkg
		verifiedDebRaw[arch] = raw
	}

	vDir := s.versionDir(ver)
	if err := os.MkdirAll(filepath.Join(vDir, "assets"), 0o755); err != nil {
		return "", err
	}
	if err := atomicWriteFile(filepath.Join(vDir, FeedName), feedBytes); err != nil {
		return "", err
	}
	if err := atomicWriteFile(filepath.Join(vDir, FeedName+".sig"), []byte(strings.TrimSpace(sigText)+"\n")); err != nil {
		return "", err
	}
	for arch, raw := range verifiedDebRaw {
		if err := atomicWriteFile(filepath.Join(vDir, debupdate.MetadataName(arch)), raw); err != nil {
			return "", err
		}
	}
	notes = strings.TrimSpace(notes)
	if notes != "" {
		if len(notes) > MaxNotesBytes {
			notes = notes[:MaxNotesBytes]
		}
		if err := atomicWriteFile(filepath.Join(vDir, "notes.md"), []byte(notes)); err != nil {
			return "", err
		}
	}

	s.mu.Lock()
	existing := s.index.Versions[ver]
	prevDownloads := make(map[string]uint64, len(existing.Assets))
	for _, a := range existing.Assets {
		prevDownloads[a.Name] = a.Downloads
	}
	// Preserve existing verified DEB descriptors if caller did not re-pass them.
	for _, arch := range []string{"amd64", "arm64"} {
		if _, ok := verifiedDeb[arch]; ok {
			continue
		}
		if raw, err := os.ReadFile(filepath.Join(vDir, debupdate.MetadataName(arch))); err == nil {
			var pkg debupdate.Package
			if json.Unmarshal(raw, &pkg) == nil && pkg.Verify(pubKey, ver, arch) == nil {
				verifiedDeb[arch] = pkg
			}
		}
	}
	assets := buildStoredAssets(feed, verifiedDeb)
	for i := range assets {
		assets[i].Downloads = prevDownloads[assets[i].Name]
	}
	hasNotes := notes != "" || fileExists(filepath.Join(vDir, "notes.md"))
	summary := existing.NotesSummary
	if notes != "" {
		summary = summarizeNotes(notes)
	}
	importedAt := existing.ImportedAt
	if importedAt.IsZero() {
		importedAt = time.Now().UTC()
	}
	s.index.Versions[ver] = storedVersion{
		Version:      ver,
		Date:         feed.Latest.Date,
		ImportedAt:   importedAt,
		NotesSummary: summary,
		HasNotes:     hasNotes,
		Assets:       assets,
		Downloads:    existing.Downloads,
	}
	err = s.saveIndexLocked()
	s.mu.Unlock()
	if err != nil {
		return "", err
	}
	s.notify()
	return ver, nil
}

// StoreVerifiedAsset verifies srcFile's size and SHA-256 against the signed
// manifest for version, then atomically places it into the version's assets directory.
func (s *Store) StoreVerifiedAsset(version, assetName, srcFile string) error {
	expected, err := s.lookupExpectedAsset(version, assetName)
	if err != nil {
		return err
	}
	in, err := os.Open(srcFile)
	if err != nil {
		return err
	}
	defer in.Close()
	return s.storeVerifiedAssetReader(version, expected, in)
}

func (s *Store) lookupExpectedAsset(version, assetName string) (storedAsset, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.index.Versions[version]
	if !ok {
		return storedAsset{}, fmt.Errorf("版本 %s 尚未导入签名清单", version)
	}
	for _, a := range v.Assets {
		if a.Name == assetName {
			return a, nil
		}
	}
	return storedAsset{}, fmt.Errorf("文件 %s 不属于 GoIM %s 官方签名清单", assetName, version)
}

func (s *Store) storeVerifiedAssetReader(version string, expected storedAsset, r io.Reader) error {
	dst := s.assetPath(version, expected.Name)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".import-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	h := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(r, expected.Size+1))
	closeErr := tmp.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n != expected.Size {
		return fmt.Errorf("%w: %s 大小不符（收到 %d 字节，官方声明 %d 字节）", update.ErrSize, expected.Name, n, expected.Size)
	}
	digest := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(digest, expected.SHA256) {
		return fmt.Errorf("%w: %s SHA-256 校验失败，文件可能已被篡改或损坏", update.ErrChecksum, expected.Name)
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	s.notify()
	return nil
}

// ImportLocal imports an official release from one or more local files or directories.
// Every manifest must pass official Ed25519 signature verification and every package
// must match the signed SHA-256.
func (s *Store) ImportLocal(paths []string) (version string, imported []string, err error) {
	if len(paths) == 0 {
		return "", nil, errors.New("未选择要导入的文件或目录")
	}
	collected := make(map[string]string) // base filename -> full path
	for _, p := range paths {
		info, statErr := os.Stat(p)
		if statErr != nil {
			return "", nil, statErr
		}
		if info.IsDir() {
			entries, readErr := os.ReadDir(p)
			if readErr != nil {
				return "", nil, readErr
			}
			for _, e := range entries {
				if e.IsDir() {
					continue
				}
				collected[e.Name()] = filepath.Join(p, e.Name())
			}
		} else {
			collected[filepath.Base(p)] = p
		}
	}

	feedPath := collected[FeedName]
	sigPath := collected[FeedName+".sig"]
	if feedPath == "" || sigPath == "" {
		return "", nil, errors.New("缺少官方签名清单 goim-update.json 或 goim-update.json.sig")
	}
	feedBytes, err := readBoundedFile(feedPath, MaxFeedBytes)
	if err != nil {
		return "", nil, fmt.Errorf("读取 goim-update.json 失败: %w", err)
	}
	sigBytes, err := readBoundedFile(sigPath, 4096)
	if err != nil {
		return "", nil, fmt.Errorf("读取 goim-update.json.sig 失败: %w", err)
	}

	debRaw := make(map[string][]byte)
	for _, arch := range []string{"amd64", "arm64"} {
		if p := collected[debupdate.MetadataName(arch)]; p != "" {
			raw, readErr := readBoundedFile(p, 64<<10)
			if readErr != nil {
				return "", nil, readErr
			}
			debRaw[arch] = raw
		}
	}

	notes := ""
	for _, candidate := range []string{"RELEASE_NOTES.md", "notes.md"} {
		if p := collected[candidate]; p != "" {
			if raw, readErr := readBoundedFile(p, MaxNotesBytes); readErr == nil {
				notes = string(raw)
				break
			}
		}
	}

	ver, err := s.StoreSignedMetadata(feedBytes, string(sigBytes), debRaw, notes)
	if err != nil {
		return "", nil, err
	}
	if notes == "" {
		if p := collected[ver+".md"]; p != "" {
			if raw, readErr := readBoundedFile(p, MaxNotesBytes); readErr == nil {
				_, _ = s.StoreSignedMetadata(feedBytes, string(sigBytes), debRaw, string(raw))
			}
		}
	}

	s.mu.Lock()
	expectedAssets := append([]storedAsset(nil), s.index.Versions[ver].Assets...)
	s.mu.Unlock()

	for _, asset := range expectedAssets {
		srcPath := collected[asset.Name]
		if srcPath == "" {
			continue
		}
		if err := s.StoreVerifiedAsset(ver, asset.Name, srcPath); err != nil {
			return ver, imported, err
		}
		imported = append(imported, asset.Name)
	}
	if len(imported) == 0 {
		return ver, nil, fmt.Errorf("已验证 GoIM %s 官方签名清单，但所选目录中未找到匹配的安装包", ver)
	}
	return ver, imported, nil
}

// SetLatest marks version as the active LAN Latest release (or clears it when version == "").
func (s *Store) SetLatest(version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if version == "" {
		s.index.LatestVersion = ""
		if err := s.saveIndexLocked(); err != nil {
			return err
		}
		go s.notify()
		return nil
	}
	v, ok := s.index.Versions[version]
	if !ok {
		return fmt.Errorf("版本 %s 不存在", version)
	}
	cached := 0
	for _, a := range v.Assets {
		if fileExists(s.assetPath(version, a.Name)) {
			cached++
		}
	}
	if cached == 0 {
		return fmt.Errorf("版本 %s 尚未缓存任何平台安装包，无法设为 Latest", version)
	}
	s.index.LatestVersion = version
	if err := s.saveIndexLocked(); err != nil {
		return err
	}
	go s.notify()
	return nil
}

// DeleteVersion removes a cached version from disk and index.
func (s *Store) DeleteVersion(version string) error {
	if _, ok := StableVersion(version); !ok {
		return errors.New("无效的版本号")
	}
	s.ioMu.Lock()
	defer s.ioMu.Unlock()
	s.mu.Lock()
	if _, ok := s.index.Versions[version]; !ok {
		s.mu.Unlock()
		return nil
	}
	delete(s.index.Versions, version)
	if s.index.LatestVersion == version {
		s.index.LatestVersion = ""
	}
	err := s.saveIndexLocked()
	s.mu.Unlock()
	_ = os.RemoveAll(s.versionDir(version))
	s.notify()
	return err
}

// Announcement builds the peer-facing wire summary for authenticated mTLS peers.
func (s *Store) Announcement(enabled bool, port uint16) *domain.PeerUpdateMirror {
	if !enabled || port == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	latest := s.index.LatestVersion
	var assets []string
	var updatedAt time.Time
	if v, ok := s.index.Versions[latest]; ok {
		updatedAt = v.ImportedAt
		for _, a := range v.Assets {
			if fileExists(s.assetPath(latest, a.Name)) {
				assets = append(assets, a.Name)
			}
		}
	}
	return &domain.PeerUpdateMirror{
		Enabled:       true,
		LatestVersion: latest,
		Port:          port,
		Assets:        assets,
		UpdatedAt:     updatedAt,
	}
}

// Snapshot returns a detached state snapshot for the desktop UI.
func (s *Store) Snapshot(running bool, endpoint string) domain.UpdateMirrorState {
	s.mu.Lock()
	defer s.mu.Unlock()

	versions := make([]domain.UpdateMirrorVersion, 0, len(s.index.Versions))
	for _, v := range s.index.Versions {
		item := domain.UpdateMirrorVersion{
			Version:      v.Version,
			Date:         v.Date,
			ImportedAt:   v.ImportedAt,
			NotesSummary: v.NotesSummary,
			HasNotes:     v.HasNotes,
			TotalCount:   len(v.Assets),
			Downloads:    v.Downloads,
			Assets:       make([]domain.UpdateMirrorAsset, 0, len(v.Assets)),
		}
		for _, a := range v.Assets {
			cached := fileExists(s.assetPath(v.Version, a.Name))
			if cached {
				item.CachedCount++
				item.CachedBytes += a.Size
			}
			item.Assets = append(item.Assets, domain.UpdateMirrorAsset{
				Name:      a.Name,
				OS:        a.OS,
				Arch:      a.Arch,
				Format:    a.Format,
				Size:      a.Size,
				SHA256:    a.SHA256,
				Cached:    cached,
				Downloads: a.Downloads,
			})
		}
		versions = append(versions, item)
	}
	sort.Slice(versions, func(i, j int) bool {
		cmp, err := update.Compare(versions[i].Version, versions[j].Version)
		if err == nil && cmp != 0 {
			return cmp > 0
		}
		return versions[i].Version > versions[j].Version
	})

	catalog := make([]domain.UpdateMirrorReleaseOption, len(s.catalog))
	for i, c := range s.catalog {
		c.Cached = false
		if _, ok := s.index.Versions[c.Version]; ok {
			c.Cached = true
		}
		catalog[i] = c
	}

	return domain.UpdateMirrorState{
		Running:         running,
		Endpoint:        endpoint,
		StorageDir:      s.dir,
		LatestVersion:   s.index.LatestVersion,
		ActiveDownloads: s.active,
		MaxConcurrent:   s.maxConcurrent,
		TotalDownloads:  s.index.TotalDownloads,
		BytesServed:     s.index.BytesServed,
		Versions:        versions,
		Catalog:         catalog,
		CatalogLoading:  s.catalogLoad,
		CatalogError:    s.catalogErr,
		Pull:            s.pull,
		LastError:       s.lastErr,
	}
}

func summarizeNotes(notes string) string {
	for _, line := range strings.Split(notes, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(line, "#-*• "))
		line = strings.ReplaceAll(line, "**", "")
		line = strings.ReplaceAll(line, "`", "")
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "GoIM ") || strings.HasPrefix(line, "本版无") ||
			line == "新功能" || line == "改进" || line == "修复" || line == "安装" {
			continue
		}
		runes := []rune(line)
		if len(runes) > 96 {
			return string(runes[:95]) + "…"
		}
		return line
	}
	return ""
}

func readBoundedFile(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("文件 %s 超过大小限制", filepath.Base(path))
	}
	return data, nil
}

func atomicWriteFile(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, 0o644); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func fileExists(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Mode()&fs.ModeSymlink == 0
}
