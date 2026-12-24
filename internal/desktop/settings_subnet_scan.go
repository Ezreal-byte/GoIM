package desktop

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

type subnetScanEditor struct {
	open        bool
	ready       bool
	picking     bool
	enabled     bool
	periodic    bool
	ranges      []domain.SubnetScanRange
	source      domain.SubnetScanConfig
	startField  ui.Field
	endField    ui.Field
	batchField  ui.Field
	intervalFld ui.Field

	toggleID    gfx.ID
	enabledID   gfx.ID
	startID     gfx.ID
	endID       gfx.ID
	addID       gfx.ID
	importID    gfx.ID
	exportID    gfx.ID
	clearID     gfx.ID
	batchID     gfx.ID
	intervalID  gfx.ID
	periodicID  gfx.ID
	saveID      gfx.ID
	scanNowID   gfx.ID
	removeScope gfx.Scope
}

func (e *subnetScanEditor) init(tree *gfx.Tree, scope gfx.Scope) {
	sub := tree.Sub(scope, tree.Name("subnet-scan"))
	e.toggleID = tree.ID(sub, "toggle")
	e.enabledID = tree.ID(sub, "enabled")
	e.startID = tree.ID(sub, "start")
	e.endID = tree.ID(sub, "end")
	e.addID = tree.ID(sub, "add")
	e.importID = tree.ID(sub, "import")
	e.exportID = tree.ID(sub, "export")
	e.clearID = tree.ID(sub, "clear")
	e.batchID = tree.ID(sub, "batch")
	e.intervalID = tree.ID(sub, "interval")
	e.periodicID = tree.ID(sub, "periodic")
	e.saveID = tree.ID(sub, "save")
	e.scanNowID = tree.ID(sub, "scan-now")
	e.removeScope = tree.Sub(sub, tree.Name("remove"))
}

func (e *subnetScanEditor) syncFromState(cfg domain.SubnetScanConfig) {
	if e.ready && e.source.Equal(cfg) {
		return
	}
	e.ready = true
	e.source = domain.SubnetScanConfig{
		Enabled:         cfg.Enabled,
		Ranges:          slices.Clone(cfg.Ranges),
		BatchSize:       cfg.BatchSize,
		IntervalSeconds: cfg.IntervalSeconds,
		PeriodicRefresh: cfg.PeriodicRefresh,
	}
	e.enabled = cfg.Enabled
	e.periodic = cfg.PeriodicRefresh
	e.ranges = slices.Clone(cfg.Ranges)
	e.batchField.SetText(strconv.Itoa(cfg.EffectiveBatchSize()))
	e.intervalFld.SetText(strconv.Itoa(cfg.EffectiveIntervalSeconds()))
}

func (p *Panels) drawSubnetScanCard(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	e := &p.settingsExtra.subnetScan
	e.syncFromState(state.Settings.SubnetScan)

	badgeText := i18n.T("未启用")
	badgeTone := theme.MutedForeground
	status := state.SubnetScanStatus
	switch {
	case status.Scanning:
		badgeText = fmt.Sprintf(i18n.T("扫描中 %d/%d"), status.ScannedIPs, status.TotalIPs)
		badgeTone = theme.Primary
	case state.Settings.SubnetScan.Enabled:
		badgeText = fmt.Sprintf(i18n.T("已启用 · %d 个网段"), len(state.Settings.SubnetScan.Ranges))
		badgeTone = theme.Success
	}

	bg := panelTint(theme.Muted, 0.55, theme.Background)
	ui.Column().FillWidth().Radius(radiusCard).Background(bg).Border(1, theme.Border).Children(func() {
		open := e.open
		toggleLabel := i18n.T("展开")
		icon := ChevronRight
		if open {
			toggleLabel = i18n.T("收起")
			icon = ChevronDown
		}
		header := ui.Row().FillWidth().PadSides(13, 16, 13, 16).Gap(10).Items(ui.Center).
			Radius(radiusCard).Hover(ui.Look{}.Background(theme.Hover)).
			HitWith(e.toggleID, i18n.T("跨网段 IP 扫描"), gfx.HitOptions{Role: gfx.RoleButton, Expanded: open}).
			Children(func() {
				ui.Row().Grow(1).MinWidth(0).Items(ui.Center).Gap(8).Children(func() {
					ui.Text(i18n.T("跨网段 IP 扫描")).FontSize(theme.Metrics.FontSizeM + 1).Weight(gfx.WeightSemibold)
					panelPill(theme, badgeText, badgeTone)
				})
				ui.Row().Items(ui.Center).Gap(4).Shrink(0).Children(func() {
					ui.Text(toggleLabel).FontSize(theme.Metrics.FontSizeS).Muted()
					ui.Icon(icon).Size(14, 14).Color(theme.MutedForeground)
				})
			})
		p.settingAnchor(i18n.T("跨网段 IP 扫描"), header)
		if header.Clicked() {
			e.open = !e.open
			open = e.open
		}
		if !open {
			return
		}
		ui.Divider().FillWidth()
		ui.Column().FillWidth().PadSides(4, 16, 6, 16).Children(func() {
			prevActive, prevHasRow := p.settingsCardActive, p.settingsCardHasRow
			p.settingsCardActive, p.settingsCardHasRow = true, false
			defer func() {
				p.settingsCardActive, p.settingsCardHasRow = prevActive, prevHasRow
			}()
			p.drawSubnetScanRows(theme, state, submit)
		})
	})
}

func (p *Panels) drawSubnetScanRows(theme ui.Theme, state domain.State, submit func(domain.Command)) {
	e := &p.settingsExtra.subnetScan

	p.settingsRow(theme, i18n.T("启用跨网段 IP 扫描"),
		i18n.T("按批次单播探测指定私网段中的 GoIM、内网通与飞鸽／飞秋设备，无需配置 DNS。"),
		func() {
			p.settingsControl(80, func() {
				sw := ui.State[bool]("subnet-scan-enabled")
				*sw = e.enabled
				if ui.Switch(sw, "").Hit(e.enabledID, i18n.T("启用跨网段 IP 扫描")).Changed() {
					e.enabled = *sw
				}
			})
		})

	p.settingsRow(theme, i18n.T("添加扫描网段"),
		i18n.T("输入起止 IP（如 172.16.10.1 至 172.16.10.254），或在起始框直接填 CIDR（如 172.16.10.0/24）或单个 IP。"),
		func() {
			p.settingsControl(350, func() {
				ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
					sField := ui.TextField(&e.startField, i18n.T("起始 IP 或 CIDR"), "172.16.10.1", ui.WithID(e.startID)).Grow(1).MinWidth(0)
					ui.Text("-").Muted()
					eField := ui.TextField(&e.endField, i18n.T("结束 IP（可选）"), "172.16.10.254", ui.WithID(e.endID)).Grow(1).MinWidth(0)
					if namedButton(e.addID, i18n.T("添加")).Small().Outline().Clicked() || sField.Submitted() || eField.Submitted() {
						p.addSubnetScanRange()
					}
				})
			})
		})

	totalIPs := len((domain.SubnetScanConfig{Ranges: e.ranges}).ExpandIPs())
	p.settingsRow(theme, i18n.T("已配置网段"),
		fmt.Sprintf(i18n.T("已添加 %d 条网段，共 %d / %d 个目标 IP（仅允许私网地址）。"), len(e.ranges), totalIPs, domain.MaxSubnetScanTotalIPs),
		func() {
			p.settingsControl(240, func() {
				ui.Row().FillWidth().Items(ui.Center).Justify(ui.End).Gap(6).Children(func() {
					if namedButton(e.importID, i18n.T("导入…")).Small().Outline().Disabled(e.picking).Clicked() {
						p.importSubnetScanRanges()
					}
					if namedButton(e.exportID, i18n.T("导出…")).Small().Outline().Disabled(e.picking || len(e.ranges) == 0).Clicked() {
						p.exportSubnetScanRanges()
					}
					if namedButton(e.clearID, i18n.T("清空")).Small().Ghost().Disabled(len(e.ranges) == 0).Clicked() {
						e.ranges = nil
					}
				})
			})
		})

	if len(e.ranges) > 0 {
		removeIdx := -1
		ui.Column().FillWidth().PadSides(0, 0, 10, 0).Gap(6).Children(func() {
			for idx, r := range e.ranges {
				removeID := e.removeScope.ID(p.tree.Name(strconv.Itoa(idx) + ":" + r.Label()))
				ui.Row().FillWidth().PadSides(7, 12, 7, 12).Gap(8).Items(ui.Center).
					Radius(radiusControl).Background(theme.Background).Border(1, theme.Border).Children(func() {
					ui.Text(r.Label()).Mono().FontSize(textSize(12.5)).Grow(1).MinWidth(0).Ellipsis()
					ui.Text(fmt.Sprintf(i18n.T("%d 个 IP"), r.Count())).FontSize(textSize(11.5)).Muted()
					if namedButton(removeID, i18n.T("移除")).Small().Ghost().Clicked() {
						removeIdx = idx
					}
				})
			}
		})
		if removeIdx >= 0 && removeIdx < len(e.ranges) {
			e.ranges = slices.Delete(e.ranges, removeIdx, removeIdx+1)
		}
	}

	p.settingsRow(theme, i18n.T("分批限速"),
		i18n.T("每批发送 IP 数（8–255）与批次间隔秒数（1–30），避免局域网突发拥塞。"),
		func() {
			p.settingsControl(250, func() {
				ui.Row().FillWidth().Items(ui.Center).Justify(ui.End).Gap(8).Children(func() {
					ui.Text(i18n.T("每批")).FontSize(textSize(12)).Muted()
					ui.TextField(&e.batchField, i18n.T("每批发送 IP 数"), "64", ui.WithID(e.batchID)).Width(64)
					ui.Text(i18n.T("间隔(秒)")).FontSize(textSize(12)).Muted()
					ui.TextField(&e.intervalFld, i18n.T("批次间隔秒数"), "2", ui.WithID(e.intervalID)).Width(56)
				})
			})
		})

	p.settingsRow(theme, i18n.T("定时后台补扫"),
		i18n.T("开启后每 5 分钟静默补扫离线或新上线的跨网段设备，已在线设备自动跳过。"),
		func() {
			p.settingsControl(80, func() {
				sw := ui.State[bool]("subnet-scan-periodic")
				*sw = e.periodic
				if ui.Switch(sw, "").Hit(e.periodicID, i18n.T("定时后台补扫")).Changed() {
					e.periodic = *sw
				}
			})
		})

	statusText := i18n.T("保存配置后点击「立即扫描」或刷新联系人列表触发探测。")
	st := state.SubnetScanStatus
	switch {
	case st.Scanning:
		statusText = fmt.Sprintf(i18n.T("正在分批扫描：%d / %d 个 IP…"), st.ScannedIPs, st.TotalIPs)
	case !st.LastScanAt.IsZero():
		statusText = fmt.Sprintf(i18n.T("上次扫描：%s（本轮探测 %d 个 IP）"), st.LastScanAt.Format("15:04:05"), st.ScannedIPs)
	}
	canScanNow := state.Settings.SubnetScan.Enabled && len(state.Settings.SubnetScan.Ranges) > 0 && !st.Scanning
	p.settingsRow(theme, i18n.T("扫描状态"), statusText, func() {
		p.settingsControl(210, func() {
			ui.Row().FillWidth().Items(ui.Center).Justify(ui.End).Gap(8).Children(func() {
				if namedButton(e.scanNowID, i18n.T("立即扫描")).Small().Outline().Disabled(!canScanNow).Clicked() {
					submit(domain.Command{Kind: domain.TriggerSubnetScan})
				}
				if namedButton(e.saveID, i18n.T("保存")).Small().Primary().Clicked() {
					p.saveSubnetScanConfig(submit)
				}
			})
		})
	})
}

func (p *Panels) addSubnetScanRange() {
	e := &p.settingsExtra.subnetScan
	r, err := domain.ParseSubnetScanRange(e.startField.Text(), e.endField.Text())
	if err != nil {
		p.showSubnetScanError(err.Error())
		return
	}
	nextRanges := append(slices.Clone(e.ranges), r)
	if _, err := (domain.SubnetScanConfig{Ranges: nextRanges}).Normalized(); err != nil {
		p.showSubnetScanError(err.Error())
		return
	}
	if !slices.Contains(e.ranges, r) {
		e.ranges = append(e.ranges, r)
	}
	e.startField.SetText("")
	e.endField.SetText("")
}

func (p *Panels) saveSubnetScanConfig(submit func(domain.Command)) {
	e := &p.settingsExtra.subnetScan
	batch, err := strconv.Atoi(strings.TrimSpace(e.batchField.Text()))
	if err != nil {
		p.showSubnetScanError(fmt.Sprintf(i18n.T("每批发送 IP 数须在 %d 到 %d 之间"), domain.MinSubnetScanBatchSize, domain.MaxSubnetScanBatchSize))
		return
	}
	interval, err := strconv.Atoi(strings.TrimSpace(e.intervalFld.Text()))
	if err != nil {
		p.showSubnetScanError(fmt.Sprintf(i18n.T("批次间隔须在 %d 到 %d 秒之间"), domain.MinSubnetScanIntervalSeconds, domain.MaxSubnetScanIntervalSeconds))
		return
	}
	cfg, err := (domain.SubnetScanConfig{
		Enabled:         e.enabled,
		Ranges:          slices.Clone(e.ranges),
		BatchSize:       batch,
		IntervalSeconds: interval,
		PeriodicRefresh: e.periodic,
	}).Normalized()
	if err != nil {
		p.showSubnetScanError(err.Error())
		return
	}
	e.enabled = cfg.Enabled
	e.periodic = cfg.PeriodicRefresh
	e.ranges = slices.Clone(cfg.Ranges)
	e.batchField.SetText(strconv.Itoa(cfg.EffectiveBatchSize()))
	e.intervalFld.SetText(strconv.Itoa(cfg.EffectiveIntervalSeconds()))
	submit(domain.Command{Kind: domain.SetSetting, Setting: "subnet_scan", SubnetScan: cfg})
}

func (p *Panels) importSubnetScanRanges() {
	e := &p.settingsExtra.subnetScan
	e.picking = true
	wake := p.invalidate
	ui.After(func() {
		defer func() {
			e.picking = false
			if wake != nil {
				wake()
			}
		}()
		paths, err := app.OpenFiles(app.OpenFileOptions{
			Title: i18n.T("导入跨网段 IP 列表（每行一段，支持起止 IP 或 CIDR）"),
			Filters: []app.FileFilter{
				{Name: i18n.T("文本文件"), Pattern: "*.txt"},
				{Name: i18n.T("所有文件"), Pattern: "*.*"},
			},
		})
		if err != nil {
			if errors.Is(err, app.ErrCanceled) || errors.Is(err, app.ErrNoDriverResponse) {
				return
			}
			p.showSubnetScanError(filePickerProblem(err))
			return
		}
		if len(paths) == 0 {
			return
		}
		raw, err := os.ReadFile(paths[0])
		if err != nil {
			p.showSubnetScanError(err.Error())
			return
		}
		parsed, err := domain.ParseSubnetScanText(string(raw))
		if err != nil {
			p.showSubnetScanError(err.Error())
			return
		}
		merged := append(slices.Clone(e.ranges), parsed...)
		normalized, err := (domain.SubnetScanConfig{Ranges: merged}).Normalized()
		if err != nil {
			p.showSubnetScanError(err.Error())
			return
		}
		e.ranges = normalized.Ranges
		if p.toast != nil {
			p.toast(i18n.T("导入成功"), fmt.Sprintf(i18n.T("已加载 %d 条网段，请点击「保存」生效"), len(e.ranges)), components.ToastSuccess)
		}
	})
}

func (p *Panels) exportSubnetScanRanges() {
	e := &p.settingsExtra.subnetScan
	content := domain.FormatSubnetScanText(e.ranges)
	e.picking = true
	wake := p.invalidate
	ui.After(func() {
		defer func() {
			e.picking = false
			if wake != nil {
				wake()
			}
		}()
		path, err := app.SaveFile(app.SaveFileOptions{
			Title:            i18n.T("导出跨网段 IP 列表"),
			SuggestedName:    "goim-subnets.txt",
			DefaultExtension: "txt",
			Filters:          []app.FileFilter{{Name: i18n.T("文本文件"), Pattern: "*.txt"}},
		})
		if err != nil {
			if errors.Is(err, app.ErrCanceled) || errors.Is(err, app.ErrNoDriverResponse) {
				return
			}
			p.showSubnetScanError(filePickerProblem(err))
			return
		}
		if strings.TrimSpace(path) == "" {
			return
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			p.showSubnetScanError(err.Error())
			return
		}
		if p.toast != nil {
			p.toast(i18n.T("导出成功"), path, components.ToastSuccess)
		}
	})
}

func (p *Panels) showSubnetScanError(detail string) {
	if p.toast != nil {
		p.toast(i18n.T("跨网段扫描配置无效"), detail, components.ToastError)
	}
}
