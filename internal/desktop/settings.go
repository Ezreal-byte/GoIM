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
	panelThemes                = [...]string{"light", "dark"}
	panelLanguages             = [...]string{i18n.Chinese, i18n.English}
	panelSendKeys              = [...]string{"Enter", "Ctrl+Enter"}
	panelDuplicatePolicies     = [...]string{"rename", "ask"}
	panelReceiveFolderPolicies = [...]string{domain.ReceiveFolderDefault, domain.ReceiveFolderSender, domain.ReceiveFolderDate}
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

func panelReceiveFolderLabel(policy string) string {
	switch domain.NormalizeReceiveFolderPolicy(policy) {
	case domain.ReceiveFolderSender:
		return i18n.T("按用户（备注/名称）")
	case domain.ReceiveFolderDate:
		return i18n.T("按时间（按天）")
	default:
		return i18n.T("默认（直接平铺）")
	}
}

const (
	panelSettingsContentMax = float32(760)
	panelSettingsNarrowAt   = float32(620)
	panelSettingsControlH   = float32(38)
)

func (p *Panels) drawSettings(theme ui.Theme, sidebar ui.Color, state domain.State, submit func(domain.Command)) ui.Box {
	available := ui.PageBounds().Width - panelSettingsWidth - 1 - 32 - 32
	p.settingsWidth = min(max(available, 0), panelSettingsContentMax)
	p.settingsNarrow = p.settingsWidth > 0 && p.settingsWidth < panelSettingsNarrowAt
	contentTheme := theme.WithControlHeight(panelSettingsControlH)
	var scroll ui.Box
	ui.Row().Fill().Children(func() {
		p.drawSettingsCategories(theme, sidebar, state)
		ui.Divider().FillHeight()
		ui.Column().Grow(1).FillHeight().PadSides(24, 32, 10, 32).
			Items(ui.Center).Children(func() {
			ui.Column().FillWidth().MaxWidth(panelSettingsContentMax).FillHeight().Gap(14).Children(func() {
				if p.search.query != "" {
					p.drawSettingResults(state)
					return
				}
				p.drawSettingsHeader(contentTheme)
				ui.KeyInt(int(p.settingsTab))
				scroll = ui.Scroll()
				if !p.scrollTabSet || p.scrollTab != p.settingsTab {
					scroll.ScrollState().ScrollTo(p.settingsScroll[p.settingsTab])
					p.scrollTab, p.scrollTabSet = p.settingsTab, true
				}
				scroll.Grow(1).FillWidth().Scrollbars().Children(func() {
					ui.Column().FillWidth().PadSides(0, 8, 22, 0).Children(func() {
						switch p.settingsTab {
						case panelSettingsGeneral:
							p.drawSettingsGeneral(contentTheme, state, submit)
						case panelSettingsAppearance:
							p.drawSettingsAppearance(contentTheme, state, submit)
						case panelSettingsChat:
							p.drawSettingsChat(contentTheme, state, submit)
						case panelSettingsShortcuts:
							p.drawSettingsShortcuts(contentTheme, state, submit)
						case panelSettingsAbout:
							p.drawSettingsAbout(theme, state, submit)
						case panelSettingsNotifications:
							p.drawSettingsNotifications(contentTheme, state, submit)
						case panelSettingsVoice:
							p.drawSettingsVoice(contentTheme, state, submit)
						case panelSettingsNetwork:
							p.drawSettingsNetwork(contentTheme, state, submit)
						case panelSettingsTransfers:
							p.drawSettingsTransfers(contentTheme, state, submit)
						case panelSettingsSecurity:
							p.drawSettingsSecurity(contentTheme, state, submit)
						}
					})
				})
				panelScrollFooter(contentTheme, "", p.settingsFooterText())
			})
		})
	})
	if p.settingsTab == panelSettingsSecurity {
		p.drawPasswordDialog(contentTheme, state, submit)
	}
	p.drawInterfaceFontPicker(contentTheme, state, submit)
	p.drawResetDataDialog(state, submit)
	return scroll
}

func (p *Panels) settingsCard(theme ui.Theme, title, description string, body func()) {
	p.drawSettingsCardBox(theme, title, description, false, body)
}

func (p *Panels) settingsDangerCard(theme ui.Theme, title, description string, body func()) {
	p.drawSettingsCardBox(theme, title, description, true, body)
}

func (p *Panels) drawSettingsCardBox(theme ui.Theme, title, description string, danger bool, body func()) {
	ui.Column().FillWidth().Gap(7).Children(func() {
		if title != "" || description != "" {
			ui.Column().FillWidth().PadSides(0, 4, 0, 4).Gap(2).Children(func() {
				if title != "" {
					txt := ui.Text(title).FontSize(textSize(13.5)).Weight(gfx.WeightSemibold)
					if danger {
						txt.Color(theme.Danger)
					} else {
						txt.Muted()
					}
				}
				if description != "" {
					ui.Paragraph(description, 2).Muted().FontSize(textSize(12))
				}
			})
		}
		bg := panelTint(theme.Muted, 0.55, theme.Background)
		border := theme.Border
		if danger {
			bg = panelTint(theme.Danger, 0.06, theme.Background)
			border = panelTint(theme.Danger, 0.28, theme.Background)
		}
		ui.Column().FillWidth().Radius(radiusCard).Background(bg).Border(1, border).
			PadSides(2, 16, 2, 16).Children(func() {
			prevActive, prevHasRow := p.settingsCardActive, p.settingsCardHasRow
			p.settingsCardActive, p.settingsCardHasRow = true, false
			defer func() {
				p.settingsCardActive, p.settingsCardHasRow = prevActive, prevHasRow
			}()
			body()
		})
	})
}

func (p *Panels) settingsRow(theme ui.Theme, title, description string, control func()) {
	p.settingsRowTagged(theme, title, "", ui.Color{}, description, control)
}

func (p *Panels) settingsRowTagged(theme ui.Theme, title, badgeText string, badgeTone ui.Color, description string, control func()) {
	if p.settingsCardActive {
		if p.settingsCardHasRow {
			ui.Divider().FillWidth()
		}
		p.settingsCardHasRow = true
	}
	labels := func() {
		ui.Column().Gap(3).Children(func() {
			if badgeText != "" {
				ui.Row().Items(ui.Center).Gap(8).Children(func() {
					ui.Text(title).FontSize(theme.Metrics.FontSizeM + 1).Weight(gfx.WeightMedium)
					panelPill(theme, badgeText, badgeTone)
				})
			} else {
				ui.Text(title).FontSize(theme.Metrics.FontSizeM + 1).Weight(gfx.WeightMedium)
			}
			if description != "" {
				ui.Paragraph(description, 3).Muted().FontSize(theme.Metrics.FontSizeS)
			}
		})
	}
	var row ui.Box
	if p.settingsNarrow {
		row = ui.Column().FillWidth().Gap(9).PadY(12).Children(func() {
			ui.Column().FillWidth().Children(labels)
			if control != nil {
				ui.Row().FillWidth().Justify(ui.End).Children(control)
			}
		})
	} else {
		row = ui.Row().FillWidth().Gap(24).PadY(12).Items(ui.Center).Children(func() {
			ui.Column().Grow(1).MinWidth(0).Children(labels)
			if control != nil {
				control()
			}
		})
	}
	p.settingAnchor(title, row)
	if !p.settingsCardActive {
		ui.Divider().FillWidth()
	}
}

func (p *Panels) settingsControl(width float32, body func()) {
	if p.settingsWidth > 0 {
		limit := p.settingsWidth
		if p.settingsCardActive {
			limit = max(limit-32, 0)
		}
		width = min(width, limit)
	}
	ui.Column().Width(width).Shrink(0).Items(ui.End).Justify(ui.Center).Children(body)
}

func (p *Panels) drawSettingsCategories(theme ui.Theme, sidebar ui.Color, state domain.State) {
	ui.Column().Width(panelSettingsWidth).FillHeight().Background(sidebar).PadSides(20, 18, 14, 18).Gap(6).Children(func() {
		ui.Text(i18n.T("设置")).FontSize(textSize(24)).Weight(gfx.WeightSemibold)
		field := ui.TextField(&p.search.field, i18n.T("搜索设置"), i18n.T("搜索设置"), ui.WithID(p.ids.settingsSearch)).FillWidth().Height(34).Icon(Search)
		p.search.update(state)
		if field.Submitted() && len(p.search.results) > 0 && p.search.query != "" {
			p.openSettingResult(p.search.results[0], state)
		}
		ui.Part("settings-sections")
		ui.Scroll().FillWidth().Grow(1).Scrollbars().Gap(2).Children(func() {
			for groupIdx, group := range panelSettingsGroups {
				topPad := float32(10)
				if groupIdx == 0 {
					topPad = 4
				}
				ui.Row().FillWidth().PadSides(topPad, 10, 4, 10).Children(func() {
					ui.Text(i18n.T(group.title)).FontSize(textSize(11.5)).Weight(gfx.WeightSemibold).Muted()
				})
				for _, tab := range group.tabs {
					label := i18n.T(panelSettingsLabels[tab])
					id := p.ids.settingsCategories.At(int(tab))
					active := p.search.query == "" && p.settingsTab == tab
					icon := panelIconGeneral
					switch tab {
					case panelSettingsAppearance:
						icon = panelIconAppearance
					case panelSettingsChat:
						icon = panelIconChat
					case panelSettingsNotifications:
						icon = panelSettingsBellIcon
					case panelSettingsVoice:
						icon = Phone
					case panelSettingsNetwork:
						icon = Wifi
					case panelSettingsTransfers:
						icon = ArrowRightLeft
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
					row := ui.Row().FillWidth().Height(38).PadX(10).Gap(10).Radius(theme.Metrics.RadiusControl).
						Items(ui.Center).HitWith(id, label, gfx.HitOptions{Role: gfx.RoleTab, Selected: active})
					if active {
						row = row.Background(panelAccentSurface(theme)).
							Hover(ui.Look{}.Background(theme.Background.Mix(panelAccentText(theme), 0.12)))
					} else {
						row = row.Hover(ui.Look{}.Background(theme.Hover))
					}
					if ui.Canvas().FocusVisible() == id {
						row = row.Stroke(1.5, theme.Ring)
					}
					if row.Children(func() {
						ui.Icon(icon).Size(17, 17).Color(foreground)
						ui.Text(label).FontSize(textSize(14)).Weight(gfx.WeightMedium).Color(foreground).Ellipsis()
					}).Clicked() {
						p.selectSettingsTab(tab)
					}
				}
			}
		})
	})
}

// fontSizeStepper is the − / size / + control for a font size setting. The
// middle button resets the size to its default.
func (p *Panels) fontSizeStepper(state domain.State, submit func(domain.Command), setting string, size, minimum, fallback, maximum int, down, reset, up gfx.ID) {
	ui.Row().Gap(6).Items(ui.Center).Children(func() {
		if namedButton(down, "−").Small().Outline().Disabled(size <= minimum).Clicked() {
			p.submitString(submit, state, setting, strconv.Itoa(size-1))
		}
		if namedButton(reset, strconv.Itoa(size)+" pt").Small().Outline().Clicked() {
			p.submitString(submit, state, setting, strconv.Itoa(fallback))
		}
		if namedButton(up, "+").Small().Outline().Disabled(size >= maximum).Clicked() {
			p.submitString(submit, state, setting, strconv.Itoa(size+1))
		}
	})
}

func (p *Panels) drawSettingsHeader(theme ui.Theme) {
	title, description := i18n.T(panelSettingsLabels[p.settingsTab]), i18n.T("管理本机名片、界面语言以及启动与窗口行为")
	switch p.settingsTab {
	case panelSettingsAppearance:
		description = i18n.T("自定义明暗主题、品牌配色、字体字号与聊天背景")
	case panelSettingsChat:
		description = i18n.T("配置消息发送习惯、截图行为、群聊邀请与联系人列表")
	case panelSettingsShortcuts:
		description = i18n.T("设置组合键，并检查应用内和系统快捷键冲突")
	case panelSettingsAbout:
		description = i18n.T("软件版本更新、局域网更新源与项目信息")
	case panelSettingsNotifications:
		description = i18n.T("设置消息提醒、声音和预览")
	case panelSettingsNetwork:
		description = i18n.T("局域网网卡、发现、跨客户端互通与高级网络")
	case panelSettingsVoice:
		description = i18n.T("选择语音通话使用的麦克风、扬声器与音频降噪")
	case panelSettingsTransfers:
		description = i18n.T("统一管理文件接收目录、自动接收策略与局域网共享功能")
	case panelSettingsSecurity:
		description = i18n.T("应用锁定保护、脱敏诊断报告与本机数据管理")
	}
	panelPageHeader(theme, title, description, func() {
		if p.saveFailed {
			ui.Text(i18n.T("保存失败")).FontSize(theme.Metrics.FontSizeS + 1).Color(theme.Danger)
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

func (p *Panels) drawSettingsGeneral(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	settings := state.Settings
	p.drawProfileCard(theme, state)
	panelSectionGap()
	p.settingsCard(theme, i18n.T("语言与区域"), "", func() {
		p.settingsRow(theme, i18n.T("界面语言"), i18n.T("立即切换 GoIM 的界面语言"), func() {
			p.settingsControl(260, func() {
				language := i18n.Normalize(settings.Language)
				ui.Part("language")
				if ui.Choice(&language, panelLanguages[:], panelLanguageLabel).FillWidth().Changed() {
					p.submitString(submit, state, "language", language)
				}
			})
		})
	})
	panelSectionGap()
	p.settingsCard(theme, i18n.T("启动与系统行为"), "", func() {
		p.settingsRow(theme, i18n.T("开机自启"), p.autostartDescription(), func() {
			p.settingsControl(80, func() {
				a := &p.settingsExtra.autostart
				enabled := ui.State[bool]("launch-at-login")
				*enabled = a.on
				if ui.Switch(enabled, "").Hit(p.ids.settingsLaunchAtLogin, i18n.T("开机自启")).
					Disabled(!a.known || !a.available || a.pending).Changed() {
					p.changeAutostart(ui.Canvas(), *enabled)
				}
			})
		})
		description := i18n.T("关闭主窗口时退出应用")
		if settings.CloseToTray {
			description = i18n.T("关闭主窗口后继续在托盘接收消息")
		}
		p.settingsRow(theme, i18n.T("关闭主窗口"), description, func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("close-to-tray")
				*enabled = settings.CloseToTray
				if ui.Switch(enabled, "").Hit(p.ids.settingsCloseToTray, i18n.T("关闭主窗口时最小化到托盘")).Changed() {
					p.submitBool(submit, state, "close_to_tray", *enabled)
				}
			})
		})
		hwLabel := i18n.T("硬件加速")
		p.settingsRow(theme, hwLabel, hardwareAccelerationDescription(settings.DisableHardwareAcceleration), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("hardware-acceleration")
				*enabled = !settings.DisableHardwareAcceleration
				ui.Part("hardware-acceleration")
				if ui.Switch(enabled, "").Hit(ui.ID(), hwLabel).Changed() {
					p.submitBool(submit, state, "hardware_acceleration", *enabled)
				}
			})
		})
	})
}

func (p *Panels) drawSettingsAppearance(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	settings := state.Settings
	activeScheme := effectiveThemeScheme(settings)
	colors := paletteFor(theme, activeScheme)
	p.settingsCard(theme, i18n.T("主题风格"), "", func() {
		schemeSection := ui.Column().FillWidth().PadSides(12, 0, 14, 0).Gap(8).Children(func() {
			ui.Column().FillWidth().Gap(2).Children(func() {
				ui.Text(i18n.T("主题风格")).FontSize(textSize(13.5)).Weight(gfx.WeightMedium)
				ui.Paragraph(i18n.T("一键切换界面主题，也可从顶栏右上角快速切换"), 2).FontSize(textSize(12)).Muted()
			})
			cols := len(themePresets)
			if p.settingsNarrow {
				cols = 3
			}
			drawThemePresetGrid(activeScheme, cols, colors, theme, p.ids.settingsThemeTiles[:], func(scheme string) {
				p.submitString(submit, state, "color_scheme", scheme)
			})
		})
		p.settingAnchor(i18n.T("主题风格"), schemeSection)
		ui.Divider().FillWidth()
		p.settingsRow(theme, i18n.T("显示 GitHub 图标"), i18n.T("在主窗口顶栏显示 GoIM 项目主页入口"), func() {
			p.settingsControl(84, func() {
				visible := ui.State[bool]("show-title-github")
				*visible = !settings.HideTitleGitHub
				if ui.Switch(visible, "").Hit(p.ids.settingsShowGitHub, i18n.T("显示 GitHub 图标")).Changed() {
					p.submitBool(submit, state, "show_title_github", *visible)
				}
			})
		})
	})
	panelSectionGap()
	p.settingsCard(theme, i18n.T("字体与排版"), "", func() {
		p.settingsRow(theme, i18n.T("界面字号"), i18n.T("调整 GoIM 全窗口文字大小"), func() {
			p.settingsControl(190, func() {
				size := domain.NormalizeInterfaceFontSize(settings.InterfaceFontSize)
				p.fontSizeStepper(state, submit, "interface_font_size", size,
					domain.InterfaceFontSizeMinimum, domain.InterfaceFontSizeDefault, domain.InterfaceFontSizeMaximum,
					p.settingsExtra.interfaceFontSizeDown, p.settingsExtra.interfaceFontSizeReset, p.settingsExtra.interfaceFontSizeUp)
			})
		})
		p.settingsRow(theme, i18n.T("聊天字号"), i18n.T("调整聊天消息和输入框的文字大小，与界面字号叠加"), func() {
			p.settingsControl(190, func() {
				size := domain.NormalizeChatFontSize(settings.ChatFontSize)
				p.fontSizeStepper(state, submit, "chat_font_size", size,
					domain.ChatFontSizeMinimum, domain.ChatFontSizeDefault, domain.ChatFontSizeMaximum,
					p.settingsExtra.chatFontSizeDown, p.settingsExtra.chatFontSizeReset, p.settingsExtra.chatFontSizeUp)
			})
		})
		p.settingsRow(theme, i18n.T("界面字体"), p.interfaceFontDescription(settings), func() {
			if namedButton(p.settingsExtra.interfaceFont.trigger, i18n.T("选择字体")).Small().Outline().Clicked() {
				p.openInterfaceFontPicker()
			}
		})
	})
	panelSectionGap()
	p.settingsCard(theme, i18n.T("聊天背景"), "", func() {
		p.drawBackgroundSettings(theme, state, submit)
	})
}

func (p *Panels) drawChatLayoutOptionCard(theme ui.Theme, colors palette, id gfx.ID, label string, leftAligned, active bool, onSelect func()) {
	borderColor := colors.border
	borderWidth := float32(1)
	if active {
		borderColor = theme.Primary
		borderWidth = 2
	}
	avatarDot := colors.border
	ownFill := colors.own
	ownBorder := theme.Primary.WithAlpha(0.24)
	inFill := colors.incoming
	chromeFill := colors.sidebar

	card := ui.Column().Width(156).Items(ui.Center).Gap(6).Radius(10).Pad(3).
		Hover(ui.Look{}.Background(theme.Hover)).
		HitWith(id, label, gfx.HitOptions{
			Role:     gfx.RoleRadio,
			Selected: active,
			Cursor:   gfx.PointerCursorHand,
			Hint:     label,
		}).Children(func() {
		// Compact miniature chat window wireframe mockup
		ui.Column().Width(148).Height(114).Radius(9).Pad(2).
			Background(colors.chat).Border(borderWidth, borderColor).Children(func() {
			// Miniature top header bar
			ui.Row().FillWidth().Height(10).Radius(5).Background(chromeFill)
			ui.Row().FillWidth().Height(1).Background(colors.border)
			// Miniature chat message rows (4 compact rows)
			ui.Column().FillWidth().Grow(1).PadSides(6, 9, 5, 9).Gap(5.5).Justify(ui.Center).Children(func() {
				// Row 1: incoming short bubble (always left)
				ui.Row().FillWidth().Items(ui.Start).Gap(5).Children(func() {
					ui.Row().Size(9, 9).Radius(4.5).Background(avatarDot).Shrink(0)
					ui.Row().Width(38).Height(11).Radius(4).Background(inFill)
				})
				// Row 2: own tall colored bubble (left in Feishu mode, right in split mode)
				if leftAligned {
					ui.Row().FillWidth().Items(ui.Start).Gap(5).Children(func() {
						ui.Row().Size(9, 9).Radius(4.5).Background(avatarDot).Shrink(0)
						ui.Row().Width(84).Height(18).Radius(4.5).Background(ownFill).Border(1, ownBorder)
					})
				} else {
					ui.Row().FillWidth().Justify(ui.End).Items(ui.Start).Gap(5).Children(func() {
						ui.Row().Width(84).Height(18).Radius(4.5).Background(ownFill).Border(1, ownBorder)
						ui.Row().Size(9, 9).Radius(4.5).Background(avatarDot).Shrink(0)
					})
				}
				// Row 3: incoming medium bubble (always left)
				ui.Row().FillWidth().Items(ui.Start).Gap(5).Children(func() {
					ui.Row().Size(9, 9).Radius(4.5).Background(avatarDot).Shrink(0)
					ui.Row().Width(74).Height(14).Radius(4).Background(inFill)
				})
				// Row 4: own short colored bubble
				if leftAligned {
					ui.Row().FillWidth().Items(ui.Start).Gap(5).Children(func() {
						ui.Row().Size(9, 9).Radius(4.5).Background(avatarDot).Shrink(0)
						ui.Row().Width(58).Height(11).Radius(4).Background(ownFill).Border(1, ownBorder)
					})
				} else {
					ui.Row().FillWidth().Justify(ui.End).Items(ui.Start).Gap(5).Children(func() {
						ui.Row().Width(58).Height(11).Radius(4).Background(ownFill).Border(1, ownBorder)
						ui.Row().Size(9, 9).Radius(4.5).Background(avatarDot).Shrink(0)
					})
				}
			})
			// Miniature bottom composer bar
			ui.Row().FillWidth().Height(1).Background(colors.border)
			ui.Row().FillWidth().Height(11).Radius(5).Background(chromeFill)
		})
		// Caption & radio dot
		ui.Text(label).FontSize(textSize(12)).Weight(gfx.WeightMedium).TextCenter()
		if active {
			ui.Row().Size(14, 14).Radius(7).Background(theme.Primary).Center().Children(func() {
				ui.Row().Size(5, 5).Radius(2.5).Background(theme.PrimaryForeground)
			})
		} else {
			ui.Row().Size(14, 14).Radius(7).Background(colors.chat).Border(1.5, colors.border)
		}
	})
	if card.Clicked() && !active && onSelect != nil {
		onSelect()
	}
}

func (p *Panels) drawSettingsChat(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	settings := state.Settings
	colors := paletteFor(theme, settings.ColorScheme)
	p.settingsCard(theme, i18n.T("会话显示模式"), i18n.T("选择聊天气泡的排布方式，切换后立即生效"), func() {
		layoutSection := ui.Row().FillWidth().PadSides(10, 0, 10, 0).Gap(18).Items(ui.Start).Children(func() {
			currentLayout := domain.NormalizeChatLayout(settings.ChatLayout)
			p.drawChatLayoutOptionCard(theme, colors, p.ids.settingsChatLayoutLeft, i18n.T("消息气泡左对齐"), true, currentLayout == domain.ChatLayoutLeft, func() {
				p.submitString(submit, state, "chat_layout", domain.ChatLayoutLeft)
			})
			p.drawChatLayoutOptionCard(theme, colors, p.ids.settingsChatLayoutSplit, i18n.T("消息气泡左右分布"), false, currentLayout == domain.ChatLayoutSplit, func() {
				p.submitString(submit, state, "chat_layout", domain.ChatLayoutSplit)
			})
		})
		p.settingAnchor(i18n.T("会话显示模式"), layoutSection)
	})
	panelSectionGap()
	p.settingsCard(theme, i18n.T("消息与截图"), "", func() {
		p.settingsRow(theme, i18n.T("发送消息"), i18n.T("Shift+Enter 始终换行"), func() {
			p.settingsControl(250, func() {
				key := settings.SendKey
				ui.Part("send-key")
				if ui.Choice(&key, panelSendKeys[:], panelSendKeyLabel).FillWidth().Changed() {
					p.submitString(submit, state, "send_key", key)
				}
			})
		})
		p.settingsRow(theme, i18n.T("点击截图按钮时保留当前窗口"), i18n.T("关闭后，截图按钮与快捷键会临时隐藏 GoIM 窗口。下拉菜单可选择相反操作。"), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("keep-window-on-screenshot")
				*enabled = settings.KeepWindowOnScreenshot
				if ui.Switch(enabled, "").Hit(p.ids.settingsScreenshot, i18n.T("点击截图按钮时保留当前窗口")).Changed() {
					p.submitBool(submit, state, "keep_window_on_screenshot", *enabled)
				}
			})
		})
	})
	panelSectionGap()
	p.settingsCard(theme, i18n.T("群聊与联系人"), "", func() {
		p.settingsRow(theme, i18n.T("自动同意群聊邀请"), i18n.T("开启后收到群聊邀请时无需确认，自动加入群聊（群主转让仍需手动确认）"), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("auto-accept-group-invites")
				*enabled = settings.AutoAcceptGroupInvites
				ui.Part("auto-accept-group-invites")
				if ui.Switch(enabled, "").Hit(ui.ID(), i18n.T("自动同意群聊邀请")).Changed() {
					p.submitBool(submit, state, "auto_accept_group_invites", *enabled)
				}
			})
		})
		p.drawContactListSettings(theme, state, submit)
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

func (p *Panels) drawSettingsNotifications(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	settings := state.Settings
	p.settingsCard(theme, i18n.T("提醒方式"), "", func() {
		p.settingsRow(theme, i18n.T("桌面通知"), i18n.T("收到新消息时提醒"), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("desktop-notifications")
				*enabled = settings.DesktopNotifications
				if ui.Switch(enabled, "").Hit(p.ids.settingsNotification, i18n.T("桌面通知")).Changed() {
					p.submitBool(submit, state, "desktop_notifications", *enabled)
				}
			})
		})
		p.settingsRow(theme, i18n.T("提示音"), i18n.T("消息免打扰的会话不播放提示音"), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("sound")
				*enabled = settings.Sound
				if ui.Switch(enabled, "").Hit(p.ids.settingsSound, i18n.T("提示音")).Changed() {
					p.submitBool(submit, state, "sound", *enabled)
				}
			})
		})
		if taskbarFlashSupported() {
			p.settingsRow(theme, i18n.T("任务栏闪动"), i18n.T("收到新消息时闪动任务栏图标"), func() {
				p.settingsControl(80, func() {
					enabled := ui.State[bool]("taskbar-flash")
					*enabled = !settings.DisableTaskbarFlash
					if ui.Switch(enabled, "").Hit(p.settingsExtra.taskbarFlash, i18n.T("任务栏闪动")).Changed() {
						p.submitBool(submit, state, "disable_taskbar_flash", !*enabled)
					}
				})
			})
		}
		p.settingsRow(theme, i18n.T("打开消息预览"), i18n.T("在通知和托盘中显示发件人与消息内容"), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("notification-preview")
				*enabled = !settings.HideNotificationText
				if ui.Switch(enabled, "").Hit(p.settingsExtra.notificationPrivacy, i18n.T("打开消息预览")).Changed() {
					p.submitBool(submit, state, "hide_notification_text", !*enabled)
				}
			})
		})
	})
}

func (p *Panels) drawSettingsTransfers(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	settings := state.Settings
	p.settingsCard(theme, i18n.T("接收目录与规则"), "", func() {
		description := i18n.T("仅影响之后接收的文件；正在进行的传输继续使用原目录")
		p.settingsRow(theme, i18n.T("默认保存位置"), description, func() {
			p.settingsControl(400, func() {
				path := settings.DownloadDir
				ui.Row().FillWidth().Gap(8).Children(func() {
					display := path
					if strings.TrimSpace(display) == "" {
						display = i18n.T("尚未选择保存位置")
					}
					ui.Row().Grow(1).Height(theme.Metrics.ControlHeight).PadX(10).
						Background(theme.Background).Border(1, theme.Border).Radius(theme.Metrics.RadiusControl).
						Clip().Items(ui.Center).Children(func() {
						ui.Text(display).FontSize(theme.Metrics.FontSizeS + 1).PadX(4).Grow(1).Ellipsis()
					})
					if namedButton(p.ids.settingsChooseDir, i18n.T("更改…")).Small().Outline().Clicked() {
						p.chooseDownloadDirectory(ui.Canvas(), submit, state)
					}
				})
				open := namedButton(p.ids.settingsOpenDir, i18n.T("打开文件夹")).Small().Link().
					Disabled(strings.TrimSpace(path) == "")
				if open.Clicked() {
					panelOpenLocal(ui.Canvas(), p, path, true)
				}
			})
		})
		p.settingsRow(theme, i18n.T("文件归类方式"), i18n.T("按发送者备注/名称或接收日期自动创建子文件夹保存"), func() {
			p.settingsControl(250, func() {
				policy := domain.NormalizeReceiveFolderPolicy(settings.ReceiveFolderPolicy)
				ui.Part("receive-folder-policy")
				if ui.Select(&policy, panelReceiveFolderPolicies[:], panelReceiveFolderLabel).
					FillWidth().Label(i18n.T("文件归类方式")).Changed() {
					p.submitString(submit, state, "receive_folder_policy", policy)
				}
			})
		})
		p.settingsRow(theme, i18n.T("同名文件"), i18n.T("不覆盖已有文件"), func() {
			p.settingsControl(250, func() {
				policy := settings.DuplicatePolicy
				ui.Part("duplicate-policy")
				if ui.Select(&policy, panelDuplicatePolicies[:], panelDuplicateLabel).
					FillWidth().Label(i18n.T("同名文件")).Changed() {
					p.submitString(submit, state, "duplicate_policy", policy)
				}
			})
		})
		p.settingsRow(theme, i18n.T("允许接收方重复下载"), i18n.T("仅限 GoIM 聊天文件。停止提供下载、撤回消息或源文件失效后不可再下载。"), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("allow-file-redownload")
				*enabled = !settings.DisableFileRedownload
				ui.Part("allow-file-redownload")
				if ui.Switch(enabled, "").Hit(ui.ID(), i18n.T("允许接收方重复下载")).Changed() {
					p.submitBool(submit, state, "allow_file_redownload", *enabled)
				}
			})
		})
	})
	panelSectionGap()
	p.settingsCard(theme, i18n.T("自动接收策略"), "", func() {
		p.settingsRow(theme, i18n.T("自动接收聊天视频"), i18n.T("小于 500 MiB 的视频自动保存，较大的视频需手动接收"), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("auto-receive-videos")
				*enabled = !settings.ManualVideoReceive
				ui.Part("auto-receive-videos")
				if ui.Switch(enabled, "").Hit(ui.ID(), i18n.T("自动接收聊天视频")).Changed() {
					p.submitBool(submit, state, "auto_receive_videos", *enabled)
				}
			})
		})
		p.settingsRow(theme, i18n.T("允许内网通同事直接发送文件"), i18n.T("对方点「主动发送」后自动保存到接收目录，同名文件自动改名。单个文件或同时接收的总量超过 2 GiB 时仍需手动接收。"), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("native-direct-receive")
				*enabled = !settings.DisableNativeDirectReceive
				ui.Part("native-direct-receive")
				if ui.Switch(enabled, "").Hit(ui.ID(), i18n.T("允许内网通同事直接发送文件")).Changed() {
					p.submitBool(submit, state, "native_direct_receive", *enabled)
				}
			})
		})
		p.settingsRow(theme, i18n.T("网页上传需要确认"), i18n.T("在传入列表逐个确认。临时关闭 10 分钟后自动恢复。"), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("web-upload-approval")
				*enabled = state.DeviceShare.AutoAcceptUntil.IsZero()
				ui.Part("web-upload-approval")
				if ui.Switch(enabled, "").Hit(ui.ID(), i18n.T("网页上传需要确认")).Disabled(state.DeviceShare.URL == "").Changed() {
					submit(domain.Command{Kind: domain.SetWebUploadApproval, Bool: *enabled})
				}
			})
		})
	})
	panelSectionGap()
	p.settingsCard(theme, i18n.T("局域网共享与打印"), "", func() {
		label := i18n.T("统计共享文件下载次数")
		description := i18n.T("开启后，在「我的分享」显示已完成的下载次数。关闭时暂停计数，保留已有记录。")
		p.settingsRow(theme, label, description, func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("share-download-stats")
				*enabled = state.Settings.ShareDownloadStats
				ui.Part("share-download-stats")
				if ui.Switch(enabled, "").Hit(ui.ID(), label).Changed() {
					p.submitBool(submit, state, "share_download_stats", *enabled)
				}
			})
		})
		printLabel := i18n.T("启用打印共享")
		p.settingsRowTagged(theme, printLabel, "Beta", theme.Warning, i18n.T("开启后，可在左侧导航栏看到「打印共享」入口并向局域网共享本机打印机。默认关闭。"), func() {
			p.settingsControl(84, func() {
				enabled := ui.State[bool]("print-sharing-enabled")
				*enabled = state.Settings.PrintSharingEnabled
				if ui.Switch(enabled, "").Hit(p.tree.ID(p.print.ids.feature, "enabled"), printLabel).Changed() {
					p.submitBool(submit, state, "print_sharing_enabled", *enabled)
				}
			})
		})
	})
}

func (p *Panels) drawSettingsNetwork(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	settings := state.Settings
	p.settingsCard(theme, i18n.T("局域网连接"), "", func() {
		description := i18n.T("进行中的传输不会因网络切换而中断")
		if settings.PendingNetwork != "" {
			description = i18n.T("传输结束后将切换至 ") + p.networkName(settings.PendingNetwork)
		}
		if p.networkReadError != "" {
			description += i18n.T("；无法读取网络接口：") + p.networkReadError
		}
		options, selected := p.networkChoicesFor(settings.Network)
		p.settingsRow(theme, i18n.T("使用的网络"), description, func() {
			p.settingsControl(280, func() {
				ui.Part("network")
				if ui.Select(&selected, options, panelNetworkOption.title).
					FillWidth().Label(i18n.T("使用的网络")).Changed() {
					p.chooseNetwork(submit, state, selected.value, selected.label)
				}
				if namedButton(p.ids.settingsRefreshNet, i18n.T("刷新网络适配器")).Small().Ghost().Clicked() {
					p.networkChange = panelNetworkChange{}
					ui.
						After(p.refreshNetworks)
				}
			})
		})
		if p.networkChange.value != "" {
			p.drawNetworkChangeConfirmation(theme, submit, state)
		}
		p.drawDiscoverySettings(theme, state, submit)
	})
	p.drawFirewall(theme, state, submit)
	panelSectionGap()
	p.drawCompatibility(theme, state, submit)
	panelSectionGap()
	p.drawDNSDiscoveryCard(theme, state, submit)
	panelSectionGap()
	p.drawSubnetScanCard(theme, state, submit)
}

func (p *Panels) drawNetworkChangeConfirmation(theme ui.Theme, submit func(domain.Command), state domain.State) {
	change := p.networkChange
	text := fmt.Sprintf(
		i18n.T("有 %d 个传输正在进行。切换到“%s”将等待这些传输结束后生效；首期不中断当前任务，如需立即切换请先取消相关传输。"),
		change.active, change.label,
	)
	if p.settingsNarrow {
		ui.Column().FillWidth().PadSides(10, 12, 10, 12).Gap(10).
			Background(panelTint(theme.Primary, 0.06, theme.Background)).
			Border(1, panelTint(theme.Primary, 0.20, theme.Background)).Radius(8).Children(func() {
			ui.Paragraph(text, 6).FontSize(theme.Metrics.FontSizeS + 1).
				Width(max(p.settingsWidth-24, 160))
			ui.Row().FillWidth().Gap(8).Justify(ui.End).Children(func() {
				if namedButton(p.ids.networkCancel, i18n.T("取消更改")).Small().Ghost().Clicked() {
					p.networkChange = panelNetworkChange{}
				}
				if namedButton(p.ids.networkDefer, i18n.T("传输结束后切换")).Small().Clicked() {
					value := change.value
					p.networkChange = panelNetworkChange{}
					p.submitString(submit, state, "network", value)
				}
			})
		})
		return
	}
	ui.Row().FillWidth().PadSides(10, 12, 10, 12).Gap(12).Items(ui.Center).
		Background(panelTint(theme.Primary, 0.06, theme.Background)).
		Border(1, panelTint(theme.Primary, 0.20, theme.Background)).Radius(8).Children(func() {
		ui.Paragraph(text, 3).FontSize(theme.Metrics.FontSizeS + 1).Grow(1)
		if namedButton(p.ids.networkCancel, i18n.T("取消更改")).Small().Ghost().Clicked() {
			p.networkChange = panelNetworkChange{}
		}
		if namedButton(p.ids.networkDefer, i18n.T("传输结束后切换")).Small().Clicked() {
			value := change.value
			p.networkChange = panelNetworkChange{}
			p.submitString(submit, state, "network", value)
		}
	})
}

func (p *Panels) drawSettingsShortcuts(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	ui.Row().FillWidth().PadY(8).Items(ui.Center).Gap(12).Children(func() {
		ui.Text(i18n.T("应用内快捷键会在当前窗口生效；全局快捷键只有注册成功后才会生效。")).Muted().
			FontSize(theme.Metrics.FontSizeS).Grow(1)
		if namedButton(p.ids.shortcutReset, i18n.T("恢复默认")).Small().Outline().Clicked() {
			p.cancelShortcutEdit()
			p.resetShortcuts = true
		}
	})
	if p.resetShortcuts {
		panelKeyboardConfirm(theme, i18n.T("恢复默认只会重置快捷键，不影响其他设置。"),
			p.ids.shortcutCancelReset, p.ids.shortcutConfirmReset,
			func() { p.resetShortcuts = false },
			func() {
				p.submitResetShortcuts(submit, state)
				p.resetShortcuts = false
				p.cancelShortcutEdit()
			})
	}
	ui.Divider().FillWidth()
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
		if groupIndex > 0 {
			panelSectionGap()
		}
		p.settingsCard(theme, i18n.T(group.title), i18n.T(group.description), func() {
			for index, shortcut := range state.Settings.Shortcuts {
				if !inGroup(shortcut, groupIndex) {
					continue
				}
				p.settingsRow(theme, i18n.T(shortcut.Action), i18n.T("点击键帽录制组合键"), func() {
					width := float32(200)
					if p.settingsNarrow {
						width = min(220, max(p.settingsWidth-32, 140))
					}
					if panelShortcutKeycap(p.ids.shortcutRecord.At(index), shortcut.Keys, width) {
						p.beginShortcutEdit(index)
					}
				})
			}
		})
	}
	ui.Text(i18n.T("发送消息使用 Enter 或 Ctrl+Enter，可在「聊天与联系人」中修改。")).Muted().
		FontSize(theme.Metrics.FontSizeS).PadY(12)
	p.drawShortcutDialog(theme, state, submit)
}

func (p *Panels) beginShortcutEdit(index int) {
	p.cancelShortcutEdit()
	p.shortcutEdit = index
	p.shortcutKeys = ""
	p.shortcutError = ""
}

func (p *Panels) drawShortcutDialog(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	index := p.shortcutEdit
	if index < 0 || index >= len(state.Settings.Shortcuts) {
		if index >= 0 {
			p.cancelShortcutEdit()
		}
		return
	}
	shortcut := state.Settings.Shortcuts[index]
	problem := panelShortcutProblem(state.Settings.Shortcuts, index, p.shortcutKeys, p.shortcutError)
	dialog := p.dialog(ui.DialogSpec{
		Title:       i18n.T("录制快捷键"),
		Description: fmt.Sprintf(i18n.T("为“%s”按下组合键。Tab 在弹窗内移动焦点，Esc 取消。"), i18n.T(shortcut.Action)),
		Width:       460, Scope: p.ids.shortcutDialog,
		DismissID: p.ids.shortcutDialogDismiss, CloseID: p.ids.shortcutDialogClose,
		InitialFocusID: p.ids.shortcutDialogSave.At(index),
	})
	dialog.Body(func() {
		ui.Column().Fill().Gap(10).Children(func() {
			ui.Text(i18n.T(shortcut.Action)).FontSize(theme.Metrics.FontSizeM).Weight(gfx.WeightMedium)
			panelShortcutChord(theme, p.shortcutKeys)
			message := problem
			tone := theme.Danger
			if message == "" && strings.TrimSpace(p.shortcutKeys) == "" {
				message, tone = i18n.T("请按下组合键…"), theme.MutedForeground
			}
			if message != "" {
				ui.Text(message).FontSize(theme.Metrics.FontSizeS).Color(tone)
			}
		})
	})
	dialog.Footer(func() {
		if dialogActionButton(p.ids.shortcutDialogReset.At(index), i18n.T("使用默认")).Outline().Clicked() {
			p.shortcutKeys = panelShortcutDefaultKeys(state.Settings, shortcut.Action)
			p.shortcutError = ""
		}
		if dialogActionButton(p.ids.shortcutDialogClear.At(index), i18n.T("清除")).Ghost().Clicked() {
			p.shortcutKeys = ""
			p.shortcutError = ""
		}
		if dialogActionButton(p.ids.shortcutDialogCancel.At(index), i18n.T("取消")).Ghost().Clicked() {
			p.cancelShortcutEdit()
			return
		}
		save := dialogActionButton(p.ids.shortcutDialogSave.At(index), i18n.T("保存"))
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

func panelShortcutKeycap(id gfx.ID, keys string, width float32) bool {
	display := keys
	if strings.TrimSpace(display) == "" {
		display = i18n.T("未设置")
	}
	return namedButton(id, display).Small().Outline().Width(width).Clicked()
}

func panelShortcutChord(theme ui.Theme, keys string) {
	display := keys
	if strings.TrimSpace(display) == "" {
		display = i18n.T("请按下组合键…")
	}
	ui.Row().FillWidth().Height(38).PadX(12).Border(1, panelAccentText(theme)).
		Background(panelAccentSurface(theme)).
		Radius(theme.Metrics.RadiusControl).Items(ui.Center).Children(func() {
		ui.Text(display).Grow(1).FontSize(theme.Metrics.FontSizeM).Weight(gfx.WeightMedium).Ellipsis()
	})
}

func panelKeyboardConfirm(theme ui.Theme, text string, cancelID, confirmID gfx.ID, cancel, confirm func()) {
	ui.Row().FillWidth().PadSides(10, 12, 10, 12).Gap(12).Items(ui.Center).
		Background(panelTint(theme.Primary, 0.06, theme.Background)).
		Border(1, panelTint(theme.Primary, 0.20, theme.Background)).Radius(8).Children(func() {
		ui.Text(text).FontSize(theme.Metrics.FontSizeS + 1).Grow(1)
		if namedButton(cancelID, i18n.T("取消")).Small().Ghost().Clicked() {
			cancel()
		}
		if namedButton(confirmID, i18n.T("恢复默认")).Small().DangerOutline().Clicked() {
			confirm()
		}
	})
}

func (p *Panels) chooseDownloadDirectory(canvas *gfx.Canvas, submit func(domain.Command), state domain.State) {
	canvas.AfterPaint(func() {
		path, problem := pickWritableDownloadDirectory(i18n.T("选择默认保存位置"))
		if problem != "" {
			p.showError(i18n.T("无法更改保存位置"), problem)
		}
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
