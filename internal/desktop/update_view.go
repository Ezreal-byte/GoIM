package desktop

import (
	"fmt"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
	"goim/internal/selfupdate"
)

type updateControls struct {
	chrome, scope, dismiss, close, action, notes, download, lanPage, cancel gfx.ID
}

type updateNotesView struct {
	document             markdown.Document
	view                 components.MarkdownView
	source               string
	width, height        float32
	fontSize, lineHeight float32
}

const updateDialogWidth = float32(640)

func (c *updateControls) init(tree *gfx.Tree, scope gfx.Scope) {
	c.chrome = tree.ID(scope, "update-titlebar")
	c.scope = tree.ID(scope, "update-dialog")
	c.dismiss = tree.ID(scope, "update-dismiss")
	c.close = tree.ID(scope, "update-close")
	c.action = tree.ID(scope, "update-primary")
	c.notes = tree.ID(scope, "update-notes")
	c.download = tree.ID(scope, "update-manual")
	c.lanPage = tree.ID(scope, "update-lan-page")
	c.cancel = tree.ID(scope, "update-secondary")
}

func (u *UI) showUpdates(check bool) {
	u.updateOpen = true
	if check && u.updater != nil {
		u.updater.checkNow()
		u.observeUpdate()
	}
}

func (u *UI) observeUpdate() {
	u.update = u.updater.snapshot()
	u.panels.update = u.update
	if offer := u.update.offer.Version; offer != "" && u.updateAnnounced != offer {
		u.updateAnnounced = offer
		u.showToast(i18n.T("发现新版本"), "GoIM "+offer, components.ToastInfo)
	}
	if previous := u.update.previous; previous != "" && !u.updateResultShown {
		u.updateResultShown = true
		if u.update.success {
			u.showToast(i18n.T("GoIM 已升级"), "GoIM "+previous, components.ToastSuccess)
		} else {
			u.showToast(i18n.T("上次升级未完成"), i18n.T("可在关于中重试或手动下载。"), components.ToastWarning)
		}
	}
}

func (u *UI) drawUpdateTitlebar(wide bool) {
	if u.update.offer.Version == "" || u.state.Locked {
		return
	}
	label := i18n.T("有更新")
	size := float32(26)
	if wide {
		size = 28
	}
	button := ui.Stack().Size(size, size).Radius(radiusControl).Items(ui.Center).Justify(ui.Center).
		Background(panelTint(u.palette.success, 0.16, u.palette.rail)).
		Hover(ui.Look{}.Background(panelTint(u.palette.success, 0.24, u.palette.rail))).
		HitWith(u.updateIDs.chrome, label, gfx.HitOptions{
			Role: gfx.RoleButton, Hint: label, Cursor: gfx.PointerCursorHand,
		}).
		Children(func() {
			ui.Icon(u.iconDownload).Size(15, 15).Color(u.palette.success)
		})
	if ui.Canvas().FocusVisible() == u.updateIDs.chrome {
		button.Stroke(1.5, u.theme.Ring)
	}
	if button.Clicked() {
		u.showUpdates(false)
	}
}

func (v updateView) isLANSource() bool {
	return v.offer.SourceLabel != "" || v.sourceLAN
}

func (v updateView) sourceBadge() (label string, isLAN bool) {
	if v.offer.SourceLabel != "" {
		return fmt.Sprintf(i18n.T("局域网更新源 · %s"), v.offer.SourceLabel), true
	}
	if v.sourceLAN {
		if v.sourceLabel != "" {
			return fmt.Sprintf(i18n.T("局域网更新源 · %s"), v.sourceLabel), true
		}
		return i18n.T("局域网更新源"), true
	}
	return i18n.T("GitHub 官方"), false
}

func (v updateView) lanDownloadPageURL() string {
	if v.offer.ManualPageURL != "" && v.offer.SourceLabel != "" {
		return v.offer.ManualPageURL
	}
	if v.sourceLAN && v.sourceBaseURL != "" {
		return v.sourceBaseURL + "/u/"
	}
	return ""
}

func (v updateView) status() string {
	if v.problem != "" {
		return i18n.T(v.problem)
	}
	switch v.phase {
	case updateIdle:
		return i18n.T("自动检查已关闭，可随时手动检查更新。")
	case updateChecking:
		return i18n.T("正在检查更新…")
	case updateCurrent:
		return i18n.T("当前已是最新版本")
	case updateOffered:
		if v.offer.FeedUnavailable {
			return i18n.T("检测到新版本，签名更新清单暂不可用。可前往发布页下载。")
		}
		if v.offer.PlatformUncached {
			return i18n.T("局域网更新源暂未缓存当前平台的安装包，请联系管理员在「更新源」页面补充拉取后重试，或点击下方打开内网下载页查看已有安装包。")
		}
		if !v.offer.Automatic {
			if v.isLANSource() {
				return i18n.T("当前安装方式不支持自动原地升级，可通过浏览器直接从局域网更新源下载安装包，安装前须退出 GoIM（包括系统托盘）。")
			}
			return i18n.T("请下载与当前安装方式对应的软件包，安装前须退出 GoIM（包括系统托盘）。")
		}
		return i18n.T("下载完成后可安装并重启 GoIM。")
	case updateDownloading:
		if v.queueWaitSeconds > 0 {
			return fmt.Sprintf(i18n.T("内网更新源并发已满，排队等待 %d 秒后自动继续…"), v.queueWaitSeconds)
		}
		return i18n.T("正在下载更新…")
	case updateReady:
		return i18n.T("更新已下载。安装时将退出当前 GoIM，完成后自动重新启动；其他运行中的实例也须退出。")
	case updateInstalling:
		return i18n.T("正在准备安装…")
	default:
		return i18n.T("当前构建未配置在线更新")
	}
}

func (p *Panels) drawUpdateSettings(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	p.settingsCard(theme, i18n.T("软件更新与局域网更新源"), "", func() {
		p.settingsRow(theme, i18n.T("自动检查更新"), i18n.T("默认开启；启动及每 6 小时检查，失败后 30 分钟重试"), func() {
			p.settingsControl(80, func() {
				enabled := ui.State[bool]("auto-update-check")
				*enabled = !state.Settings.DisableAutoUpdateCheck
				if ui.Switch(enabled, "").Hit(p.ids.aboutAutoUpdate, i18n.T("自动检查更新")).Changed() {
					p.submitBool(submit, state, "disable_auto_update_check", !*enabled)
				}
			})
		})
		p.settingsRow(theme, i18n.T("检查更新"), p.update.status(), func() {
			check := p.update.offer.Version == ""
			label := i18n.T("检查更新")
			if !check {
				label = i18n.T("查看更新")
			}
			if p.openUpdates != nil &&
				namedButton(p.ids.aboutCards.ID(p.tree.Name("check-updates")), label).Small().Outline().Clicked() {
				p.openUpdates(check)
			}
		})
		p.drawUpdateSourceSettings(theme, state, submit)
	})
}

func (u *UI) drawUpdateDialog(c *gfx.Canvas, viewport gfx.Rect) {
	view, ids := u.update, u.updateIDs
	installBlocked := u.updateBlocked()
	lanPageURL := view.lanDownloadPageURL()
	u.dialogPage.Draw(c, viewport, func() {
		dialog := ui.Dialog(ui.DialogSpec{Layer: 77, Width: updateDialogWidth,
			Scope: ids.scope, DismissID: ids.dismiss, CloseID: ids.close,
			InitialFocusID: ids.action, NoClose: view.phase == updateInstalling})
		open := func(url string) { u.panels.openAboutURL(c, url) }
		dialog.Header(func() {
			ui.Row().Fill().Items(ui.Center).Gap(10).PadSides(0, 34, 0, 0).Children(func() {
				ui.Text(i18n.T("软件更新")).FontSize(u.theme.Metrics.FontSizeL).Weight(gfx.WeightSemibold)
				badgeText, isLAN := view.sourceBadge()
				if badgeText != "" {
					bg := u.theme.Muted
					border := u.theme.Border
					fg := u.theme.MutedForeground
					if isLAN {
						bg = u.theme.Primary.WithAlpha(0.14)
						border = u.theme.Primary.WithAlpha(0.32)
						fg = u.theme.Primary
					}
					ui.Row().PadSides(3, 10, 3, 10).Radius(999).Background(bg).Border(1, border).Items(ui.Center).Children(func() {
						ui.Text(badgeText).FontSize(textSize(11.5)).Weight(gfx.WeightMedium).Color(fg).Ellipsis()
					})
				}
			})
		})
		dialog.Body(func() {
			ui.Column().FillWidth().Gap(10).Children(func() {
				if view.offer.Version != "" {
					title := "GoIM " + view.offer.Version
					if view.offer.Bytes > 0 {
						title += " · " + formatBytes(view.offer.Bytes)
					}
					ui.Text(title).FontSize(textSize(15)).Weight(gfx.WeightSemibold)
					if view.offer.SourceLabel != "" {
						ui.Text(fmt.Sprintf(i18n.T("来源：局域网更新源 · %s（已通过官方签名验证）"), view.offer.SourceLabel)).
							FontSize(textSize(12)).Color(u.theme.Primary)
					}
				}
				ui.Paragraph(view.status(), 3).Muted()
				if view.offer.Version != "" && (view.notesLoading || view.notes != "" || view.notesProblem != "") {
					ui.Text(i18n.T("更新说明")).Weight(gfx.WeightMedium)
					switch {
					case view.notes != "":
						ui.Column().FillWidth().Height(260).Shrink(0).PadSides(12, 12, 10, 10).
							Background(u.theme.Muted).Border(1, u.theme.Border).
							Radius(u.theme.Metrics.RadiusControl).Children(func() {
							u.drawUpdateNotes(c, viewport)
						})
					case view.notesProblem != "":
						ui.Paragraph(i18n.T(view.notesProblem), 2).Muted()
					default:
						ui.Text(i18n.T("正在加载发布说明…")).Muted()
					}
				}
				if view.phase == updateDownloading || view.phase == updateReady {
					ui.Progress(view.progress).FillWidth()
					if view.phase == updateDownloading {
						ui.Text(fmt.Sprintf("%.0f%%", view.progress*100)).Muted()
					}
				}
				if view.phase == updateReady && installBlocked {
					ui.Paragraph(i18n.T("请等文件传输或截图结束，再安装更新。"), 2).Muted()
				}
				if view.phase == updateCheckFailed {
					ui.Row().Gap(6).Children(func() {
						if view.isLANSource() {
							if namedButton(ids.notes, i18n.T("重新检查")).Small().Ghost().Clicked() {
								u.updater.checkNow()
							}
							if lanPageURL != "" && namedButton(ids.lanPage, i18n.T("打开内网下载页")).Small().Ghost().Clicked() {
								open(lanPageURL)
							}
						} else if namedButton(ids.notes, i18n.T("打开发布页")).Small().Ghost().Clicked() {
							open(selfupdate.Releases + "/latest")
						}
					})
				} else if view.offer.FeedUnavailable {
					if namedButton(ids.notes, i18n.T("重新检查")).Small().Ghost().Clicked() {
						u.updater.checkNow()
					}
				} else if view.offer.SourceLabel != "" {
					ui.Row().Gap(6).Children(func() {
						if view.offer.Automatic && (view.phase == updateOffered || view.phase == updateDownloadFailed) && view.offer.DownloadURL != "" &&
							namedButton(ids.download, i18n.T("浏览器从内网下载")).Small().Ghost().Clicked() {
							open(view.offer.DownloadURL)
						}
						if lanPageURL != "" && (view.offer.Automatic || view.offer.PlatformUncached || view.offer.DownloadURL != lanPageURL) &&
							namedButton(ids.lanPage, i18n.T("打开内网下载页")).Small().Ghost().Clicked() {
							open(lanPageURL)
						}
					})
				} else if view.offer.NotesURL != "" {
					ui.Row().Gap(6).Children(func() {
						if namedButton(ids.notes, i18n.T("发布说明")).Small().Ghost().Clicked() {
							open(view.offer.NotesURL)
						}
						if view.offer.Automatic && (view.phase == updateOffered || view.phase == updateDownloadFailed) &&
							namedButton(ids.download, i18n.T("官方下载")).Small().Ghost().Clicked() {
							open(view.offer.DownloadURL)
						}
					})
				}
			})
		})
		dialog.Footer(func() {
			if view.phase != updateInstalling && dialogActionButton(ids.cancel, i18n.T("关闭")).Outline().Clicked() {
				u.updateOpen = false
			}
			switch view.phase {
			case updateChecking, updateInstalling:
			case updateDisabled:
				if view.isLANSource() && lanPageURL != "" {
					if dialogActionButton(ids.action, i18n.T("打开内网下载页")).Clicked() {
						open(lanPageURL)
					}
				} else if dialogActionButton(ids.action, i18n.T("打开发布页")).Clicked() {
					open(selfupdate.Releases + "/latest")
				}
			case updateOffered, updateDownloadFailed:
				if view.offer.PlatformUncached {
					if dialogActionButton(ids.action, i18n.T("重新检查")).Clicked() {
						u.updater.checkNow()
					}
				} else if !view.offer.Automatic {
					target := view.offer.DownloadURL
					label := "官方下载"
					if view.isLANSource() {
						if target == "" {
							target = lanPageURL
						}
						if target != "" && target != lanPageURL {
							label = "从内网下载安装包"
						} else {
							label = "打开内网下载页"
						}
					} else if view.offer.FeedUnavailable {
						label = "打开发布页"
					}
					if target != "" && dialogActionButton(ids.action, i18n.T(label)).Clicked() {
						open(target)
					}
				} else {
					label := i18n.T("下载更新")
					if view.problem != "" {
						label = i18n.T("继续下载")
					}
					if dialogActionButton(ids.action, label).Clicked() {
						u.updater.download()
					}
				}
			case updateDownloading:
				if dialogActionButton(ids.action, i18n.T("暂停下载")).Clicked() {
					u.updater.pauseDownload()
				}
			case updateReady:
				if dialogActionButton(ids.action, i18n.T("安装并重启")).Disabled(installBlocked).Clicked() {
					c.AfterPaint(func() {
						// Consult the backend again after the paint pass.
						// Incoming work can have started since the last wake.
						if u.backend != nil && hasActiveTransfers(u.backend.Snapshot().Transfers) || u.updateBlocked() {
							u.invalidator.Invalidate()
							return
						}
						u.updater.install(u.restartArguments)
					})
				}
			default:
				if dialogActionButton(ids.action, i18n.T("检查更新")).Clicked() {
					u.updater.checkNow()
				}
			}
		})
		if view.phase != updateInstalling && dialog.Dismissed() {
			u.updateOpen = false
		}
	})
}

func (u *UI) drawUpdateNotes(canvas *gfx.Canvas, viewport gfx.Rect) {
	width := updateNotesWidth(viewport.Width, u.theme)
	if width <= 0 {
		return
	}
	notes := &u.updateNotes
	fontSize := u.theme.Metrics.FontSizeS + 1
	lineHeight := max(fontSize+7, u.theme.Metrics.FontSizeM+4)
	if notes.source != u.update.notes || notes.width != width ||
		notes.fontSize != fontSize || notes.lineHeight != lineHeight {
		if notes.source != u.update.notes {
			notes.document.Parse(u.update.notes)
			notes.source = u.update.notes
		}
		notes.width = width
		notes.fontSize = fontSize
		notes.lineHeight = lineHeight
		notes.height = notes.view.Layout(canvas, components.MarkdownStyle{
			Size: fontSize, LineHeight: lineHeight,
		}, &notes.document, width)
	}
	linkScope := u.updateIDs.notes.Scope()
	ui.Scroll().Scrollbars().Fill().Children(func() {
		ui.Slot().FillWidth().Height(max(notes.height, 1)).Draw(func(d *ui.DrawContext) {
			notes.view.Paint(d.Canvas, components.MarkdownPaint{
				Look: components.MarkdownLookFor(*d.Theme), X: d.Rect.X, Y: d.Rect.Y, Links: linkScope,
			})
			for index := 0; index < notes.view.LinkCount(); index++ {
				if !d.Canvas.Clicked(linkScope.At(index)) {
					continue
				}
				target := notes.view.Link(index)
				u.panels.openAboutURL(d.Canvas, target)
			}
		})
	})
}

func updateNotesWidth(viewportWidth float32, theme ui.Theme) float32 {
	const (
		viewportInset = float32(32)
		notesPadding  = float32(12)
	)
	surface := min(updateDialogWidth, max(viewportWidth-viewportInset, 1))
	return max(surface-2*(theme.Metrics.PadSurface+theme.Metrics.GapItem)-2*notesPadding, 1)
}

func (u *UI) updateBlocked() bool {
	return u.screenshotActive != nil && u.screenshotActive() || hasActiveTransfers(u.state.Transfers)
}

func hasActiveTransfers(transfers []domain.Transfer) bool {
	for _, transfer := range transfers {
		if transfer.Status == "preparing" || transfer.Status == "transferring" || transfer.Status == "verifying" {
			return true
		}
	}
	return false
}
