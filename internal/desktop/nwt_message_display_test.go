package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	vivaheadless "github.com/vivaui/viva/headless"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

func TestNormalizeDisplayLineBreaks(t *testing.T) {
	tests := []struct {
		name, in, want string
	}{
		{"empty", "", ""},
		{"single cr", "\r", "\n"},
		{"plain", "192.0.2.44 ft.alpha.invalid.example", "192.0.2.44 ft.alpha.invalid.example"},
		{"lf", "a\nb\nc", "a\nb\nc"},
		{"crlf preserved", "第一行  \r\n第二行🙂\n第三行", "第一行  \r\n第二行🙂\n第三行"},
		{"cr before crlf", "a\r\r\nb", "a\n\r\nb"},
		{"invalid utf8 preserved around cr", "\xff\r\xfe", "\xff\n\xfe"},
		{"bare cr", "test-user/PlaceholderPass.80\r192.0.2.44 ft.alpha.invalid.example", "test-user/PlaceholderPass.80\n192.0.2.44 ft.alpha.invalid.example"},
		{"leading cr", "\r192.0.2.44 ft.alpha.invalid.example", "\n192.0.2.44 ft.alpha.invalid.example"},
		{"trailing cr", "192.0.2.44\r", "192.0.2.44\n"},
		{"mixed crlf and bare cr", "a\r\nb\rc\r\nd", "a\r\nb\nc\r\nd"},
		{"vt ff nel ls ps", "\va\fb\u0085c\u2028d\u2029e", "\na\nb\nc\nd\ne"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeDisplayLineBreaks(tc.in); got != tc.want {
				t.Fatalf("normalizeDisplayLineBreaks(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	if allocs := testing.AllocsPerRun(100, func() {
		_ = normalizeDisplayLineBreaks("第一行  \r\n第二行🙂\n第三行")
	}); allocs != 0 {
		t.Fatalf("clean/CRLF string allocated %.1f times, want 0", allocs)
	}
}

func TestNeiwangtongIntranetLinkAndBareCRMessagesRenderCompletely(t *testing.T) {
	// Simulate the stock client splitting a test hostname suffix after a dotted
	// label and emitting RichEdit bare CR (\r) / soft-break VT (\v) line breaks.
	wire1 := `<X_SEND_MSG docver="1"><MSG_ID>101</MSG_ID><RECEIPT>0</RECEIPT><MSG>{` +
		`&quot;app&quot;:&quot;shiyeline&quot;,&quot;type&quot;:&quot;0&quot;,&quot;id&quot;:&quot;0123456789abcdef0123456789abcdef&quot;,` +
		`&quot;dt&quot;:[` +
		`{&quot;txt&quot;:{&quot;t&quot;:&quot;normal&quot;,&quot;v&quot;:&quot;28.管控中心（需配hosts）\r\n\r\n管控中心地址（上海）：&quot;}},` +
		`{&quot;lnk&quot;:{&quot;v&quot;:&quot;https://ft.alpha.invalid&quot;}},` +
		`{&quot;txt&quot;:{&quot;t&quot;:&quot;normal&quot;,&quot;v&quot;:&quot;.example:9080/\r\n管控中心地址（北京）：&quot;}},` +
		`{&quot;lnk&quot;:{&quot;v&quot;:&quot;https://ft.beta.invalid&quot;}},` +
		`{&quot;txt&quot;:{&quot;t&quot;:&quot;normal&quot;,&quot;v&quot;:&quot;.example:9080/\r\n用户名/密码：demo-account/ExamplePass.2025 test-user/PlaceholderPass.80\r192.0.2.41 ft.wire-east.invalid.example\r192.0.2.42 ft.wire-west.invalid.example&quot;}}` +
		`]}</MSG><MSG_TIME>0</MSG_TIME><OFFLINE>0</OFFLINE><HIDE_RECORD>0</HIDE_RECORD></X_SEND_MSG>`
	parsed1, err := neiwangtong.ParseDirectMessage([]byte(wire1))
	if err != nil {
		t.Fatalf("ParseDirectMessage(wire1): %v", err)
	}
	if strings.Contains(parsed1.Text(), ".invalid .example") {
		t.Fatalf("custom intranet domain was split with a space: %q", parsed1.Text())
	}
	if !strings.Contains(parsed1.Text(), "https://ft.alpha.invalid.example:9080/") ||
		!strings.Contains(parsed1.Text(), "https://ft.beta.invalid.example:9080/") {
		t.Fatalf("rejoined test URLs missing: %q", parsed1.Text())
	}
	if strings.ContainsRune(parsed1.Text(), '\r') {
		t.Fatalf("bare CR leaked into decoded message text: %q", parsed1.Text())
	}

	now := time.Now()
	st := shellTestState(t)
	st.Settings.ColorScheme = "light"
	st.Conversations = []domain.Conversation{
		{
			ID: "conv-nwt", Kind: "direct", PeerID: "peer-a", Title: "测试成员-网站组-示例公司",
			UpdatedAt: now,
			// Distinct legacy stored preview with leading bare CR must still show in sidebar.
			Preview: "\r192.0.2.40 ft.sidebar-preview.invalid.example",
		},
	}
	st.Messages = []domain.Message{
		{
			ID: "m1-nwt-wire", ConversationID: "conv-nwt", SenderID: "peer-a", Kind: "text",
			CreatedAt: now.Add(-3 * time.Minute),
			Text:      parsed1.Text(),
		},
		{
			// Distinct persisted legacy message from v0.3.8 with raw bare CR before IP+domain.
			ID: "m2-legacy-cr", ConversationID: "conv-nwt", SenderID: "peer-a", Kind: "text",
			CreatedAt: now.Add(-2 * time.Minute),
			Text:      "\r192.0.2.44 ft.legacy-cr1.invalid.example\r192.0.2.45 ft.legacy-cr2.invalid.example",
		},
		{
			// Distinct persisted legacy message with vertical tab / Unicode line separator.
			ID: "m3-legacy-vt", ConversationID: "conv-nwt", SenderID: "peer-a", Kind: "text",
			CreatedAt: now.Add(-1 * time.Minute),
			Text:      "\v192.0.2.46 ft.legacy-vt.invalid.example\u2028192.0.2.47 ft.legacy-ls.invalid.example",
		},
	}

	h := newShellTestHarness(t, st)
	h.ui.selected = "conv-nwt"
	h.ui.rebuildSelection()
	h.settle()

	// Both split reserved test URLs in m1 must be complete clickable links.
	links := h.messageLinkHits("m1-nwt-wire")
	gotLinks := make(map[string]bool, len(links))
	for _, hit := range links {
		if hit.Role != gfx.RoleLink {
			t.Fatalf("unexpected link role: %+v", hit)
		}
		gotLinks[hit.Label] = true
	}
	for _, want := range []string{
		"https://ft.alpha.invalid.example:9080/",
		"https://ft.beta.invalid.example:9080/",
	} {
		if !gotLinks[want] {
			t.Fatalf("missing complete intranet link hit %q; got %+v", want, links)
		}
	}

	// Verify every distinct hosts line (sidebar preview, wire msg, legacy CR msg,
	// legacy VT/LS msg) renders independently as a clean painted label.
	snap := h.snapshot()
	wantPainted := []string{
		"192.0.2.40 ft.sidebar-preview",
		"192.0.2.41 ft.wire-east.invalid.example",
		"192.0.2.42 ft.wire-west.invalid.example",
		"192.0.2.44 ft.legacy-cr1.invalid.example",
		"192.0.2.45 ft.legacy-cr2.invalid.example",
		"192.0.2.46 ft.legacy-vt.invalid.example",
		"192.0.2.47 ft.legacy-ls.invalid.example",
	}
	for _, needle := range wantPainted {
		found := false
		for _, label := range snap.Texts {
			if strings.Contains(label.Value, needle) && !strings.ContainsAny(label.Value, "\r\v\f\u0085\u2028\u2029") {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected painted line containing %q without embedded control breaks", needle)
		}
	}

	// Sidebar conversationCard on a rebuildPresentation-prepared multiline preview
	// must allocate zero times on Paint.
	conv := h.ui.conversations[0]
	if strings.ContainsAny(conv.Preview, "\r\n\v\f\u0085\u2028\u2029") {
		t.Fatalf("rebuildPresentation left line breaks in sidebar preview: %q", conv.Preview)
	}
	if allocs := testing.AllocsPerRun(50, func() {
		_ = h.ui.conversationCard(conv)
	}); allocs != 0 {
		t.Fatalf("conversationCard allocated %.1f times per frame, want 0", allocs)
	}

	if dir := os.Getenv("GOIM_NWT_DISPLAY_SHOT"); dir != "" {
		backend := newShellTestBackend(st)
		shell := New(backend)
		shell.selected = "conv-nwt"
		shell.rebuildSelection()
		sess, err := vivaheadless.Open(shell.Config(), nil, vivaheadless.Options{Scale: 1})
		if err != nil {
			shell.Close()
			t.Fatal(err)
		}
		defer sess.Close()
		_ = sess.Wait(300 * time.Millisecond)
		if err := sess.Screenshot(filepath.Join(dir, "fixed-nwt-display.png")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRobotAndHistoryControlLineBreaksNormalized(t *testing.T) {
	parsed := parseSafeMarkdown("第一行\v第二行\f第三行\u0085第四行\u2028第五行\u2029第六行")
	if parsed == nil || len(parsed.blocks) == 0 {
		t.Fatal("parseSafeMarkdown produced no blocks")
	}
	joined := parsed.blocks[0].raw
	if strings.ContainsAny(joined, "\r\v\f\u0085\u2028\u2029") {
		t.Fatalf("parseSafeMarkdown retained control line breaks: %q", joined)
	}
	if strings.Count(joined, "\n") != 5 {
		t.Fatalf("parseSafeMarkdown line breaks = %d, want 5: %q", strings.Count(joined, "\n"), joined)
	}

	rawRobot := &domain.RobotMessage{
		RobotName: "运维告警",
		Card: &domain.RobotCardPayload{
			Title:  "告警\v标题",
			Text:   "内容\u2028第二行",
			Fields: []domain.RobotCardField{{Label: "主机\r名", Value: "192.0.2.1\fprod"}},
		},
		Link: &domain.RobotLinkPayload{
			Title: "链接\u0085标题",
			Text:  "摘要\u2029行二",
		},
	}
	norm := normalizeRobotDisplay(rawRobot)
	if norm == rawRobot {
		t.Fatal("expected copy-on-write clone for dirty robot message")
	}
	if rawRobot.Card.Title != "告警\v标题" {
		t.Fatal("normalizeRobotDisplay mutated original state pointer")
	}
	if norm.Card.Title != "告警\n标题" || norm.Card.Fields[0].Label != "主机 名" ||
		norm.Card.Fields[0].Value != "192.0.2.1\nprod" || norm.Link.Title != "链接\n标题" || norm.Link.Text != "摘要\n行二" {
		t.Fatalf("unexpected normalized robot display: %+v", norm)
	}
	if same := normalizeRobotDisplay(norm); same != norm {
		t.Fatal("expected clean robot message to return original pointer without cloning")
	}

	now := time.Now()
	st := shellTestState(t)
	st.Messages = []domain.Message{
		{
			ID: "robot-hist", ConversationID: "conv-group", SenderID: st.Self.ID,
			Kind: domain.MessageKindRobotCard, Text: "兜底", CreatedAt: now,
			Robot: rawRobot,
		},
	}
	hv := newHistoryWindowView(newShellTestBackend(st), "conv-group")
	defer hv.Close()
	if len(hv.all) != 1 || strings.ContainsAny(hv.all[0].text, "\r\v\f\u0085\u2028\u2029") {
		t.Fatalf("history robot preview still contains control line breaks: %+v", hv.all)
	}
}
