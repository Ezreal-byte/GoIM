package updatemirror

import (
	"fmt"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type lanDownloadPageData struct {
	Version       string
	LatestVersion string
	HasVersion    bool
	Notes         string
	Assets        []lanDownloadAssetView
}

type lanDownloadAssetView struct {
	Name        string
	Label       string
	OS          string
	Arch        string
	Format      string
	SizeText    string
	SHA256      string
	DownloadURL string
}

var lanDownloadPageTmpl = template.Must(template.New("lan-download").Parse(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>GoIM 局域网更新源{{if .HasVersion}} · v{{.Version}}{{end}}</title>
<style>
  :root {
    --bg: #f6f8fb; --card: #ffffff; --muted: #f1f5f9; --border: #e2e8f0;
    --text: #0f172a; --sub: #475569; --primary: #2563eb; --primary-soft: rgba(37,99,235,0.10);
    --ok: #15803d; --ok-soft: rgba(21,128,61,0.11);
  }
  @media (prefers-color-scheme: dark) {
    :root {
      --bg: #111827; --card: #1b2434; --muted: #243044; --border: #2f3c52;
      --text: #f1f5f9; --sub: #94a3b8; --primary: #3b82f6; --primary-soft: rgba(59,130,246,0.18);
      --ok: #4ade80; --ok-soft: rgba(74,222,128,0.14);
    }
  }
  * { box-sizing: border-box; }
  body { margin: 0; font-family: -apple-system, BlinkMacSystemFont, "Microsoft YaHei UI", "Segoe UI", sans-serif; background: var(--bg); color: var(--text); padding: 28px 18px 48px; }
  .wrap { max-width: 820px; margin: 0 auto; display: flex; flex-direction: column; gap: 18px; }
  .hero { background: var(--card); border: 1px solid var(--border); border-radius: 14px; padding: 22px 24px; }
  .hero-top { display: flex; align-items: center; flex-wrap: wrap; gap: 10px; }
  h1 { margin: 0; font-size: 22px; }
  .pill { font-size: 12px; font-weight: 600; padding: 3px 10px; border-radius: 999px; background: var(--primary-soft); color: var(--primary); }
  .pill.ok { background: var(--ok-soft); color: var(--ok); }
  .sub { margin: 8px 0 0; font-size: 13.5px; color: var(--sub); line-height: 1.55; }
  .card { background: var(--card); border: 1px solid var(--border); border-radius: 14px; overflow: hidden; }
  .card-head { padding: 14px 20px; border-bottom: 1px solid var(--border); font-size: 14px; font-weight: 600; display: flex; justify-content: space-between; align-items: center; }
  .row { display: flex; align-items: center; justify-content: space-between; gap: 14px; padding: 14px 20px; border-bottom: 1px solid var(--border); }
  .row:last-child { border-bottom: none; }
  .row.rec { background: var(--primary-soft); }
  .info { min-width: 0; }
  .title { font-size: 14.5px; font-weight: 600; display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .meta { font-size: 12px; color: var(--sub); margin-top: 4px; word-break: break-all; font-family: ui-monospace, Consolas, monospace; }
  .btn { flex-shrink: 0; text-decoration: none; background: var(--primary); color: #fff; font-size: 13px; font-weight: 600; padding: 8px 16px; border-radius: 8px; }
  .btn:hover { opacity: 0.92; }
  .notes { padding: 16px 20px; margin: 0; white-space: pre-wrap; font-size: 13px; line-height: 1.6; color: var(--sub); max-height: 260px; overflow-y: auto; font-family: inherit; }
  .empty { padding: 28px 20px; text-align: center; color: var(--sub); font-size: 13.5px; }
  .tip { font-size: 12px; color: var(--sub); text-align: center; }
</style>
</head>
<body>
<div class="wrap">
  <section class="hero">
    <div class="hero-top">
      <h1>GoIM 局域网更新源{{if .HasVersion}} v{{.Version}}{{end}}</h1>
      <span class="pill ok">官方 Ed25519 签名与 SHA-256 已校验</span>
    </div>
    <p class="sub">本页面由局域网管理员节点直接提供，无需连接外网即可下载安装包。安装或覆盖前请先退出 GoIM（包括系统托盘图标）。</p>
  </section>

  {{if .HasVersion}}
  <section class="card">
    <div class="card-head">
      <span>可下载的安装包（{{len .Assets}}）</span>
      <span style="font-size:12px;color:var(--sub)">内网高速直连</span>
    </div>
    {{if .Assets}}
      <div id="asset-list">
      {{range .Assets}}
        <div class="row" data-os="{{.OS}}" data-arch="{{.Arch}}">
          <div class="info">
            <div class="title">{{.Label}} <span class="pill" style="font-weight:500">{{.SizeText}}</span></div>
            <div class="meta">{{.Name}}{{if .SHA256}} · SHA-256: {{.SHA256}}{{end}}</div>
          </div>
          <a class="btn" href="{{.DownloadURL}}" download>下载安装包</a>
        </div>
      {{end}}
      </div>
    {{else}}
      <div class="empty">管理员尚未缓存该版本的平台安装包，请联系管理员在 GoIM 左侧「更新源」页面补充拉取。</div>
    {{end}}
  </section>

  {{if .Notes}}
  <section class="card">
    <div class="card-head"><span>v{{.Version}} 更新说明</span></div>
    <pre class="notes">{{.Notes}}</pre>
  </section>
  {{end}}
  {{else}}
  <section class="card">
    <div class="empty">管理员尚未设置当前内网 Latest 版本，请稍后再试。</div>
  </section>
  {{end}}

  <div class="tip">GoIM 局域网内网分发通道 · 所有安装包均源自官方签名清单</div>
</div>
<script>
(function () {
  var ua = (navigator.userAgent || "").toLowerCase();
  var os = ua.indexOf("windows") >= 0 ? "windows" : (ua.indexOf("mac") >= 0 ? "darwin" : (ua.indexOf("linux") >= 0 ? "linux" : ""));
  if (!os) return;
  var list = document.getElementById("asset-list");
  if (!list) return;
  var rows = Array.prototype.slice.call(list.children);
  var matched = [];
  rows.forEach(function (r) {
    if (r.getAttribute("data-os") === os) {
      r.classList.add("rec");
      var badge = document.createElement("span");
      badge.className = "pill";
      badge.textContent = "适用本机系统";
      var t = r.querySelector(".title");
      if (t) t.appendChild(badge);
      matched.push(r);
    }
  });
  matched.reverse().forEach(function (r) { list.insertBefore(r, list.firstChild); });
})();
</script>
</body>
</html>`))

func (s *Store) serveDownloadPage(w http.ResponseWriter, requestedVer string) {
	s.mu.Lock()
	targetVer := strings.TrimSpace(requestedVer)
	if targetVer == "" {
		targetVer = s.index.LatestVersion
	}
	data := lanDownloadPageData{
		Version:       targetVer,
		LatestVersion: s.index.LatestVersion,
	}
	if targetVer != "" {
		if v, ok := s.index.Versions[targetVer]; ok {
			data.HasVersion = true
			for _, a := range v.Assets {
				if !fileExists(s.assetPath(targetVer, a.Name)) {
					continue
				}
				data.Assets = append(data.Assets, lanDownloadAssetView{
					Name:        a.Name,
					Label:       friendlyAssetLabel(a),
					OS:          a.OS,
					Arch:        a.Arch,
					Format:      a.Format,
					SizeText:    formatHTTPBytes(a.Size),
					SHA256:      a.SHA256,
					DownloadURL: "/u/releases/v" + targetVer + "/assets/" + a.Name,
				})
			}
			if v.HasNotes {
				if raw, err := os.ReadFile(filepath.Join(s.versionDir(targetVer), "notes.md")); err == nil {
					if len(raw) > 32<<10 {
						raw = raw[:32<<10]
					}
					data.Notes = strings.TrimSpace(string(raw))
				}
			}
		}
	}
	s.mu.Unlock()

	if requestedVer != "" && !data.HasVersion {
		http.NotFound(w, &http.Request{})
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
	_ = lanDownloadPageTmpl.Execute(w, data)
}

func friendlyAssetLabel(a storedAsset) string {
	switch a.OS + "/" + a.Arch + "/" + a.Format {
	case "windows/amd64/nsis":
		return "Windows x64 安装版 (.exe)"
	case "windows/amd64/zip":
		return "Windows x64 便携版 (.zip)"
	case "windows/arm64/nsis":
		return "Windows ARM64 安装版 (.exe)"
	case "windows/arm64/zip":
		return "Windows ARM64 便携版 (.zip)"
	case "darwin/arm64/zip":
		return "macOS Apple 芯片 (.zip)"
	case "darwin/amd64/zip":
		return "macOS Intel (.zip)"
	case "linux/amd64/deb":
		return "Linux x64 安装包 (.deb)"
	case "linux/arm64/deb":
		return "Linux ARM64 安装包 (.deb)"
	case "linux/amd64/tar.gz":
		return "Linux x64 压缩包 (.tar.gz)"
	case "linux/arm64/tar.gz":
		return "Linux ARM64 压缩包 (.tar.gz)"
	default:
		return a.Name
	}
}

func formatHTTPBytes(size int64) string {
	if size <= 0 {
		return "0 B"
	}
	const mb = 1024 * 1024
	if size >= mb {
		return fmt.Sprintf("%.1f MB", float64(size)/float64(mb))
	}
	if size >= 1024 {
		return fmt.Sprintf("%.1f KB", float64(size)/1024)
	}
	return fmt.Sprintf("%d B", size)
}
