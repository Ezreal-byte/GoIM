package desktop

import (
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

type robotModalState struct {
	open            bool
	groupID         string
	mode            string // "list" | "form"
	editingID       string
	deletingID      string
	deletingName    string
	resettingID     string
	resettingName   string
	resettingTarget string // "token" | "secret"
	revealed        map[string]bool
	autoRevealNext  bool
	knownIDs        map[string]bool

	portEditing bool
	portField   ui.Field
	portErr     string

	nameField     ui.Field
	descField     ui.Field
	icon          string
	color         string
	enableSign    bool
	enableKeyword bool
	keywords      []string
	keywordField  ui.Field
	enableIP      bool
	ipField       ui.Field
	rateField     ui.Field
	formErr       string
}

type robotModalIDs struct {
	scope         gfx.ID
	sub           gfx.Scope
	dismiss       gfx.ID
	close         gfx.ID
	addBtn        gfx.ID
	emptyAddBtn   gfx.ID
	backBtn       gfx.ID
	saveBtn       gfx.ID
	doneBtn       gfx.ID
	portEditBtn   gfx.ID
	portInput     gfx.ID
	portSaveBtn   gfx.ID
	portCancelBtn gfx.ID
	deleteCancel  gfx.ID
	deleteConfirm gfx.ID
	resetCancel   gfx.ID
	resetConfirm  gfx.ID

	nameField  gfx.ID
	descField  gfx.ID
	signSwitch gfx.ID
	kwSwitch   gfx.ID
	kwInput    gfx.ID
	kwAddBtn   gfx.ID
	ipSwitch   gfx.ID
	ipArea     gfx.ID
	rateInput  gfx.ID

	iconIDs   [len(robotIconOptions)]gfx.ID
	colorIDs  [len(domain.RobotColorPresets)]gfx.ID
	kwChipIDs [domain.MaxRobotKeywords]gfx.ID
}

func (u *UI) initRobotModalIDs() {
	sub := u.tree.Sub(u.ids.dialog, u.tree.Name("group-robots"))
	ids := robotModalIDs{
		scope:         u.tree.ID(u.ids.dialog, "group-robots-scope"),
		sub:           sub,
		dismiss:       u.tree.ID(sub, "dismiss"),
		close:         u.tree.ID(sub, "close"),
		addBtn:        u.tree.ID(sub, "add"),
		emptyAddBtn:   u.tree.ID(sub, "empty-add"),
		backBtn:       u.tree.ID(sub, "back"),
		saveBtn:       u.tree.ID(sub, "save"),
		doneBtn:       u.tree.ID(sub, "done"),
		portEditBtn:   u.tree.ID(sub, "port-edit"),
		portInput:     u.tree.ID(sub, "port-input"),
		portSaveBtn:   u.tree.ID(sub, "port-save"),
		portCancelBtn: u.tree.ID(sub, "port-cancel"),
		deleteCancel:  u.tree.ID(sub, "delete-cancel"),
		deleteConfirm: u.tree.ID(sub, "delete-confirm"),
		resetCancel:   u.tree.ID(sub, "reset-cancel"),
		resetConfirm:  u.tree.ID(sub, "reset-confirm"),
		nameField:     u.tree.ID(sub, "name"),
		descField:     u.tree.ID(sub, "desc"),
		signSwitch:    u.tree.ID(sub, "sign-switch"),
		kwSwitch:      u.tree.ID(sub, "kw-switch"),
		kwInput:       u.tree.ID(sub, "kw-input"),
		kwAddBtn:      u.tree.ID(sub, "kw-add"),
		ipSwitch:      u.tree.ID(sub, "ip-switch"),
		ipArea:        u.tree.ID(sub, "ip-area"),
		rateInput:     u.tree.ID(sub, "rate-input"),
	}
	for i, opt := range robotIconOptions {
		ids.iconIDs[i] = u.tree.ID(sub, "icon-"+opt.key)
	}
	for i, hexCol := range domain.RobotColorPresets {
		ids.colorIDs[i] = u.tree.ID(sub, "color-"+hexCol)
	}
	for i := range ids.kwChipIDs {
		ids.kwChipIDs[i] = u.tree.ID(sub, "kw-rm-"+strconv.Itoa(i))
	}
	u.ids.robot = ids
}

func (u *UI) openGroupRobotModal(groupID string) {
	m := &u.robotModal
	m.open = true
	m.groupID = groupID
	m.mode = "list"
	m.editingID = ""
	m.deletingID = ""
	m.deletingName = ""
	m.resettingID = ""
	m.resettingName = ""
	m.resettingTarget = ""
	m.portEditing = false
	m.portErr = ""
	m.formErr = ""
	m.autoRevealNext = false
	if m.revealed == nil {
		m.revealed = make(map[string]bool)
	} else {
		clear(m.revealed)
	}
	m.knownIDs = make(map[string]bool)
	for _, r := range u.state.RobotsForGroup(groupID) {
		m.knownIDs[r.ID] = true
	}
}

func (u *UI) closeGroupRobotModal() {
	m := &u.robotModal
	m.open = false
	m.groupID = ""
	m.mode = "list"
	m.editingID = ""
	m.deletingID = ""
	m.deletingName = ""
	m.resettingID = ""
	m.resettingName = ""
	m.resettingTarget = ""
	m.portEditing = false
	m.portErr = ""
	m.formErr = ""
	m.autoRevealNext = false
	clear(m.revealed)
}

func (u *UI) handleGroupRobotModalEscape() {
	m := &u.robotModal
	switch {
	case m.portEditing:
		m.portEditing = false
		m.portErr = ""
	case m.deletingID != "":
		m.deletingID = ""
		m.deletingName = ""
	case m.resettingID != "":
		m.resettingID = ""
		m.resettingName = ""
		m.resettingTarget = ""
	case m.mode == "form":
		m.mode = "list"
		m.editingID = ""
		m.formErr = ""
	default:
		u.closeGroupRobotModal()
	}
}

func (u *UI) openRobotCreateForm() {
	m := &u.robotModal
	m.mode = "form"
	m.editingID = ""
	m.deletingID = ""
	m.deletingName = ""
	m.resettingID = ""
	m.resettingName = ""
	m.resettingTarget = ""
	m.formErr = ""
	m.nameField.SetText("")
	m.descField.SetText("")
	m.icon = domain.DefaultRobotIcon
	m.color = domain.DefaultRobotColor
	m.enableSign = true
	m.enableKeyword = false
	m.keywords = nil
	m.keywordField.SetText("")
	m.enableIP = false
	m.ipField.SetText("")
	m.rateField.SetText(strconv.Itoa(domain.DefaultRobotRateLimitPerMin))
}

func (u *UI) openRobotEditForm(bot domain.GroupRobot) {
	m := &u.robotModal
	m.mode = "form"
	m.editingID = bot.ID
	m.deletingID = ""
	m.deletingName = ""
	m.resettingID = ""
	m.resettingName = ""
	m.resettingTarget = ""
	m.formErr = ""
	m.nameField.SetText(bot.Name)
	m.descField.SetText(bot.Description)
	m.icon = domain.NormalizeRobotIcon(bot.AvatarIcon)
	m.color = domain.NormalizeRobotColor(bot.AvatarColor)
	m.enableSign = bot.EnableSign
	m.keywords = slices.Clone(bot.Keywords)
	m.enableKeyword = len(m.keywords) > 0
	m.keywordField.SetText("")
	m.enableIP = len(bot.IPWhitelist) > 0
	m.ipField.SetText(strings.Join(bot.IPWhitelist, "\n"))
	rate := bot.RateLimitPerMin
	if rate <= 0 {
		rate = domain.DefaultRobotRateLimitPerMin
	}
	m.rateField.SetText(strconv.Itoa(rate))
}

func (u *UI) addRobotKeywordTag() {
	m := &u.robotModal
	kw := strings.TrimSpace(m.keywordField.Text())
	if kw == "" {
		return
	}
	if len(m.keywords) >= domain.MaxRobotKeywords {
		m.formErr = i18n.T("最多添加 10 个自定义关键词")
		return
	}
	runes := []rune(kw)
	if len(runes) > 32 {
		kw = string(runes[:32])
	}
	if !slices.Contains(m.keywords, kw) {
		m.keywords = append(m.keywords, kw)
	}
	m.keywordField.SetText("")
	m.formErr = ""
}

func parseRobotIPText(raw string) ([]string, error) {
	parts := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '\n' || r == '\r' || r == ',' || r == '，' || r == ';' || r == '；' || r == ' ' || r == '\t'
	})
	var out []string
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if err := validateRobotIPRuleUI(p); err != nil {
			return nil, err
		}
		if !slices.Contains(out, p) {
			if len(out) >= domain.MaxRobotIPWhitelist {
				return nil, fmt.Errorf("%s", i18n.T("最多填写 20 条 IP 或网段白名单"))
			}
			out = append(out, p)
		}
	}
	return out, nil
}

func validateRobotIPRuleUI(rule string) error {
	if strings.Contains(rule, "/") {
		if _, err := netip.ParsePrefix(rule); err != nil {
			return fmt.Errorf("%s: %s", i18n.T("无效的 IP / CIDR 格式"), rule)
		}
		return nil
	}
	if _, err := netip.ParseAddr(rule); err != nil {
		return fmt.Errorf("%s: %s", i18n.T("无效的 IP / CIDR 格式"), rule)
	}
	return nil
}

func hasNonSpaceText(s string) bool {
	for _, r := range s {
		if !unicode.IsSpace(r) {
			return true
		}
	}
	return false
}

func (u *UI) submitRobotForm() {
	m := &u.robotModal
	name := strings.TrimSpace(m.nameField.Text())
	if name == "" {
		m.formErr = i18n.T("请输入机器人名称")
		return
	}
	if utf8.RuneCountInString(name) > 40 {
		m.formErr = i18n.T("机器人名称不能超过 40 个字符")
		return
	}
	if strings.TrimSpace(m.keywordField.Text()) != "" && m.enableKeyword {
		u.addRobotKeywordTag()
	}
	var keywords []string
	if m.enableKeyword {
		keywords = slices.Clone(m.keywords)
		if len(keywords) == 0 {
			m.formErr = i18n.T("已启用关键词校验，请至少添加 1 个关键词")
			return
		}
	}
	var ips []string
	if m.enableIP {
		parsedIPs, err := parseRobotIPText(m.ipField.Text())
		if err != nil {
			m.formErr = err.Error()
			return
		}
		if len(parsedIPs) == 0 {
			m.formErr = i18n.T("已启用 IP 白名单，请至少填写 1 个 IP 或网段")
			return
		}
		ips = parsedIPs
	}
	rate := domain.DefaultRobotRateLimitPerMin
	if rawRate := strings.TrimSpace(m.rateField.Text()); rawRate != "" {
		parsed, err := strconv.Atoi(rawRate)
		if err != nil || parsed < 1 || parsed > domain.MaxRobotRateLimitPerMin {
			m.formErr = i18n.T("发送频率上限须在 1 到 120 之间")
			return
		}
		rate = parsed
	}
	draft := &domain.GroupRobotDraft{
		Name:            name,
		Description:     strings.TrimSpace(m.descField.Text()),
		AvatarIcon:      m.icon,
		AvatarColor:     m.color,
		EnableSign:      m.enableSign,
		Keywords:        keywords,
		IPWhitelist:     ips,
		RateLimitPerMin: rate,
	}
	m.formErr = ""
	if m.editingID == "" {
		m.autoRevealNext = true
		m.knownIDs = make(map[string]bool)
		for _, r := range u.state.RobotsForGroup(m.groupID) {
			m.knownIDs[r.ID] = true
		}
		u.submit(domain.Command{
			Kind:       domain.CreateGroupRobot,
			GroupID:    m.groupID,
			RobotDraft: draft,
		})
	} else {
		u.submit(domain.Command{
			Kind:       domain.UpdateGroupRobot,
			GroupID:    m.groupID,
			RobotID:    m.editingID,
			RobotDraft: draft,
		})
	}
	m.mode = "list"
	m.editingID = ""
}

func (u *UI) copyRobotClipboard(canvas *gfx.Canvas, value, label string) {
	if value == "" {
		return
	}
	canvas.AfterPaint(func() {
		if err := app.SetClipboardText(value); err != nil {
			u.showToast(i18n.T("复制失败"), err.Error(), components.ToastError)
			return
		}
		msg := i18n.T("已复制") + label
		if u.state.Settings.Language == "en" {
			msg = i18n.T("已复制") + " " + label
		}
		u.showToast(msg, "", components.ToastSuccess)
	})
}

func maskRobotSecret(secret string) string {
	if secret == "" {
		return ""
	}
	if len(secret) <= 12 {
		return "••••••••••••"
	}
	return secret[:8] + "••••••••••••••••" + secret[len(secret)-6:]
}

func formatRobotLastSent(ts time.Time) string {
	if ts.IsZero() {
		return i18n.T("尚未推送")
	}
	return ts.Local().Format("01-02 15:04")
}

func (u *UI) formatRobotStatsLine(bot domain.GroupRobot) string {
	if u.state.Settings.Language == "en" {
		return fmt.Sprintf("· Limit %d/min · Sent %d · Last %s",
			bot.RateLimitPerMin, bot.TotalSentCount, formatRobotLastSent(bot.LastSentAt))
	}
	return fmt.Sprintf("· 限流 %d/分 · 已推送 %d 条 · 最近 %s",
		bot.RateLimitPerMin, bot.TotalSentCount, formatRobotLastSent(bot.LastSentAt))
}

func (u *UI) drawGroupRobotModal(canvas *gfx.Canvas, viewport ui.Rect) {
	m := &u.robotModal
	if !m.open {
		return
	}
	group := u.state.Group(m.groupID)
	if group.ID == "" || group.Dissolved || group.Left || group.Transport != domain.TransportGoIM || !containsString(group.Members, u.state.Self.ID) {
		u.closeGroupRobotModal()
		return
	}
	owner := group.OwnerID == u.state.Self.ID
	if !owner && m.mode == "form" {
		m.mode = "list"
	}
	robots := u.state.RobotsForGroup(group.ID)
	if m.autoRevealNext {
		for _, r := range robots {
			if !m.knownIDs[r.ID] {
				if m.revealed == nil {
					m.revealed = make(map[string]bool)
				}
				m.revealed[r.ID] = true
				m.knownIDs[r.ID] = true
				m.autoRevealNext = false
			}
		}
	}

	title := i18n.T("群机器人管理")
	subtitle := group.Name + i18n.T(" · 外部系统通过群主客户端 Webhook 推送文本、Markdown 与通知卡片")
	if m.mode == "form" {
		if m.editingID != "" {
			title = i18n.T("编辑群机器人")
		} else {
			title = i18n.T("添加群机器人")
		}
		subtitle = i18n.T("配置自定义 Webhook 通知机器人及安全校验策略")
	}

	dialog := components.BeginDialog(canvas, u.theme, viewport, components.DialogOptions{
		Layer:       76,
		Scope:       u.ids.robot.scope,
		DismissID:   u.ids.robot.dismiss,
		CloseID:     u.ids.robot.close,
		ContentSize: ui.Size{Width: 600},
		FitBody:     true,
		BodyHeight:  min(580, viewport.Height*0.72),
		ButtonSize:  dialogActionButtonSize,
	})
	layout := dialog.Begin(title, subtitle)

	u.dialogPage.Draw(canvas, layout.Body, func() {
		ui.Part("group-robot-modal")
		ui.Key(m.mode)
		ui.Scroll().Fill().Scrollbars().Gap(10).Children(func() {
			if m.mode == "form" {
				u.drawRobotFormBody()
			} else {
				u.drawRobotListBody(canvas, group, robots, owner)
			}
		})
	})

	if m.mode == "form" {
		saveLabel := i18n.T("创建并生成调用 ID")
		if m.editingID != "" {
			saveLabel = i18n.T("保存修改")
		}
		paintDialogActions(canvas, u.theme, layout.Footer,
			components.ButtonAction{ID: u.ids.robot.backBtn, Label: i18n.T("返回列表"), Outline: true},
			components.ButtonAction{ID: u.ids.robot.saveBtn, Label: saveLabel},
		)
	} else {
		paintDialogActions(canvas, u.theme, layout.Footer,
			components.ButtonAction{ID: u.ids.robot.doneBtn, Label: i18n.T("关闭"), Outline: true},
		)
	}
	dialog.End()

	switch {
	case canvas.Clicked(u.ids.robot.dismiss), canvas.Clicked(u.ids.robot.close), canvas.Clicked(u.ids.robot.doneBtn):
		u.closeGroupRobotModal()
	case canvas.Clicked(u.ids.robot.backBtn):
		m.mode = "list"
		m.editingID = ""
		m.formErr = ""
	case canvas.Clicked(u.ids.robot.saveBtn):
		u.submitRobotForm()
	}
}

func (u *UI) drawRobotListBody(canvas *gfx.Canvas, group domain.Group, robots []domain.GroupRobot, owner bool) {
	m := &u.robotModal
	u.drawRobotHostStatusBar(owner)

	// Header row: count + add button
	ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
		ui.Text(fmt.Sprintf("%s %d / %d %s", i18n.T("已接入"), len(robots), domain.MaxRobotsPerGroup, i18n.T("个机器人"))).
			FontSize(textSize(12)).Muted().Grow(1)
		if owner {
			addBtn := namedButton(u.ids.robot.addBtn, i18n.T("+ 添加机器人")).XSmall()
			if len(robots) >= domain.MaxRobotsPerGroup {
				addBtn.Disabled(true)
			}
			if addBtn.Clicked() {
				u.openRobotCreateForm()
			}
		}
	})

	// Inline delete confirmation banner
	if owner && m.deletingID != "" {
		ui.Row().FillWidth().PadSides(9, 12, 9, 12).Radius(radiusControl).Gap(10).Items(ui.Center).
			Background(u.palette.danger.WithAlpha(0.08)).Border(1, u.palette.danger.WithAlpha(0.32)).Children(func() {
			ui.Wrap(i18n.T("确定移除机器人「") + m.deletingName + i18n.T("」？移除后其调用 ID 立即失效（历史消息保留）。")).
				FontSize(textSize(12)).Color(u.palette.danger).Grow(1)
			if namedButton(u.ids.robot.deleteCancel, i18n.T("取消")).XSmall().Outline().Clicked() {
				m.deletingID = ""
				m.deletingName = ""
			}
			if namedButton(u.ids.robot.deleteConfirm, i18n.T("确认移除")).XSmall().Danger().Clicked() {
				id := m.deletingID
				m.deletingID = ""
				m.deletingName = ""
				u.submit(domain.Command{Kind: domain.DeleteGroupRobot, GroupID: group.ID, RobotID: id})
			}
		})
	}

	// Inline credential reset confirmation banner
	if owner && m.resettingID != "" {
		warn := ui.RGB(217, 119, 6)
		prompt := i18n.T("确定重置机器人「") + m.resettingName + i18n.T("」的调用 ID？旧调用 ID 将立即失效。")
		if m.resettingTarget == "secret" {
			prompt = i18n.T("确定重置机器人「") + m.resettingName + i18n.T("」的加签密钥？旧密钥将立即失效，需同步更新调用方。")
		}
		ui.Row().FillWidth().PadSides(9, 12, 9, 12).Radius(radiusControl).Gap(10).Items(ui.Center).
			Background(warn.WithAlpha(0.10)).Border(1, warn.WithAlpha(0.32)).Children(func() {
			ui.Wrap(prompt).FontSize(textSize(12)).Color(warn).Grow(1)
			if namedButton(u.ids.robot.resetCancel, i18n.T("取消")).XSmall().Outline().Clicked() {
				m.resettingID = ""
				m.resettingName = ""
				m.resettingTarget = ""
			}
			if namedButton(u.ids.robot.resetConfirm, i18n.T("确认重置")).XSmall().Clicked() {
				id := m.resettingID
				target := m.resettingTarget
				m.resettingID = ""
				m.resettingName = ""
				m.resettingTarget = ""
				if target == "secret" {
					if m.revealed == nil {
						m.revealed = make(map[string]bool)
					}
					m.revealed[id] = true
				}
				u.submit(domain.Command{
					Kind:             domain.ResetGroupRobotCredential,
					GroupID:          group.ID,
					RobotID:          id,
					RobotResetToken:  target == "token",
					RobotResetSecret: target == "secret",
				})
			}
		})
	}

	if len(robots) == 0 {
		ui.Column().FillWidth().PadSides(26, 18, 26, 18).Radius(radiusCard).Gap(8).
			Items(ui.Center).Justify(ui.Center).
			Background(u.palette.incoming).Border(1, u.palette.border).Children(func() {
			ui.Row().Size(44, 44).Radius(22).Background(u.palette.selected).Center().Children(func() {
				ui.Icon(robotIconBot).Size(22, 22).Color(u.palette.selectedText)
			})
			ui.Text(i18n.T("暂未添加群机器人")).FontSize(textSize(13)).Weight(gfx.WeightMedium)
			ui.Wrap(i18n.T("添加自定义通知机器人后，CI/CD、监控告警或业务脚本可通过调用群主客户端接口向本群推送消息。")).
				FontSize(textSize(11.5)).Muted().TextCenter().MaxWidth(360)
			if owner {
				if namedButton(u.ids.robot.emptyAddBtn, i18n.T("+ 立即添加")).XSmall().Clicked() {
					u.openRobotCreateForm()
				}
			}
		})
		return
	}

	for _, bot := range robots {
		ui.Key(bot.ID)
		u.drawRobotListItem(canvas, group, bot, owner)
	}
}

func (u *UI) drawRobotHostStatusBar(owner bool) {
	m := &u.robotModal
	srv := u.state.RobotServer
	effectivePort := u.state.Settings.RobotWebhook.EffectivePort()
	if srv.Port > 0 {
		effectivePort = srv.Port
	}
	ui.Column().FillWidth().PadSides(9, 12, 9, 12).Radius(radiusCard).Gap(6).
		Background(u.palette.incoming).Border(1, u.palette.border).Children(func() {
		ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
			dotColor := u.palette.secondaryText
			statusText := i18n.T("客户端 Webhook 待命 · 端口 ") + strconv.Itoa(effectivePort)
			if srv.Running {
				dotColor = u.palette.success
				statusText = i18n.T("客户端 Webhook 运行中 · 端口 ") + strconv.Itoa(effectivePort)
			} else if srv.Error != "" {
				dotColor = u.palette.danger
				statusText = i18n.T("客户端 Webhook 端口异常")
			}
			if !owner {
				statusText = i18n.T("由当前群主的 GoIM 客户端托管运行（仅群主可配置与查看凭证）")
			}
			ui.Row().Size(7, 7).Radius(3.5).Background(dotColor).Shrink(0)
			ui.Text(statusText).FontSize(textSize(12)).Weight(gfx.WeightMedium).Grow(1).Ellipsis()
			if owner && !m.portEditing {
				if namedButton(u.ids.robot.portEditBtn, i18n.T("修改端口")).XSmall().Outline().Clicked() {
					m.portEditing = true
					m.portErr = ""
					m.portField.SetText(strconv.Itoa(u.state.Settings.RobotWebhook.EffectivePort()))
				}
			}
		})
		if owner {
			ui.Wrap(i18n.T("接口运行于群主本机 GoIM 上，群主在线时外部系统可调用，消息将以群主身份发出并在顶部标注机器人来源。")).
				FontSize(textSize(11)).Muted()
		}
		if srv.Error != "" && owner {
			ui.Wrap(srv.Error).FontSize(textSize(11)).Color(u.palette.danger)
		}
		if owner && m.portEditing {
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				field := ui.TextField(&m.portField, i18n.T("固定端口"), "47843", ui.WithID(u.ids.robot.portInput)).Height(32).Width(130)
				if namedButton(u.ids.robot.portCancelBtn, i18n.T("取消")).XSmall().Outline().Clicked() {
					m.portEditing = false
					m.portErr = ""
				}
				if namedButton(u.ids.robot.portSaveBtn, i18n.T("保存端口")).XSmall().Clicked() || field.Submitted() {
					raw := strings.TrimSpace(m.portField.Text())
					port := 0
					if raw != "" {
						v, err := strconv.Atoi(raw)
						if err != nil || v < 1 || v > 65535 {
							m.portErr = i18n.T("端口须在 1 到 65535 之间（留空使用默认 47843）")
							return
						}
						port = v
					}
					m.portEditing = false
					m.portErr = ""
					u.submit(domain.Command{Kind: domain.SetRobotWebhookPort, RobotPort: port})
				}
			})
			if m.portErr != "" {
				ui.Text(m.portErr).FontSize(textSize(11)).Color(u.palette.danger)
			}
		}
	})
}

func (u *UI) drawRobotListItem(canvas *gfx.Canvas, group domain.Group, bot domain.GroupRobot, owner bool) {
	m := &u.robotModal
	bgColor := robotHexColor(bot.AvatarColor, u.theme.Primary)
	if !bot.Enabled {
		bgColor = bgColor.WithAlpha(0.45)
	}

	ui.Column().FillWidth().Pad(12).Radius(radiusCard).Gap(9).
		Background(u.palette.fileCard).Border(1, u.palette.border).Children(func() {
		// Top row: avatar + info + actions
		ui.Row().FillWidth().Items(ui.Start).Gap(10).Children(func() {
			ui.Row().Size(36, 36).Radius(8).Background(bgColor).Center().Shrink(0).Children(func() {
				ui.Icon(robotAvatarIcon(bot.AvatarIcon)).Size(18, 18).Color(ui.RGB(255, 255, 255))
			})
			ui.Column().Grow(1).MinWidth(0).Gap(3).Children(func() {
				ui.Row().FillWidth().MinWidth(0).Items(ui.Center).Gap(6).Children(func() {
					ui.Text(bot.Name).FontSize(textSize(13)).Weight(gfx.WeightSemibold).Ellipsis()
					ui.Row().PadSides(1, 6, 1, 6).Radius(4).Background(u.palette.selected).Shrink(0).Children(func() {
						ui.Text(i18n.T("机器人")).FontSize(textSize(10)).Weight(gfx.WeightMedium).Color(u.palette.selectedText)
					})
					if !bot.Enabled {
						ui.Row().PadSides(1, 6, 1, 6).Radius(4).Background(u.palette.danger.WithAlpha(0.12)).Shrink(0).Children(func() {
							ui.Text(i18n.T("已停用")).FontSize(textSize(10)).Weight(gfx.WeightMedium).Color(u.palette.danger)
						})
					}
				})
				if bot.Description != "" {
					ui.Text(bot.Description).FontSize(textSize(11.5)).Muted().Ellipsis()
				}
				if bot.CanManage {
					ui.Flow().Gap(5).Items(ui.Center).Children(func() {
						if bot.EnableSign {
							u.drawRobotPolicyTag(i18n.T("HMAC 加签"), false)
						}
						if len(bot.Keywords) > 0 {
							u.drawRobotPolicyTag(fmt.Sprintf("%s(%d)", i18n.T("关键词"), len(bot.Keywords)), false)
						}
						if len(bot.IPWhitelist) > 0 {
							u.drawRobotPolicyTag(fmt.Sprintf("%s(%d)", i18n.T("IP白名单"), len(bot.IPWhitelist)), false)
						}
						if !bot.EnableSign && len(bot.Keywords) == 0 && len(bot.IPWhitelist) == 0 {
							u.drawRobotPolicyTag(i18n.T("仅 Token 校验"), true)
						}
						ui.Text(u.formatRobotStatsLine(bot)).FontSize(textSize(10.5)).Muted()
					})
				}
			})

			if owner && bot.CanManage {
				ui.Row().Items(ui.Center).Gap(6).Shrink(0).Children(func() {
					ui.Part("toggle")
					enabled := ui.State[bool]("bot-en:" + bot.ID)
					*enabled = bot.Enabled
					if ui.Switch(enabled, "").Hit(gfx.ID{}, i18n.T("启停机器人")).Changed() {
						next := *enabled
						u.submit(domain.Command{
							Kind:       domain.UpdateGroupRobot,
							GroupID:    group.ID,
							RobotID:    bot.ID,
							RobotDraft: &domain.GroupRobotDraft{Enabled: &next},
						})
					}
					ui.Part("edit")
					if u.iconButton(gfx.ID{}, u.iconPencil, i18n.T("编辑配置"), 28).Clicked() {
						u.openRobotEditForm(bot)
					}
					ui.Part("delete")
					delBtn := ui.Row().Size(28, 28).Radius(6).Center().
						Hover(ui.Look{}.Background(u.palette.danger.WithAlpha(0.12))).
						HitWith(gfx.ID{}, i18n.T("删除机器人"), gfx.HitOptions{Role: gfx.RoleButton}).
						Children(func() {
							ui.Icon(Trash2).Size(15, 15).Color(u.palette.danger)
						})
					if delBtn.Clicked() {
						m.resettingID = ""
						m.resettingName = ""
						m.resettingTarget = ""
						m.deletingID = bot.ID
						m.deletingName = bot.Name
					}
				})
			}
		})

		// Credentials panel (owner only)
		if owner && bot.CanManage && bot.WebhookToken != "" {
			ui.Column().FillWidth().PadSides(8, 10, 8, 10).Radius(8).Gap(6).
				Background(u.palette.incoming).Border(1, u.palette.border).Children(func() {
				// 1. Call ID / access_token
				u.drawRobotCredentialRow(canvas, "tok", i18n.T("调用 ID"), bot.WebhookToken, bot.WebhookToken, false, false,
					func() {
						m.deletingID = ""
						m.deletingName = ""
						m.resettingID = bot.ID
						m.resettingName = bot.Name
						m.resettingTarget = "token"
					}, nil)
				// 2. LAN Webhook URL
				u.drawRobotCredentialRow(canvas, "lan", i18n.T("局域网地址"), bot.WebhookURL, bot.WebhookURL, false, false, nil, nil)
				// 3. Localhost Webhook URL
				u.drawRobotCredentialRow(canvas, "loc", i18n.T("本机地址"), bot.LocalWebhookURL, bot.LocalWebhookURL, false, false, nil, nil)
				// 4. HMAC Sign Secret
				if bot.EnableSign && bot.SignSecret != "" {
					shown := m.revealed[bot.ID]
					display := maskRobotSecret(bot.SignSecret)
					if shown {
						display = bot.SignSecret
					}
					u.drawRobotCredentialRow(canvas, "sec", i18n.T("加签密钥"), display, bot.SignSecret, true, shown,
						func() {
							m.deletingID = ""
							m.deletingName = ""
							m.resettingID = bot.ID
							m.resettingName = bot.Name
							m.resettingTarget = "secret"
						},
						func() {
							if m.revealed == nil {
								m.revealed = make(map[string]bool)
							}
							m.revealed[bot.ID] = !m.revealed[bot.ID]
						})
				}
			})
		}
	})
}

func (u *UI) drawRobotPolicyTag(label string, warn bool) {
	bg := u.palette.incoming
	fg := u.palette.secondaryText
	border := u.palette.border
	if warn {
		bg = ui.RGB(217, 119, 6).WithAlpha(0.12)
		fg = ui.RGB(217, 119, 6)
		border = ui.RGB(217, 119, 6).WithAlpha(0.35)
	}
	ui.Row().PadSides(1, 6, 1, 6).Radius(4).Background(bg).Border(1, border).Children(func() {
		ui.Text(label).FontSize(textSize(10.5)).Color(fg)
	})
}

func (u *UI) drawRobotCredentialRow(canvas *gfx.Canvas, key, label, displayValue, copyValue string, canReveal, revealed bool, onReset, onToggleReveal func()) {
	ui.Part(key)
	ui.Row().FillWidth().Items(ui.Center).Gap(6).Children(func() {
		ui.Text(label).FontSize(textSize(11)).Weight(gfx.WeightMedium).Muted().Width(88).Ellipsis().Shrink(0)
		ui.Row().Grow(1).MinWidth(0).PadSides(3, 7, 3, 7).Radius(5).
			Background(u.palette.fileCard).Border(1, u.palette.border).Children(func() {
			ui.Text(displayValue).FontSize(textSize(11)).Mono().Ellipsis()
		})
		if canReveal && onToggleReveal != nil {
			ic := Eye
			tip := i18n.T("显示密钥")
			if revealed {
				ic = robotIconEyeOff
				tip = i18n.T("隐藏密钥")
			}
			ui.Part("reveal")
			if u.iconButton(gfx.ID{}, ic, tip, 24).Clicked() {
				onToggleReveal()
			}
		}
		ui.Part("copy")
		if ui.Button(i18n.T("复制")).XSmall().Outline().Clicked() {
			u.copyRobotClipboard(canvas, copyValue, label)
		}
		if onReset != nil {
			resetTip := i18n.T("重置") + label
			if u.state.Settings.Language == "en" {
				resetTip = i18n.T("重置") + " " + label
			}
			ui.Part("reset")
			if u.iconButton(gfx.ID{}, RefreshCw, resetTip, 24).Clicked() {
				onReset()
			}
		}
	})
}

func (u *UI) drawRobotFormBody() {
	m := &u.robotModal
	if m.formErr != "" {
		ui.Row().FillWidth().PadSides(7, 10, 7, 10).Radius(6).
			Background(u.palette.danger.WithAlpha(0.10)).Border(1, u.palette.danger.WithAlpha(0.3)).Children(func() {
			ui.Wrap(m.formErr).FontSize(textSize(12)).Color(u.palette.danger)
		})
	}

	// Name & description
	ui.Column().FillWidth().Gap(5).Children(func() {
		ui.Text(i18n.T("机器人名称 *")).FontSize(textSize(12)).Weight(gfx.WeightMedium)
		ui.TextField(&m.nameField, i18n.T("机器人名称"), i18n.T("例如：GitLab 发布通知、Prometheus 告警助手"), ui.WithID(u.ids.robot.nameField)).Height(34)
	})
	ui.Column().FillWidth().Gap(5).Children(func() {
		ui.Text(i18n.T("用途说明（可选）")).FontSize(textSize(12)).Weight(gfx.WeightMedium)
		ui.TextField(&m.descField, i18n.T("用途说明"), i18n.T("简要说明该机器人用于接收哪类系统通知"), ui.WithID(u.ids.robot.descField)).Height(34)
	})

	// Icon & theme color picker (pre-allocated IDs)
	ui.Row().FillWidth().Gap(16).Items(ui.Start).Children(func() {
		ui.Column().Grow(1).Gap(6).Children(func() {
			ui.Text(i18n.T("图标样式")).FontSize(textSize(12)).Weight(gfx.WeightMedium)
			ui.Row().Gap(6).Items(ui.Center).Children(func() {
				activeColor := robotHexColor(m.color, u.theme.Primary)
				for i, opt := range robotIconOptions {
					selected := m.icon == opt.key
					bg := u.palette.fileCard
					fg := u.palette.secondaryText
					border := u.palette.border
					if selected {
						bg = activeColor
						fg = ui.RGB(255, 255, 255)
						border = activeColor
					}
					btn := ui.Row().Size(32, 32).Radius(7).Center().
						Background(bg).Border(1, border).
						HitWith(u.ids.robot.iconIDs[i], i18n.T(opt.label), gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).
						Children(func() {
							ui.Icon(opt.icon).Size(15, 15).Color(fg)
						})
					if btn.Clicked() {
						m.icon = opt.key
					}
				}
			})
		})
		ui.Column().Gap(6).Children(func() {
			ui.Text(i18n.T("主题配色")).FontSize(textSize(12)).Weight(gfx.WeightMedium)
			ui.Row().Gap(7).Items(ui.Center).Height(32).Children(func() {
				for i, hexCol := range domain.RobotColorPresets {
					selected := strings.EqualFold(m.color, hexCol)
					c := robotHexColor(hexCol, u.theme.Primary)
					border := ui.Color{}
					if selected {
						border = u.theme.Foreground
					}
					btn := ui.Row().Size(24, 24).Radius(12).Center().
						Background(c).Border(2, border).
						HitWith(u.ids.robot.colorIDs[i], hexCol, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).
						Children(func() {
							if selected {
								ui.Icon(Check).Size(12, 12).Color(ui.RGB(255, 255, 255))
							}
						})
					if btn.Clicked() {
						m.color = hexCol
					}
				}
			})
		})
	})

	// Security policies box
	ui.Column().FillWidth().Pad(12).Radius(radiusCard).Gap(10).
		Background(u.palette.incoming).Border(1, u.palette.border).Children(func() {
		ui.Text(i18n.T("安全设置（可组合启用）")).FontSize(textSize(12.5)).Weight(gfx.WeightSemibold)

		// 1. HMAC-SHA256 Sign
		ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
			ui.Column().Grow(1).Gap(2).Children(func() {
				ui.Text(i18n.T("加签（HMAC-SHA256，推荐）")).FontSize(textSize(12)).Weight(gfx.WeightMedium)
				ui.Wrap(i18n.T("调用接口需附带 timestamp 与签名 sign，防止调用 ID 泄漏后被恶意刷屏")).FontSize(textSize(11)).Muted()
			})
			ui.Switch(&m.enableSign, "").Hit(u.ids.robot.signSwitch, i18n.T("开启 HMAC 加签"))
		})

		ui.Divider()

		// 2. Keywords
		ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
			ui.Column().Grow(1).Gap(2).Children(func() {
				ui.Text(i18n.T("自定义关键词")).FontSize(textSize(12)).Weight(gfx.WeightMedium)
				ui.Wrap(i18n.T("最多设置 10 个关键词，消息标题或正文需至少包含其中一个才允许发送")).FontSize(textSize(11)).Muted()
			})
			ui.Switch(&m.enableKeyword, "").Hit(u.ids.robot.kwSwitch, i18n.T("开启关键词校验"))
		})
		if m.enableKeyword {
			ui.Row().FillWidth().Items(ui.Center).Gap(8).Children(func() {
				kwField := ui.TextField(&m.keywordField, i18n.T("关键词"), i18n.T("输入关键词按回车添加，例如：告警、发布"), ui.WithID(u.ids.robot.kwInput)).Height(32).Grow(1)
				if namedButton(u.ids.robot.kwAddBtn, i18n.T("添加")).XSmall().Outline().Clicked() || kwField.Submitted() {
					u.addRobotKeywordTag()
				}
			})
			if len(m.keywords) > 0 {
				removeIdx := -1
				ui.Flow().FillWidth().Gap(6).Children(func() {
					for i, kw := range m.keywords {
						var chipID gfx.ID
						if i < len(u.ids.robot.kwChipIDs) {
							chipID = u.ids.robot.kwChipIDs[i]
						}
						chip := ui.Row().PadSides(2, 8, 2, 8).Radius(99).Gap(5).Items(ui.Center).
							Background(u.palette.fileCard).Border(1, u.palette.border).
							HitWith(chipID, i18n.T("移除关键词 ")+kw, gfx.HitOptions{Role: gfx.RoleButton}).
							Children(func() {
								ui.Text(kw).FontSize(textSize(11))
								ui.Icon(u.iconX).Size(11, 11).Color(u.palette.secondaryText)
							})
						if chip.Clicked() {
							removeIdx = i
						}
					}
				})
				if removeIdx >= 0 && removeIdx < len(m.keywords) {
					m.keywords = append(m.keywords[:removeIdx], m.keywords[removeIdx+1:]...)
					ui.Canvas().RequestFrame()
				}
			}
		}

		ui.Divider()

		// 3. IP Whitelist
		ui.Row().FillWidth().Items(ui.Center).Gap(10).Children(func() {
			ui.Column().Grow(1).Gap(2).Children(func() {
				ui.Text(i18n.T("IP 地址（段）白名单")).FontSize(textSize(12)).Weight(gfx.WeightMedium)
				ui.Wrap(i18n.T("仅允许白名单内的来源 IP 发起调用，支持 IPv4 / IPv6 与 CIDR（如 192.168.31.0/24）")).FontSize(textSize(11)).Muted()
			})
			ui.Switch(&m.enableIP, "").Hit(u.ids.robot.ipSwitch, i18n.T("开启 IP 白名单"))
		})
		if m.enableIP {
			ui.TextArea(&m.ipField, i18n.T("IP 白名单"), i18n.T("每行或逗号分隔一个 IP/CIDR，例如：\n127.0.0.1\n192.168.31.0/24"), ui.WithID(u.ids.robot.ipArea)).
				Height(72).FillWidth()
		}

		// Warning when all policies off (zero-allocation whitespace check)
		hasAny := m.enableSign || (m.enableKeyword && len(m.keywords) > 0) || (m.enableIP && hasNonSpaceText(m.ipField.Text()))
		if !hasAny {
			warn := ui.RGB(217, 119, 6)
			ui.Row().FillWidth().PadSides(7, 10, 7, 10).Radius(6).Gap(7).Items(ui.Start).
				Background(warn.WithAlpha(0.10)).Border(1, warn.WithAlpha(0.30)).Children(func() {
				ui.Icon(CircleAlert).Size(14, 14).Color(warn).Shrink(0)
				ui.Wrap(i18n.T("当前未启用附加安全策略，仅通过调用 ID（access_token）校验，建议仅在内网可信环境使用。")).
					FontSize(textSize(11)).Color(warn).Grow(1)
			})
		}
	})

	// Rate limit
	ui.Row().FillWidth().Items(ui.Center).Gap(12).Children(func() {
		ui.Column().Grow(1).Gap(2).Children(func() {
			ui.Text(i18n.T("发送频率上限（条 / 分钟）")).FontSize(textSize(12)).Weight(gfx.WeightMedium)
			ui.Text(i18n.T("防止告警风暴刷屏，默认 20，最高可设为 120")).FontSize(textSize(11)).Muted()
		})
		ui.TextField(&m.rateField, i18n.T("频率上限"), "20", ui.WithID(u.ids.robot.rateInput)).Width(92).Height(32)
	})
}
