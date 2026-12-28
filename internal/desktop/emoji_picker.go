package desktop

import (
	"errors"
	"slices"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

const (
	emojiTabDefault  = 0
	emojiTabStickers = 1
)

func (u *UI) drawEmojiPicker(c *gfx.Canvas, viewport ui.Rect) {
	if !u.emojiOpen {
		u.stickerMenuID = ""
		return
	}
	if !u.emojiButton.Valid() || u.selected == "" {
		u.closeEmojiPicker()
		return
	}

	anchor := u.emojiButton.Rect()
	size := ui.Size{Width: 476, Height: min(432, max(anchor.Y-viewport.Y-16, 210))}
	panel, _ := components.PlaceOverlay(anchor, size, viewport, components.OverlayPlacement{
		Side: components.OverlayTop, Align: components.OverlayAlignStart, SideOffset: 8, Margin: 8,
	})
	u.emojiPanel = panel
	c.PushLayer(58)
	defer c.PopLayer()
	c.PushFocusScope(u.ids.emojiScope)
	defer c.PopFocusScope()
	if u.stickerMenuID == "" {
		c.HitWithOptions(u.ids.emojiDismiss, viewport, i18n.T("关闭表情面板"), gfx.HitOptions{
			Role: gfx.RoleButton, SkipFocus: true, Backdrop: true, PassPrimary: true, PassSecondary: true,
		})
		c.HitWithOptions(u.ids.emojiDismiss, anchor, i18n.T("关闭表情面板"), gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Backdrop: true})
		c.SetEscapeTarget(u.ids.emojiDismiss)
	}
	c.RoundedBorder(panel, radiusCard, 1, u.palette.border, u.theme.Popover)
	c.Block(panel)
	columns := max(1, min(10, int((panel.Width-28)/42)))

	var pickedEmoji string
	var sendSticker domain.Sticker
	var openImport bool

	u.emojiPage.Draw(c, panel, func() {
		ui.Column().Fill().Children(func() {
			if u.emojiTab == emojiTabStickers {
				u.drawStickerPickerContent(c, &sendSticker, &openImport)
			} else {
				u.drawDefaultEmojiContent(columns, &pickedEmoji)
			}
			// Bottom WeChat-style tab bar: Default Emoji + Favorite Stickers.
			ui.Row().FillWidth().Height(1).Background(u.palette.border)
			ui.Row().FillWidth().Height(42).PadX(10).Items(ui.Center).Gap(6).Children(func() {
				if u.emojiTabButton(u.ids.emojiTabDefault, u.iconSmile, i18n.T("默认表情"), u.emojiTab == emojiTabDefault).Clicked() {
					if u.emojiTab != emojiTabDefault {
						u.emojiTab = emojiTabDefault
						u.stickerMenuID = ""
						u.stickerDesiredPaths = make(map[string]bool)
						u.refreshImages()
					}
				}
				if u.emojiTabButton(u.ids.emojiTabStickers, Heart, i18n.T("收藏表情包"), u.emojiTab == emojiTabStickers).Clicked() {
					u.emojiTab = emojiTabStickers
					u.stickerMenuID = ""
				}
			})
		})
	})

	if pickedEmoji != "" {
		u.insertChatText(pickedEmoji)
		u.recentEmoji = slices.DeleteFunc(u.recentEmoji, func(old string) bool { return old == pickedEmoji })
		u.recentEmoji = append([]string{pickedEmoji}, u.recentEmoji...)
		u.recentEmoji = u.recentEmoji[:min(10, len(u.recentEmoji))]
		u.submit(domain.Command{Kind: domain.RememberEmoji, Text: pickedEmoji})
		u.closeEmojiPicker()
		c.AfterPaint(func() { c.RequestFocus(u.activeChatFieldID()) })
		return
	}
	if sendSticker.ID != "" && sendSticker.Path != "" {
		u.closeEmojiPicker()
		u.chatScrollToEnd = true
		u.chatUnreadBanner = chatUnreadBannerState{}
		u.submit(domain.Command{
			Kind:           domain.SendFiles,
			ConversationID: u.selected,
			Paths:          []string{sendSticker.Path},
		})
		c.AfterPaint(func() { c.RequestFocus(u.activeChatFieldID()) })
		return
	}
	if openImport {
		u.chooseStickerImport(c)
	}
	if u.stickerMenuID != "" {
		u.drawStickerContextMenu(c, viewport)
	}
	if u.stickerMenuID == "" && c.Clicked(u.ids.emojiDismiss) {
		u.closeEmojiPicker()
	}
}

func (u *UI) closeEmojiPicker() {
	wasOpen := u.emojiOpen
	u.emojiOpen = false
	u.stickerMenuID = ""
	if wasOpen {
		u.stickerDesiredPaths = make(map[string]bool)
		u.refreshImages()
	}
}

func (u *UI) drawDefaultEmojiContent(columns int, picked *string) {
	ui.Part("default-emoji")
	ui.Scroll().Scrollbars().FillWidth().Grow(1).PadSides(12, 12, 10, 12).Children(func() {
		ui.Column().FillWidth().Gap(7).Children(func() {
			if len(u.recentEmoji) > 0 {
				ui.Text(i18n.T("最近使用")).FontSize(textSize(12)).Muted().PadX(6)
				for start := 0; start < len(u.recentEmoji); start += columns {
					ui.Row().Height(41).Children(func() {
						for _, value := range u.recentEmoji[start:min(start+columns, len(u.recentEmoji))] {
							for _, choice := range emojiChoices {
								if choice.Value == value {
									if u.emojiTile(choice, u.emojiRecentIDs[choice.Name]) {
										*picked = choice.Value
									}
									break
								}
							}
						}
					})
				}
				ui.Row().Height(6)
			}
			ui.Text(i18n.T("所有表情")).FontSize(textSize(12)).Muted().PadX(6)
			for start := 0; start < len(emojiChoices); start += columns {
				ui.Row().Height(41).Children(func() {
					for _, choice := range emojiChoices[start:min(start+columns, len(emojiChoices))] {
						if u.emojiTile(choice, u.emojiIDs[choice.Name]) {
							*picked = choice.Value
						}
					}
				})
			}
		})
	})
}

func (u *UI) drawStickerPickerContent(c *gfx.Canvas, sendSticker *domain.Sticker, openImport *bool) {
	stickers := u.state.Stickers
	ui.Row().FillWidth().Height(36).PadSides(8, 12, 2, 14).Items(ui.Center).Children(func() {
		header := i18n.T("收藏的表情")
		if len(stickers) > 0 {
			header += " (" + intString(len(stickers)) + ")"
		}
		ui.Text(header).FontSize(textSize(12)).Muted()
		ui.Spacer()
		if namedButton(u.ids.stickerImport, i18n.T("批量导入")).XSmall().Outline().Icon(u.iconPlus).Clicked() {
			*openImport = true
		}
	})
	if len(stickers) == 0 {
		ui.Column().FillWidth().Grow(1).Items(ui.Center).Justify(ui.Center).PadX(28).Gap(10).Children(func() {
			ui.Row().Size(46, 46).Radius(14).Background(u.palette.mutedAvatar).Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(Heart).Size(22, 22).Color(u.palette.secondaryText)
			})
			ui.Text(i18n.T("还没有收藏的表情包")).FontSize(textSize(14)).Weight(gfx.WeightMedium)
			ui.Paragraph(i18n.T("支持批量导入 PNG、JPEG、GIF 动图和 WebP，也可在聊天中右键图片添加到表情包。"), 2).
				FontSize(textSize(11.5)).Muted().TextCenter().LineHeight(textSize(17))
		})
		return
	}

	const stickerCols = 5
	const tileSize = float32(82)
	const tileGap = float32(8)
	const prefetchRows = 2
	ui.Part("favorite-stickers")
	scrollBox := ui.Scroll().Scrollbars().FillWidth().Grow(1).PadSides(8, 12, 12, 12)
	scrollOffset := scrollBox.ScrollState().Offset
	viewH := max(u.emojiPanel.Height-78, tileSize*3)
	prefetch := float32(prefetchRows) * (tileSize + tileGap)

	windowDesired := make(map[string]bool)
	scrollBox.Children(func() {
		ui.Column().FillWidth().Gap(tileGap).Children(func() {
			rowIdx := 0
			for start := 0; start < len(stickers); start += stickerCols {
				rowTop := float32(rowIdx) * (tileSize + tileGap)
				visibleRow := rowTop+tileSize >= scrollOffset && rowTop <= scrollOffset+viewH
				inPrefetch := rowTop+tileSize >= scrollOffset-prefetch && rowTop <= scrollOffset+viewH+prefetch
				rowStickers := stickers[start:min(start+stickerCols, len(stickers))]
				if inPrefetch {
					for _, stk := range rowStickers {
						if stk.Path != "" {
							windowDesired[stk.Path] = true
						}
					}
				}
				ui.Row().Height(tileSize).Gap(tileGap).Children(func() {
					for _, stk := range rowStickers {
						u.drawStickerTile(c, stk, tileSize, visibleRow, inPrefetch, sendSticker)
					}
				})
				rowIdx++
			}
		})
	})

	if !sameStringSet(u.stickerDesiredPaths, windowDesired) {
		u.stickerDesiredPaths = windowDesired
		u.refreshImages()
	}
	for p := range windowDesired {
		u.markImage(p)
		if _, cached := u.imageCache[p]; !cached {
			if _, failed := u.imageFailed[p]; !failed {
				u.queueImage(p)
			}
		}
	}
}

func sameStringSet(a, b map[string]bool) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

func (u *UI) drawStickerTile(c *gfx.Canvas, stk domain.Sticker, tileSize float32, visible, inPrefetch bool, sendSticker *domain.Sticker) {
	id := u.ensureID(u.stickerTileIDs, u.ids.chat, "sticker:", stk.ID)
	label := stk.Name
	if label == "" {
		label = i18n.T("表情包")
	}
	var bitmap gfx.Bitmap
	if visible {
		bitmap = u.liveBitmap(c, stk.Path)
	} else if inPrefetch {
		bitmap = u.fileBitmap(stk.Path)
	}
	tile := ui.Stack().Size(tileSize, tileSize).Radius(8).Clip().
		Background(u.palette.mutedAvatar.WithAlpha(0.35)).
		Hover(ui.Look{}.Background(u.palette.hover)).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Hint: i18n.T("点击发送，右键管理")})
	if c.FocusVisible() == id {
		tile.Stroke(1.5, u.theme.Ring)
	}
	tile.Children(func() {
		if bitmapReady(bitmap) {
			maxSide := tileSize - 8
			scale := min(maxSide/float32(bitmap.Width), maxSide/float32(bitmap.Height))
			w := max(float32(1), float32(bitmap.Width)*scale)
			h := max(float32(1), float32(bitmap.Height)*scale)
			ui.Row().Fill().Pad(4).Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Image(bitmap).Size(w, h)
			})
		} else {
			ui.Row().Fill().Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Icon(u.iconImage).Size(22, 22).Color(u.palette.secondaryText)
			})
		}
		if stk.Animated {
			ui.Column().Fill().Justify(ui.End).Items(ui.End).Pad(4).Children(func() {
				ui.Row().PadSides(1, 5, 1, 5).Radius(4).
					Background(ui.Color{Red: 0, Green: 0, Blue: 0, Alpha: 0.58}).Children(func() {
					ui.Text("GIF").FontSize(textSize(9)).Weight(gfx.WeightSemibold).
						Color(ui.Color{Red: 1, Green: 1, Blue: 1, Alpha: 0.96})
				})
			})
		}
	})
	if event, ok := c.PointerOn(id); ok && event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary {
		u.stickerMenuID = stk.ID
		u.stickerMenuPos = ui.Point{X: event.X, Y: event.Y}
		c.Consume()
		c.RequestFrame()
		return
	}
	if tile.Clicked() {
		*sendSticker = stk
	}
}

func (u *UI) drawStickerContextMenu(c *gfx.Canvas, viewport ui.Rect) {
	var target domain.Sticker
	for _, stk := range u.state.Stickers {
		if stk.ID == u.stickerMenuID {
			target = stk
			break
		}
	}
	if target.ID == "" {
		u.stickerMenuID = ""
		return
	}
	width := float32(156)
	height := float32(10 + 2*32)
	x := min(max(u.stickerMenuPos.X, viewport.X+8), viewport.Right()-width-8)
	y := min(max(u.stickerMenuPos.Y, viewport.Y+8), viewport.Bottom()-height-8)
	menu := components.BeginContextMenu(c, u.theme, ui.Rect{X: x, Y: y, Width: width, Height: height}, components.ContextMenuOptions{
		Layer: 74, Scope: u.ids.stickerMenuScope, DismissID: u.ids.stickerMenuDismiss, Viewport: viewport,
	})
	menu.AddItem(components.ContextMenuItem{
		ID: u.ids.stickerMenuPinTop, Label: i18n.T("移到最前"), Icon: ArrowUpToLine,
		Disabled: len(u.state.Stickers) > 0 && u.state.Stickers[0].ID == target.ID,
	})
	menu.AddItem(components.ContextMenuItem{
		ID: u.ids.stickerMenuDelete, Label: i18n.T("删除表情包"), Icon: Trash2,
		Variant: components.ContextMenuItemDestructive,
	})
	menu.End()

	switch {
	case c.Clicked(u.ids.stickerMenuPinTop):
		u.stickerMenuID = ""
		u.submit(domain.Command{Kind: domain.MoveStickerToTop, Value: target.ID})
	case c.Clicked(u.ids.stickerMenuDelete):
		u.stickerMenuID = ""
		u.submit(domain.Command{Kind: domain.DeleteSticker, Value: target.ID})
	case c.Clicked(u.ids.stickerMenuDismiss):
		u.stickerMenuID = ""
	}
}

func (u *UI) chooseStickerImport(canvas *gfx.Canvas) {
	canvas.AfterPaint(func() {
		defer canvas.RequestFrame()
		paths, err := u.openFilePicker(app.OpenFileOptions{
			Title:         i18n.T("批量导入表情包"),
			AllowMultiple: true,
			Filters: []app.FileFilter{
				{Name: i18n.T("图片与 GIF"), Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp"},
				{Name: i18n.T("所有文件"), Pattern: "*.*"},
			},
		})
		if err != nil {
			if errors.Is(err, app.ErrCanceled) || errors.Is(err, app.ErrNoDriverResponse) {
				return
			}
			u.showToast(i18n.T("无法导入表情包"), filePickerProblem(err), components.ToastError)
			return
		}
		if len(paths) == 0 {
			return
		}
		u.emojiTab = emojiTabStickers
		u.submit(domain.Command{Kind: domain.ImportStickers, Paths: paths})
	})
}

func (u *UI) emojiTabButton(id gfx.ID, icon gfx.Icon, label string, active bool) ui.Box {
	bg := ui.Color{}
	fg := u.palette.secondaryText
	if active {
		bg = u.palette.selected
		fg = u.palette.selectedText
	}
	return ui.Row().Size(36, 30).Radius(radiusControl).Items(ui.Center).Justify(ui.Center).
		Background(bg).
		Hover(ui.Look{}.Background(u.palette.hover)).
		Focus(ui.Look{}.Ring(1.5, u.theme.Ring)).
		HitWith(id, label, gfx.HitOptions{Role: gfx.RoleButton, Selected: active, Cursor: gfx.PointerCursorHand, Hint: label}).
		Children(func() {
			ui.Icon(icon).Size(18, 18).Color(fg)
		})
}

func (u *UI) emojiTile(choice emojiChoice, id gfx.ID) bool {
	label := i18n.T(choice.Label)
	tile := ui.Row().Size(42, 41).Radius(radiusControl).Items(ui.Center).Justify(ui.Center).
		Hover(ui.Look{}.Background(u.palette.hover)).
		HitWith(id, i18n.T("表情 ")+label, gfx.HitOptions{Role: gfx.RoleButton, Hint: label})
	if ui.Canvas().FocusVisible() == id {
		tile.Stroke(1.5, u.theme.Ring)
	}
	return tile.Children(func() {
		ui.Image(emojiBitmaps()[choice.Name]).Size(27, 27)
	}).Clicked()
}
