package domain

import "testing"

func TestRobotWebhookConfigEffectivePort(t *testing.T) {
	if got := (RobotWebhookConfig{}).EffectivePort(); got != DefaultRobotWebhookPort {
		t.Fatalf("default port = %d, want %d", got, DefaultRobotWebhookPort)
	}
	if got := (RobotWebhookConfig{Port: 18088}).EffectivePort(); got != 18088 {
		t.Fatalf("custom port = %d, want 18088", got)
	}
	if got := (RobotWebhookConfig{Port: 70000}).EffectivePort(); got != DefaultRobotWebhookPort {
		t.Fatalf("out-of-range port = %d, want default %d", got, DefaultRobotWebhookPort)
	}
}

func TestRobotNormalizers(t *testing.T) {
	if got := NormalizeRobotIcon("ROCKET"); got != "rocket" {
		t.Fatalf("NormalizeRobotIcon = %q, want rocket", got)
	}
	if got := NormalizeRobotIcon("unknown"); got != DefaultRobotIcon {
		t.Fatalf("NormalizeRobotIcon fallback = %q, want %q", got, DefaultRobotIcon)
	}
	if got := NormalizeRobotColor("#0F766E"); got != "#0f766e" {
		t.Fatalf("NormalizeRobotColor = %q, want #0f766e", got)
	}
	if got := NormalizeRobotColor("red"); got != DefaultRobotColor {
		t.Fatalf("NormalizeRobotColor fallback = %q, want %q", got, DefaultRobotColor)
	}
	if got := NormalizeRobotCardTheme("DANGER"); got != "danger" {
		t.Fatalf("NormalizeRobotCardTheme = %q, want danger", got)
	}
	if got := NormalizeRobotCardTheme("weird"); got != "default" {
		t.Fatalf("NormalizeRobotCardTheme fallback = %q, want default", got)
	}
	if got := NormalizeRobotCardButtonStyle("PRIMARY"); got != "primary" {
		t.Fatalf("NormalizeRobotCardButtonStyle = %q, want primary", got)
	}
	if got := NormalizeRobotButtonOrientation("0"); got != "0" {
		t.Fatalf("NormalizeRobotButtonOrientation = %q, want 0", got)
	}
	if got := NormalizeRobotButtonOrientation("other"); got != "1" {
		t.Fatalf("NormalizeRobotButtonOrientation fallback = %q, want 1", got)
	}
}

func TestRobotMessageHelpersAndClone(t *testing.T) {
	msg := Message{
		ID:   "m1",
		Kind: MessageKindRobotCard,
		Text: "发布完成",
		Robot: &RobotMessage{
			RobotID:        "r1",
			RobotName:      "发布助手",
			AvatarIcon:     "rocket",
			AvatarColor:    "#2563eb",
			MentionAll:     false,
			MentionPeerIDs: []string{"p1"},
			MentionLabels:  []string{"@张三"},
			Card: &RobotCardPayload{
				Title:       "v1.0 发布",
				Text:        "构建通过",
				HeaderTheme: "success",
				Fields:      []RobotCardField{{Label: "环境", Value: "生产"}},
				Buttons:     []RobotCardButton{{Title: "日志", ActionURL: "https://ci.local/1", Style: "primary"}},
			},
		},
	}
	if !msg.IsRobot() {
		t.Fatal("expected IsRobot to be true")
	}
	if !msg.MentionsPeer("p1") || msg.MentionsPeer("p2") {
		t.Fatalf("unexpected MentionsPeer results")
	}
	if got := msg.Robot.NoticeBanner(); got != "此消息由机器人「发布助手」发出" {
		t.Fatalf("NoticeBanner = %q", got)
	}
	if got := (&RobotMessage{}).NoticeBanner(); got != "此消息由机器人发出" {
		t.Fatalf("empty NoticeBanner = %q", got)
	}
	if got := msg.RobotPreview(); got != "[机器人] [卡片] v1.0 发布" {
		t.Fatalf("RobotPreview = %q", got)
	}
	if !containsSubstring(msg.RobotSearchText(), "发布助手") || !containsSubstring(msg.RobotSearchText(), "生产") {
		t.Fatalf("RobotSearchText = %q", msg.RobotSearchText())
	}
	copyText := msg.RobotCopyText()
	for _, want := range []string{"v1.0 发布", "构建通过", "环境: 生产", "日志 https://ci.local/1"} {
		if !containsSubstring(copyText, want) {
			t.Fatalf("RobotCopyText missing %q in %q", want, copyText)
		}
	}

	cloned := msg.Robot.Clone()
	cloned.Card.Fields[0].Value = "mutated"
	cloned.MentionPeerIDs[0] = "p9"
	if msg.Robot.Card.Fields[0].Value != "生产" || msg.Robot.MentionPeerIDs[0] != "p1" {
		t.Fatal("RobotMessage.Clone did not deep copy slices")
	}

	state := State{
		GroupRobots: []GroupRobot{
			{ID: "r1", GroupID: "g1", Name: "Bot1"},
			{ID: "r2", GroupID: "g2", Name: "Bot2"},
		},
	}
	got := state.RobotsForGroup("g1")
	if len(got) != 1 || got[0].ID != "r1" {
		t.Fatalf("RobotsForGroup(g1) = %+v", got)
	}
}

func containsSubstring(s, sub string) bool {
	return len(sub) == 0 || len(s) >= len(sub) && indexString(s, sub) >= 0
}

func indexString(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
