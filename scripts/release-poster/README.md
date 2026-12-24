# GoIM 发版图生成器

复用 `0.3.2` 暗色流光视觉模板，基于 JSON 配置生成带真实版本下载二维码的独立 HTML，并通过本机无头 Chrome / Edge 精确截取 `1080px` 宽度的发版 PNG。

## 复用方式

1. 复制 `0.3.5.json` 为 `<版本号>.json` 并更新版本号、日期与条目内容；
2. 在仓库根目录执行：

```powershell
$env:GOWORK='off'
go run ./scripts/release-poster -spec scripts/release-poster/<版本号>.json
```

默认输出：
- `artifacts/goim-<版本号>-release-notes.html`
- `artifacts/goim-<版本号>-release-poster.png`

如需 2 倍高清图可追加 `-scale 2`。
