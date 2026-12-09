package desktop

import (
	"errors"
	"fmt"
	"github.com/vivaui/viva/gfx"
	"os"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

var (
	panelThemes            = [...]string{"light", "dark"}
	panelLanguages         = [...]string{i18n.Chinese, i18n.English}
	panelSendKeys          = [...]string{"Enter", "Ctrl+Enter"}
	panelDuplicatePolicies = [...]string{"rename", "ask"}
)

func panelThemeLabel(theme string) string {
	if theme == "dark" {
		return i18n.T("暗黑")
	}
	return i18n.T("明亮")
}

func panelLanguageLabel(language string) string {
	if language == i18n.English {
		return "English"
	}
	return "简体中文"
}

func panelSendKeyLabel(key string) string {
	if key == "Ctrl+Enter" {
		return i18n.T("Ctrl+Enter 发送")
	}
	return i18n.T("Enter 发送")
}

func panelDuplicateLabel(policy string) string {
	if policy == "ask" {
		return i18n.T("每次询问")
	}
	return i18n.T("自动重命名")
}

const (
	panelSettingsContentMax = float32(760)
	panelSettingsNarrowAt   = float32(620)
	panelSettingsControlH   = float32(38)
)

func (p *Panels) drawSettings(f ui.C, theme ui.Theme, sidebar ui.Color, state domain.State, submit func(domain.Command)) ui.Box {
	available := f.Bounds().Width - panelSettingsWidth - 1 - 32 - 32
	p.settingsWidth = min(max(available, 0), panelSettingsContentMax)
	p.settingsNarrow = p.settingsWidth > 0 && p.settingsWidth < panelSettingsNarrowAt
	contentTheme := theme.WithControlHeight(panelSettingsControlH)
	var scroll ui.Box
	ui.Row(f).Fill().Children(func() {
		p.drawSettingsCategories(f, theme, sidebar, state)
		ui.Divider(f).FillHeight()
		ui.Column(f).Grow(1).FillHeight().PadSides(24, 32, 10, 32).
			Items(ui.Center).Children(func() {
			ui.Column(f).FillWidth().MaxWidth(panelSettingsContentMax).FillHeight().Gap(14).Children(func() {
				if p.search.query != "" {
					p.drawSettingResults(f, state)
					return
				}
				p.drawSettingsHeader(f, contentTheme)
				p.panelFeedback(f, contentTheme, state, submit, p.ids.settingsDismissLocal, p.ids.settingsClearError)
				scroll = ui.Scroll(f.KeyInt(int(p.settingsTab)))
				if !p.scrollTabSet || p.scrollTab != p.settingsTab {
					scroll.ScrollState().ScrollTo(p.settingsScroll[p.settingsTab])
					p.scrollTab, p.scrollTabSet = p.settingsTab, true
				}
				scroll.Grow(1).FillWidth().Scrollbars().Children(func() {
					ui.Column(f).FillWidth().PadSides(0, 8, 22, 0).Children(func() {
						switch p.settingsTab {
						case panelSettingsGeneral:
							p.drawSettingsGeneral(f, contentTheme, state, submit)
						case panelSettingsShortcuts:
							p.drawSettingsShortcuts(f, contentTheme, state, submit)
						case panelSettingsAbout:
							p.drawSettingsAbout(f, theme, state, submit)
						case panelSettingsProfile:
							p.drawSettingsProfile(f, contentTheme, state, submit)
						case panelSettingsNotifications:
							p.drawSettingsNotifications(f, contentTheme, state, submit)
						case panelSettingsVoice:
							p.drawSettingsVoice(f, contentTheme, state, submit)
						case panelSettingsNetwork:
							p.drawSettingsNetwork(f, contentTheme, state, submit)
						case panelSettingsTransfers:
							p.drawSettingsTransfers(f, contentTheme, state, submit)
						case panelSettingsShares:
							p.drawSettingsShares(f, contentTheme, state, submit)
						case panelSettingsSecurity:
							p.drawSettingsSecurity(f, contentTheme, state, submit)
						}
					})
				})
				panelScrollFooter(f, contentTheme, "", p.settingsFooterText())
			})
		})
	})
	if p.settingsTab == panelSettingsSecurity {
		p.drawPasswordDialog(f, contentTheme, state, submit)
	}
	p.drawInterfaceFontPicker(f, contentTheme, state, submit)
	p.drawResetDataDialog(f, state, submit)
	return scroll
}

func (p *Panels) settingsRow(f ui.C, theme ui.Theme, title, description string, control func()) {
	labels := func() {
		ui.Column(f).Gap(3).Children(func() {
			ui.Text(f, title).FontSize(theme.Metrics.FontSizeM + 1).Weight(gfx.WeightMedium)
			if description != "" {
				ui.Paragraph(f, description, 3).Muted().FontSize(theme.Metrics.FontSizeS)
			}
		})
	}
	var row ui.Box
	if p.settingsNarrow {
		row = ui.Column(f).FillWidth().Gap(9).PadY(13).Children(func() {
			ui.Column(f).FillWidth().Children(labels)
			if control != nil {
				ui.Row(f).FillWidth().Justify(ui.End).Children(control)
			}
		})
	} else {
		row = ui.Row(f).FillWidth().Gap(24).PadY(13).Items(ui.Center).Children(func() {
			ui.Column(f).Grow(1).Children(labels)
			if control != nil {
				control()
			}
		})
	}
	p.settingAnchor(title, row)
	ui.Divider(f).FillWidth()
}

func (p *Panels) settingsControl(f ui.C, width float32, body func()) {
	if p.settingsWidth > 0 {
		width = min(width, p.settingsWidth)
	}
	ui.Column(f).Width(width).Shrink(0).Items(ui.End).Justify(ui.Center).Children(body)
}

func (p *Panels) drawSettingsCategories(f ui.C, theme ui.Theme, sidebar ui.Color, state domain.State) {
	ui.Column(f).Width(panelSettingsWidth).FillHeight().Background(sidebar).PadSides(22, 20, 14, 20).Gap(3).Children(func() {
		ui.Text(f, i18n.T("设置")).FontSize(textSize(f, 26)).Weight(gfx.WeightSemibold)
		field := ui.TextField(f, &p.search.field, i18n.T("搜索设置"), i18n.T("搜索设置"), ui.WithID(p.ids.settingsSearch)).FillWidth().Height(34).Icon(Search)
		p.search.update(state)
		if field.Submitted() && len(p.search.results) > 0 && p.search.query != "" {
			p.openSettingResult(f, p.search.results[0], state)
		}
		ui.Scroll(f.Part("settings-sections")).FillWidth().Grow(1).Scrollbars().Gap(3).Children(func() {
			for _, tab := range panelSettingsOrder {
				label := i18n.T(panelSettingsLabels[tab])
				id := p.ids.settingsCategories.At(int(tab))
				active := p.search.query == "" && p.settingsTab == tab
				icon := panelIconGeneral
				switch tab {
				case panelSettingsProfile:
					icon = Users
				case panelSettingsNotifications:
					icon = panelSettingsBellIcon
				case panelSettingsVoice:
					icon = Phone
				case panelSettingsNetwork:
					icon = Wifi
				case panelSettingsTransfers:
					icon = ArrowRightLeft
				case panelSettingsShares:
					icon = FolderOutput
				case panelSettingsShortcuts:
					icon = panelIconKeyboard
				case panelSettingsAbout:
					icon = panelIconInfo
				case panelSettingsSecurity:
					icon = panelSettingsLockIcon
				}
				foreground := theme.Foreground
				if active {
					foreground = panelAccentText(theme)
				}
				row := ui.Row(f).FillWidth().Height(44).PadX(12).Gap(12).Radius(theme.Metrics.RadiusControl).
					Items(ui.Center).HitWith(id, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: active})
				if active {
					row = row.Background(panelAccentSurface(theme)).
						Hover(ui.Look{}.Background(theme.Background.Mix(panelAccentText(theme), 0.12)))
				} else {
					row = row.Hover(ui.Look{}.Background(theme.Hover))
				}
				if f.Canvas().FocusVisible() == id {
					row = row.Stroke(1.5, theme.Ring)
				}
				if row.Children(func() {
					ui.Icon(f, icon).Size(18, 18).Color(foreground)
					ui.Text(f, label).FontSize(textSize(f, 15)).Weight(gfx.WeightMedium).Color(foreground)
				}).Clicked() {
					p.selectSettingsTab(f, tab)
				}
			}
		})
	})
}

func (p *Panels) drawSettingsHeader(f ui.C, theme ui.Theme) {
	title, description := i18n.T(panelSettingsLabels[p.settingsTab]), i18n.T("管理外观、消息发送与窗口行为")
	switch p.settingsTab {
	case panelSettingsShortcuts:
		title, description = i18n.T("快捷键"), i18n.T("设置组合键，并检查应用内和系统快捷键冲突")
	case panelSettingsAbout:
		title, description = i18n.T("关于"), i18n.T("版本、构建信息与开源许可")
	case panelSettingsProfile:
		description = i18n.T("在局域网内展示的昵称与头像")
	case panelSettingsNotifications:
		description = i18n.T("设置消息提醒、声音和预览")
	case panelSettingsNetwork:
		description = i18n.T("局域网发现、网卡和手动连接")
	case panelSettingsVoice:
		description = i18n.T("选择语音通话使用的麦克风和扬声器")
	case panelSettingsTransfers:
		description = i18n.T("设置接收方式和文件保存位置")
	case panelSettingsShares:
		description = i18n.T("管理共享下载统计")
	case panelSettingsSecurity:
		description = i18n.T("设置锁定密码与启动保护")
	}
	panelPageHeader(f, theme, title, description, func() {
		if p.saveFailed {
			ui.Text(f, i18n.T("保存失败")).FontSize(theme.Metrics.FontSizeS + 1).Color(theme.Danger)
		}
	})
}

func (p *Panels) settingsFooterText() string {
	switch p.settingsTab {
	case panelSettingsNetwork:
		return i18n.T("互通设置修改后请点击保存")
	case panelSettingsShortcuts:
		return i18n.T("录制后点击保存")
	case panelSettingsAbout:
		return i18n.T("此页面可离线查看")
	default:
		return i18n.T("修改后自动保存")
	}
}

func (p *Panels) drawSettingsGeneral(f ui.C, theme ui.Theme, state domain.State, submit func(domain.Command)) {
	settings := state.Settings
	panelSection(f, i18n.T("外观"), "", func() {
		p.settingsRow(f, theme, i18n.T("主题"), i18n.T("切换明暗时保留当前配色"), func() {
			p.settingsControl(f, 260, func() {
				theme := settings.Theme
				if ui.Choice(f.Part("theme"), &theme, panelThemes[:], panelThemeLabel).FillWidth().Changed() {
					p.submitString(submit, state, "theme", theme)
				}
			})
		})
		p.settingsRow(f, theme, i18n.T("主题配色"), "", func() {
			p.settingsControl(f, 260, func() {
				scheme := settings.ColorScheme
				if scheme == "" {
					scheme = "classic"
				}
				options := domain.ColorSchemes()
				if ui.Select(f.Part("color-scheme"), &scheme, options[:], schemeLabel).FillWidth().Label(i18n.T("主题配色")).Changed() {
					p.submitString(submit, state, "color_scheme", scheme)
				}
			})
		})
	})
	p.settingsRow(f, theme, i18n.T("显示 GitHub 图标"), i18n.T("在主窗口顶栏显示 GoIM 项目主页入口"), func() {
		p.settingsControl(f, 84, func() {
			visible := ui.State[bool](f, "show-title-github")
			*visible = !settings.HideTitleGitHub
			if ui.Switch(f, visible, "").Hit(p.ids.settingsShowGitHub, i18n.T("显示 GitHub 图标")).Changed() {
				p.submitBool(submit, state, "show_title_github", *visible)
			}
		})
	})
	p.settingsRow(f, theme, i18n.T("界面语言"), i18n.T("立即切换 GoIM 的界面语言"), func() {
		p.settingsControl(f, 260, func() {
			language := i18n.Normalize(settings.Language)
			if ui.Choice(f.Part("language"), &language, panelLanguages[:], panelLanguageLabel).FillWidth().Changed() {
				p.submitString(submit, state, "language", language)
			}
		})
	})
	p.settingsRow(f, theme, i18n.T("界面字号"), i18n.T("调整 GoIM 全窗口文字大小"), func() {
		p.settingsControl(f, 190, func() {
			size := domain.NormalizeInterfaceFontSize(settings.InterfaceFontSize)
			ui.Row(f).Gap(6).Items(ui.Center).Children(func() {
				if namedButton(f, p.settingsExtra.interfaceFontSizeDown, "−").Small().Outline().
					Disabled(size <= domain.InterfaceFontSizeMinimum).Clicked() {
					p.submitString(submit, state, "interface_font_size", strconv.Itoa(size-1))
				}
				if namedButton(f, p.settingsExtra.interfaceFontSizeReset, strconv.Itoa(size)+" pt").Small().Outline().Clicked() {
					p.submitString(submit, state, "interface_font_size", strconv.Itoa(domain.InterfaceFontSizeDefault))
				}
				if namedButton(f, p.settingsExtra.interfaceFontSizeUp, "+").Small().Outline().
					Disabled(size >= domain.InterfaceFontSizeMaximum).Clicked() {
					p.submitString(submit, state, "interface_font_size", strconv.Itoa(size+1))
				}
			})
		})
	})
	p.settingsRow(f, theme, i18n.T("界面字体"), p.interfaceFontDescription(settings), func() {
		if namedButton(f, p.settingsExtra.interfaceFont.trigger, i18n.T("选择字体")).Small().Outline().Clicked() {
			p.openInterfaceFontPicker()
		}
	})
	p.drawBackgroundSettings(f, theme, state, submit)
	panelSectionGap(f)
	panelSection(f, i18n.T("发送"), "", func() {
		p.settingsRow(f, theme, i18n.T("点击截图按钮时保留当前窗口"), i18n.T("关闭后，截图按钮与快捷键会临时隐藏 GoIM 窗口。下拉菜单可选择相反操作。"), func() {
			p.settingsControl(f, 80, func() {
				enabled := ui.State[bool](f, "keep-window-on-screenshot")
				*enabled = settings.KeepWindowOnScreenshot
				if ui.Switch(f, enabled, "").Hit(p.ids.settingsScreenshot, i18n.T("点击截图按钮时保留当前窗口")).Changed() {
					p.submitBool(submit, state, "keep_window_on_screenshot", *enabled)
				}
			})
		})
		p.settingsRow(f, theme, i18n.T("发送消息"), i18n.T("Shift+Enter 始终换行"), func() {
			p.settingsControl(f, 250, func() {
				key := settings.SendKey
				if ui.Choice(f.Part("send-key"), &key, panelSendKeys[:], panelSendKeyLabel).FillWidth().Changed() {
					p.submitString(submit, state, "send_key", key)
				}
			})
		})
	})
	panelSectionGap(f)
	panelSection(f, i18n.T("启动与关闭"), "", func() {
		p.settingsRow(f, theme, i18n.T("开机自启"), p.autostartDescription(), func() {
			p.settingsControl(f, 80, func() {
				a := &p.settingsExtra.autostart
				enabled := ui.State[bool](f, "launch-at-login")
				*enabled = a.on
				if ui.Switch(f, enabled, "").Hit(p.ids.settingsLaunchAtLogin, i18n.T("开机自启")).
					Disabled(!a.known || !a.available || a.pending).Changed() {
					p.changeAutostart(f.Canvas(), *enabled)
				}
			})
		})
		description := i18n.T("关闭主窗口时退出应用")
		if settings.CloseToTray {
			description = i18n.T("关闭主窗口后继续在托盘接收消息")
		}
		p.settingsRow(f, theme, i18n.T("关闭主窗口"), description, func() {
			p.settingsControl(f, 80, func() {
				enabled := ui.State[bool](f, "close-to-tray")
				*enabled = settings.CloseToTray
				if ui.Switch(f, enabled, "").Hit(p.ids.settingsCloseToTray, i18n.T("关闭主窗口时最小化到托盘")).Changed() {
					p.submitBool(submit, state, "close_to_tray", *enabled)
				}
			})
		})
		hwLabel := i18n.T("硬件加速")
		p.settingsRow(f, theme, hwLabel, hardwareAccelerationDescription(settings.DisableHardwareAcceleration), func() {
			p.settingsControl(f, 80, func() {
				enabled := ui.State[bool](f, "hardware-acceleration")
				*enabled = !settings.DisableHardwareAcceleration
				if ui.Switch(f, enabled, "").Hit(ui.ID(f.Part("hardware-acceleration")), hwLabel).Changed() {
					p.submitBool(submit, state, "hardware_acceleration", *enabled)
				}
			})
		})
	})
}

func hardwareAccelerationDescription(disabled bool) string {
	softwareActive := os.Getenv("VIVA_SOFTWARE_RENDERING") == "1"
	switch {
	case !disabled && softwareActive:
		return i18n.T("当前本次以软件渲染运行；关闭后下次直接启动也将保持软件渲染")
	case disabled && !softwareActive:
		return i18n.T("已关闭，重启 GoIM 后切换为软件渲染（兼容模式）")
	case disabled && softwareActive:
		return i18n.T("当前以软件渲染（兼容模式）运行；开启并重启后恢复硬件加速")
	default:
		return i18n.T("使用显卡加速界面绘制；如遇启动卡死或花屏，关闭并重启后改用软件渲染")
	}
}

func (p *Panels) drawSettingsNotifications(f ui.C, theme ui.Theme, state domain.State, submit func(domain.Command)) {
	settings := state.Settings
	panelSection(f, i18n.T("消息通知"), "", func() {
		p.settingsRow(f, theme, i18n.T("桌面通知"), i18n.T("收到新消息时提醒"), func() {
			p.settingsControl(f, 80, func() {
				enabled := ui.State[bool](f, "desktop-notifications")
				*enabled = settings.DesktopNotifications
				if ui.Switch(f, enabled, "").Hit(p.ids.settingsNotification, i18n.T("桌面通知")).Changed() {
					p.submitBool(submit, state, "desktop_notifications", *enabled)
				}
			})
		})
		p.settingsRow(f, theme, i18n.T("提示音"), i18n.T("消息免打扰的会话不播放提示音"), func() {
			p.settingsControl(f, 80, func() {
				enabled := ui.State[bool](f, "sound")
				*enabled = settings.Sound
				if ui.Switch(f, enabled, "").Hit(p.ids.settingsSound, i18n.T("提示音")).Changed() {
					p.submitBool(submit, state, "sound", *enabled)
				}
			})
		})
		if taskbarFlashSupported() {
			p.settingsRow(f, theme, i18n.T("任务栏闪动"), i18n.T("收到新消息时闪动任务栏图标"), func() {
				p.settingsControl(f, 80, func() {
					enabled := ui.State[bool](f, "taskbar-flash")
					*enabled = !settings.DisableTaskbarFlash
					if ui.Switch(f, enabled, "").Hit(p.settingsExtra.taskbarFlash, i18n.T("任务栏闪动")).Changed() {
						p.submitBool(submit, state, "disable_taskbar_flash", !*enabled)
					}
				})
			})
		}
		p.settingsRow(f, theme, i18n.T("打开消息预览"), i18n.T("在通知和托盘中显示发件人与消息内容"), func() {
			p.settingsControl(f, 80, func() {
				enabled := ui.State[bool](f, "notification-preview")
				*enabled = !settings.HideNotificationText
				if ui.Switch(f, enabled, "").Hit(p.settingsExtra.notificationPrivacy, i18n.T("打开消息预览")).Changed() {
					p.submitBool(submit, state, "hide_notification_text", !*enabled)
				}
			})
		})
	})
}

func (p *Panels) drawSettingsTransfers(f ui.C, theme ui.Theme, state domain.State, submit func(domain.Command)) {
	settings := state.Settings
	panelSection(f, i18n.T("文件传输"), "", func() {
		description := i18n.T("仅影响之后接收的文件；正在进行的传输继续使用原目录")
		p.settingsRow(f, theme, i18n.T("默认保存位置"), description, func() {
			p.settingsControl(f, 420, func() {
				path := settings.DownloadDir
				ui.Row(f).FillWidth().Gap(8).Children(func() {
					display := path
					if strings.TrimSpace(display) == "" {
						display = i18n.T("尚未选择保存位置")
					}
					ui.Row(f).Grow(1).Height(theme.Metrics.ControlHeight).PadX(10).
						Background(theme.Muted).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).
						Clip().Items(ui.Center).Children(func() {
						ui.Text(f, display).FontSize(theme.Metrics.FontSizeS + 1).PadX(4).Grow(1).Ellipsis()
					})
					if namedButton(f, p.ids.settingsChooseDir, i18n.T("更改…")).Small().Outline().Clicked() {
						p.chooseDownloadDirectory(f.Canvas(), submit, state)
					}
				})
				open := namedButton(f, p.ids.settingsOpenDir, i18n.T("打开文件夹")).Small().Link().
					Disabled(strings.TrimSpace(path) == "")
				if open.Clicked() {
					panelOpenLocal(f.Canvas(), p, path, true)
				}
			})
		})
		p.settingsRow(f, theme, i18n.T("同名文件"), i18n.T("不覆盖已有文件"), func() {
			p.settingsControl(f, 250, func() {
				policy := settings.DuplicatePolicy
				if ui.Select(f.Part("duplicate-policy"), &policy, panelDuplicatePolicies[:], panelDuplicateLabel).
					FillWidth().Label(i18n.T("同名文件")).Changed() {
					p.submitString(submit, state, "duplicate_policy", policy)
				}
			})
		})
		p.settingsRow(f, theme, i18n.T("允许接收方重复下载"), i18n.T("仅限 GoIM 聊天文件。停止提供下载、撤回消息或源文件失效后不可再下载。"), func() {
			enabled := ui.State[bool](f, "allow-file-redownload")
			*enabled = !settings.DisableFileRedownload
			if ui.Switch(f.Part("allow-file-redownload"), enabled, i18n.T("允许接收方重复下载")).Changed() {
				p.submitBool(submit, state, "allow_file_redownload", *enabled)
			}
		})
		p.settingsRow(f, theme, i18n.T("网页上传需要确认"), i18n.T("在传入列表逐个确认。临时关闭 10 分钟后自动恢复。"), func() {
			enabled := ui.State[bool](f, "web-upload-approval")
			*enabled = state.DeviceShare.AutoAcceptUntil.IsZero()
			if ui.Switch(f.Part("web-upload-approval"), enabled, i18n.T("网页上传需要确认")).Disabled(state.DeviceShare.URL == "").Changed() {
				submit(domain.Command{Kind: domain.SetWebUploadApproval, Bool: *enabled})
			}
		})
		p.settingsRow(f, theme, i18n.T("自动接收聊天视频"), i18n.T("小于 500 MiB 的视频自动保存，较大的视频需手动接收"), func() {
			enabled := ui.State[bool](f, "auto-receive-videos")
			*enabled = !settings.ManualVideoReceive
			if ui.Switch(f.Part("auto-receive-videos"), enabled, i18n.T("自动接收聊天视频")).Changed() {
				p.submitBool(submit, state, "auto_receive_videos", *enabled)
			}
		})
	})
}

func (p *Panels) drawSettingsShares(f ui.C, theme ui.Theme, state domain.State, submit func(domain.Command)) {
	panelSection(f, i18n.T("下载统计"), "", func() {
		label := i18n.T("统计共享文件下载次数")
		description := i18n.T("开启后，在「我的分享」显示已完成的下载次数。关闭时暂停计数，保留已有记录。")
		p.settingsRow(f, theme, label, description, func() {
			p.settingsControl(f, 80, func() {
				enabled := ui.State[bool](f, "share-download-stats")
				*enabled = state.Settings.ShareDownloadStats
				if ui.Switch(f, enabled, "").Hit(ui.ID(f.Part("share-download-stats")), label).Changed() {
					p.submitBool(submit, state, "share_download_stats", *enabled)
				}
			})
		})
	})
}

func (p *Panels) drawSettingsNetwork(f ui.C, theme ui.Theme, state domain.State, submit func(domain.Command)) {
	settings := state.Settings
	panelSection(f, i18n.T("局域网"), "", func() {
		description := i18n.T("进行中的传输不会因网络切换而中断")
		if settings.PendingNetwork != "" {
			description = i18n.T("传输结束后将切换至 ") + p.networkName(settings.PendingNetwork)
		}
		if p.networkReadError != "" {
			description += i18n.T("；无法读取网络接口：") + p.networkReadError
		}
		options, selected := p.networkChoicesFor(settings.Network)
		p.settingsRow(f, theme, i18n.T("使用的网络"), description, func() {
			p.settingsControl(f, 280, func() {
				if ui.Select(f.Part("network"), &selected, options, panelNetworkOption.title).
					FillWidth().Label(i18n.T("使用的网络")).Changed() {
					p.chooseNetwork(submit, state, selected.value, selected.label)
				}
				if namedButton(f, p.ids.settingsRefreshNet, i18n.T("刷新网络适配器")).Small().Ghost().Clicked() {
					p.networkChange = panelNetworkChange{}
					f.After(p.refreshNetworks)
				}
			})
		})
		if p.networkChange.value != "" {
			p.drawNetworkChangeConfirmation(f, theme, submit, state)
		}
		p.drawDiscoverySettings(f, theme, state, submit)
	})
	p.drawFirewall(f, theme, state, submit)
	p.drawCompatibility(f, theme, state, submit)
	ui.Collapsible(f, &p.settingsExtra.dns.advanced, i18n.T("高级网络设置"), func() {
		p.drawDNSDiscovery(f, theme, state, submit)
	})
}

func (p *Panels) drawNetworkChangeConfirmation(f ui.C, theme ui.Theme, submit func(domain.Command), state domain.State) {
	change := p.networkChange
	text := fmt.Sprintf(
		i18n.T("有 %d 个传输正在进行。切换到“%s”将等待这些传输结束后生效；首期不中断当前任务，如需立即切换请先取消相关传输。"),
		change.active, change.label,
	)
	if p.settingsNarrow {
		ui.Column(f).FillWidth().PadSides(10, 12, 10, 12).Gap(10).
			Background(panelTint(theme.Primary, 0.06, theme.Background)).
			Border(1, panelTint(theme.Primary, 0.20, theme.Background)).Radius(8).Children(func() {
			ui.Paragraph(f, text, 6).FontSize(theme.Metrics.FontSizeS + 1).
				Width(max(p.settingsWidth-24, 160))
			ui.Row(f).FillWidth().Gap(8).Justify(ui.End).Children(func() {
				if namedButton(f, p.ids.networkCancel, i18n.T("取消更改")).Small().Ghost().Clicked() {
					p.networkChange = panelNetworkChange{}
				}
				if namedButton(f, p.ids.networkDefer, i18n.T("传输结束后切换")).Small().Clicked() {
					value := change.value
					p.networkChange = panelNetworkChange{}
					p.submitString(submit, state, "network", value)
				}
			})
		})
		return
	}
	ui.Row(f).FillWidth().PadSides(10, 12, 10, 12).Gap(12).Items(ui.Center).
		Background(panelTint(theme.Primary, 0.06, theme.Background)).
		Border(1, panelTint(theme.Primary, 0.20, theme.Background)).Radius(8).Children(func() {
		ui.Paragraph(f, text, 3).FontSize(theme.Metrics.FontSizeS + 1).Grow(1)
		if namedButton(f, p.ids.networkCancel, i18n.T("取消更改")).Small().Ghost().Clicked() {
			p.networkChange = panelNetworkChange{}
		}
		if namedButton(f, p.ids.networkDefer, i18n.T("传输结束后切换")).Small().Clicked() {
			value := change.value
			p.networkChange = panelNetworkChange{}
			p.submitString(submit, state, "network", value)
		}
	})
}

func (p *Panels) drawSettingsShortcuts(f ui.C, theme ui.Theme, state domain.State, submit func(domain.Command)) {
	ui.Row(f).FillWidth().PadY(8).Items(ui.Center).Gap(12).Children(func() {
		ui.Text(f, i18n.T("应用内快捷键会在当前窗口生效；全局快捷键只有注册成功后才会生效。")).Muted().
			FontSize(theme.Metrics.FontSizeS).Grow(1)
		if namedButton(f, p.ids.shortcutReset, i18n.T("恢复默认")).Small().Outline().Clicked() {
			p.cancelShortcutEdit()
			p.resetShortcuts = true
		}
	})
	if p.resetShortcuts {
		panelKeyboardConfirm(f, theme, i18n.T("恢复默认只会重置快捷键，不影响其他设置。"),
			p.ids.shortcutCancelReset, p.ids.shortcutConfirmReset,
			func() { p.resetShortcuts = false },
			func() {
				p.submitResetShortcuts(submit, state)
				p.resetShortcuts = false
				p.cancelShortcutEdit()
			})
	}
	ui.Divider(f).FillWidth()
	groups := [...]struct {
		title, description, scope string
	}{
		{title: "应用内", description: "仅在 GoIM 获得焦点时生效", scope: "应用内"},
		{title: "全局", description: "在系统中全局注册，可显示或隐藏 GoIM", scope: "全局"},
		{title: "其他", description: "由现有用户设置保留", scope: ""},
	}
	inGroup := func(shortcut domain.Shortcut, group int) bool {
		if group < len(groups)-1 {
			return shortcut.Scope == groups[group].scope
		}
		return shortcut.Scope != groups[0].scope && shortcut.Scope != groups[1].scope
	}
	for groupIndex, group := range groups {
		count := 0
		for _, shortcut := range state.Settings.Shortcuts {
			if inGroup(shortcut, groupIndex) {
				count++
			}
		}
		if count == 0 {
			continue
		}
		ui.Column(f).FillWidth().PadY(10).Gap(2).Children(func() {
			ui.Text(f, i18n.T(group.title)).FontSize(theme.Metrics.FontSizeM + 1).Weight(gfx.WeightSemibold)
			ui.Text(f, i18n.T(group.description)).Muted().FontSize(theme.Metrics.FontSizeS)
		})
		if !p.settingsNarrow {
			ui.Row(f).FillWidth().PadY(6).Gap(12).Items(ui.Center).Children(func() {
				ui.Text(f, i18n.T("操作")).Muted().FontSize(theme.Metrics.FontSizeS).Grow(1)
				ui.Text(f, i18n.T("点击键帽录制")).Muted().FontSize(theme.Metrics.FontSizeS).Width(220)
			})
		}
		for index, shortcut := range state.Settings.Shortcuts {
			if !inGroup(shortcut, groupIndex) {
				continue
			}
			row := ui.Column(f).FillWidth().PadY(11).Gap(7).Children(func() {
				if p.settingsNarrow {
					ui.Column(f).FillWidth().Gap(2).Children(func() {
						ui.Text(f, i18n.T(shortcut.Action)).FontSize(theme.Metrics.FontSizeM).Weight(gfx.WeightMedium)
						ui.Text(f, i18n.T("点击键帽录制组合键")).Muted().FontSize(theme.Metrics.FontSizeS)
					})
					ui.Row(f).FillWidth().Justify(ui.End).Children(func() {
						if panelShortcutKeycap(f, p.ids.shortcutRecord.At(index), shortcut.Keys, min(240, p.settingsWidth)) {
							p.beginShortcutEdit(index)
						}
					})
				} else {
					ui.Row(f).FillWidth().Gap(12).Items(ui.Center).Children(func() {
						ui.Column(f).Grow(1).Gap(2).Children(func() {
							ui.Text(f, i18n.T(shortcut.Action)).FontSize(theme.Metrics.FontSizeM).Weight(gfx.WeightMedium)
							ui.Text(f, i18n.T("点击键帽录制组合键")).Muted().FontSize(theme.Metrics.FontSizeS)
						})
						if panelShortcutKeycap(f, p.ids.shortcutRecord.At(index), shortcut.Keys, 220) {
							p.beginShortcutEdit(index)
						}
					})
				}
			})
			p.settingAnchor(i18n.T(shortcut.Action), row)
			ui.Divider(f).FillWidth()
		}
	}
	ui.Text(f, i18n.T("发送消息使用 Enter 或 Ctrl+Enter，可在“常规”中修改。")).Muted().
		FontSize(theme.Metrics.FontSizeS).PadY(12)
	p.drawShortcutDialog(f, theme, state, submit)
}

func (p *Panels) beginShortcutEdit(index int) {
	p.cancelShortcutEdit()
	p.shortcutEdit = index
	p.shortcutKeys = ""
	p.shortcutError = ""
}

func (p *Panels) drawShortcutDialog(f ui.C, theme ui.Theme, state domain.State, submit func(domain.Command)) {
	index := p.shortcutEdit
	if index < 0 || index >= len(state.Settings.Shortcuts) {
		if index >= 0 {
			p.cancelShortcutEdit()
		}
		return
	}
	shortcut := state.Settings.Shortcuts[index]
	problem := panelShortcutProblem(state.Settings.Shortcuts, index, p.shortcutKeys, p.shortcutError)
	dialog := p.dialog(f, ui.DialogSpec{
		Title:       i18n.T("录制快捷键"),
		Description: fmt.Sprintf(i18n.T("为“%s”按下组合键。Tab 在弹窗内移动焦点，Esc 取消。"), i18n.T(shortcut.Action)),
		Width:       460, Scope: p.ids.shortcutDialog,
		DismissID: p.ids.shortcutDialogDismiss, CloseID: p.ids.shortcutDialogClose,
		InitialFocusID: p.ids.shortcutDialogSave.At(index),
	})
	dialog.Body(func() {
		ui.Column(f).Fill().Gap(10).Children(func() {
			ui.Text(f, i18n.T(shortcut.Action)).FontSize(theme.Metrics.FontSizeM).Weight(gfx.WeightMedium)
			panelShortcutChord(f, theme, p.shortcutKeys)
			message := problem
			tone := theme.Danger
			if message == "" && strings.TrimSpace(p.shortcutKeys) == "" {
				message, tone = i18n.T("请按下组合键…"), theme.MutedForeground
			}
			if message != "" {
				ui.Text(f, message).FontSize(theme.Metrics.FontSizeS).Color(tone)
			}
		})
	})
	dialog.Footer(func() {
		if dialogActionButton(f, p.ids.shortcutDialogReset.At(index), i18n.T("使用默认")).Outline().Clicked() {
			p.shortcutKeys = panelShortcutDefaultKeys(state.Settings, shortcut.Action)
			p.shortcutError = ""
		}
		if dialogActionButton(f, p.ids.shortcutDialogClear.At(index), i18n.T("清除")).Ghost().Clicked() {
			p.shortcutKeys = ""
			p.shortcutError = ""
		}
		if dialogActionButton(f, p.ids.shortcutDialogCancel.At(index), i18n.T("取消")).Ghost().Clicked() {
			p.cancelShortcutEdit()
			return
		}
		save := dialogActionButton(f, p.ids.shortcutDialogSave.At(index), i18n.T("保存"))
		if problem != "" {
			save = save.Disabled(true)
		}
		if save.Clicked() && problem == "" {
			shortcuts := append([]domain.Shortcut(nil), state.Settings.Shortcuts...)
			shortcuts[index].Keys = p.shortcutKeys
			p.submitShortcuts(submit, state, shortcuts)
			p.cancelShortcutEdit()
		}
	})
	if dialog.Dismissed() {
		p.cancelShortcutEdit()
	}
}

func panelShortcutProblem(shortcuts []domain.Shortcut, index int, keys, recordingError string) string {
	switch {
	case recordingError != "":
		return recordingError
	case keys != "" && !panelShortcutValid(keys):
		return i18n.T("快捷键需要 Ctrl、Alt、Meta 或功能键")
	default:
		return panelShortcutConflict(shortcuts, index, keys)
	}
}

func panelShortcutDefaultKeys(settings domain.Settings, action string) string {
	for _, shortcut := range domain.DefaultSettings(settings.DownloadDir).Shortcuts {
		if shortcut.Action == action {
			return shortcut.Keys
		}
	}
	return ""
}

func panelShortcutKeycap(f ui.C, id gfx.ID, keys string, width float32) bool {
	display := keys
	if strings.TrimSpace(display) == "" {
		display = i18n.T("未设置")
	}
	return namedButton(f, id, display).Small().Outline().Width(width).Clicked()
}

func panelShortcutChord(f ui.C, theme ui.Theme, keys string) {
	display := keys
	if strings.TrimSpace(display) == "" {
		display = i18n.T("请按下组合键…")
	}
	ui.Row(f).FillWidth().Height(38).PadX(12).Border(1, panelAccentText(theme)).
		Background(panelAccentSurface(theme)).
		Radius(theme.Metrics.RadiusControl).Items(ui.Center).Children(func() {
		ui.Text(f, display).Grow(1).FontSize(theme.Metrics.FontSizeM).Weight(gfx.WeightMedium).Ellipsis()
	})
}

func panelKeyboardConfirm(f ui.C, theme ui.Theme, text string, cancelID, confirmID gfx.ID, cancel, confirm func()) {
	ui.Row(f).FillWidth().PadSides(10, 12, 10, 12).Gap(12).Items(ui.Center).
		Background(panelTint(theme.Primary, 0.06, theme.Background)).
		Border(1, panelTint(theme.Primary, 0.20, theme.Background)).Radius(8).Children(func() {
		ui.Text(f, text).FontSize(theme.Metrics.FontSizeS + 1).Grow(1)
		if namedButton(f, cancelID, i18n.T("取消")).Small().Ghost().Clicked() {
			cancel()
		}
		if namedButton(f, confirmID, i18n.T("恢复默认")).Small().DestructiveOutline().Clicked() {
			confirm()
		}
	})
}

func (p *Panels) chooseDownloadDirectory(canvas *gfx.Canvas, submit func(domain.Command), state domain.State) {
	canvas.AfterPaint(func() {
		path, problem := pickWritableDownloadDirectory(i18n.T("选择默认保存位置"))
		p.localError = problem
		if path != "" {
			p.submitString(submit, state, "download_dir", path)
		}
	})
}

func pickWritableDownloadDirectory(title string) (path, problem string) {
	path, err := app.OpenDirectory(app.OpenDirectoryOptions{Title: title})
	switch {
	case errors.Is(err, app.ErrCanceled):
		return "", ""
	case err != nil:
		return "", i18n.T("无法选择保存位置：") + filePickerProblem(err)
	}
	if err := panelWritableDirectory(path); err != nil {
		return "", i18n.T("保存位置不可写：") + err.Error()
	}
	return path, ""
}

func panelWritableDirectory(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf(i18n.T("%q 不是目录"), path)
	}
	file, err := os.CreateTemp(path, ".goim-write-check-*")
	if err != nil {
		return err
	}
	name := file.Name()
	closeErr := file.Close()
	removeErr := os.Remove(name)
	if closeErr != nil {
		return closeErr
	}
	return removeErr
}

const panelLicenseText = `GoIM 应用许可证

GoIM — Apache License 2.0，Copyright (c) 2026 Ezreal-byte。完整许可与第三方声明随应用压缩包提供。

第三方组件

Viva — Apache License 2.0
Go 标准库 — BSD 3-Clause
bbolt — MIT
pelletier/go-toml/v2 — MIT
purego — Apache License 2.0
Lucide 图标 — ISC
shadcn-svelte 组件 — MIT

完整许可证与第三方声明随相应依赖及其分发材料提供。Viva 的 LICENSE 与 THIRD_PARTY_NOTICES.md 包含其完整许可文本和图标来源说明。

该页面为只读内容，可离线查看。`
