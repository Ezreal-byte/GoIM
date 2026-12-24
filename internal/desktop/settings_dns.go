package desktop

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

type dnsSettingsEditor struct {
	advanced                             ui.CollapsibleState
	toggleID, serverID, domainID, saveID gfx.ID
	server, zone                         ui.Field
	source                               domain.DNSDiscoveryConfig
	ready                                bool
}

func (p *Panels) drawDNSDiscoveryCard(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	editor := &p.settingsExtra.dns
	bg := panelTint(theme.Muted, 0.55, theme.Background)
	ui.Column().FillWidth().Radius(radiusCard).Background(bg).Border(1, theme.Border).Children(func() {
		open := editor.advanced.Open
		toggleLabel := i18n.T("展开")
		icon := ChevronRight
		if open {
			toggleLabel = i18n.T("收起")
			icon = ChevronDown
		}
		header := ui.Row().FillWidth().PadSides(13, 16, 13, 16).Gap(10).Items(ui.Center).
			Radius(radiusCard).Hover(ui.Look{}.Background(theme.Hover)).
			HitWith(editor.toggleID, i18n.T("高级网络设置"), gfx.HitOptions{Role: gfx.RoleButton, Expanded: open}).
			Children(func() {
				ui.Text(i18n.T("高级网络设置 · 跨网段 DNS-SD 发现")).FontSize(theme.Metrics.FontSizeM + 1).
					Weight(gfx.WeightSemibold).Grow(1).MinWidth(0).Ellipsis()
				ui.Row().Items(ui.Center).Gap(4).Shrink(0).Children(func() {
					ui.Text(toggleLabel).FontSize(theme.Metrics.FontSizeS).Muted()
					ui.Icon(icon).Size(14, 14).Color(theme.MutedForeground)
				})
			})
		if header.Clicked() {
			editor.advanced.Open = !editor.advanced.Open
			open = editor.advanced.Open
		}
		if !open {
			return
		}
		ui.Divider().FillWidth()
		ui.Column().FillWidth().PadSides(4, 16, 4, 16).Children(func() {
			prevActive, prevHasRow := p.settingsCardActive, p.settingsCardHasRow
			p.settingsCardActive, p.settingsCardHasRow = true, false
			defer func() {
				p.settingsCardActive, p.settingsCardHasRow = prevActive, prevHasRow
			}()
			p.drawDNSDiscoveryRows(theme, state, submit)
		})
	})
}

func (p *Panels) drawDNSDiscoveryRows(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	editor := &p.settingsExtra.dns
	cfg := state.Settings.DNSDiscovery
	if !editor.ready || cfg != editor.source {
		editor.ready, editor.source = true, cfg
		editor.server.SetText(cfg.Server)
		editor.zone.SetText(cfg.Domain)
	}
	status := state.DNSDiscoveryStatus
	switch {
	case state.Settings.DisableAutoDiscovery:
		status = "自动发现已关闭"
	case state.Self.Presence == domain.PresenceInvisible:
		status = "隐身时暂停发现"
	case cfg.Server == "":
		status = "未启用"
	case status == "":
		status = "正在查询 DNS 服务记录"
	}
	var save bool
	p.settingsRow(theme, i18n.T("DNS 服务器"), i18n.T("仅供 GoIM 使用，留空并保存可关闭。各网段需能互访并开启「自动发现联系人」。"), func() {
		p.settingsControl(260, func() {
			save = ui.TextField(&editor.server, i18n.T("DNS 服务器"), "10.0.0.53", ui.WithID(editor.serverID)).FillWidth().Submitted()
		})
	})
	p.settingsRow(theme, i18n.T("发现域名"), i18n.T("请管理员将该域的 _goim._tcp SRV 记录指向一台常在线的 GoIM，作为发现入口。"), func() {
		p.settingsControl(260, func() {
			if ui.TextField(&editor.zone, i18n.T("发现域名"), domain.DefaultDiscoveryDomain, ui.WithID(editor.domainID)).FillWidth().Submitted() {
				save = true
			}
		})
	})
	p.settingsRow(theme, i18n.T("发现状态"), i18n.T(status), func() {
		p.settingsControl(100, func() {
			if namedButton(editor.saveID, i18n.T("保存")).Small().Primary().Clicked() {
				save = true
			}
		})
	})
	if save {
		next, err := (domain.DNSDiscoveryConfig{Server: editor.server.Text(), Domain: editor.zone.Text()}).Normalized()
		if err != nil {
			p.showError(i18n.T("无法保存跨网段发现"), i18n.Message(err.Error()))
			return
		}
		editor.ready = false
		submit(domain.Command{Kind: domain.SetSetting, Setting: "dns_discovery", DNSDiscovery: next})
	}
}
