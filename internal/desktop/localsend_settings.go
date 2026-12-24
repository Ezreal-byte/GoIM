package desktop

import (
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"goim/internal/domain"
	"goim/internal/i18n"
)

type localSendModal uint8

const (
	localSendNoModal localSendModal = iota
	localSendSettingsModal
	localSendFilesModal
	localSendPINModal
)

func (p *Panels) localSendSettingsRow(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	cfg := state.Settings.LocalSend
	status := state.LocalSend
	label := i18n.T("启用 LocalSend")
	port := cfg.Port
	if port <= 0 {
		port = domain.LocalSendDefaultPort
	}
	badgeText := fmt.Sprintf("%s %d", i18n.T("端口"), port)
	badgeTone := theme.MutedForeground
	if status.Active {
		badgeText = fmt.Sprintf("%s %d · %s", i18n.T("端口"), port, i18n.T("运行中"))
		badgeTone = theme.Success
	}
	p.settingsRowTagged(theme, i18n.T("LocalSend 互通"), badgeText, badgeTone,
		i18n.T("开启后，可在同一局域网和手机 LocalSend 双向传送文件。默认关闭。"), func() {
			p.settingsControl(84, func() {
				value := ui.State[bool]("localsend-enabled")
				*value = cfg.Enabled
				if ui.Switch(value, "").Hit(p.tree.ID(p.localSend.scope, "enabled"), label).Disabled(status.Unavailable).Changed() {
					cfg.Enabled = *value
					submit(domain.Command{Kind: domain.LocalSendConfigure, LocalSend: domain.LocalSendRequest{Config: cfg}})
				}
			})
		})
}

func (v *localSendPanel) openSettings(cfg domain.LocalSendConfig) {
	v.closeModal()
	v.modal = localSendSettingsModal
	if cfg.Port == 0 {
		cfg.Port = domain.LocalSendDefaultPort
	}
	v.port.SetText(strconv.Itoa(cfg.Port))
	v.httpReceive = cfg.HTTP
}

func (v *localSendPanel) closeModal() {
	if v.modal == localSendNoModal {
		return
	}
	v.modal = localSendNoModal
	v.recordID = ""
	v.clearPIN = false
	v.receivePIN.SetText("")
	v.sendPIN.SetText("")
}

func (p *Panels) drawLocalSendDialog(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	v := &p.localSend
	switch v.modal {
	case localSendSettingsModal:
		p.drawLocalSendSettingsDialog(theme, state, submit)
	case localSendFilesModal, localSendPINModal:
		for i := range v.records {
			if v.records[i].transfer.ID != v.recordID {
				continue
			}
			entry := &v.records[i]
			if v.modal == localSendFilesModal {
				p.drawLocalSendFilesDialog(theme, entry)
			} else {
				p.drawLocalSendPINDialog(entry, submit)
			}
			return
		}
		v.closeModal()
	}
}

func (p *Panels) localSendDialog(name, title, desc string, width float32, focus gfx.ID) (ui.Box, gfx.Scope) {
	scope := p.tree.Sub(p.localSend.scope, p.tree.Name(name))
	return p.dialog(ui.DialogSpec{
		Title: title, Description: desc, Width: width, Scope: p.tree.ID(scope, "dialog"), InitialFocusID: focus,
		DismissID: p.tree.ID(scope, "dismiss"), CloseID: p.tree.ID(scope, "close"),
	}), scope
}

func (p *Panels) drawLocalSendSettingsDialog(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	v := &p.localSend
	portID := p.tree.ID(v.scope, "port")
	dialog, scope := p.localSendDialog("settings-dialog", i18n.T("LocalSend 设置"), "", 500, portID)
	port, err := strconv.Atoi(strings.TrimSpace(v.port.Text()))
	pin := strings.TrimSpace(v.receivePIN.Text())
	validPort := err == nil && port >= 1 && port <= 65535
	validPIN := pin == "" || len(pin) >= 4 && len(pin) <= 8 && strings.Trim(pin, "0123456789") == ""
	var submitted bool
	dialog.Body(func() {
		ui.Column().FillWidth().Gap(13).Children(func() {
			ui.Column().FillWidth().Gap(5).Children(func() {
				ui.Text(i18n.T("LocalSend 端口")).Weight(gfx.WeightSemibold)
				field := ui.TextField(&v.port, i18n.T("LocalSend 端口"), "53317", ui.WithID(portID)).Width(135)
				submitted = field.Submitted()
				ui.Wrap(i18n.T("默认 TCP 端口 53317。发现使用 UDP 53317。")).Muted()
			})
			ui.Divider().FillWidth()
			ui.Column().FillWidth().Gap(5).Children(func() {
				ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Text(i18n.T("HTTP 明文接收")).Grow(1).Weight(gfx.WeightSemibold)
					ui.Switch(&v.httpReceive, "").Hit(p.tree.ID(v.scope, "receive-http"), i18n.T("HTTP 明文接收"))
				})
				ui.Wrap(i18n.T("关闭时使用 HTTPS。启用 HTTP 后，文件和 PIN 在网络上以明文传输。")).Muted()
			})
			ui.Divider().FillWidth()
			ui.Column().FillWidth().Gap(6).Children(func() {
				ui.Text(i18n.T("LocalSend 接收 PIN")).Weight(gfx.WeightSemibold)
				ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
					field := ui.TextField(&v.receivePIN, i18n.T("LocalSend 接收 PIN"), i18n.T("输入新 PIN"), ui.WithID(p.tree.ID(v.scope, "receive-pin"))).Width(135).Disabled(v.clearPIN)
					submitted = field.Submitted() || submitted
					if state.LocalSend.HasPIN {
						ui.Part("clear-pin")
						ui.Checkbox(&v.clearPIN, i18n.T("清除当前 PIN"))
					}
				})
				ui.Wrap(i18n.T("PIN 使用 4–8 位数字，仅在本次运行期间有效。")).Muted()
			})
			if state.LocalSend.Problem != "" {
				ui.Wrap(state.LocalSend.Problem).Color(theme.Danger)
			}
		})
	})
	dialog.Footer(func() {
		if dialogActionButton(p.tree.ID(scope, "cancel"), i18n.T("取消")).Outline().Clicked() {
			v.closeModal()
		}
		if dialogActionButton(p.tree.ID(scope, "save"), i18n.T("保存")).Disabled(!validPort || !validPIN && !v.clearPIN).Clicked() {
			submitted = true
		}
	})
	if dialog.Dismissed() {
		v.closeModal()
	} else if v.modal == localSendSettingsModal && submitted && validPort && (validPIN || v.clearPIN) {
		if v.clearPIN {
			pin = ""
		}
		cfg := state.Settings.LocalSend
		cfg.Port, cfg.HTTP = port, v.httpReceive
		submit(domain.Command{Kind: domain.LocalSendConfigure, Password: pin, LocalSend: domain.LocalSendRequest{
			Config: cfg, SetPIN: pin != "" || v.clearPIN,
		}})
		v.closeModal()
	}
}

func (p *Panels) drawLocalSendReady(theme ui.Theme, width float32, state domain.State, submit func(domain.Command)) {
	status := state.LocalSend
	cardWidth := min(610, width)
	name := status.Alias
	if name == "" {
		name = "GoIM"
	}
	ui.Part("receiver-ready")
	ui.Column().FillWidth().Items(ui.Center).PadY(22).Children(func() {
		ui.Column().Width(cardWidth).MinWidth(0).Radius(radiusCard).Border(1, theme.Border).
			Background(theme.Background).Clip().Children(func() {
			tint := localSendReceiveGreen(theme)
			ui.Part("identity")
			ui.Column().FillWidth().Items(ui.Center).PadSides(26, 20, 24, 20).Gap(10).
				Background(panelTint(tint, .045, theme.Background)).Children(func() {
				healthy := panelStatusColor(theme, "completed")
				ui.Row().Items(ui.Center).Gap(6).PadX(10).Height(27).Radius(14).
					Background(panelTint(healthy, .10, theme.Background)).Children(func() {
					ui.Row().Size(7, 7).Radius(4).Background(healthy)
					ui.Text(i18n.T("可接收")).FontSize(textSize(13)).Weight(gfx.WeightMedium).Color(healthy)
				})
				ui.Stack().Size(92, 92).Radius(46).Center().Border(1, panelTint(tint, .18, theme.Background)).Children(func() {
					ui.Stack().Size(71, 71).Radius(36).Center().Background(panelTint(tint, .12, theme.Background)).Children(func() {
						p.drawLocalSendReceiveLogo(theme)
					})
				})
				ui.Text(name).MaxWidth(max(0, cardWidth-40)).FontSize(textSize(28)).Weight(gfx.WeightSemibold).Ellipsis()
				ui.Wrap(i18n.T("在同一 Wi-Fi 的 LocalSend 中选择这台设备。")).Muted()
				if state.LocalIP != "" && status.Port != 0 {
					p.drawLocalSendReceiveAddress(theme, net.JoinHostPort(state.LocalIP, strconv.Itoa(status.Port)))
				}
			})
			ui.Divider().FillWidth()
			p.drawLocalSendDestination(theme, state, submit)
		})
	})
}

func (p *Panels) drawLocalSendReceiveAddress(theme ui.Theme, endpoint string) {
	label := i18n.T("复制接收地址")
	id := p.tree.ID(p.localSend.scope, "copy-receive-address")
	copyAddress := ui.Row().Height(32).PadX(10).Items(ui.Center).Gap(8).Radius(radiusControl).
		Border(1, theme.Border).Background(theme.Background).Hover(ui.Look{}.Background(theme.Hover)).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Hint: endpoint}).Tooltip(label)
	copyAddress.Children(func() {
		ui.Text(endpoint).FontSize(textSize(13)).Weight(gfx.WeightMedium)
		ui.Icon(Copy).Size(14, 14).Color(theme.MutedForeground)
	})
	if copyAddress.Clicked() {
		p.localSendCopy(endpoint)
	}
}

func (p *Panels) drawLocalSendDestination(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	v := &p.localSend
	dir := state.Settings.LocalSendReceiveDirectory()
	ui.Part("receive-destination")
	ui.Row().FillWidth().Items(ui.Center).Gap(11).PadSides(12, 16, 12, 16).Children(func() {
		ui.Stack().Size(36, 36).Radius(radiusControl).Background(theme.Muted).Center().Children(func() {
			ui.Icon(FolderOpen).Size(19, 19).Color(theme.MutedForeground)
		})
		ui.Column().Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(i18n.T("接收目录")).FontSize(textSize(13)).Weight(gfx.WeightSemibold)
			ui.Text(dir).FontSize(textSize(13)).Muted().Ellipsis()
		})
		if namedButton(p.tree.ID(v.scope, "choose-receive-directory"), i18n.T("更改目录")).Small().Outline().Disabled(v.choosingDir || v.directoryChange != nil).Clicked() {
			v.choosingDir = true
			ui.
				After(func() {
					defer func() { v.choosingDir = false }()
					path, problem := pickWritableDownloadDirectory(i18n.T("选择 LocalSend 接收目录"))
					if problem != "" && p.toast != nil {
						p.toast("LocalSend", problem, components.ToastError)
					}
					if path != "" && path != state.Settings.LocalSendDownloadDir {
						p.saveLocalSendDirectory(submit, path)
					}
				})
		}
	})
}

type localSendDirectoryChange struct {
	path   string
	result <-chan error
}

func (p *Panels) saveLocalSendDirectory(submit func(domain.Command), path string) {
	result := make(chan error, 1)
	p.localSend.directoryChange = &localSendDirectoryChange{path: path, result: result}
	wake := p.invalidate
	submit(domain.Command{
		Kind: domain.SetSetting, Setting: "localsend_download_dir", Value: path,
		OnResult: func(err error) {
			result <- err
			wake()
		},
	})
}

func (p *Panels) observeLocalSendDirectory(settings domain.Settings) {
	change := p.localSend.directoryChange
	if change == nil {
		return
	}
	if settings.LocalSendDownloadDir == change.path {
		p.localSend.directoryChange = nil
		return
	}
	select {
	case err := <-change.result:
		if err != nil {
			p.localSend.directoryChange = nil
			if p.toast != nil {
				p.toast("LocalSend", i18n.T(err.Error()), components.ToastError)
			}
		}
	default:
	}
}
