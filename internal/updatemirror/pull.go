package updatemirror

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"goim/internal/debupdate"
	"goim/internal/domain"
)

const (
	githubReleasesAPI = "https://api.github.com/repos/Ezreal-byte/GoIM/releases?per_page=12"
	githubTagAPI      = "https://api.github.com/repos/Ezreal-byte/GoIM/releases/tags/v"
)

func defaultGitHubClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: githubTransport(),
	}
}

// FetchGitHubCatalog queries recent stable releases from GitHub for the admin UI.
func (s *Store) FetchGitHubCatalog(ctx context.Context, client *http.Client) error {
	if client == nil {
		client = defaultGitHubClient(15 * time.Second)
	}
	s.mu.Lock()
	s.catalogLoad = true
	s.catalogErr = ""
	s.mu.Unlock()
	s.notify()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, githubReleasesAPI, nil)
	if err != nil {
		s.setCatalogError(err)
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GoIM update-mirror")
	resp, err := client.Do(req)
	if err != nil {
		s.setCatalogError(err)
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("GitHub 返回 HTTP %d", resp.StatusCode)
		s.setCatalogError(err)
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		s.setCatalogError(err)
		return err
	}
	var releases []struct {
		Tag        string    `json:"tag_name"`
		Draft      bool      `json:"draft"`
		Prerelease bool      `json:"prerelease"`
		Published  time.Time `json:"published_at"`
	}
	if err := json.Unmarshal(raw, &releases); err != nil {
		s.setCatalogError(err)
		return err
	}
	options := make([]domain.UpdateMirrorReleaseOption, 0, len(releases))
	for _, r := range releases {
		if r.Draft || r.Prerelease {
			continue
		}
		ver, ok := StableVersion(r.Tag)
		if !ok || r.Tag != "v"+ver {
			continue
		}
		options = append(options, domain.UpdateMirrorReleaseOption{
			Version: ver,
			Date:    r.Published,
		})
	}
	s.mu.Lock()
	s.catalog = options
	s.catalogLoad = false
	s.catalogErr = ""
	s.mu.Unlock()
	s.notify()
	return nil
}

func (s *Store) setCatalogError(err error) {
	s.mu.Lock()
	s.catalogLoad = false
	s.catalogErr = err.Error()
	s.mu.Unlock()
	s.notify()
}

// CancelPull cancels any active GitHub pull task.
func (s *Store) CancelPull() {
	s.mu.Lock()
	cancel := s.pullCancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// PullFromGitHub downloads and verifies the official signed manifest, release notes,
// and selected platform packages from GitHub Releases into the local mirror store.
func (s *Store) PullFromGitHub(ctx context.Context, client *http.Client, req domain.UpdateMirrorPullRequest) error {
	ver, ok := StableVersion(req.Version)
	if !ok {
		return errors.New("请选择有效的正式版本号（例如 0.3.4）")
	}
	if client == nil {
		client = defaultGitHubClient(0)
	}

	pullCtx, cancel := context.WithCancel(ctx)
	s.mu.Lock()
	if s.pull.Active {
		s.mu.Unlock()
		cancel()
		return errors.New("已有版本正在拉取中，请稍候或先取消当前任务")
	}
	s.pullCancel = cancel
	s.pull = domain.UpdateMirrorPullTask{
		Active:      true,
		Version:     ver,
		CurrentFile: FeedName,
		Progress:    0.02,
	}
	s.lastErr = ""
	s.mu.Unlock()
	s.notify()

	defer func() {
		cancel()
		s.mu.Lock()
		s.pullCancel = nil
		s.pull.Active = false
		s.mu.Unlock()
		s.notify()
	}()

	fail := func(err error) error {
		s.mu.Lock()
		if errors.Is(err, context.Canceled) {
			s.pull.Error = "已取消拉取"
		} else {
			s.pull.Error = err.Error()
			s.lastErr = err.Error()
		}
		s.mu.Unlock()
		return err
	}

	base := ReleasesBaseURL + "/download/v" + ver + "/"
	feedBytes, err := fetchBoundedURL(pullCtx, client, base+FeedName, MaxFeedBytes)
	if err != nil {
		return fail(fmt.Errorf("拉取官方清单失败: %w", err))
	}
	sigBytes, err := fetchBoundedURL(pullCtx, client, base+FeedName+".sig", 4096)
	if err != nil {
		return fail(fmt.Errorf("拉取官方签名失败: %w", err))
	}
	debRaw := make(map[string][]byte)
	for _, arch := range []string{"amd64", "arm64"} {
		if raw, debErr := fetchBoundedURL(pullCtx, client, base+debupdate.MetadataName(arch), 64<<10); debErr == nil {
			debRaw[arch] = raw
		}
	}
	notes := fetchGitHubNotes(pullCtx, client, ver)

	if _, err := s.StoreSignedMetadata(feedBytes, string(sigBytes), debRaw, notes); err != nil {
		return fail(err)
	}

	s.mu.Lock()
	allAssets := append([]storedAsset(nil), s.index.Versions[ver].Assets...)
	s.mu.Unlock()

	selected := selectPullAssets(allAssets, req.AssetNames)
	if len(selected) == 0 {
		return fail(errors.New("未选择任何匹配的平台安装包"))
	}

	s.mu.Lock()
	s.pull.Total = len(selected)
	s.pull.Completed = 0
	s.pull.Progress = 0.08
	s.mu.Unlock()
	s.notify()

	for i, asset := range selected {
		if err := pullCtx.Err(); err != nil {
			return fail(err)
		}
		s.mu.Lock()
		s.pull.CurrentFile = asset.Name
		s.pull.Completed = i
		s.pull.BytesDone = 0
		s.pull.BytesTotal = asset.Size
		s.pull.Speed = 0
		s.pull.Progress = 0.08 + 0.90*float32(i)/float32(len(selected))
		s.mu.Unlock()
		s.notify()

		if fileExists(s.assetPath(ver, asset.Name)) {
			continue
		}
		if err := s.downloadAsset(pullCtx, client, ver, base+asset.Name, asset, i, len(selected)); err != nil {
			return fail(err)
		}
	}

	s.mu.Lock()
	s.pull.Completed = len(selected)
	s.pull.BytesDone = 0
	s.pull.BytesTotal = 0
	s.pull.Speed = 0
	s.pull.Progress = 1
	s.pull.CurrentFile = ""
	s.pull.Error = ""
	s.mu.Unlock()
	if req.SetAsLatest {
		if err := s.SetLatest(ver); err != nil {
			return fail(err)
		}
	}
	s.notify()
	return nil
}

func selectPullAssets(all []storedAsset, names []string) []storedAsset {
	if len(names) == 0 {
		// Default to Windows amd64 Setup + Portable ZIP when unspecified.
		var defaults []storedAsset
		for _, a := range all {
			if a.OS == "windows" && a.Arch == "amd64" {
				defaults = append(defaults, a)
			}
		}
		if len(defaults) > 0 {
			return defaults
		}
		return all
	}
	want := make(map[string]bool, len(names))
	for _, n := range names {
		want[strings.TrimSpace(n)] = true
	}
	var out []storedAsset
	for _, a := range all {
		if want[a.Name] || want[a.OS+"/"+a.Arch+"/"+a.Format] {
			out = append(out, a)
		}
	}
	return out
}

func (s *Store) downloadAsset(ctx context.Context, client *http.Client, version, url string, expected storedAsset, index, total int) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "GoIM update-mirror")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("下载 %s 失败: %w", expected.Name, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载 %s 返回 HTTP %d", expected.Name, resp.StatusCode)
	}
	var readBytes int64
	var lastBytes int64
	var smoothedSpeed float64
	startedAt := time.Now()
	lastUpdate := startedAt
	progressReader := &countingReader{
		r: resp.Body,
		onRead: func(n int64) {
			readBytes += n
			now := time.Now()
			dt := now.Sub(lastUpdate).Seconds()
			if expected.Size <= 0 || dt < 0.25 {
				return
			}
			delta := readBytes - lastBytes
			instant := float64(delta) / dt
			if smoothedSpeed <= 0 {
				smoothedSpeed = instant
			} else {
				smoothedSpeed = smoothedSpeed*0.65 + instant*0.35
			}
			lastBytes = readBytes
			lastUpdate = now
			frac := min(1.0, float64(readBytes)/float64(expected.Size))
			s.mu.Lock()
			s.pull.BytesDone = readBytes
			s.pull.BytesTotal = expected.Size
			s.pull.Speed = smoothedSpeed
			s.pull.Progress = float32(0.08 + 0.90*(float64(index)+frac)/float64(total))
			s.mu.Unlock()
			s.notify()
		},
	}
	return s.storeVerifiedAssetReader(version, expected, progressReader)
}

type countingReader struct {
	r      io.Reader
	onRead func(int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	if n > 0 && c.onRead != nil {
		c.onRead(int64(n))
	}
	return n, err
}

func fetchBoundedURL(ctx context.Context, client *http.Client, target string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "GoIM update-mirror")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("响应超过大小限制")
	}
	return data, nil
}

func fetchGitHubNotes(ctx context.Context, client *http.Client, version string) string {
	notesCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(notesCtx, http.MethodGet, githubTagAPI+version, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "GoIM update-mirror")
	resp, err := client.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return ""
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxNotesBytes))
	if err != nil {
		return ""
	}
	var payload struct {
		Body string `json:"body"`
	}
	if json.Unmarshal(raw, &payload) != nil {
		return ""
	}
	return strings.TrimSpace(payload.Body)
}
