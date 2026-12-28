package desktop

import (
	"errors"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"github.com/vivaui/viva/app/systemauth"
	"goim/internal/domain"
	"goim/internal/i18n"
)

type panelSettingsExtra struct {
	systemMethod                                                                                                          systemauth.VerificationMethod
	systemUnlockAvailable                                                                                                 bool
	background, clearBackground, notificationPrivacy, taskbarFlash, offline, autoDepartmentGroup, discovery, acceptImages gfx.ID
	profile, connect, connectAddress, lockStartup, lockSystem, passwordOld, passwordNew, passwordRepeat                   gfx.ID
	passwordSave                                                                                                          gfx.ID
	transparency                                                                                                          ui.SliderState
	transparencyDirty                                                                                                     bool
	connectRoute                                                                                                          connectionRoute
	compat                                                                                                                [2]compatibilityEditor
	address, old, password, repeat                                                                                        ui.Field
	dns                                                                                                                   dnsSettingsEditor
	subnetScan                                                                                                            subnetScanEditor
	passwordError                                                                                                         string
	passwordOpen, passwordPending, passwordRefocus, passwordSystem                                                        bool
	passwordRequest                                                                                                       uint64
	passwordTrigger, passwordScope, passwordDismiss, passwordClose, passwordCancel                                        gfx.ID
	interfaceFontSizeDown, interfaceFontSizeReset, interfaceFontSizeUp                                                    gfx.ID
	chatFontSizeDown, chatFontSizeReset, chatFontSizeUp                                                                   gfx.ID
	interfaceFont                                                                                                         panelInterfaceFontPicker
	voiceMicrophoneLevel, voiceSpeakerLevel                                                                               panelVoiceLevelState
	voiceDevices                                                                                                          panelVoiceDeviceState
	autostart                                                                                                             panelAutostartState
	openProfile                                                                                                           func()
	chooseBackground                                                                                                      func(*gfx.Canvas)
}

type panelAutostartState struct {
	enabled func() (bool, error)
	set     func(bool) error

	known     bool
	available bool
	pending   bool
	on        bool
	err       string
}

func (p *Panels) setAutostartProvider(enabled func() (bool, error), set func(bool) error) {
	p.settingsExtra.autostart.enabled = enabled
	p.settingsExtra.autostart.set = set
	p.settingsExtra.autostart.known = false
	p.settingsExtra.autostart.available = enabled != nil && set != nil
	p.settingsExtra.autostart.pending = false
	p.settingsExtra.autostart.on = false
	p.settingsExtra.autostart.err = ""
}

// loadAutostart performs the operating-system read outside Viva's paint path.
func (p *Panels) loadAutostart() {
	a := &p.settingsExtra.autostart
	a.known, a.pending, a.on, a.err = false, false, false, ""
	a.available = a.enabled != nil && a.set != nil
	if !a.available {
		return
	}
	on, err := a.enabled()
	if err != nil {
		if errors.Is(err, app.ErrAutostartUnsupported) {
			a.available = false
		}
		a.err = i18n.T("无法读取开机自启状态：") + err.Error()
		if p.invalidate != nil {
			p.invalidate()
		}
		return
	}
	a.known, a.on = true, on
	if p.invalidate != nil {
		p.invalidate()
	}
}

func (p *Panels) changeAutostart(canvas *gfx.Canvas, desired bool) {
	a := &p.settingsExtra.autostart
	if !a.known || !a.available || a.pending || a.set == nil {
		return
	}
	previous := a.on
	a.pending, a.on, a.err = true, desired, ""
	canvas.AfterPaint(func() {
		err := a.set(desired)
		a.pending = false
		if err != nil {
			a.on = previous
			a.err = i18n.T("无法修改开机自启设置：") + err.Error()
		}
		if p.invalidate != nil {
			p.invalidate()
		}
	})
}

func (p *Panels) autostartDescription() string {
	a := &p.settingsExtra.autostart
	switch {
	case a.err != "":
		return a.err
	case a.pending:
		return i18n.T("正在更新系统登录项…")
	case !a.available:
		return i18n.T("当前系统或运行环境不支持开机自启")
	case !a.known:
		return i18n.T("正在读取系统登录项…")
	default:
		return i18n.T("登录系统后自动启动 GoIM")
	}
}

func (p *Panels) autostartDiagnosticState() string {
	a := &p.settingsExtra.autostart
	switch {
	case a.err != "":
		return "error"
	case a.pending:
		return "updating"
	case !a.available:
		return "unsupported"
	case !a.known:
		return "unknown"
	case a.on:
		return "enabled"
	default:
		return "disabled"
	}
}

var panelIconGeneral = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(3, 6), gfx.LineTo(7, 6), gfx.MoveTo(11, 6), gfx.LineTo(21, 6), gfx.MoveTo(7, 3), gfx.LineTo(7, 9),
	gfx.MoveTo(3, 12), gfx.LineTo(15, 12), gfx.MoveTo(19, 12), gfx.LineTo(21, 12), gfx.MoveTo(15, 9), gfx.LineTo(15, 15),
	gfx.MoveTo(3, 18), gfx.LineTo(9, 18), gfx.MoveTo(13, 18), gfx.LineTo(21, 18), gfx.MoveTo(9, 15), gfx.LineTo(9, 21),
}}

var panelSettingsLockIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(7, 10), gfx.LineTo(7, 7), gfx.CubicTo(7, 1, 17, 1, 17, 7), gfx.LineTo(17, 10),
	gfx.MoveTo(4, 10), gfx.LineTo(20, 10), gfx.LineTo(20, 21), gfx.LineTo(4, 21), gfx.ClosePath(),
	gfx.MoveTo(12, 14), gfx.LineTo(12, 17),
}}

var panelSettingsBellIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(5, 17), gfx.LineTo(19, 17), gfx.LineTo(17, 14), gfx.LineTo(17, 8), gfx.CubicTo(17, 2, 7, 2, 7, 8),
	gfx.LineTo(7, 14), gfx.LineTo(5, 17), gfx.ClosePath(), gfx.MoveTo(10, 21), gfx.QuadTo(12, 23, 14, 21),
}}

var panelIconAppearance = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(12, 3), gfx.CubicTo(7, 3, 3, 7, 3, 12), gfx.CubicTo(3, 17, 7, 21, 12, 21),
	gfx.CubicTo(13.5, 21, 14.5, 20, 14.5, 18.8), gfx.CubicTo(14.5, 17.7, 15.2, 17, 16.3, 17),
	gfx.LineTo(18, 17), gfx.CubicTo(20, 17, 21, 15.5, 21, 13.5), gfx.CubicTo(21, 7.8, 17, 3, 12, 3), gfx.ClosePath(),
	gfx.MoveTo(8, 10), gfx.LineTo(8.1, 10), gfx.MoveTo(11, 7.5), gfx.LineTo(11.1, 7.5),
	gfx.MoveTo(15.5, 9), gfx.LineTo(15.6, 9), gfx.MoveTo(17, 12.5), gfx.LineTo(17.1, 12.5),
}}

var panelIconChat = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(21, 11.5), gfx.CubicTo(21, 6.8, 17, 3, 12, 3), gfx.CubicTo(7, 3, 3, 6.8, 3, 11.5),
	gfx.CubicTo(3, 13.5, 3.8, 15.3, 5, 16.7), gfx.LineTo(3.5, 21), gfx.LineTo(8.2, 19.3),
	gfx.CubicTo(9.4, 19.7, 10.7, 20, 12, 20), gfx.CubicTo(17, 20, 21, 16.2, 21, 11.5), gfx.ClosePath(),
}}

func (s *panelSettingsExtra) init(tree *gfx.Tree, scope gfx.Scope) {
	s.background = tree.ID(scope, "background-choose")
	s.clearBackground = tree.ID(scope, "background-clear")
	s.notificationPrivacy = tree.ID(scope, "notification-private")
	s.taskbarFlash = tree.ID(scope, "notification-taskbar-flash")
	s.offline = tree.ID(scope, "offline-contacts")
	s.autoDepartmentGroup = tree.ID(scope, "auto-department-group")
	s.discovery = tree.ID(scope, "auto-discovery")
	s.dns.toggleID = tree.ID(scope, "discovery-dns-toggle")
	s.dns.serverID = tree.ID(scope, "discovery-dns-server")
	s.dns.domainID = tree.ID(scope, "discovery-dns-domain")
	s.dns.saveID = tree.ID(scope, "discovery-dns-save")
	s.subnetScan.init(tree, scope)
	s.acceptImages = tree.ID(scope, "auto-accept-images")
	s.profile = tree.ID(scope, "open-profile")
	s.connect = tree.ID(scope, "manual-connect")
	s.connectAddress = tree.ID(scope, "manual-address")
	s.compat[0].init(tree, tree.Sub(scope, tree.Name("neiwangtong")))
	s.compat[1].init(tree, tree.Sub(scope, tree.Name("ipmsg")))
	s.lockStartup = tree.ID(scope, "lock-startup")
	s.lockSystem = tree.ID(scope, "system-unlock")
	s.passwordOld = tree.ID(scope, "password-old")
	s.passwordNew = tree.ID(scope, "password-new")
	s.passwordRepeat = tree.ID(scope, "password-repeat")
	s.passwordSave = tree.ID(scope, "password-save")
	s.passwordTrigger = tree.ID(scope, "password-trigger")
	s.passwordScope = tree.ID(scope, "password-dialog")
	s.passwordDismiss = tree.ID(scope, "password-dismiss")
	s.passwordClose = tree.ID(scope, "password-close")
	s.passwordCancel = tree.ID(scope, "password-cancel")
	s.interfaceFont.init(tree, scope)
	s.interfaceFontSizeDown = tree.ID(scope, "interface-font-size-down")
	s.interfaceFontSizeReset = tree.ID(scope, "interface-font-size-reset")
	s.interfaceFontSizeUp = tree.ID(scope, "interface-font-size-up")
	s.chatFontSizeDown = tree.ID(scope, "chat-font-size-down")
	s.chatFontSizeReset = tree.ID(scope, "chat-font-size-reset")
	s.chatFontSizeUp = tree.ID(scope, "chat-font-size-up")
	s.resetSecrets()
}

func (s *panelSettingsExtra) resetSecrets() {
	s.old, s.password, s.repeat = ui.Field{Secure: true}, ui.Field{Secure: true}, ui.Field{Secure: true}
	s.passwordError = ""
	s.passwordOpen, s.passwordPending, s.passwordRefocus, s.passwordSystem = false, false, false, false
	s.passwordRequest = 0
}

func (s *panelSettingsExtra) isPasswordField(id gfx.ID) bool {
	return !id.IsZero() && (id == s.passwordOld || id == s.passwordNew || id == s.passwordRepeat)
}

func (p *Panels) drawBackgroundSettings(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	s := &p.settingsExtra
	settings := state.Settings
	p.settingsRow(theme, i18n.T("自定义背景"), i18n.T("用于聊天区域，图片仅保存在本机"), func() {
		p.settingsControl(240, func() {
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				if namedButton(s.background, i18n.T("选择图片")).Small().Outline().Clicked() {
					if s.chooseBackground != nil {
						s.chooseBackground(ui.Canvas())
					}
				}
				if settings.Background != "" && namedButton(s.clearBackground, i18n.T("恢复默认")).Small().Ghost().Clicked() {
					submit(domain.Command{Kind: domain.SetSetting, Setting: "background", Value: ""})
				}
			})
		})
	})
	p.settingsRow(theme, i18n.T("背景透明度"), i18n.T("数值越高，聊天背景图越淡。"), func() {
		p.settingsControl(240, func() {
			if !s.transparency.Dragging() && !s.transparencyDirty && (p.pending == nil || p.pending.setting != "background_transparency") {
				s.transparency.Value = float32(settings.BackgroundTransparency)
			}
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				slider := ui.Slider(&s.transparency).Step(1).Grow(1).
					Label(i18n.T("背景透明度")).Disabled(settings.Background == "")
				if slider.Changed() {
					s.transparencyDirty = true
				}
				if s.transparencyDirty && !s.transparency.Dragging() {
					p.submitString(submit, state, "background_transparency", strconv.Itoa(int(s.transparency.Value)))
					s.transparencyDirty = false
				}
				ui.Text(strconv.Itoa(int(s.transparency.Value)) + "%").FontSize(textSize(12)).Muted().Width(40)
			})
		})
	})
}

func (p *Panels) drawProfileCard(theme ui.Theme, state domain.State) {
	s := &p.settingsExtra
	name := strings.TrimSpace(state.Self.Name)
	if name == "" {
		name = i18n.T("本机用户")
	}
	sub := i18n.T("在局域网内展示的昵称、头像与个性签名")
	if dept := strings.TrimSpace(state.Settings.ProfileDetails.Department); dept != "" {
		if sig := strings.TrimSpace(state.Settings.Signature); sig != "" {
			sub = dept + " · " + sig
		} else {
			sub = dept + " · " + i18n.T("在局域网内展示的昵称与头像")
		}
	} else if sig := strings.TrimSpace(state.Settings.Signature); sig != "" {
		sub = sig
	}
	bg := panelTint(theme.Primary, 0.06, panelTint(theme.Muted, 0.55, theme.Background))
	row := ui.Row().FillWidth().PadSides(14, 16, 14, 16).Gap(14).Items(ui.Center).
		Radius(radiusCard).Background(bg).Border(1, theme.Border).Children(func() {
		avatarPath := state.Self.Avatar
		if avatarPath == "" {
			avatarPath = state.Settings.Avatar
		}
		if p.printAvatar != nil {
			online := state.Self.Presence == "" || state.Self.Presence == domain.PresenceOnline
			p.printAvatar(state.Self.ID, name, avatarPath, 44, online)
		} else {
			ui.Stack().Size(44, 44).Radius(gfx.RadiusFull).Background(theme.Primary).
				Items(ui.Center).Justify(ui.Center).Shrink(0).Children(func() {
				initial := "G"
				for _, r := range name {
					initial = strings.ToUpper(string(r))
					break
				}
				ui.Text(initial).FontSize(textSize(17)).Weight(gfx.WeightSemibold).Color(theme.PrimaryForeground)
			})
		}
		ui.Column().Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Text(name).FontSize(textSize(16)).Weight(gfx.WeightSemibold).Ellipsis()
			ui.Text(sub).FontSize(theme.Metrics.FontSizeS).Muted().Ellipsis()
		})
		if namedButton(s.profile, i18n.T("编辑资料")).Small().Outline().Clicked() && s.openProfile != nil {
			s.openProfile()
		}
	})
	p.settingAnchor(i18n.T("编辑资料"), row)
}

func (p *Panels) drawContactListSettings(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	s := &p.settingsExtra
	p.settingsRow(theme, i18n.T("隐藏离线联系人"), i18n.T("联系人列表仅显示自己和在线联系人"), func() {
		p.settingsControl(80, func() {
			hidden := ui.State[bool]("hide-offline")
			*hidden = state.Settings.HideOfflineContacts
			if ui.Switch(hidden, "").Hit(s.offline, i18n.T("隐藏离线联系人")).Changed() {
				p.submitBool(submit, state, "hide_offline_contacts", *hidden)
			}
		})
	})
	p.settingsRow(theme, i18n.T("按部门自动分组"), i18n.T("自动按对方个人资料中的部门字段归类联系人，已手动调整的分组不受影响"), func() {
		p.settingsControl(80, func() {
			enabled := ui.State[bool]("auto-department-group")
			*enabled = !state.Settings.DisableAutoDepartmentGroup
			if ui.Switch(enabled, "").Hit(s.autoDepartmentGroup, i18n.T("按部门自动分组")).Changed() {
				p.submitBool(submit, state, "auto_department_group", *enabled)
			}
		})
	})
}

func (p *Panels) drawDiscoverySettings(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	s := &p.settingsExtra
	p.settingsRow(theme, i18n.T("自动发现联系人"), i18n.T("搜索同一局域网内运行 GoIM 的设备"), func() {
		p.settingsControl(80, func() {
			discovery := ui.State[bool]("auto-discovery")
			*discovery = !state.Settings.DisableAutoDiscovery
			if ui.Switch(discovery, "").Hit(s.discovery, i18n.T("自动发现联系人")).Changed() {
				p.submitBool(submit, state, "disable_auto_discovery", !*discovery)
			}
		})
	})
	p.settingsRow(theme, i18n.T("手动连接"), i18n.T("先选择连接方式，再输入对方设备地址。"), func() {
		p.settingsControl(300, func() {
			submitted := connectionFields(state, panelConnectionFields{
				route:   &s.connectRoute,
				address: &s.address, addressID: s.connectAddress, connectID: s.connect,
			})
			connectionFeedbackText(state)
			if !submitted || state.ConnectionFeedback.Pending {
				return
			}
			address := strings.TrimSpace(s.address.Text())
			if address == "" {
				p.showError(i18n.T("请输入对方 IP 地址"), "")
				return
			}
			if p.toast != nil {
				p.toast(i18n.T("已发起连接"), "", components.ToastInfo)
			}
			submit(domain.Command{Kind: domain.Connect, Address: address, Transport: s.connectRoute.transport()})
		})
	})
}

func (p *Panels) drawSettingsSecurity(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	s := &p.settingsExtra
	settings := state.Settings
	p.settingsCard(theme, i18n.T("应用锁定"), i18n.T("锁定后需要输入密码才能查看会话。消息与文件仍在后台接收。"), func() {
		p.settingsRow(theme, i18n.T("锁定密码"), i18n.T("用于验证 GoIM 的应用锁定。"), func() {
			if namedButton(s.passwordTrigger, lockPasswordAction(settings.HasLockPassword)).Small().Outline().Clicked() {
				s.resetSecrets()
				s.passwordOpen = true
			}
		})
		p.settingsRow(theme, i18n.T("启动时锁定"), i18n.T("下次启动 GoIM 时先验证密码"), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("lock-on-startup")
				*enabled = settings.LockOnStartup
				if ui.Switch(enabled, "").Hit(s.lockStartup, i18n.T("启动时锁定")).Disabled(!settings.HasLockPassword).Changed() {
					p.submitBool(submit, state, "lock_on_startup", *enabled)
				}
			})
		})
		description := systemUnlockDescription(s.systemMethod)
		if !s.systemUnlockAvailable {
			description = "系统验证当前不可用，请使用 GoIM 锁定密码。"
		}
		p.settingsRow(theme, i18n.T("使用系统验证解锁"), i18n.T(description), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("system-unlock")
				*enabled = settings.SystemUnlock
				if ui.Switch(enabled, "").Hit(s.lockSystem, i18n.T("使用系统验证解锁")).Disabled(!settings.HasLockPassword || !s.systemUnlockAvailable && !settings.SystemUnlock).Changed() {
					if *enabled {
						s.resetSecrets()
						s.passwordOpen, s.passwordSystem = true, true
						return
					}
					submit(domain.Command{Kind: domain.SetSystemUnlock})
				}
			})
		})
	})
	panelSectionGap()
	p.settingsCard(theme, i18n.T("诊断与反馈"), "", func() {
		p.settingsRow(theme, i18n.T("诊断与反馈"),
			i18n.T("报告含最近 10 分钟的在线人数、网络事件和 CPU 统计。仅在本机生成，不含聊天内容、联系人姓名、IP 地址、路径或凭据。一键保存到接收目录。"),
			func() {
				ui.Column().Shrink(0).Gap(6).Items(ui.End).Children(func() {
					if namedButton(p.ids.aboutQuickDiagnostics, i18n.T("一键保存诊断报告")).Small().Clicked() {
						p.saveDiagnostics(ui.Canvas(), state, true)
					}
					if namedButton(p.ids.aboutDiagnostics, i18n.T("导出脱敏报告")).Small().Outline().Clicked() {
						p.exportDiagnostics(ui.Canvas(), state)
					}
					if namedButton(p.ids.aboutCopyDiagnostics, i18n.T("复制脱敏报告")).Small().Outline().Clicked() {
						p.copyDiagnostics(ui.Canvas(), state)
					}
				})
			})
	})
	panelSectionGap()
	p.settingsDangerCard(theme, i18n.T("危险操作"), "", func() {
		p.settingsRow(theme, i18n.T("清除所有用户数据"),
			i18n.T("清除本机身份、联系人、聊天记录、密码、设置及应用缓存，不删除已下载或分享的原始文件。清除后需重新启动 GoIM。"), func() {
				if namedButton(p.ids.aboutResetData, i18n.T("清除用户数据…")).Small().DangerOutline().Disabled(state.DataResetPending).Clicked() {
					p.resetDataOpen = true
				}
			})
	})
}

func lockPasswordAction(hasPassword bool) string {
	if hasPassword {
		return i18n.T("修改密码")
	}
	return i18n.T("设置密码")
}

func (p *Panels) drawPasswordDialog(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	s := &p.settingsExtra
	if !s.passwordOpen {
		return
	}
	hasPassword := state.Settings.HasLockPassword
	focus := s.passwordNew
	if hasPassword {
		focus = s.passwordOld
	}
	title, saveLabel := lockPasswordAction(hasPassword), i18n.T("保存密码")
	if s.passwordSystem {
		title, saveLabel = i18n.T("启用系统验证解锁"), i18n.T("确认开启")
	}
	dialog := p.dialog(ui.DialogSpec{
		Title: title, Width: 420,
		Scope: s.passwordScope, DismissID: s.passwordDismiss, CloseID: s.passwordClose,
		InitialFocusID: focus, NoClose: s.passwordPending,
	})
	if s.passwordRefocus {
		ui.
			Canvas().RequestFocus(focus)
		s.passwordRefocus = false
	}
	var save, cancel bool
	dialog.Body(func() {
		ui.Column().FillWidth().Gap(10).Children(func() {
			field := func(id gfx.ID, editor *ui.Field, label, hint string) ui.Box {
				var result ui.Box
				ui.Column().FillWidth().Gap(4).Children(func() {
					ui.Text(i18n.T(label)).FontSize(textSize(13))
					result = ui.TextField(editor, i18n.T(label), i18n.T(hint), ui.WithID(id)).FillWidth().Disabled(s.passwordPending)
				})
				return result
			}
			if hasPassword {
				submitted := field(s.passwordOld, &s.old, "当前密码", "输入当前密码").Submitted()
				if s.passwordSystem {
					save = submitted
				}
			}
			if !s.passwordSystem {
				field(s.passwordNew, &s.password, "新密码", "至少 6 个字符")
				save = field(s.passwordRepeat, &s.repeat, "确认新密码", "再输入一次新密码").Submitted()
			}
			if s.passwordSystem {
				ui.Paragraph(i18n.T("输入当前锁定密码以确认开启。"), 2).Muted().FontSize(textSize(12))
			}
			if s.passwordError != "" {
				ui.Paragraph(s.passwordError, 2).Color(theme.Danger).FontSize(textSize(12))
			}
		})
	})
	dialog.Footer(func() {
		cancel = dialogActionButton(s.passwordCancel, i18n.T("取消")).Outline().Disabled(s.passwordPending).Clicked()
		save = dialogActionButton(s.passwordSave, saveLabel).Disabled(s.passwordPending).Clicked() || save
	})
	if s.passwordPending {
		return
	}
	if cancel || dialog.Dismissed() {
		s.resetSecrets()
		ui.
			Canvas().RequestFocus(s.passwordTrigger)
		return
	}
	if save {
		if s.passwordSystem {
			if s.old.Text() == "" {
				s.passwordError = i18n.T("请输入当前密码")
				return
			}
			s.passwordRequest = nextLockRequest()
			s.passwordPending = true
			submit(domain.Command{Kind: domain.SetSystemUnlock, Password: s.old.Text(), Bool: true, Request: s.passwordRequest})
			return
		}
		password := s.password.Text()
		s.passwordError = validatePasswordPair(password, s.repeat.Text())
		if s.passwordError == "" {
			s.passwordRequest = nextLockRequest()
			s.passwordPending = true
			submit(domain.Command{Kind: domain.SetLockPassword, Password: s.old.Text(), Text: password, Request: s.passwordRequest})
		}
	}
}

func (s *panelSettingsExtra) observePassword(state domain.State) {
	if state.Locked {
		s.resetSecrets()
		return
	}
	result := state.LockResult
	if !s.passwordPending || result.Request != s.passwordRequest {
		return
	}
	if result.Error == "" {
		if s.passwordSystem && !state.Settings.SystemUnlock {
			return
		}
		s.resetSecrets()
		return
	}
	s.passwordPending, s.passwordRefocus = false, true
	s.passwordError = i18n.T(result.Error)
	s.old.SetText("")
}

func (p *Panels) drawAutoAcceptImages(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	settings := state.Settings
	p.settingsRow(theme, i18n.T("自动接收聊天图片"), i18n.T("接收后可直接在聊天中预览"), func() {
		p.settingsControl(80, func() {
			enabled := ui.State[bool]("accept-images")
			*enabled = settings.AutoAcceptImages || settings.AutoAccept
			if ui.Switch(enabled, "").Hit(p.settingsExtra.acceptImages, i18n.T("自动接收聊天图片")).Disabled(settings.AutoAccept).Changed() {
				p.submitBool(submit, state, "auto_accept_images", *enabled)
			}
		})
	})
}
