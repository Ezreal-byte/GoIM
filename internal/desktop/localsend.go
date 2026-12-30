package desktop

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"goim/internal/domain"
	"goim/internal/i18n"
)

//go:embed assets/localsend-black.png
var localSendBlack []byte

//go:embed assets/localsend-white.png
var localSendWhite []byte

var localSendMarks = [2]gfx.Bitmap{
	localSendBitmap("localsend-dark-ink", localSendBlack),
	localSendBitmap("localsend-light-ink", localSendWhite),
}

func localSendBitmap(key string, bytes []byte) gfx.Bitmap {
	decoded, ok := decodeShareQR(bytes, 224)
	if ok {
		decoded.ID = shareQRBitmapID(shareQRKey{fileID: key, digest: sha256.Sum256(bytes)})
		decoded.Version = 1
	}
	return decoded
}

func drawLocalSendMark(theme ui.Theme, size float32) {
	mark := localSendMarks[0]
	if panelDark(theme) {
		mark = localSendMarks[1]
	}
	ui.Image(mark).Size(size, size)
}

type localSendDraftFile struct {
	path, name, size string
	folder           bool
}

type localSendPanel struct {
	scope                                                 gfx.Scope
	tab                                                   int
	selected, checked                                     map[string]bool
	offerID                                               string
	draft                                                 []localSendDraftFile
	manual, manualHTTP, composingText, picking, allowHTTP bool
	text, address                                         ui.Field

	choosingDir, animateLogo bool
	directoryChange          *localSendDirectoryChange
	logoAtlases              [2]gfx.Bitmap

	modal                     localSendModal
	recordID                  string
	port, receivePIN, sendPIN ui.Field
	httpReceive, clearPIN     bool
	recordSort                panelTableSort
	recordFilter              localSendRecordFilter
	recordSearch              ui.Field
	records                   []panelTransferEntry
}

func (v *localSendPanel) observe(state domain.LocalSendStatus) {
	if state.Offer.ID != v.offerID {
		v.offerID = state.Offer.ID
		v.checked = make(map[string]bool, len(state.Offer.Files))
		for _, file := range state.Offer.Files {
			v.checked[file.ID] = true
		}
		if v.offerID != "" {
			v.tab = 1
		}
	}
}

func (p *Panels) drawLocalSend(theme ui.Theme, width float32, state domain.State, submit func(domain.Command)) {
	v := &p.localSend
	status := state.LocalSend
	pad := panelPageInset(width)
	bodyWidth := width - 2*pad
	ui.Part("localsend-panel")
	ui.Column().Fill().PadSides(panelPageTop, pad, 18, pad).Children(func() {
		ui.Row().FillWidth().Gap(12).Items(ui.Start).Children(func() {
			drawPanelPageHeading(width, "LocalSend", i18n.T("与同一局域网的设备互传文件。"))
			height, labelSize := float32(45), float32(15)
			if width < 760 {
				height, labelSize = 39, 13
			}
			fontSize := textSize(labelSize)
			if namedButton(p.tree.ID(v.scope, "settings"), i18n.T("模块设置")).
				Icon(panelIconGeneral).Outline().FontSize(fontSize).Height(max(height, fontSize+14)).Clicked() {
				v.openSettings(state.Settings.LocalSend)
			}
		})
		if !status.Active {
			ui.Column().Fill().Center().Gap(14).Children(func() {
				drawLocalSendMark(theme, 52)
				title := i18n.T("LocalSend 服务未启动")
				body := status.Problem
				ui.Text(title).FontSize(textSize(23)).Weight(gfx.WeightSemibold)
				ui.Wrap(body).MaxWidth(470).Muted()
			})
			return
		}
		tabs := [...]int{0, 1, 2}
		labels := [...]string{i18n.T("发送"), i18n.T("接收"), i18n.T("记录")}
		ui.Row().FillWidth().PadSides(6, 0, 0, 0).Items(ui.Center).Children(func() {
			ui.Part("localsend-tabs")
			if ui.Tabs(&v.tab, tabs[:], func(i int) string { return labels[i] }).
				Line().FontSize(textSize(panelTabFontSize)).Changed() {
				p.transferMenu = ""
			}
		})
		ui.Divider().FillWidth()
		ui.Column().FillWidth().Grow(1).MinHeight(0).PadY(14).Gap(14).Children(func() {
			if status.Problem != "" {
				ui.Wrap(status.Problem).Muted()
			}
			if v.tab == 2 {
				p.drawLocalSendRecords(theme, bodyWidth, submit)
				return
			}
			ui.KeyInt(v.tab)
			ui.Part("body")
			ui.Scroll().Grow(1).MinHeight(0).FillWidth().Scrollbars().Children(func() {
				ui.Column().FillWidth().Gap(14).Children(func() {
					switch v.tab {
					case 0:
						p.drawLocalSendSend(theme, bodyWidth, status, submit)
					case 1:
						p.drawLocalSendReceive(theme, bodyWidth, state, submit)
					}
				})
			})
		})
	})
}

func (p *Panels) drawLocalSendSend(theme ui.Theme, width float32, status domain.LocalSendStatus, submit func(domain.Command)) {
	v := &p.localSend
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text(i18n.T("选择接收设备")).Grow(1).FontSize(textSize(19)).Weight(gfx.WeightSemibold)
		if namedButton(p.tree.ID(v.scope, "manual"), i18n.T("按地址添加")).Icon(UserPlus).Outline().Clicked() {
			v.manual = !v.manual
		}
		if namedButton(p.tree.ID(v.scope, "refresh"), i18n.T("刷新")).Icon(RefreshCw).Outline().Clicked() {
			submit(domain.Command{Kind: domain.LocalSendRefresh})
		}
	})
	if v.manual {
		ui.Column().FillWidth().Pad(12).Gap(8).Radius(radiusControl).Border(1, theme.Border).Children(func() {
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				ui.TextField(&v.address, i18n.T("设备 IP 地址"), "192.168.1.85:53317", ui.WithID(p.tree.ID(v.scope, "device-address"))).Grow(1)
				if namedButton(p.tree.ID(v.scope, "add-device"), i18n.T("添加设备")).Disabled(strings.TrimSpace(v.address.Text()) == "").Clicked() {
					submit(domain.Command{Kind: domain.LocalSendAddDevice, Address: v.address.Text(), LocalSend: domain.LocalSendRequest{AllowHTTP: v.manualHTTP}})
				}
			})
			ui.Part("manual-http")
			ui.Checkbox(&v.manualHTTP, i18n.T("通过 HTTP（明文）连接"))
			ui.Wrap(i18n.T("证书变更时，请先在对方设备上核对地址，再手动添加。")).Muted()
		})
	}
	var ids []string
	cleartext := false
	if len(status.Devices) == 0 {
		ui.Column().FillWidth().Height(190).Center().Gap(10).Radius(radiusCard).Background(theme.Background).Border(1, theme.Border).Children(func() {
			ui.Stack().Size(56, 56).Center().Radius(28).Background(panelAccentSurface(theme)).Children(func() {
				ui.Icon(Wifi).Size(25, 25).Color(panelAccentText(theme))
			})
			ui.Text(i18n.T("暂未找到附近设备")).FontSize(textSize(18)).Weight(gfx.WeightSemibold)
			ui.Wrap(i18n.T("让两台设备连接同一 Wi-Fi，并在手机上打开 LocalSend。")).Muted().MaxWidth(400)
		})
	}
	if v.selected == nil {
		v.selected = make(map[string]bool)
	}
	columns := 1
	if width >= 740 {
		columns = 2
	}
	for index := 0; index < len(status.Devices); index += columns {
		ui.KeyInt(index)
		ui.Row().FillWidth().Items(ui.Stretch).Gap(12).Children(func() {
			for _, device := range status.Devices[index:min(index+columns, len(status.Devices))] {
				picked := v.selected[device.ID]
				ui.Key(device.ID)
				card := ui.Row().Grow(1).Basis(0).MinWidth(0).MinHeight(76).Pad(12).Gap(11).Items(ui.Center).
					Radius(radiusCard).Border(1, theme.Border).Background(theme.Background).Hover(ui.Look{}.Background(theme.Hover)).
					HitWith(p.tree.ID(v.scope, "device:"+device.ID), device.Name, gfx.HitOptions{Role: gfx.RoleButton, Selected: picked, Disabled: device.Changed})
				if picked {
					card = card.Background(panelAccentSurface(theme))
				}
				card.Children(func() {
					glyph := Wifi
					if device.Type == "mobile" {
						glyph = Phone
					}
					ui.Stack().Size(40, 40).Radius(radiusControl).Background(theme.Muted).Center().Children(func() {
						ui.Icon(glyph).Size(20, 20).Color(theme.MutedForeground)
					})
					ui.Column().Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Text(device.Name).Weight(gfx.WeightSemibold).Ellipsis()
						meta := device.Address
						if device.Model != "" {
							meta = device.Model + " · " + meta
						}
						if device.Changed {
							meta = i18n.T("设备证书已变更，请核对后重新添加。")
						}
						ui.Text(meta).FontSize(textSize(13)).Muted().Ellipsis()
					})
					if !device.Changed && width >= 380 {
						protocol := "HTTPS"
						if device.Plain {
							protocol = "HTTP"
						}
						ui.Row().Height(23).PadX(7).Items(ui.Center).Radius(radiusControl).Background(theme.Muted).Children(func() {
							ui.Text(protocol).FontSize(textSize(11)).Muted()
						})
					}
				})
				if card.Clicked() {
					picked = !picked
					v.selected[device.ID] = picked
				}
				if picked && !device.Changed {
					ids = append(ids, device.ID)
					cleartext = cleartext || device.Plain
				}
			}
			if columns == 2 && index+1 == len(status.Devices) {
				ui.Row().Grow(1).Basis(0).MinWidth(0)
			}
		})
	}

	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		if namedButton(p.tree.ID(v.scope, "pick-files"), i18n.T("选择文件")).Icon(File).Outline().Disabled(v.picking).Clicked() {
			p.pickLocalSend(false)
		}
		if namedButton(p.tree.ID(v.scope, "pick-folder"), i18n.T("选择文件夹")).Icon(Folder).Outline().Disabled(v.picking).Clicked() {
			p.pickLocalSend(true)
		}
		if namedButton(p.tree.ID(v.scope, "write-text"), i18n.T("发送文字")).Icon(MessageSquare).Outline().Clicked() {
			v.composingText = !v.composingText
		}
	})
	if v.composingText {
		ui.TextArea(&v.text, i18n.T("要发送的文字"), i18n.T("输入文字"), ui.WithID(p.tree.ID(v.scope, "message"))).FillWidth().Height(95)
	} else if len(v.draft) > 0 {
		p.localSendTable(theme, "操作", func() {
			for _, item := range v.draft {
				ui.Key(item.path)
				p.localSendFileRow(theme, item.name, item.size, item.folder, func() {
					if namedButton(p.tree.ID(v.scope, "remove:"+item.path), i18n.T("移除")).Small().Outline().Clicked() {
						draft := make([]localSendDraftFile, 0, len(v.draft)-1)
						for _, other := range v.draft {
							if other.path != item.path {
								draft = append(draft, other)
							}
						}
						v.draft = draft
					}
				})
			}
		})
	}
	if cleartext {
		ui.Part("allow-http")
		ui.Checkbox(&v.allowHTTP, i18n.T("允许向所选设备明文发送文件和 PIN"))
	} else {
		v.allowHTTP = false
	}
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text(i18n.T("已选设备") + " " + intString(len(ids))).Grow(1).Muted()
		if namedButton(p.tree.ID(v.scope, "send"), i18n.T("发送")).Icon(Send).Disabled(len(ids) == 0 ||
			v.composingText && v.text.Text() == "" || !v.composingText && len(v.draft) == 0 || cleartext && !v.allowHTTP).Clicked() {
			c := domain.Command{Kind: domain.LocalSendSend, IDs: ids, LocalSend: domain.LocalSendRequest{AllowHTTP: v.allowHTTP}}
			if v.composingText {
				c.Text = v.text.Text()
			} else {
				c.Paths = v.paths()
			}
			submit(c)
			v.allowHTTP = false
			v.tab = 2
		}
	})
}

func (p *Panels) pickLocalSend(folder bool) {
	v := &p.localSend
	v.picking = true
	canvas := ui.Canvas()
	ui.
		After(func() {
			defer func() { v.picking = false; canvas.RequestFrame() }()
			var paths []string
			var err error
			if folder {
				var path string
				path, err = app.OpenDirectory(app.OpenDirectoryOptions{Title: i18n.T("选择文件夹")})
				if err == nil && path != "" {
					paths = []string{path}
				}
			} else {
				paths, err = app.OpenFiles(app.OpenFileOptions{Title: i18n.T("选择文件"), AllowMultiple: true})
			}
			if err != nil {
				if !errors.Is(err, app.ErrCanceled) && p.toast != nil {
					p.toast("LocalSend", filePickerProblem(err), components.ToastError)
				}
				return
			}
			for _, path := range paths {
				known := false
				for _, old := range v.draft {
					known = known || old.path == path
				}
				if known {
					continue
				}
				size := i18n.T("文件夹")
				if !folder {
					info, err := os.Stat(path)
					if err != nil {
						continue
					}
					size = panelFormatBytes(info.Size())
				}
				v.draft = append(v.draft, localSendDraftFile{path: path, name: filepath.Base(path), size: size, folder: folder})
			}
			if len(paths) > 0 {
				v.composingText = false
			}
		})
}

func (v *localSendPanel) paths() []string {
	paths := make([]string, len(v.draft))
	for i, f := range v.draft {
		paths[i] = f.path
	}
	return paths
}

func (p *Panels) drawLocalSendReceive(theme ui.Theme, width float32, state domain.State, submit func(domain.Command)) {
	v := &p.localSend
	status := state.LocalSend
	if status.Offer.ID == "" {
		p.drawLocalSendReady(theme, width, state, submit)
		return
	}
	ui.Column().FillWidth().Items(ui.Center).Gap(12).Children(func() {
		ui.Part("receiver-card")
		ui.Column().Width(min(700, width)).MinWidth(0).
			Radius(radiusCard).Border(1, theme.Border).Background(theme.Background).Pad(18).Gap(12).Children(func() {
			offer := status.Offer
			ui.Row().FillWidth().Items(ui.Center).Gap(12).Children(func() {
				ui.Stack().Size(42, 42).Radius(radiusControl).Background(panelAccentSurface(theme)).Center().Children(func() {
					ui.Icon(Inbox).Size(22, 22).Color(panelAccentText(theme))
				})
				ui.Column().Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(offer.From).FontSize(textSize(20)).Weight(gfx.WeightSemibold).Ellipsis()
					ui.Text(i18n.T("接收请求")).FontSize(textSize(13)).Muted()
				})
			})
			c := domain.Command{Kind: domain.LocalSendAnswer, TransferID: offer.ID}
			if offer.IsText {
				ui.Wrap(normalizeDisplayLineBreaks(offer.Text)).FontSize(textSize(15))
			} else {
				p.localSendTable(theme, "操作", func() {
					for _, file := range offer.Files {
						ui.Key(file.ID)
						p.localSendFileRow(theme, file.Name, panelFormatBytes(file.Size), false, func() {
							picked := v.checked[file.ID]
							ui.Part("accept")
							if ui.Checkbox(&picked, "").Label(i18n.T("选择 ") + file.Name).Changed() {
								v.checked[file.ID] = picked
							}
						})
					}
				})
				for _, file := range offer.Files {
					if v.checked[file.ID] {
						c.IDs = append(c.IDs, file.ID)
					}
				}
				ui.Column().FillWidth().Radius(radiusControl).Background(theme.Muted).Children(func() {
					p.drawLocalSendDestination(theme, state, submit)
				})
			}
			ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
				ui.Spacer()
				if namedButton(p.tree.ID(v.scope, "reject"), i18n.T("拒绝")).Outline().Clicked() {
					submit(c)
				}
				label := i18n.T("接收所选")
				if offer.IsText {
					label = i18n.T("接收并复制")
				}
				canAccept := offer.IsText || len(c.IDs) > 0 && v.directoryChange == nil
				if namedButton(p.tree.ID(v.scope, "accept"), label).Disabled(!canAccept).Clicked() {
					c.Bool = true
					submit(c)
					if offer.IsText {
						p.localSendCopy(offer.Text)
					}
				}
			})
		})
	})
}

func (p *Panels) localSendTable(theme ui.Theme, trailing string, rows func()) {
	ui.Part("file-table")
	ui.Column().FillWidth().Radius(radiusControl).Border(1, theme.Border).Children(func() {
		ui.Row().FillWidth().Height(32).PadX(12).Items(ui.Center).Background(theme.Muted).Children(func() {
			ui.Text(i18n.T("名称")).Grow(1).Muted()
			ui.Text(i18n.T("大小")).Width(72).Muted()
			ui.Text(i18n.T(trailing)).Width(63).Muted()
		})
		rows()
	})
}

func (p *Panels) localSendFileRow(theme ui.Theme, name, size string, folder bool, actions func()) {
	ui.Divider().FillWidth()
	ui.Row().FillWidth().MinHeight(43).PadX(12).Gap(8).Items(ui.Center).Children(func() {
		drawFileIcon(theme, fileTypeIcon(domain.File{Name: name, Folder: folder}), 30, 19)
		ui.Text(name).Grow(1).MinWidth(0).Ellipsis()
		ui.Text(size).Width(72).Muted().Ellipsis()
		ui.Row().Width(60).Items(ui.Center).Children(actions)
	})
}

func (p *Panels) localSendCopy(value string) {
	ui.
		After(func() {
			err := app.SetClipboardText(value)
			if p.toast == nil {
				return
			}
			if err != nil {
				p.toast(i18n.T("复制失败"), err.Error(), components.ToastError)
			} else {
				p.toast(i18n.T("已复制"), "", components.ToastSuccess)
			}
		})
}
