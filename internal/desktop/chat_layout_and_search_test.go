package desktop

import (
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
	vivaheadless "github.com/vivaui/viva/headless"

	"goim/internal/domain"
	"goim/internal/i18n"
)

func TestTitlebarCenteredSearchAndTopRightLockSettings(t *testing.T) {
	for _, width := range []int{1440, 1000} {
		h := newShellTestHarnessAtSize(t, shellTestState(t), width, 820)
		ids := h.ui.ids
		if h.hasHit(ids.navTheme) {
			t.Fatalf("[w=%d] duplicate bottom-left appearance button must be removed", width)
		}
		lockHit, okLock := h.findHit(ids.navLock)
		settingsHit, okSettings := h.findHit(ids.navSettings)
		if !okLock || !okSettings {
			t.Fatalf("[w=%d] lock/settings missing from titlebar: lock=%v settings=%v", width, okLock, okSettings)
		}
		if lockHit.Bounds.Bottom() > titlebarHeight || settingsHit.Bounds.Bottom() > titlebarHeight {
			t.Fatalf("[w=%d] lock %v / settings %v must sit in top-right titlebar", width, lockHit.Bounds, settingsHit.Bounds)
		}
		searchHit, okSearch := h.findHit(ids.titleSearch)
		if !okSearch {
			t.Fatalf("[w=%d] titlebar search missing", width)
		}
		if width >= 1400 {
			center := searchHit.Bounds.X + searchHit.Bounds.Width/2
			if math.Abs(float64(center-float32(width)/2)) > 2 {
				t.Fatalf("search center=%.1f, want visual center %.1f", center, float32(width)/2)
			}
		}
		requireShellLayout(t, h.snapshot())

		// Clicking top-right settings opens settings cleanly.
		h.clickID(ids.navSettings)
		if h.ui.section != sectionSettings {
			t.Fatalf("[w=%d] clicking top-right settings did not open settings", width)
		}
	}
}

func TestQuickSwitchSearchesChatHistoryAndJumpsToMessage(t *testing.T) {
	for _, lang := range []string{"zh-CN", "en-US"} {
		t.Run(lang, func(t *testing.T) {
			defer i18n.SetLanguage("zh-CN")
			state := shellTestState(t)
			state.Settings.Language = lang
			now := time.Now()
			state.Messages = append(state.Messages,
				domain.Message{
					ID: "msg-search-direct", ConversationID: "conv-alice", SenderID: "peer-a",
					Kind: "text", Text: "部署密钥已经更新到内部文档 K8S-PROD-99", CreatedAt: now.Add(-2 * time.Minute),
				},
				domain.Message{
					ID: "msg-search-recalled", ConversationID: "conv-alice", SenderID: "peer-a",
					Kind: "text", Text: "K8S-PROD-99 已撤回", Recalled: true, CreatedAt: now.Add(-1 * time.Minute),
				},
			)
			h := newShellTestHarness(t, state)
			h.ui.selectConversation("conv-group")
			h.wake()

			h.clickID(h.ui.ids.titleSearch)
			h.typeInto(h.ui.quickSwitch.field, "K8S-PROD-99")
			q := &h.ui.quickSwitch
			if len(q.messages) != 1 || q.messages[0].messageID != "msg-search-direct" {
				t.Fatalf("[%s] expected 1 non-recalled message hit, got %+v", lang, q.messages)
			}
			snap := h.snapshot()
			requireShellLayout(t, snap)
			if h.hasText("定位消息") || h.hasText("Jump") {
				t.Fatalf("[%s] quickSwitch message row should not render jump button label", lang)
			}
			rowHit, ok := h.findHit(q.messageRows.At(0))
			if !ok {
				t.Fatalf("[%s] missing quickSwitch message row hit", lang)
			}
			foundWhen := false
			for _, txt := range snap.Texts {
				if txt.Value == q.messages[0].when && txt.Bounds.Y >= rowHit.Bounds.Y && txt.Bounds.Bottom() <= rowHit.Bounds.Bottom() {
					rowMid := rowHit.Bounds.Y + rowHit.Bounds.Height/2
					txtMid := txt.Bounds.Y + txt.Bounds.Height/2
					if diff := txtMid - rowMid; diff < -3 || diff > 3 {
						t.Fatalf("[%s] quickSwitch message date not vertically centered: txtMid=%.2f rowMid=%.2f (txt=%+v row=%+v)",
							lang, txtMid, rowMid, txt.Bounds, rowHit.Bounds)
					}
					foundWhen = true
					break
				}
			}
			if !foundWhen {
				t.Fatalf("[%s] missing date %q inside quickSwitch message row", lang, q.messages[0].when)
			}

			// Press Enter to jump straight to conv-alice and highlight msg-search-direct.
			if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if q.open || h.ui.selected != "conv-alice" || h.ui.highlightMessageID != "msg-search-direct" {
				t.Fatalf("[%s] quickSwitch jump state: open=%v selected=%q highlight=%q",
					lang, q.open, h.ui.selected, h.ui.highlightMessageID)
			}
		})
	}
}

func TestChatLayoutLeftAlignedModeAndSettingsPreviewCards(t *testing.T) {
	for _, theme := range []string{"light", "dark"} {
		t.Run(theme, func(t *testing.T) {
			state := shellTestState(t)
			state.Settings.Theme = theme
			now := time.Now()
			state.Messages = append(state.Messages, domain.Message{
				ID: "msg-own-layout", ConversationID: "conv-group", SenderID: state.Self.ID,
				Kind: "text", Text: "这是我发出的飞书左对齐测试消息", Status: "sent", CreatedAt: now.Add(-5 * time.Second),
			})
			h := newShellTestHarness(t, state)
			h.ui.selected = "conv-group"
			h.ui.refresh()
			h.wake()

			// Default split mode: own bubble is to the RIGHT of incoming bubble.
			inSplit, okIn := h.findHit(h.ui.messageIDs["message-1"])
			ownSplit, okOwn := h.findHit(h.ui.messageIDs["msg-own-layout"])
			if !okIn || !okOwn || ownSplit.Bounds.X <= inSplit.Bounds.X+100 {
				t.Fatalf("[%s] split mode expected own bubble on right: in=%v own=%v", theme, inSplit.Bounds, ownSplit.Bounds)
			}

			// Open Settings -> Chat -> click "消息气泡左对齐" preview card.
			h.clickID(h.ui.ids.navSettings)
			h.clickID(h.ui.panels.ids.settingsCategories.At(int(panelSettingsChat)))
			h.settle()
			if !h.hasHit(h.ui.panels.ids.settingsChatLayoutLeft) || !h.hasHit(h.ui.panels.ids.settingsChatLayoutSplit) {
				t.Fatalf("[%s] chat settings missing chat layout preview cards", theme)
			}
			requireShellLayout(t, h.snapshot())

			h.backend.clearCommands()
			h.clickID(h.ui.panels.ids.settingsChatLayoutLeft)
			cmd, found := findShellCommand(h.backend.commandLog(), domain.SetSetting)
			if !found || cmd.Setting != "chat_layout" || cmd.Value != domain.ChatLayoutLeft {
				t.Fatalf("[%s] clicking left-align card command = %+v", theme, cmd)
			}

			// Apply left-aligned layout & return to Messages -> own bubble aligns on LEFT!
			updateTestState(h, func(s *domain.State) { s.Settings.ChatLayout = domain.ChatLayoutLeft })
			h.clickID(h.ui.ids.navMessages)
			h.settle()
			inLeft, _ := h.findHit(h.ui.messageIDs["message-1"])
			ownLeft, _ := h.findHit(h.ui.messageIDs["msg-own-layout"])
			if math.Abs(float64(ownLeft.Bounds.X-inLeft.Bounds.X)) > 2 {
				t.Fatalf("[%s] left-aligned mode expected own bubble X (%.1f) == incoming bubble X (%.1f)",
					theme, ownLeft.Bounds.X, inLeft.Bounds.X)
			}
			// Hover own bubble in left-aligned mode -> hover toolbar floats cleanly without layout issues.
			if err := h.driver.Move(ownLeft.Bounds.X+ownLeft.Bounds.Width/2, ownLeft.Bounds.Y+ownLeft.Bounds.Height/2); err != nil {
				t.Fatal(err)
			}
			h.settle()
			if h.ui.hoverBar.messageID != "msg-own-layout" {
				t.Fatalf("[%s] hover bar did not open on left-aligned own bubble", theme)
			}
			requireShellLayout(t, h.snapshot())
		})
	}
}

func TestUIUXBatch3ScreenshotQA(t *testing.T) {
	dir := os.Getenv("GOIM_BATCH3_SHOTS")
	if dir == "" {
		t.Skip("set GOIM_BATCH3_SHOTS to capture Batch 3 screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	avatarDir := t.TempDir()
	avatarA := writeTestAvatarPNG(t, avatarDir, "a.png", color.RGBA{R: 59, G: 130, B: 246, A: 255})
	avatarB := writeTestAvatarPNG(t, avatarDir, "b.png", color.RGBA{R: 16, G: 185, B: 129, A: 255})

	buildState := func(theme, layout string) domain.State {
		st := shellTestState(t)
		st.Settings.Theme = theme
		st.Settings.ChatLayout = layout
		st.Self.Name = "林晓"
		st.Peers[0].Name = "陈思远"
		st.Peers[0].Avatar = avatarA
		st.Peers[0].ReactionSupported = true
		st.Peers[1].Name = "周明"
		st.Peers[1].Avatar = avatarB
		now := time.Now()
		st.Groups[0].Name = "产品研发群"
		st.Groups[0].Members = []string{st.Self.ID, "peer-a", "peer-b"}
		st.Conversations[0].Title = "产品研发群"
		st.Conversations[0].Unread = 0
		st.Messages = []domain.Message{
			{
				ID: "m1", ConversationID: "conv-group", SenderID: "peer-a", Kind: "text",
				Text: "大家好，新版 GoIM v0.4.0 飞书左对齐模式和全局聊天记录搜索可以开始验收了！", CreatedAt: now.Add(-6 * time.Minute),
			},
			{
				ID: "m2", ConversationID: "conv-group", SenderID: st.Self.ID, Kind: "text",
				Text: "收到！全左侧布局下我的消息自带主题着色，视线不用左右来回扫，阅读长对话舒服很多。", Status: "sent", CreatedAt: now.Add(-4 * time.Minute),
				Reactions: []domain.MessageReaction{
					{Emoji: "👍", PeerIDs: []string{"peer-a", "peer-b"}},
					{Emoji: "🫡", PeerIDs: []string{st.Self.ID}},
				},
			},
			{
				ID: "m3", ConversationID: "conv-group", SenderID: "peer-b", Kind: "text",
				Text: "而且顶栏搜索框严格居中，按 Ctrl+K 也能直接搜到历史聊天记录并定位过去。", CreatedAt: now.Add(-2 * time.Minute),
			},
			{
				ID: "m4", ConversationID: "conv-group", SenderID: st.Self.ID, Kind: "text",
				Text: "左下角重复的外观入口也清理掉了，锁定应用和设置统一收进右上角。", Status: "sent", CreatedAt: now.Add(-1 * time.Minute),
			},
			{
				ID: "m5", ConversationID: "conv-alice", SenderID: "peer-a", Kind: "text",
				Text: "单聊里提到了新版验收清单，Ctrl+K 应该也能直接检索到这条记录。", CreatedAt: now.Add(-3 * time.Minute),
			},
		}
		return st
	}

	openSess := func(theme, layout string) (*UI, *vivaheadless.Session) {
		backend := newShellTestBackend(buildState(theme, layout))
		shell := New(backend)
		shell.selected = "conv-group"
		shell.rebuildSelection()
		sess, err := vivaheadless.Open(shell.Config(), nil, vivaheadless.Options{Scale: 1})
		if err != nil {
			shell.Close()
			t.Fatal(err)
		}
		t.Cleanup(sess.Close)
		_ = sess.Wait(500 * time.Millisecond)
		return shell, sess
	}
	clickID := func(sess *vivaheadless.Session, id gfx.ID) {
		t.Helper()
		for _, hit := range sess.Snapshot().Hits {
			if hit.ID == id {
				if err := sess.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("hit %v not found", id)
	}
	hoverID := func(sess *vivaheadless.Session, id gfx.ID) {
		t.Helper()
		for _, hit := range sess.Snapshot().Hits {
			if hit.ID == id {
				if err := sess.Driver().Move(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("hit %v not found", id)
	}

	// 1. Light Feishu left-aligned chat + centered titlebar + top-right lock/settings + hover bar
	shellL, sessL := openSess("light", domain.ChatLayoutLeft)
	hoverID(sessL, shellL.messageIDs["m4"])
	_ = sessL.Wait(200 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "03-chat-feishu-left-light.png")); err != nil {
		t.Fatal(err)
	}

	// 2. Ctrl+K global search showing Contacts + Groups + Chat History hits
	clickID(sessL, shellL.ids.titleSearch)
	if err := sessL.Driver().Type("验收"); err != nil {
		t.Fatal(err)
	}
	_ = sessL.Wait(150 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "01-titlebar-centered-and-ctrlk-messages.png")); err != nil {
		t.Fatal(err)
	}
	_ = sessL.Driver().Key(gfx.KeyEscape, 0)

	// 3. Settings -> Chat -> visual Chat Layout wireframe preview cards
	clickID(sessL, shellL.ids.navSettings)
	_ = sessL.Wait(100 * time.Millisecond)
	clickID(sessL, shellL.panels.ids.settingsCategories.At(int(panelSettingsChat)))
	_ = sessL.Wait(150 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "02-settings-chat-layout-cards-light.png")); err != nil {
		t.Fatal(err)
	}

	// 4. Settings -> Appearance -> 6 flat standalone themes (no light/dark toggle)
	clickID(sessL, shellL.panels.ids.settingsCategories.At(int(panelSettingsAppearance)))
	_ = sessL.Wait(150 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "06-appearance-settings-6-presets.png")); err != nil {
		t.Fatal(err)
	}

	// 5. Titlebar 3x2 Theme Popover (6 Synergy IM themes, no light/dark mode toggle)
	clickID(sessL, shellL.ids.navMessages)
	_ = sessL.Wait(100 * time.Millisecond)
	clickID(sessL, shellL.ids.titleTheme)
	_ = sessL.Wait(150 * time.Millisecond)
	requireShellLayout(t, sessL.Snapshot())
	if err := sessL.Screenshot(filepath.Join(dir, "05-theme-popover-6-presets.png")); err != nil {
		t.Fatal(err)
	}
	_ = sessL.Driver().Key(gfx.KeyEscape, 0)

	// 6. Dark Feishu left-aligned chat
	shellD, sessD := openSess("dark", domain.ChatLayoutLeft)
	hoverID(sessD, shellD.messageIDs["m4"])
	_ = sessD.Wait(200 * time.Millisecond)
	requireShellLayout(t, sessD.Snapshot())
	if err := sessD.Screenshot(filepath.Join(dir, "04-chat-feishu-left-dark.png")); err != nil {
		t.Fatal(err)
	}
}
