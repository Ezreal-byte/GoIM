package desktop

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/buildinfo"
	"goim/internal/domain"
	"goim/internal/i18n"
	"goim/internal/selfupdate"
)

type updateMirrorModalKind uint8

const (
	updateMirrorModalNone updateMirrorModalKind = iota
	updateMirrorModalPull
	updateMirrorModalConfig
)

type updateMirrorPanel struct {
	scope gfx.Scope

	// Settings -> About controls
	sourceManualInput  gfx.ID
	sourceManualTest   gfx.ID
	sourceManualSave   gfx.ID
	mirrorEnableSwitch gfx.ID
	mirrorCopyAddr     gfx.ID
	mirrorOpenManage   gfx.ID

	// Admin page controls
	headerCopy    gfx.ID
	headerImport  gfx.ID
	headerConfig  gfx.ID
	headerPull    gfx.ID
	pullCancelBtn gfx.ID
	versionsScope gfx.Scope
	assetsScope   gfx.Scope

	// Dialog controls
	dialogScope    gfx.ID
	dialogSub      gfx.Scope
	dialogDismiss  gfx.ID
	dialogClose    gfx.ID
	dialogCancel   gfx.ID
	dialogConfirm  gfx.ID
	pullVerInput   gfx.ID
	pullCatalogScp gfx.Scope
	pullPlatScope  gfx.Scope
	pullPresetWin  gfx.ID
	pullPresetAll  gfx.ID
	pullSetLatest  gfx.ID
	cfgPortInput   gfx.ID
	cfgConcDec     gfx.ID
	cfgConcInc     gfx.ID
	cfgPickDir     gfx.ID

	// State
	modal            updateMirrorModalKind
	manualURL        ui.Field
	manualLoaded     string
	manualSourcePick domain.UpdateSourceMode
	pullVersion      ui.Field
	pullSelected     map[string]bool
	pullAutoLatest   bool
	cfgPort          ui.Field
	cfgMaxConc       int
	cfgStorageDir    string
	confirmDeleteVer string
	picking          bool

	testMu     sync.Mutex
	testing    bool
	testResult string
	testFailed bool

	openMirrorSection func()
}

type mirrorPlatformPreset struct {
	key   string // os/arch/format
	label string
}

var mirrorPlatformOptions = []mirrorPlatformPreset{
	{key: "windows/amd64/nsis", label: "Windows x64 安装版 (.exe)"},
	{key: "windows/amd64/zip", label: "Windows x64 便携版 (.zip)"},
	{key: "windows/arm64/nsis", label: "Windows ARM64 安装版"},
	{key: "windows/arm64/zip", label: "Windows ARM64 便携版"},
	{key: "darwin/arm64/zip", label: "macOS Apple 芯片 (.zip)"},
	{key: "darwin/amd64/zip", label: "macOS Intel (.zip)"},
	{key: "linux/amd64/deb", label: "Linux amd64 (.deb)"},
	{key: "linux/arm64/deb", label: "Linux arm64 (.deb)"},
	{key: "linux/amd64/tar.gz", label: "Linux amd64 (.tar.gz)"},
	{key: "linux/arm64/tar.gz", label: "Linux arm64 (.tar.gz)"},
}

func (m *updateMirrorPanel) init(tree *gfx.Tree) {
	m.scope = tree.Feature("update-mirror")
	m.sourceManualInput = tree.ID(m.scope, "src-manual-input")
	m.sourceManualTest = tree.ID(m.scope, "src-manual-test")
	m.sourceManualSave = tree.ID(m.scope, "src-manual-save")
	m.mirrorEnableSwitch = tree.ID(m.scope, "mirror-enable")
	m.mirrorCopyAddr = tree.ID(m.scope, "mirror-copy-addr")
	m.mirrorOpenManage = tree.ID(m.scope, "mirror-open-manage")

	m.headerCopy = tree.ID(m.scope, "hdr-copy")
	m.headerImport = tree.ID(m.scope, "hdr-import")
	m.headerConfig = tree.ID(m.scope, "hdr-config")
	m.headerPull = tree.ID(m.scope, "hdr-pull")
	m.pullCancelBtn = tree.ID(m.scope, "pull-cancel")
	m.versionsScope = tree.Sub(m.scope, tree.Name("versions"))
	m.assetsScope = tree.Sub(m.scope, tree.Name("assets"))

	m.dialogScope = tree.ID(m.scope, "dialog")
	m.dialogSub = tree.Sub(m.scope, tree.Name("dialog"))
	m.dialogDismiss = tree.ID(m.dialogSub, "dismiss")
	m.dialogClose = tree.ID(m.dialogSub, "close")
	m.dialogCancel = tree.ID(m.dialogSub, "cancel")
	m.dialogConfirm = tree.ID(m.dialogSub, "confirm")
	m.pullVerInput = tree.ID(m.dialogSub, "pull-ver-input")
	m.pullCatalogScp = tree.Sub(m.dialogSub, tree.Name("pull-catalog"))
	m.pullPlatScope = tree.Sub(m.dialogSub, tree.Name("pull-plats"))
	m.pullPresetWin = tree.ID(m.dialogSub, "pull-preset-win")
	m.pullPresetAll = tree.ID(m.dialogSub, "pull-preset-all")
	m.pullSetLatest = tree.ID(m.dialogSub, "pull-set-latest")
	m.cfgPortInput = tree.ID(m.dialogSub, "cfg-port-input")
	m.cfgConcDec = tree.ID(m.dialogSub, "cfg-conc-dec")
	m.cfgConcInc = tree.ID(m.dialogSub, "cfg-conc-inc")
	m.cfgPickDir = tree.ID(m.dialogSub, "cfg-pick-dir")

	m.pullSelected = map[string]bool{
		"windows/amd64/nsis": true,
		"windows/amd64/zip":  true,
	}
	m.pullAutoLatest = true
}

func (m *updateMirrorPanel) closeModal() {
	m.modal = updateMirrorModalNone
}

func (m *updateMirrorPanel) activeMode(saved domain.UpdateSourceMode) domain.UpdateSourceMode {
	if m.manualSourcePick != "" {
		return m.manualSourcePick
	}
	return saved
}

var updateSourceModes = [...]domain.UpdateSourceMode{
	domain.UpdateSourceGitHub,
	domain.UpdateSourceLANPeer,
	domain.UpdateSourceLANManual,
}

func updateSourceModeLabel(mode domain.UpdateSourceMode) string {
	switch mode {
	case domain.UpdateSourceLANPeer:
		return i18n.T("局域网管理员")
	case domain.UpdateSourceLANManual:
		return i18n.T("手动内网地址")
	default:
		return i18n.T("GitHub 官方")
	}
}

func formatMirrorBytes(size int64) string {
	if size <= 0 {
		return "0 B"
	}
	return formatBytes(size)
}

func formatMirrorSpeed(bytesPerSec float64) string {
	if bytesPerSec < 1 {
		return ""
	}
	return formatMirrorBytes(int64(bytesPerSec)) + "/s"
}

func (p *Panels) drawUpdateSourceSettings(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	m := &p.updateMirror
	saved := state.Settings.UpdateSource
	if m.manualLoaded != saved.ManualURL {
		m.manualLoaded = saved.ManualURL
		m.manualURL.SetText(saved.ManualURL)
	}
	mode := m.activeMode(saved.Mode)

	p.settingsRow(theme, i18n.T("更新源"),
		i18n.T("无外网终端可切换为局域网管理员节点，下载后仍强制校验官方 Ed25519 签名与 SHA-256。"),
		func() {
			p.settingsControl(360, func() {
				selected := mode
				ui.Part("update-source-mode")
				if ui.Choice(&selected, updateSourceModes[:], updateSourceModeLabel).FillWidth().Changed() {
					m.manualSourcePick = selected
					if selected == domain.UpdateSourceGitHub {
						m.manualSourcePick = ""
						submit(domain.Command{Kind: domain.SetUpdateSource, UpdateSource: domain.UpdateSourceConfig{Mode: domain.UpdateSourceGitHub}})
					}
				}
			})
		})

	if mode == domain.UpdateSourceLANPeer {
		p.drawUpdateSourcePeerPicker(theme, state, submit)
	} else if mode == domain.UpdateSourceLANManual {
		p.drawUpdateSourceManualPicker(theme, state, submit)
	}

	p.settingsRow(theme, i18n.T("将本机作为局域网更新源"),
		i18n.T("管理员开启后将在左侧显示「更新源」管理入口，复用局域网文件共享通道为内网成员分发官方签名版本。"),
		func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("lan-update-mirror-enabled")
				*enabled = state.Settings.UpdateMirror.Enabled
				if ui.Switch(enabled, "").Hit(m.mirrorEnableSwitch, i18n.T("将本机作为局域网更新源")).Changed() {
					cfg := state.Settings.UpdateMirror
					cfg.Enabled = *enabled
					submit(domain.Command{Kind: domain.SetUpdateMirrorConfig, UpdateMirrorConfig: cfg})
				}
			})
		})

	if state.Settings.UpdateMirror.Enabled {
		mirror := state.UpdateMirror
		addr := mirror.Endpoint
		if addr == "" {
			addr = i18n.T("正在准备内网地址…")
		}
		latest := i18n.T("未设置")
		if mirror.LatestVersion != "" {
			latest = "v" + mirror.LatestVersion
		}
		portDesc := i18n.T("自动端口")
		if state.Settings.UpdateMirror.Port > 0 {
			portDesc = fmt.Sprintf(i18n.T("固定端口 %d"), state.Settings.UpdateMirror.Port)
		}
		ui.Column().FillWidth().PadSides(0, 0, 10, 0).Children(func() {
			ui.Row().FillWidth().PadSides(10, 12, 10, 12).Radius(theme.Metrics.RadiusControl).
				Background(theme.Background).Border(1, theme.Border).Items(ui.Center).Gap(10).Children(func() {
				ui.Column().Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Text(fmt.Sprintf(i18n.T("内网更新源运行中 · %s"), addr)).FontSize(textSize(12.5)).Weight(gfx.WeightMedium).Ellipsis()
					ui.Text(fmt.Sprintf(i18n.T("当前 Latest：%s · 并发上限 %d 台 · %s"), latest, mirror.MaxConcurrent, portDesc)).
						FontSize(textSize(11.5)).Muted().Ellipsis()
				})
				if mirror.Endpoint != "" && namedButton(m.mirrorCopyAddr, i18n.T("复制地址")).Small().Outline().Clicked() {
					panelCopy(ui.Canvas(), p, mirror.Endpoint)
				}
				if m.openMirrorSection != nil && namedButton(m.mirrorOpenManage, i18n.T("前往管理")).Small().Primary().Clicked() {
					m.openMirrorSection()
				}
			})
		})
	}
}

func (p *Panels) drawUpdateSourcePeerPicker(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	m := &p.updateMirror
	saved := state.Settings.UpdateSource
	var mirrors []domain.Peer
	for _, peer := range state.Peers {
		if peer.Transport == domain.TransportGoIM && peer.UpdateMirror != nil && peer.UpdateMirror.Enabled {
			mirrors = append(mirrors, peer)
		}
	}
	desc := i18n.T("按 PeerID 绑定，管理员 IP 或端口变化时自动跟随。")
	if len(mirrors) == 0 {
		desc = i18n.T("暂未发现局域网更新源节点。请管理员开启「将本机作为局域网更新源」，或改用「手动内网地址」。")
		if saved.Mode == domain.UpdateSourceLANPeer && saved.PeerID != "" {
			name := saved.PeerName
			if name == "" {
				name = saved.PeerID
			}
			desc = fmt.Sprintf(i18n.T("已绑定管理员「%s」（当前离线），对方上线后将自动恢复检测。"), name)
		}
	} else if saved.Mode == domain.UpdateSourceLANPeer && saved.PeerID != "" {
		for _, peer := range mirrors {
			if peer.ID == saved.PeerID {
				latest := i18n.T("未设置 Latest")
				if peer.UpdateMirror.LatestVersion != "" {
					latest = "Latest v" + peer.UpdateMirror.LatestVersion
				}
				endpoint := peer.UpdateMirror.Endpoint
				if endpoint == "" {
					endpoint = i18n.T("离线")
				}
				desc = fmt.Sprintf("%s · %s", endpoint, latest)
				break
			}
		}
	}

	p.settingsRow(theme, i18n.T("指定管理员节点"), desc, func() {
		p.settingsControl(260, func() {
			if len(mirrors) == 0 {
				ui.Text(i18n.T("暂无可用更新源")).FontSize(textSize(12.5)).Muted()
				return
			}
			options := make([]string, 0, len(mirrors)+1)
			labels := make(map[string]string, len(mirrors)+1)
			selected := ""
			if saved.Mode == domain.UpdateSourceLANPeer {
				for _, peer := range mirrors {
					if peer.ID == saved.PeerID {
						selected = peer.ID
						break
					}
				}
			}
			if selected == "" {
				options = append(options, "")
				labels[""] = i18n.T("请选择管理员")
			}
			for _, peer := range mirrors {
				options = append(options, peer.ID)
				label := peer.DisplayName()
				if peer.UpdateMirror.LatestVersion != "" {
					label += " (v" + peer.UpdateMirror.LatestVersion + ")"
				}
				labels[peer.ID] = label
			}
			ui.Part("update-source-peer")
			if ui.Select(&selected, options, func(id string) string { return labels[id] }).
				FillWidth().Label(i18n.T("指定管理员节点")).Changed() && selected != "" {
				m.manualSourcePick = ""
				name := selected
				for _, peer := range mirrors {
					if peer.ID == selected {
						name = peer.DisplayName()
						break
					}
				}
				submit(domain.Command{
					Kind: domain.SetUpdateSource,
					UpdateSource: domain.UpdateSourceConfig{
						Mode:     domain.UpdateSourceLANPeer,
						PeerID:   selected,
						PeerName: name,
					},
				})
			}
		})
	})
}

func (p *Panels) drawUpdateSourceManualPicker(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	m := &p.updateMirror
	m.testMu.Lock()
	testing, testResult, testFailed := m.testing, m.testResult, m.testFailed
	m.testMu.Unlock()

	desc := i18n.T("跨网段兜底，仅允许内网私网或本机地址（例如 http://192.168.10.12:54321）。")
	p.settingsRow(theme, i18n.T("内网更新源地址"), desc, func() {
		p.settingsControl(340, func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
				ui.TextField(&m.manualURL, i18n.T("内网更新源地址"), "http://192.168.10.12:54321",
					ui.WithID(m.sourceManualInput)).Grow(1).MinWidth(0)
				if namedButton(m.sourceManualTest, i18n.T("测试")).Small().Outline().Disabled(testing).Clicked() {
					raw := strings.TrimSpace(m.manualURL.Text())
					m.testMu.Lock()
					m.testing = true
					m.testResult = i18n.T("正在测试连接并校验官方签名…")
					m.testFailed = false
					m.testMu.Unlock()
					wake := p.invalidate
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
						defer cancel()
						ver, assets, err := selfupdate.TestLANMirror(ctx, raw, buildinfo.UpdatePublicKey)
						m.testMu.Lock()
						m.testing = false
						if err != nil {
							m.testFailed = true
							m.testResult = err.Error()
						} else if ver == "" {
							m.testFailed = false
							m.testResult = i18n.T("连接成功，但管理员尚未设置 Latest 版本。")
						} else {
							m.testFailed = false
							m.testResult = fmt.Sprintf(i18n.T("连接成功：检测到 Latest v%s（已缓存 %d 个平台包，官方签名通过）"), ver, len(assets))
						}
						m.testMu.Unlock()
						if wake != nil {
							wake()
						}
					}()
				}
				if namedButton(m.sourceManualSave, i18n.T("保存")).Small().Primary().Clicked() {
					m.manualSourcePick = ""
					submit(domain.Command{
						Kind: domain.SetUpdateSource,
						UpdateSource: domain.UpdateSourceConfig{
							Mode:      domain.UpdateSourceLANManual,
							ManualURL: strings.TrimSpace(m.manualURL.Text()),
						},
					})
				}
			})
		})
	})
	if testResult != "" {
		border := theme.Primary.WithAlpha(0.35)
		fg := theme.Primary
		if testFailed {
			border = theme.Danger.WithAlpha(0.35)
			fg = theme.Danger
		}
		ui.Row().FillWidth().PadSides(8, 12, 8, 12).Radius(theme.Metrics.RadiusControl).
			Background(theme.Muted).Border(1, border).Children(func() {
			ui.Paragraph(testResult, 2).FontSize(textSize(12)).Color(fg)
		})
	}
}

func (p *Panels) drawUpdateMirror(theme ui.Theme, width float32, state domain.State, submit func(domain.Command)) {
	m := &p.updateMirror
	mirror := state.UpdateMirror

	ui.Column().Fill().PadSides(20, 24, 20, 24).Gap(16).Children(func() {
		// Header bar
		ui.Row().FillWidth().Items(ui.Center).Gap(12).Children(func() {
			ui.Column().Grow(1).MinWidth(0).Gap(4).Children(func() {
				ui.Row().Items(ui.Center).Gap(8).Children(func() {
					ui.Text(i18n.T("局域网更新源")).FontSize(textSize(20)).Weight(gfx.WeightSemibold)
					if mirror.Running {
						ui.Row().PadSides(2, 8, 2, 8).Radius(999).Background(theme.Primary.WithAlpha(0.14)).Children(func() {
							ui.Text(i18n.T("服务运行中")).FontSize(textSize(11.5)).Weight(gfx.WeightMedium).Color(theme.Primary)
						})
					}
				})
				sub := i18n.T("拉取或离线导入官方签名安装包，设为 Latest 后内网成员自动检测并错峰下载。")
				if mirror.Endpoint != "" {
					sub = mirror.Endpoint + "  ·  " + sub
				}
				ui.Text(sub).FontSize(textSize(12)).Muted().Ellipsis()
			})
			ui.Row().Shrink(0).Gap(8).Children(func() {
				if mirror.Endpoint != "" && namedButton(m.headerCopy, i18n.T("复制地址")).Small().Outline().Clicked() {
					panelCopy(ui.Canvas(), p, mirror.Endpoint)
				}
				if namedButton(m.headerImport, i18n.T("离线导入")).Small().Outline().Disabled(m.picking).Clicked() {
					p.pickOfflineImport(submit)
				}
				if namedButton(m.headerConfig, i18n.T("服务设置")).Small().Outline().Clicked() {
					if state.Settings.UpdateMirror.Port > 0 {
						m.cfgPort.SetText(strconv.Itoa(state.Settings.UpdateMirror.Port))
					} else {
						m.cfgPort.SetText("")
					}
					m.cfgMaxConc = state.Settings.UpdateMirror.EffectiveMaxConcurrent()
					m.cfgStorageDir = mirror.StorageDir
					m.modal = updateMirrorModalConfig
				}
				if namedButton(m.headerPull, i18n.T("从 GitHub 拉取版本")).Small().Primary().Disabled(mirror.Pull.Active).Clicked() {
					m.modal = updateMirrorModalPull
					submit(domain.Command{Kind: domain.FetchUpdateMirrorCatalog})
				}
			})
		})

		// 4 summary cards
		latestText := i18n.T("未设置")
		if mirror.LatestVersion != "" {
			latestText = "v" + mirror.LatestVersion
		}
		var totalBytes int64
		for _, v := range mirror.Versions {
			totalBytes += v.CachedBytes
		}
		ui.Row().FillWidth().Gap(10).Children(func() {
			mirrorStatCard(theme, i18n.T("当前内网 Latest"), latestText, i18n.T("官方 Ed25519 签名验证"))
			mirrorStatCard(theme, i18n.T("实时并发下载"), fmt.Sprintf("%d / %d", mirror.ActiveDownloads, mirror.MaxConcurrent), i18n.T("超限时返回 503 自动排队"))
			mirrorStatCard(theme, i18n.T("累计内网分发"), fmt.Sprintf("%d", mirror.TotalDownloads), formatMirrorBytes(mirror.BytesServed))
			mirrorStatCard(theme, i18n.T("版本库占用"), formatMirrorBytes(totalBytes), fmt.Sprintf(i18n.T("已缓存 %d 个版本"), len(mirror.Versions)))
		})

		// Active GitHub pull progress bar
		if mirror.Pull.Active {
			ui.Column().FillWidth().PadSides(12, 14, 12, 14).Radius(theme.Metrics.RadiusControl).
				Background(theme.Muted).Border(1, theme.Primary.WithAlpha(0.45)).Gap(8).Children(func() {
				ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
					label := fmt.Sprintf(i18n.T("正在从 GitHub 拉取 GoIM %s"), mirror.Pull.Version)
					if mirror.Pull.CurrentFile != "" {
						label += " · " + mirror.Pull.CurrentFile
					}
					ui.Text(label).FontSize(textSize(12.5)).Weight(gfx.WeightMedium).Grow(1).MinWidth(0).Ellipsis()
					var metrics []string
					if mirror.Pull.BytesTotal > 0 {
						metrics = append(metrics, formatMirrorBytes(mirror.Pull.BytesDone)+" / "+formatMirrorBytes(mirror.Pull.BytesTotal))
					}
					if speed := formatMirrorSpeed(mirror.Pull.Speed); speed != "" {
						metrics = append(metrics, speed)
					}
					metrics = append(metrics, fmt.Sprintf("%.0f%%", mirror.Pull.Progress*100))
					ui.Text(strings.Join(metrics, " · ")).FontSize(textSize(12)).Muted()
					if namedButton(m.pullCancelBtn, i18n.T("取消拉取")).Small().Outline().Clicked() {
						submit(domain.Command{Kind: domain.CancelUpdateMirrorPull})
					}
				})
				ui.Progress(mirror.Pull.Progress).FillWidth()
			})
		}

		// Version cards list
		ui.Scroll().Scrollbars().Fill().Children(func() {
			ui.Column().FillWidth().Gap(10).Children(func() {
				if len(mirror.Versions) == 0 {
					ui.Column().FillWidth().PadSides(28, 24, 28, 24).Radius(theme.Metrics.RadiusControl).
						Background(theme.Muted).Border(1, theme.Border).Items(ui.Center).Gap(6).Children(func() {
						ui.Text(i18n.T("尚未缓存任何 GoIM 版本")).FontSize(textSize(14)).Weight(gfx.WeightMedium)
						ui.Paragraph(i18n.T("点击右上角「从 GitHub 拉取版本」或「离线导入」添加官方签名版本，然后设为 Latest 即可向局域网成员分发。"), 3).
							FontSize(textSize(12.5)).Muted()
					})
					return
				}
				for _, ver := range mirror.Versions {
					p.drawUpdateMirrorVersionCard(theme, mirror.LatestVersion, ver, mirror.Pull.Active, submit)
				}
			})
		})
	})
}

func mirrorStatCard(theme ui.Theme, label, value, sub string) {
	ui.Column().Grow(1).MinWidth(0).PadSides(12, 14, 12, 14).Radius(theme.Metrics.RadiusControl).
		Background(theme.Muted).Border(1, theme.Border).Gap(3).Children(func() {
		ui.Text(label).FontSize(textSize(12)).Muted().Ellipsis()
		ui.Text(value).FontSize(textSize(18)).Weight(gfx.WeightSemibold).Ellipsis()
		ui.Text(sub).FontSize(textSize(11.5)).Muted().Ellipsis()
	})
}

func (p *Panels) drawUpdateMirrorVersionCard(theme ui.Theme, latestVersion string, ver domain.UpdateMirrorVersion, pullActive bool, submit func(domain.Command)) {
	m := &p.updateMirror
	isLatest := ver.Version == latestVersion
	border := theme.Border
	if isLatest {
		border = theme.Primary
	}
	ui.Column().FillWidth().PadSides(14, 16, 14, 16).Radius(theme.Metrics.RadiusControl).
		Background(theme.Background).Border(1, border).Gap(10).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
			ui.Row().Grow(1).MinWidth(0).Items(ui.Center).Gap(8).Children(func() {
				ui.Text("v" + ver.Version).FontSize(textSize(16)).Weight(gfx.WeightSemibold)
				if isLatest {
					ui.Row().PadSides(2, 8, 2, 8).Radius(999).Background(theme.Primary.WithAlpha(0.15)).Children(func() {
						ui.Text(i18n.T("当前 Latest")).FontSize(textSize(11.5)).Weight(gfx.WeightMedium).Color(theme.Primary)
					})
				}
				ui.Text(fmt.Sprintf(i18n.T("已缓存 %d/%d 个平台 · %s · 分发 %d 次"),
					ver.CachedCount, ver.TotalCount, formatMirrorBytes(ver.CachedBytes), ver.Downloads)).
					FontSize(textSize(12)).Muted().Ellipsis()
			})
			ui.Row().Shrink(0).Gap(6).Children(func() {
				setLatestID := m.versionsScope.ID(p.tree.Name("latest:" + ver.Version))
				if !isLatest && namedButton(setLatestID, i18n.T("设为 Latest")).Small().Primary().Disabled(ver.CachedCount == 0).Clicked() {
					submit(domain.Command{Kind: domain.SetUpdateMirrorLatest, Value: ver.Version})
				}
				suppID := m.versionsScope.ID(p.tree.Name("supp:" + ver.Version))
				if namedButton(suppID, i18n.T("补充平台")).Small().Outline().Disabled(pullActive).Clicked() {
					m.pullVersion.SetText(ver.Version)
					m.pullAutoLatest = isLatest
					m.modal = updateMirrorModalPull
				}
				delID := m.versionsScope.ID(p.tree.Name("del:" + ver.Version))
				if m.confirmDeleteVer == ver.Version {
					cancelDelID := m.versionsScope.ID(p.tree.Name("del-cancel:" + ver.Version))
					confirmDelID := m.versionsScope.ID(p.tree.Name("del-confirm:" + ver.Version))
					if namedButton(cancelDelID, i18n.T("取消")).Small().Ghost().Clicked() {
						m.confirmDeleteVer = ""
					}
					if namedButton(confirmDelID, i18n.T("确认删除")).Small().DangerOutline().Clicked() {
						m.confirmDeleteVer = ""
						submit(domain.Command{Kind: domain.DeleteUpdateMirrorVersion, Value: ver.Version})
					}
				} else if namedButton(delID, i18n.T("删除")).Small().Ghost().Clicked() {
					m.confirmDeleteVer = ver.Version
				}
			})
		})

		if ver.NotesSummary != "" {
			ui.Text(ver.NotesSummary).FontSize(textSize(12)).Muted().Ellipsis()
		}

		// Per-platform cache chips (up to 5 per row)
		for start := 0; start < len(ver.Assets); start += 4 {
			end := min(len(ver.Assets), start+4)
			ui.Row().FillWidth().Gap(6).Children(func() {
				for _, asset := range ver.Assets[start:end] {
					chipID := m.assetsScope.ID(p.tree.Name(ver.Version + ":" + asset.Name))
					label := mirrorAssetShortLabel(asset)
					if asset.Cached {
						ui.Row().PadSides(4, 9, 4, 9).Radius(6).
							Background(theme.Primary.WithAlpha(0.12)).Border(1, theme.Primary.WithAlpha(0.30)).Children(func() {
							ui.Text("✓ " + label).FontSize(textSize(11.5)).Color(theme.Primary)
						})
					} else {
						chip := ui.Row().PadSides(4, 9, 4, 9).Radius(6).
							Background(theme.Muted).Border(1, theme.Border).
							Hover(ui.Look{}.Border(theme.Primary)).
							HitWith(chipID, i18n.T("点击补充拉取")+" "+label, gfx.HitOptions{Role: gfx.RoleButton}).
							Children(func() {
								ui.Text("+ " + label).FontSize(textSize(11.5)).Muted()
							})
						if chip.Clicked() && !pullActive {
							submit(domain.Command{
								Kind: domain.PullUpdateMirrorVersion,
								UpdateMirrorPull: domain.UpdateMirrorPullRequest{
									Version:    ver.Version,
									AssetNames: []string{asset.Name},
								},
							})
						}
					}
				}
			})
		}
	})
}

func mirrorAssetShortLabel(a domain.UpdateMirrorAsset) string {
	switch a.OS + "/" + a.Arch + "/" + a.Format {
	case "windows/amd64/nsis":
		return "Win x64 安装版"
	case "windows/amd64/zip":
		return "Win x64 便携版"
	case "windows/arm64/nsis":
		return "Win ARM64 安装版"
	case "windows/arm64/zip":
		return "Win ARM64 便携版"
	case "darwin/arm64/zip":
		return "macOS Apple"
	case "darwin/amd64/zip":
		return "macOS Intel"
	case "linux/amd64/deb":
		return "Linux x64 DEB"
	case "linux/arm64/deb":
		return "Linux ARM64 DEB"
	case "linux/amd64/tar.gz":
		return "Linux x64 tar.gz"
	case "linux/arm64/tar.gz":
		return "Linux ARM64 tar.gz"
	default:
		return a.Name
	}
}

func (p *Panels) drawUpdateMirrorDialogs(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	m := &p.updateMirror
	switch m.modal {
	case updateMirrorModalPull:
		p.drawPullMirrorDialog(theme, state, submit)
	case updateMirrorModalConfig:
		p.drawConfigMirrorDialog(theme, state, submit)
	}
}

func (p *Panels) drawPullMirrorDialog(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	m := &p.updateMirror
	mirror := state.UpdateMirror
	dialog := p.dialog(ui.DialogSpec{
		Title:          i18n.T("从 GitHub 拉取官方版本"),
		Width:          560,
		Layer:          76,
		Scope:          m.dialogScope,
		DismissID:      m.dialogDismiss,
		CloseID:        m.dialogClose,
		InitialFocusID: m.dialogConfirm,
	})
	dialog.Body(func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			ui.Text(i18n.T("目标正式版本号")).FontSize(textSize(12.5)).Weight(gfx.WeightMedium)
			ui.TextField(&m.pullVersion, i18n.T("目标版本号"), "0.3.4", ui.WithID(m.pullVerInput)).FillWidth()
			if mirror.CatalogLoading {
				ui.Text(i18n.T("正在获取 GitHub 最近稳定版本列表…")).FontSize(textSize(12)).Muted()
			} else if len(mirror.Catalog) > 0 {
				ui.Row().FillWidth().Gap(6).Children(func() {
					limit := min(5, len(mirror.Catalog))
					for _, opt := range mirror.Catalog[:limit] {
						id := m.pullCatalogScp.ID(p.tree.Name("cat:" + opt.Version))
						btn := namedButton(id, "v"+opt.Version).Small()
						if strings.TrimPrefix(strings.TrimSpace(m.pullVersion.Text()), "v") == opt.Version {
							btn = btn.Primary()
						} else {
							btn = btn.Outline()
						}
						if btn.Clicked() {
							m.pullVersion.SetText(opt.Version)
						}
					}
				})
			} else if mirror.CatalogError != "" {
				ui.Text(i18n.T("获取版本列表失败，可直接手动输入版本号（如 0.3.4）")).FontSize(textSize(12)).Muted()
			}

			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.Text(i18n.T("勾选需要缓存的平台安装包")).FontSize(textSize(12.5)).Weight(gfx.WeightMedium).Grow(1)
				if namedButton(m.pullPresetWin, i18n.T("仅 Windows x64")).Small().Outline().Clicked() {
					clear(m.pullSelected)
					m.pullSelected["windows/amd64/nsis"] = true
					m.pullSelected["windows/amd64/zip"] = true
				}
				if namedButton(m.pullPresetAll, i18n.T("全平台")).Small().Outline().Clicked() {
					for _, opt := range mirrorPlatformOptions {
						m.pullSelected[opt.key] = true
					}
				}
			})

			for i := 0; i < len(mirrorPlatformOptions); i += 2 {
				ui.Row().FillWidth().Gap(8).Children(func() {
					for j := i; j < min(i+2, len(mirrorPlatformOptions)); j++ {
						opt := mirrorPlatformOptions[j]
						checked := ui.State[bool]("pull-plat-" + opt.key)
						*checked = m.pullSelected[opt.key]
						id := m.pullPlatScope.ID(p.tree.Name(opt.key))
						ui.Row().Grow(1).MinWidth(0).Children(func() {
							if ui.Checkbox(checked, i18n.T(opt.label)).Hit(id, opt.label).Changed() {
								m.pullSelected[opt.key] = *checked
							}
						})
					}
				})
			}

			autoLatest := ui.State[bool]("pull-auto-latest")
			*autoLatest = m.pullAutoLatest
			if ui.Checkbox(autoLatest, i18n.T("拉取并验签通过后自动设为内网 Latest")).Hit(m.pullSetLatest, i18n.T("自动设为 Latest")).Changed() {
				m.pullAutoLatest = *autoLatest
			}
		})
	})
	dialog.Footer(func() {
		if dialogActionButton(m.dialogCancel, i18n.T("取消")).Outline().Clicked() {
			m.closeModal()
		}
		if dialogActionButton(m.dialogConfirm, i18n.T("开始拉取并验签")).Clicked() {
			ver := strings.TrimPrefix(strings.TrimSpace(m.pullVersion.Text()), "v")
			if ver == "" && len(mirror.Catalog) > 0 {
				ver = mirror.Catalog[0].Version
			}
			var keys []string
			for _, opt := range mirrorPlatformOptions {
				if m.pullSelected[opt.key] {
					keys = append(keys, opt.key)
				}
			}
			submit(domain.Command{
				Kind: domain.PullUpdateMirrorVersion,
				UpdateMirrorPull: domain.UpdateMirrorPullRequest{
					Version:     ver,
					AssetNames:  keys,
					SetAsLatest: m.pullAutoLatest,
				},
			})
			m.closeModal()
		}
	})
	if dialog.Dismissed() {
		m.closeModal()
	}
}

func (p *Panels) drawConfigMirrorDialog(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	m := &p.updateMirror
	dialog := p.dialog(ui.DialogSpec{
		Title:          i18n.T("局域网更新源服务设置"),
		Width:          520,
		Layer:          76,
		Scope:          m.dialogScope,
		DismissID:      m.dialogDismiss,
		CloseID:        m.dialogClose,
		InitialFocusID: m.dialogConfirm,
	})
	dialog.Body(func() {
		ui.Column().FillWidth().Gap(12).Children(func() {
			p.settingsRow(theme, i18n.T("监听端口"),
				i18n.T("留空或填 0 时自动复用局域网文件共享端口；填写 1–65535 可固定端口，便于跨网段访问与防火墙放行。"),
				func() {
					ui.Row().Width(140).Items(ui.Center).Children(func() {
						ui.TextField(&m.cfgPort, i18n.T("监听端口"), i18n.T("0（自动）"), ui.WithID(m.cfgPortInput)).FillWidth()
					})
				})
			p.settingsRow(theme, i18n.T("最大并发下载数"),
				i18n.T("超出上限的客户端自动收到 503 并在数秒后错峰重试（1–32）。"),
				func() {
					ui.Row().Items(ui.Center).Gap(8).Children(func() {
						if namedButton(m.cfgConcDec, "-").Small().Outline().Disabled(m.cfgMaxConc <= 1).Clicked() {
							m.cfgMaxConc--
						}
						ui.Text(strconv.Itoa(m.cfgMaxConc)).FontSize(textSize(14)).Weight(gfx.WeightSemibold)
						if namedButton(m.cfgConcInc, "+").Small().Outline().Disabled(m.cfgMaxConc >= domain.MaxUpdateMirrorMaxConcurrent).Clicked() {
							m.cfgMaxConc++
						}
					})
				})
			p.settingsRow(theme, i18n.T("版本库存储路径"),
				m.cfgStorageDir,
				func() {
					if namedButton(m.cfgPickDir, i18n.T("更改目录…")).Small().Outline().Disabled(m.picking).Clicked() {
						m.picking = true
						wake := p.invalidate
						ui.After(func() {
							defer func() {
								m.picking = false
								if wake != nil {
									wake()
								}
							}()
							path, problem := pickWritableDownloadDirectory(i18n.T("选择更新源版本库目录"))
							if problem != "" && p.toast != nil {
								p.toast(i18n.T("更新源"), problem, components.ToastError)
							}
							if path != "" {
								m.cfgStorageDir = path
							}
						})
					}
				})
		})
	})
	dialog.Footer(func() {
		if dialogActionButton(m.dialogCancel, i18n.T("取消")).Outline().Clicked() {
			m.closeModal()
		}
		if dialogActionButton(m.dialogConfirm, i18n.T("保存")).Clicked() {
			port := 0
			rawPort := strings.TrimSpace(m.cfgPort.Text())
			if rawPort != "" {
				parsed, err := strconv.Atoi(rawPort)
				if err != nil || parsed < 0 || parsed > 65535 {
					if p.toast != nil {
						p.toast(i18n.T("端口无效"), i18n.T("请输入 1 到 65535 之间的端口，或留空使用自动端口"), components.ToastError)
					}
					return
				}
				port = parsed
			}
			cfg := state.Settings.UpdateMirror
			cfg.Port = port
			cfg.MaxConcurrent = m.cfgMaxConc
			cfg.StorageDir = m.cfgStorageDir
			submit(domain.Command{Kind: domain.SetUpdateMirrorConfig, UpdateMirrorConfig: cfg})
			m.closeModal()
		}
	})
	if dialog.Dismissed() {
		m.closeModal()
	}
}

func (p *Panels) pickOfflineImport(submit func(domain.Command)) {
	m := &p.updateMirror
	m.picking = true
	wake := p.invalidate
	ui.After(func() {
		defer func() {
			m.picking = false
			if wake != nil {
				wake()
			}
		}()
		dir, err := app.OpenDirectory(app.OpenDirectoryOptions{
			Title: i18n.T("选择官方发布目录（含 goim-update.json、.sig 与安装包）"),
		})
		if err != nil {
			if errors.Is(err, app.ErrCanceled) || errors.Is(err, app.ErrNoDriverResponse) {
				return
			}
			if problem := filePickerProblem(err); problem != "" && p.toast != nil {
				p.toast(i18n.T("离线导入失败"), problem, components.ToastError)
			}
			return
		}
		if strings.TrimSpace(dir) == "" {
			return
		}
		submit(domain.Command{Kind: domain.ImportUpdateMirrorLocal, Paths: []string{dir}})
	})
}
