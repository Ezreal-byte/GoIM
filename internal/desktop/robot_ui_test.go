package desktop

import (
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
)

func TestRobotMessagesRenderAllFourFormatsAndClickAction(t *testing.T) {
	state := shellTestState(t)
	now := time.Now()
	state.Messages = []domain.Message{
		{
			ID:             "robot-text-1",
			ConversationID: "conv-group",
			SenderID:       "self",
			Kind:           "text",
			Text:           "数据库连接池使用率 91%",
			CreatedAt:      now.Add(-4 * time.Minute),
			Status:         "delivered",
			Robot: &domain.RobotMessage{
				RobotID:       "r1",
				RobotName:     "监控告警",
				AvatarIcon:    "shield",
				AvatarColor:   "#dc2626",
				MentionAll:    true,
				MentionLabels: []string{"@所有人"},
			},
		},
		{
			ID:             "robot-md-1",
			ConversationID: "conv-group",
			SenderID:       "peer-a",
			Kind:           domain.MessageKindRobotMarkdown,
			Text:           "构建成功",
			CreatedAt:      now.Add(-3 * time.Minute),
			Status:         "delivered",
			Robot: &domain.RobotMessage{
				RobotID:     "r2",
				RobotName:   "发布助手",
				AvatarIcon:  "rocket",
				AvatarColor: "#0f766e",
				Markdown: &domain.RobotMarkdownPayload{
					Title: "构建部署成功",
					Text:  "### 构建完成\n- 项目：`goim`\n- 分支：**main**",
				},
			},
		},
		{
			ID:             "robot-card-1",
			ConversationID: "conv-group",
			SenderID:       "self",
			Kind:           domain.MessageKindRobotCard,
			Text:           "版本发布通知",
			CreatedAt:      now.Add(-2 * time.Minute),
			Status:         "sent",
			Robot: &domain.RobotMessage{
				RobotID:     "r2",
				RobotName:   "发布助手",
				AvatarIcon:  "rocket",
				AvatarColor: "#2563eb",
				Card: &domain.RobotCardPayload{
					Title:          "v0.4.0 生产发布完成",
					Text:           "冒烟测试全部通过，P99 **21ms**。",
					HeaderTheme:    "success",
					BtnOrientation: "1",
					Fields: []domain.RobotCardField{
						{Label: "发布环境", Value: "生产集群"},
						{Label: "总耗时", Value: "42 秒"},
					},
					Buttons: []domain.RobotCardButton{
						{Title: "查看日志", ActionURL: "https://ci.local/1024", Style: "primary"},
						{Title: "一键回滚", ActionURL: "https://ci.local/rollback/1024", Style: "danger"},
					},
				},
			},
		},
		{
			ID:             "robot-link-1",
			ConversationID: "conv-group",
			SenderID:       "peer-a",
			Kind:           domain.MessageKindRobotLink,
			Text:           "Q4 压测报告",
			CreatedAt:      now.Add(-time.Minute),
			Status:         "delivered",
			Robot: &domain.RobotMessage{
				RobotID:     "r3",
				RobotName:   "日报机器人",
				AvatarIcon:  "bell",
				AvatarColor: "#7c3aed",
				Link: &domain.RobotLinkPayload{
					Title:      "2026 Q4 系统容量压测报告",
					Text:       "点击查看完整压测指标与扩容建议。",
					MessageURL: "https://docs.local/q4-report",
				},
			},
		},
	}

	var opened []string
	prevOpen := openExternalURL
	prevBG := openLinksInBackground
	openLinksInBackground = false
	openExternalURL = func(target string) error {
		opened = append(opened, target)
		return nil
	}
	t.Cleanup(func() {
		openExternalURL = prevOpen
		openLinksInBackground = prevBG
	})

	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			st := state
			st.Settings.Theme = theme
			h := newShellTestHarnessAtSize(t, st, 1440, 1500)
			h.ui.selected = "conv-group"
			h.ui.refresh()
			h.wake()
			snap := h.snapshot()

			var texts []string
			for _, lbl := range snap.Texts {
				texts = append(texts, lbl.Value)
			}
			joined := strings.Join(texts, "\n")
			for _, want := range []string{
				"此消息由机器人「监控告警」发出",
				"此消息由机器人「发布助手」发出",
				"此消息由机器人「日报机器人」发出",
				"v0.4.0 生产发布完成",
				"生产集群",
				"查看日志",
				"2026 Q4 系统容量压测报告",
			} {
				if !strings.Contains(joined, want) {
					t.Fatalf("[%s] rendered texts missing %q", theme, want)
				}
			}

			// Click ActionCard button & Link card -> triggers safe openExternalURL
			opened = nil
			for _, hit := range snap.Hits {
				if hit.Label == "查看日志" {
					cx := hit.Bounds.X + hit.Bounds.Width/2
					cy := hit.Bounds.Y + hit.Bounds.Height/2
					_ = h.driver.Click(cx, cy)
					break
				}
			}
			if len(opened) != 1 || opened[0] != "https://ci.local/1024" {
				t.Fatalf("[%s] clicking card button opened = %v, want https://ci.local/1024", theme, opened)
			}
		})
	}
}

func TestGroupRobotModalOwnerAndMemberReadOnly(t *testing.T) {
	state := shellTestState(t)
	state.RobotServer = domain.RobotServerStatus{
		Running:      true,
		Port:         47843,
		LANBaseURL:   "http://192.168.1.10:47843",
		LocalBaseURL: "http://127.0.0.1:47843",
	}
	state.GroupRobots = []domain.GroupRobot{
		{
			ID:              "bot-1",
			GroupID:         "group-1",
			Name:            "发布通知助手",
			Description:     "CI/CD 自动播报",
			AvatarIcon:      "rocket",
			AvatarColor:     "#2563eb",
			Enabled:         true,
			CanManage:       true,
			EnableSign:      true,
			RateLimitPerMin: 20,
			WebhookToken:    "goimbot_0123456789abcdef0123456789abcdef",
			WebhookURL:      "http://192.168.1.10:47843/api/v1/robot/send?access_token=goimbot_0123456789abcdef0123456789abcdef",
			LocalWebhookURL: "http://127.0.0.1:47843/api/v1/robot/send?access_token=goimbot_0123456789abcdef0123456789abcdef",
			SignSecret:      "SECabcdef0123456789abcdef0123456789abcdef01234567",
		},
	}

	// Owner clicks chatHeaderMembers -> opens group drawer -> clicks group robots -> sees credentials & add button.
	h := newShellTestHarness(t, state)
	h.ui.selected = "conv-group"
	h.ui.refresh()
	h.wake()
	h.clickID(h.ui.ids.chatHeaderMembers)
	h.clickID(h.ui.ids.memberRobots)
	if !h.ui.robotModal.open {
		t.Fatal("expected group robot modal to open")
	}
	snap := h.snapshot()
	var texts []string
	for _, lbl := range snap.Texts {
		texts = append(texts, lbl.Value)
	}
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"群机器人管理", "发布通知助手", "goimbot_0123456789abcdef0123456789abcdef", "+ 添加机器人"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("owner robot modal missing %q", want)
		}
	}

	// Switch to create form & submit a new robot.
	h.clickID(h.ui.ids.robot.addBtn)
	if h.ui.robotModal.mode != "form" {
		t.Fatalf("expected form mode, got %q", h.ui.robotModal.mode)
	}
	h.ui.robotModal.nameField.SetText("监控助手")
	h.ui.submitRobotForm()
	foundCreate := false
	for _, cmd := range h.backend.commands {
		if cmd.Kind == domain.CreateGroupRobot && cmd.GroupID == "group-1" && cmd.RobotDraft != nil && cmd.RobotDraft.Name == "监控助手" {
			foundCreate = true
		}
	}
	if !foundCreate {
		t.Fatalf("expected CreateGroupRobot command submitted, got %+v", h.backend.commands)
	}

	// Non-owner member sees read-only modal with NO credentials and NO add button.
	memberState := state
	memberState.Groups = []domain.Group{
		{ID: "group-1", Name: "产品讨论组", OwnerID: "peer-a", Members: []string{"peer-a", "self", "peer-b"}},
	}
	memberState.GroupRobots = []domain.GroupRobot{
		{
			ID:          "bot-1",
			GroupID:     "group-1",
			Name:        "发布通知助手",
			Description: "CI/CD 自动播报",
			AvatarIcon:  "rocket",
			AvatarColor: "#2563eb",
			Enabled:     true,
			CanManage:   false,
		},
	}
	hm := newShellTestHarness(t, memberState)
	hm.ui.selected = "conv-group"
	hm.ui.openGroupRobotModal("group-1")
	hm.wake()
	msnap := hm.snapshot()
	if _, hasAdd := hm.findHit(hm.ui.ids.robot.addBtn); hasAdd {
		t.Fatal("non-owner must not see add robot button")
	}
	var mTexts []string
	for _, lbl := range msnap.Texts {
		mTexts = append(mTexts, lbl.Value)
	}
	mJoined := strings.Join(mTexts, "\n")
	if !strings.Contains(mJoined, "发布通知助手") {
		t.Fatalf("member modal missing robot name")
	}
	if strings.Contains(mJoined, "goimbot_") || strings.Contains(mJoined, "SEC") {
		t.Fatalf("member modal must not expose credentials")
	}
}

func TestRobotModalEscapeFeiQHideValidationQuoteAndLinkContextMenu(t *testing.T) {
	state := shellTestState(t)
	now := time.Now()
	state.Messages = append(state.Messages, domain.Message{
		ID:             "robot-link-ctx",
		ConversationID: "conv-group",
		SenderID:       "self",
		Kind:           domain.MessageKindRobotLink,
		Text:           "压测报告",
		CreatedAt:      now,
		Status:         "sent",
		Robot: &domain.RobotMessage{
			RobotID:   "r1",
			RobotName: "日报机器人",
			Link: &domain.RobotLinkPayload{
				Title:      "压测报告详情",
				Text:       "点击查看详情",
				MessageURL: "https://docs.local/report",
			},
		},
	})
	state.GroupRobots = []domain.GroupRobot{
		{
			ID:           "r1",
			GroupID:      "group-1",
			Name:         "日报机器人",
			Enabled:      true,
			CanManage:    true,
			EnableSign:   true,
			WebhookToken: "goimbot_0123456789abcdef0123456789abcdef",
			SignSecret:   "SECabcdef0123456789abcdef0123456789abcdef01234567",
		},
	}

	h := newShellTestHarness(t, state)
	h.ui.selected = "conv-group"
	h.ui.refresh()
	h.wake()

	// M6: quoteMessageSummary uses RobotPreview
	if got := h.ui.quoteMessageSummary(state.Messages[len(state.Messages)-1]); got != "[机器人] [链接] 压测报告详情" {
		t.Fatalf("quoteMessageSummary = %q", got)
	}

	// M5: Right-clicking link card body opens message context menu
	linkHit, ok := h.findHit(h.ui.robotLinkIDs["robot-link-ctx"])
	if !ok {
		t.Fatal("expected pre-registered robotLinkIDs hit on screen")
	}
	if err := h.driver.ClickButton(linkHit.Bounds.X+linkHit.Bounds.Width/2, linkHit.Bounds.Y+linkHit.Bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !h.ui.shellMenu.open || h.ui.shellMenu.target != "robot-link-ctx" {
		t.Fatalf("expected right-click on robot link card body to open message menu, got %+v", h.ui.shellMenu)
	}
	h.ui.closeShellMenu()
	h.wake()

	// H6 + M3 + M4: Open drawer -> open modal -> form validation preserves input -> Escape returns form->list->closes modal WITHOUT closing drawer -> revealed cleared
	h.clickID(h.ui.ids.chatHeaderMembers)
	h.clickID(h.ui.ids.memberRobots)
	h.ui.robotModal.revealed["r1"] = true
	h.clickID(h.ui.ids.robot.addBtn)
	h.ui.robotModal.nameField.SetText("保留的机器人名")
	h.ui.robotModal.enableIP = true
	h.ui.robotModal.ipField.SetText("192.168.1.999")
	h.ui.submitRobotForm()
	if h.ui.robotModal.mode != "form" || h.ui.robotModal.formErr == "" || h.ui.robotModal.nameField.Text() != "保留的机器人名" {
		t.Fatalf("invalid IP should keep form open with error and preserve name, got mode=%q err=%q name=%q",
			h.ui.robotModal.mode, h.ui.robotModal.formErr, h.ui.robotModal.nameField.Text())
	}

	// 1st Escape: form -> list
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if !h.ui.robotModal.open || h.ui.robotModal.mode != "list" || h.ui.drawer != "members" {
		t.Fatalf("1st Escape should return form->list keeping drawer open, got open=%v mode=%q drawer=%q",
			h.ui.robotModal.open, h.ui.robotModal.mode, h.ui.drawer)
	}
	// 2nd Escape: closes modal, keeps drawer open, and clears revealed secrets!
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if h.ui.robotModal.open || h.ui.drawer != "members" {
		t.Fatalf("2nd Escape should close modal without closing drawer, got open=%v drawer=%q",
			h.ui.robotModal.open, h.ui.drawer)
	}
	if len(h.ui.robotModal.revealed) != 0 {
		t.Fatalf("closing robot modal must clear revealed secrets, got %+v", h.ui.robotModal.revealed)
	}

	// M2: FeiQ group must NOT render the group robots button in drawer
	feiqState := shellTestState(t)
	feiqState.Groups = []domain.Group{
		{ID: "feiq-1", Name: "飞秋群", OwnerID: "self", Transport: domain.TransportIPMSG, Members: []string{"self", "peer-a"}},
	}
	feiqState.Conversations = []domain.Conversation{
		{ID: "group:feiq-1", Kind: "group", GroupID: "feiq-1", UpdatedAt: now},
	}
	hf := newShellTestHarness(t, feiqState)
	hf.ui.selected = "group:feiq-1"
	hf.ui.drawer = "members"
	hf.ui.refresh()
	hf.wake()
	if _, exists := hf.findHit(hf.ui.ids.memberRobots); exists {
		t.Fatal("FeiQ group drawer must not display group robots button")
	}
}
