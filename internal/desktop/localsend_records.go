package desktop

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"goim/internal/domain"
	"goim/internal/i18n"
)

type localSendRecordFilter uint8

const (
	localSendAllRecords localSendRecordFilter = iota
	localSendSentRecords
	localSendReceivedRecords
)

var localSendRecordFilters = [...]localSendRecordFilter{localSendAllRecords, localSendSentRecords, localSendReceivedRecords}

func localSendRecordFilterLabel(filter localSendRecordFilter) string {
	switch filter {
	case localSendSentRecords:
		return i18n.T("发出")
	case localSendReceivedRecords:
		return i18n.T("接收")
	default:
		return i18n.T("全部")
	}
}

func (v *localSendPanel) rebuildRecords(transfers []panelTransferEntry) {
	v.records = v.records[:0]
	for _, entry := range transfers {
		if entry.transfer.LegacyTransport != domain.TransportLocalSend {
			continue
		}
		entry.source = localSendRecordFilterLabel(localSendSentRecords)
		if entry.transfer.Direction == "receive" {
			entry.source = localSendRecordFilterLabel(localSendReceivedRecords)
		}
		if !entry.updated.IsZero() {
			entry.timeLabel = entry.updated.Local().Format("01-02 15:04")
		}
		v.records = append(v.records, entry)
	}
	sortTransferEntries(v.records, v.recordSort)
}

func (p *Panels) drawLocalSendRecords(theme ui.Theme, width float32, submit func(domain.Command)) {
	v := &p.localSend
	columns := measureTransferColumns(width)
	columns.source, columns.actions = 50, 150
	if width >= 850 {
		columns.date = 105
	}
	if width < 670 {
		columns.peer, columns.status, columns.size = 64, 100, 64
	}
	ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
		drawTableSearch(p.tree.ID(v.scope, "record-search"), &v.recordSearch, i18n.T("搜索文件"))
		ui.Part("record-filter")
		ui.Tabs(&v.recordFilter, localSendRecordFilters[:], localSendRecordFilterLabel).Width(222)
	})
	ui.Column().FillWidth().Grow(1).MinHeight(0).Children(func() {
		ui.Part("record-header")
		ui.Row().FillWidth().Height(panelTableHeadHeight).PadX(15).Gap(12).Items(ui.Center).Children(func() {
			apply := func() {
				p.transferMenu = ""
				sortTransferEntries(v.records, v.recordSort)
			}
			v.recordSort.header("文件名", 0, apply)
			v.recordSort.header("对方", columns.peer, apply)
			v.recordSort.header("方向", columns.source, apply)
			v.recordSort.header("大小", columns.size, apply)
			if columns.date > 0 {
				v.recordSort.header("时间", columns.date, apply)
			}
			v.recordSort.header("状态", columns.status, apply)
			ui.Row().Width(columns.actions).Justify(ui.End).Children(func() {
				ui.Text(i18n.T("操作")).FontSize(textSize(13)).Muted()
			})
		})
		ui.Divider().FillWidth()
		ui.KeyInt(int(v.recordFilter))
		ui.Part("record-list")
		ui.Scroll().Grow(1).MinHeight(0).FillWidth().Scrollbars().Children(func() {
			ui.Column().FillWidth().Children(func() {
				shown := false
				query := strings.ToLower(strings.TrimSpace(v.recordSearch.Text()))
				for i := range v.records {
					entry := &v.records[i]
					isReceive := entry.transfer.Direction == "receive"
					if v.recordFilter == localSendSentRecords && isReceive || v.recordFilter == localSendReceivedRecords && !isReceive {
						continue
					}
					if query != "" && !strings.Contains(strings.ToLower(entry.name), query) && !strings.Contains(strings.ToLower(entry.peer), query) {
						continue
					}
					shown = true
					ui.Key(entry.transfer.ID)
					p.drawTransferRow(theme, columns, entry, submit)
				}
				if !shown {
					ui.Column().FillWidth().PadY(22).Children(func() {
						if len(v.records) == 0 {
							panelEmpty(theme, i18n.T("暂无 LocalSend 记录"), i18n.T("发送和接收进度会显示在这里。"))
						} else {
							panelEmpty(theme, i18n.T("暂无匹配的传输"), i18n.T("换个筛选或关键词试试。"))
						}
					})
				}
			})
		})
	})
}

func (p *Panels) drawLocalSendRecordActions(theme ui.Theme, entry *panelTransferEntry) {
	v := &p.localSend
	if len(entry.transfer.LocalSendItems) > 0 && panelActionIcon(theme, p.tree.ID(v.scope, "details:"+entry.transfer.ID), FileText, i18n.T("文件清单"), false, false).Clicked() {
		p.transferMenu = ""
		v.modal, v.recordID = localSendFilesModal, entry.transfer.ID
	}
	if entry.transfer.LocalSendNeedsPIN && panelActionIcon(theme, p.tree.ID(v.scope, "request-pin:"+entry.transfer.ID), Lock, i18n.T("输入对方 PIN"), false, false).Clicked() {
		p.transferMenu = ""
		v.modal, v.recordID = localSendPINModal, entry.transfer.ID
		v.sendPIN.SetText("")
	}
}

func (p *Panels) drawLocalSendFilesDialog(theme ui.Theme, entry *panelTransferEntry) {
	v := &p.localSend
	dialog, scope := p.localSendDialog("files-dialog", i18n.T("文件清单"), entry.peer, 625, gfx.ID{})
	dialog.Body(func() {
		maxHeight := max(145, min(400, p.dialogViewport.Height-220))
		height := min(maxHeight, float32(36+len(entry.transfer.LocalSendItems)*44))
		ui.Part("file-list")
		ui.Scroll().FillWidth().Height(height).Scrollbars().Children(func() {
			p.localSendTable(theme, "状态", func() {
				for _, item := range entry.transfer.LocalSendItems {
					ui.Key(item.ID)
					p.localSendFileRow(theme, item.Name, panelFormatBytes(item.Size), false, func() {
						ui.Text(panelTransferStatus(item.Status, entry.transfer.Direction)).FontSize(textSize(12)).
							Color(panelStatusColor(theme, item.Status)).Ellipsis()
					})
				}
			})
		})
	})
	dialog.Footer(func() {
		if dialogActionButton(p.tree.ID(scope, "done"), i18n.T("关闭")).Outline().Clicked() {
			v.closeModal()
		}
	})
	if dialog.Dismissed() {
		v.closeModal()
	}
}

func (p *Panels) drawLocalSendPINDialog(entry *panelTransferEntry, submit func(domain.Command)) {
	v := &p.localSend
	fieldID := p.tree.ID(v.scope, "send-pin")
	dialog, scope := p.localSendDialog("pin-dialog", i18n.T("输入对方 PIN"), entry.peer, 410, fieldID)
	var submitted bool
	dialog.Body(func() {
		field := ui.TextField(&v.sendPIN, i18n.T("对方 PIN"), "PIN", ui.WithID(fieldID)).FillWidth()
		submitted = field.Submitted()
	})
	pin := strings.TrimSpace(v.sendPIN.Text())
	dialog.Footer(func() {
		if dialogActionButton(p.tree.ID(scope, "cancel"), i18n.T("取消")).Outline().Clicked() {
			v.closeModal()
		}
		if dialogActionButton(p.tree.ID(scope, "send"), i18n.T("继续发送")).Disabled(pin == "").Clicked() {
			submitted = true
		}
	})
	if dialog.Dismissed() {
		v.closeModal()
	} else if v.modal == localSendPINModal && submitted && pin != "" {
		submit(domain.Command{Kind: domain.RetryTransfer, TransferID: entry.transfer.ID, Password: pin})
		v.closeModal()
	}
}
