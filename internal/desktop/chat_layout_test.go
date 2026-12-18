package desktop

import (
	"errors"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
)

func TestSidebarPinsSearchAndActionsAroundScrollingList(t *testing.T) {
	for _, section := range []string{sectionMessages, sectionContacts} {
		t.Run(section, func(t *testing.T) {
			const height = 700
			state := shellTestState(t)
			state.Settings.LastSection = section
			for i := 0; i < 24; i++ {
				id := "extra-" + intString(i)
				state.Peers = append(state.Peers, domain.Peer{ID: id, Name: id, Online: true})
				state.Conversations = append(state.Conversations, domain.Conversation{ID: id, Kind: "direct", PeerID: id})
			}
			h := newShellTestHarnessAtSize(t, state, 1000, height)
			bounds := func(id gfx.ID) ui.Rect {
				t.Helper()
				hit, ok := h.findHit(id)
				if !ok {
					t.Fatalf("missing sidebar control %v", id)
				}
				return hit.Bounds
			}
			ids := h.ui.ids
			search, list := bounds(ids.sidebarSearch), bounds(ids.sidebarSurface)
			if search.Bottom() > list.Y || search.X != list.X || search.Width != list.Width {
				t.Fatalf("search %v must span the list %v above the results", search, list)
			}
			var actions []gfx.ID
			first := h.ui.convRowIDs["conv-group"]
			if section == sectionContacts {
				actions = append(actions, ids.sidebarRefresh)
				first = ids.selfRow
			} else if list.Bottom() < height-16 {
				t.Fatalf("the conversation list %v must reach the window bottom without a footer", list)
			}
			checkFooter := func() {
				t.Helper()
				for _, id := range actions {
					button := bounds(id)
					if button.Y < list.Bottom() || button.Bottom() < height-16 || button.Bottom() > height {
						t.Fatalf("action %v must stay below list %v at the window bottom", button, list)
					}
				}
			}
			checkFooter()
			before := bounds(first)
			if err := h.driver.Scroll(gfx.ScrollEvent{X: list.X + list.Width/2, Y: list.Y + list.Height/2, DeltaY: 900, Precise: true}); err != nil {
				t.Fatal(err)
			}
			if after, ok := h.findHit(first); ok && after.Bounds == before {
				t.Fatal("the long list did not scroll")
			}
			if bounds(ids.sidebarSearch) != search {
				t.Fatal("the search field moved with the results")
			}
			checkFooter()
			h.typeInto(ids.sidebarSearch, "no matching sidebar entry")
			checkFooter()
		})
	}
}

type testWindowGeometry struct {
	frame   ui.Rect
	sizes   [][2]int
	err     error
	topmost bool
}

func (window *testWindowGeometry) Frame() (ui.Rect, bool) {
	return window.frame, true
}

func (window *testWindowGeometry) SetSize(width, height int) error {
	window.sizes = append(window.sizes, [2]int{width, height})
	if window.err == nil {
		window.frame.Width, window.frame.Height = float32(width), float32(height)
	}
	return window.err
}

func (window *testWindowGeometry) SetAlwaysOnTop(enabled bool) error {
	if window.err != nil {
		return window.err
	}
	window.topmost = enabled
	return nil
}

func (window *testWindowGeometry) AlwaysOnTop() bool {
	return window.topmost
}

func TestMainTitlebarPinUsesNativeAlwaysOnTop(t *testing.T) {
	harness := newChatSurfaceHarness(t, shellTestState(t), 1000, 700)
	window := &testWindowGeometry{frame: ui.Rect{Width: 1000, Height: 700}}
	harness.ui.attachNativeWindow(window)
	harness.settle()

	if !harness.hasHit(harness.ui.ids.mainPin) {
		t.Fatal("main window pin is missing from the titlebar")
	}
	harness.clickID(harness.ui.ids.mainPin)
	if !window.topmost || !harness.ui.mainPinned {
		t.Fatalf("main pin state = native:%v ui:%v", window.topmost, harness.ui.mainPinned)
	}
	harness.clickID(harness.ui.ids.mainPin)
	if window.topmost || harness.ui.mainPinned {
		t.Fatalf("main pin did not toggle off: native:%v ui:%v", window.topmost, harness.ui.mainPinned)
	}
}

// chatSurfaceConfig drives drawMainBody, the splitter hooks and the viewer hooks
// as root wires them into the shell. Panel sections and modal overlays are
// outside these component tests.
func chatSurfaceConfig(shell *UI) app.Config {
	config := shell.Config()
	config.Paint = func(canvas *gfx.Canvas, size ui.Size) {
		shell.theme = themeForName(shell.state.Settings.Theme)
		shell.palette = paletteFor(shell.theme, shell.state.Settings.ColorScheme)
		bounds := ui.Rect{Width: size.Width, Height: size.Height}
		canvas.Fill(bounds, shell.palette.rail)
		shell.focusedID = canvas.Focused()
		title := min(titlebarHeight, bounds.Height)
		body := ui.Rect{
			Y: title, Width: bounds.Width,
			Height: max(bounds.Height-title, 0),
		}
		shell.lastBody = body
		shell.drawTitlebar(canvas, ui.Rect{Width: bounds.Width, Height: title})
		shell.drawMainBody(canvas, body)
		shell.hover.Paint(canvas, shell.theme, body, components.TooltipOptions{Layer: 55}, 0)
		shell.drawOverlays(canvas, bounds)
		shell.drawChatImageViewer(canvas)
	}
	config.OnKey = func(event gfx.KeyEvent) gfx.EventResult {
		if result, handled := shell.chatOverlayKey(event); handled {
			return result
		}
		return gfx.EventResult{}
	}
	config.OnShortcut = func(event gfx.KeyEvent) gfx.EventResult {
		if result, handled := shell.chatOverlayShortcut(event); handled {
			return result
		}
		return gfx.EventResult{}
	}
	config.OnScroll = func(event gfx.ScrollEvent) gfx.EventResult {
		if result, handled := shell.chatOverlayWheel(event); handled {
			return result
		}
		return gfx.EventResult{}
	}
	config.OnMaximize = shell.setWindowMaximized
	return config
}

func newChatSurfaceHarness(t *testing.T, state domain.State, width, height int) *shellTestHarness {
	t.Helper()
	backend := newShellTestBackend(state)
	shell := New(backend)
	config := chatSurfaceConfig(shell)
	config.Width, config.Height = width, height
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		shell.Close()
		t.Fatal(err)
	}
	harness := &shellTestHarness{t: t, ui: shell, backend: backend, driver: driver}
	shell.invalidator.Invalidate()
	t.Cleanup(shell.Close)
	t.Cleanup(driver.Close)
	return harness
}

func (harness *shellTestHarness) dragID(id gfx.ID, dx, dy float32) {
	harness.t.Helper()
	hit, ok := harness.findHit(id)
	if !ok {
		harness.t.Fatalf("control %v is not on screen", id)
	}
	x := hit.Bounds.X + hit.Bounds.Width/2
	y := hit.Bounds.Y + hit.Bounds.Height/2
	if err := harness.driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		harness.t.Fatal(err)
	}
	if err := harness.driver.Move(x+dx, y+dy); err != nil {
		harness.t.Fatal(err)
	}
	if err := harness.driver.Release(x+dx, y+dy, gfx.PointerButtonPrimary); err != nil {
		harness.t.Fatal(err)
	}
}

func (harness *shellTestHarness) dragLabel(label string, dx, dy float32) {
	harness.t.Helper()
	hit, ok := harness.findHitLabel(label)
	if !ok {
		harness.t.Fatalf("control %q is not on screen", label)
	}
	x := hit.Bounds.X + hit.Bounds.Width/2
	y := hit.Bounds.Y + hit.Bounds.Height/2
	if err := harness.driver.Press(x, y, gfx.PointerButtonPrimary); err != nil {
		harness.t.Fatal(err)
	}
	if err := harness.driver.Move(x+dx, y+dy); err != nil {
		harness.t.Fatal(err)
	}
	if err := harness.driver.Release(x+dx, y+dy, gfx.PointerButtonPrimary); err != nil {
		harness.t.Fatal(err)
	}
}

func TestChatSidebarSplitterDragsAndMovesWithKeyboard(t *testing.T) {
	harness := newChatSurfaceHarness(t, shellTestState(t), 1440, 960)
	surface := harness.ui.surface
	hit, ok := harness.findHitLabel("调整联系人和聊天区域宽度")
	if !ok {
		t.Fatal("sidebar splitter is missing")
	}
	if hit.Bounds.Width < chatSplitterExtent-0.01 {
		t.Fatalf("sidebar splitter is %.1fpx wide, want at least %.0f", hit.Bounds.Width, chatSplitterExtent)
	}

	before := surface.sidebar.Pos
	harness.dragLabel("调整联系人和聊天区域宽度", 64, 0)
	if surface.sidebar.Pos <= before+40 {
		t.Fatalf("sidebar drag moved %.1fpx, want about 64px", surface.sidebar.Pos-before)
	}
	if surface.sidebar.Pos > chatSidebarMaxWidth {
		t.Fatalf("sidebar width %.1f exceeds its maximum %.0f", surface.sidebar.Pos, chatSidebarMaxWidth)
	}

	boundary := harness.ui.chatSidebarBoundary()
	search, ok := harness.findHit(harness.ui.ids.sidebarSearch)
	if !ok || search.Bounds.X < railWidth || search.Bounds.X+search.Bounds.Width > boundary+0.01 {
		t.Fatalf("sidebar search escaped the resized sidebar: %+v, boundary %.1f", search.Bounds, boundary)
	}
	header, ok := harness.findHit(harness.ui.ids.chatHeaderFile)
	if !ok || header.Bounds.X < boundary {
		t.Fatalf("chat controls did not follow the sidebar: %+v, boundary %.1f", header.Bounds, boundary)
	}

	harness.clickLabel("调整联系人和聊天区域宽度")
	before = surface.sidebar.Pos
	if err := harness.driver.Key(gfx.KeyLeft, 0); err != nil {
		t.Fatal(err)
	}
	if surface.sidebar.Pos != before-16 {
		t.Fatalf("sidebar keyboard step moved %.1fpx, want 16", surface.sidebar.Pos-before)
	}

	harness.dragLabel("调整联系人和聊天区域宽度", chatSidebarMinWidth-surface.sidebar.Pos-40, 0)
	if surface.sidebar.Pos != chatSidebarMinWidth {
		t.Fatalf("sidebar did not clamp at its minimum: %.1f", surface.sidebar.Pos)
	}
	requireShellLayout(t, harness.snapshot())
	harness.dragLabel("调整联系人和聊天区域宽度", chatSidebarMaxWidth-surface.sidebar.Pos+40, 0)
	if surface.sidebar.Pos != chatSidebarMaxWidth {
		t.Fatalf("sidebar did not clamp at its maximum: %.1f", surface.sidebar.Pos)
	}
	requireShellLayout(t, harness.snapshot())

	if err := harness.driver.Resize(1000, 700); err != nil {
		t.Fatal(err)
	}
	harness.settle()
	if harness.ui.lastChat.Width < chatWorkspaceMinWidth-0.01 {
		t.Fatalf("chat workspace shrank to %.1f, want at least %.0f",
			harness.ui.lastChat.Width, chatWorkspaceMinWidth)
	}
	if surface.sidebar.Pos > chatSidebarMaxWidth ||
		surface.sidebar.Pos < chatSidebarMinWidth {
		t.Fatalf("sidebar escaped its bounds after resize: %.1f", surface.sidebar.Pos)
	}
	requireShellLayout(t, harness.snapshot())
}

func TestFilesDrawerKeepsNormalWindowGeometry(t *testing.T) {
	harness := newChatSurfaceHarness(t, shellTestState(t), 1440, 960)
	harness.ui.selected = "conv-group"
	window := &testWindowGeometry{frame: ui.Rect{Width: 1440, Height: 960}}
	harness.ui.attachNativeWindow(window)
	harness.ui.toggleFilesPane()
	if len(window.sizes) != 0 {
		t.Fatalf("open sizes = %v", window.sizes)
	}
	harness.ui.toggleFilesPane()
	if len(window.sizes) != 0 {
		t.Fatalf("close sizes = %v", window.sizes)
	}
}

func TestFilesPaneDoesNotResizeMaximizedOrFullscreenWindow(t *testing.T) {
	harness := newChatSurfaceHarness(t, shellTestState(t), 1440, 960)
	harness.ui.selected = "conv-group"
	window := &testWindowGeometry{frame: ui.Rect{Width: 1920, Height: 1040}}
	harness.ui.attachNativeWindow(window)
	harness.ui.setWindowMaximized(true)
	harness.ui.toggleFilesPane()
	if len(window.sizes) != 0 {
		t.Fatalf("maximized window sizes = %v", window.sizes)
	}
	harness.ui.closeDrawer()
	harness.ui.setWindowMaximized(false)
	harness.ui.setWindowFullscreen(true)
	harness.ui.toggleFilesPane()
	if len(window.sizes) != 0 {
		t.Fatalf("fullscreen window sizes = %v", window.sizes)
	}
}

func TestFilesPaneSizeFailureLeavesTheWindowAlone(t *testing.T) {
	harness := newChatSurfaceHarness(t, shellTestState(t), 1440, 960)
	harness.ui.selected = "conv-group"
	window := &testWindowGeometry{frame: ui.Rect{Width: 1440, Height: 960}, err: errors.New("resize failed")}
	harness.ui.attachNativeWindow(window)
	harness.ui.toggleFilesPane()
	if len(window.sizes) != 0 {
		t.Fatalf("drawer attempted native resize: sizes=%v", window.sizes)
	}
}

func TestChatHistorySplitterKeepsBothPanesUsable(t *testing.T) {
	harness := newChatSurfaceHarness(t, shellTestState(t), 1440, 960)
	surface := harness.ui.surface
	if _, ok := harness.findHitLabel("调整聊天记录和输入框高度"); !ok {
		t.Fatal("history/composer splitter is missing")
	}
	initial := surface.history.Pos
	if initial <= chatHistoryMinHeight {
		t.Fatalf("initial history pane is %.1fpx, want above the minimum", initial)
	}

	harness.dragLabel("调整聊天记录和输入框高度", 0, -120)
	if surface.history.Pos > initial-100 {
		t.Fatalf("history pane moved %.1fpx, want about -120px", surface.history.Pos-initial)
	}

	harness.dragLabel("调整聊天记录和输入框高度", 0, -10000)
	if surface.history.Pos != chatHistoryMinHeight {
		t.Fatalf("history pane minimum is %.1f, want %.0f", surface.history.Pos, chatHistoryMinHeight)
	}

	harness.dragLabel("调整聊天记录和输入框高度", 0, 10000)
	chat := harness.ui.lastChat
	if chat.Y != titlebarHeight || chat.Bottom() != 960-workspaceInset || chat.Right() != 1440-workspaceInset {
		t.Fatalf("chat bounds do not respect the title bar and workspace insets: %+v", chat)
	}
	maxHistory := chat.Height - chatHeaderExtent - chatSplitterExtent - chatComposerMinHeight
	if surface.history.Pos != maxHistory {
		t.Fatalf("history pane maximum is %.1f, want %.0f", surface.history.Pos, maxHistory)
	}

	harness.clickLabel("调整聊天记录和输入框高度")
	if err := harness.driver.Key(gfx.KeyHome, 0); err != nil {
		t.Fatal(err)
	}
	if surface.history.Pos != chatHistoryMinHeight {
		t.Fatalf("Home did not reach the history minimum: %.1f", surface.history.Pos)
	}
	if err := harness.driver.Key(gfx.KeyEnd, 0); err != nil {
		t.Fatal(err)
	}
	if surface.history.Pos != maxHistory {
		t.Fatalf("End did not reach the history maximum: %.1f", surface.history.Pos)
	}

	harness.clickID(harness.ui.ids.chatHeaderSearch)
	harness.settle()
	searchMax := maxHistory - chatSearchExtent
	if surface.history.Pos != searchMax {
		t.Fatalf("search did not make room in the history pane: %.1f, want %.1f",
			surface.history.Pos, searchMax)
	}
	requireShellLayout(t, harness.snapshot())
	harness.clickID(harness.ui.ids.chatSearchClose)
	harness.settle()
	if surface.history.Pos != maxHistory {
		t.Fatalf("closing search did not restore the history pane: %.1f, want %.1f", surface.history.Pos, maxHistory)
	}

	editor, ok := harness.chatEditorHit()
	if !ok || editor.Bounds.Height < 40 {
		t.Fatalf("composer editor is not usable at the splitter limit: %+v", editor.Bounds)
	}
	requireShellLayout(t, harness.snapshot())
}

func TestChatComposerResizesAndKeepsTheManualHeight(t *testing.T) {
	harness := newShellTestHarnessAtSize(t, shellTestState(t), 1440, 850)
	shell := harness.ui
	resize := func(width, height int) {
		t.Helper()
		if err := harness.driver.Resize(width, height); err != nil {
			t.Fatal(err)
		}
		harness.settle()
		requireShellLayout(t, harness.snapshot())
	}
	initial := shell.composerBox.Rect().Height
	resize(1000, 700)
	compact := shell.composerBox.Rect().Height
	if compact >= initial || compact < chatComposerMinHeight {
		t.Fatalf("composer did not adapt to the shorter window: %.1f -> %.1f", initial, compact)
	}
	toolbar, toolbarOK := harness.findHit(shell.ids.chatEmoji)
	editor, editorOK := harness.chatEditorHit()
	send, sendOK := harness.findHit(shell.ids.chatSend)
	if !toolbarOK || !editorOK || !sendOK || !send.Disabled ||
		toolbar.Bounds.Bottom() > editor.Bounds.Y || editor.Bounds.Bottom() > send.Bounds.Y {
		t.Fatalf("expected toolbar, editor and disabled send button in order: %+v, %+v, %+v", toolbar, editor, send)
	}
	harness.dragLabel("调整聊天记录和输入框高度", 0, -48)
	manual := shell.composerBox.Rect().Height
	if manual <= compact {
		t.Fatalf("drag did not grow the editor: %.1f -> %.1f", compact, manual)
	}
	resize(1440, 960)
	if height := shell.composerBox.Rect().Height; height < manual-1 || height > manual+1 {
		t.Fatalf("window resize moved the manual composer height: %.1f -> %.1f", manual, height)
	}
	harness.typeIntoLabel("消息输入框", "版式检查")
	if send, ok := harness.findHit(shell.ids.chatSend); !ok || send.Disabled {
		t.Fatal("typing a draft did not enable the send button")
	}
	harness.clickID(shell.ids.chatSend)
	if command, ok := findShellCommand(harness.backend.commandLog(), domain.SendText); !ok || command.Text != "版式检查" {
		t.Fatalf("clicking Send did not submit the draft: %+v", command)
	}
}

func TestChatFilesInspectorDocksBesideUsableChat(t *testing.T) {
	harness := newChatSurfaceHarness(t, shellTestState(t), 1440, 960)
	harness.clickID(harness.ui.ids.chatHeaderFile)
	harness.settle()
	if harness.ui.drawer != "files" {
		t.Fatalf("files drawer = %q, want docked files pane", harness.ui.drawer)
	}
	surface := harness.ui.surface
	pane := surface.filesPane
	if pane.Width < chatFilesMinWidth || pane.Width > 420 {
		t.Fatalf("docked pane width %.1f is outside %.0f..%.0f", pane.Width, chatFilesMinWidth, chatFilesMaxWidth)
	}
	if pane.X+pane.Width > 1440.01 || pane.Y < titlebarHeight {
		t.Fatalf("docked pane is outside the content area: %+v", pane)
	}

	header, ok := harness.findHit(harness.ui.ids.chatHeaderFile)
	if !ok || header.Bounds.Right() > pane.X {
		t.Fatalf("inspector overlaps the chat header: %+v vs %+v", header.Bounds, pane)
	}
	editor, ok := harness.chatEditorHit()
	if !ok || editor.Bounds.Right() > pane.X {
		t.Fatalf("inspector overlaps the composer: %+v vs %+v", editor.Bounds, pane)
	}
	search, ok := harness.findHit(harness.ui.ids.fileSearch)
	if !ok || search.Bounds.X < pane.X || search.Bounds.X+search.Bounds.Width > pane.X+pane.Width+0.01 {
		t.Fatalf("file search is outside the docked pane: %+v vs %+v", search.Bounds, pane)
	}

	harness.clickID(harness.ui.fileRowIDs["file-1"])
	harness.settle()
	if harness.ui.activeFileID != "file-1" || !harness.hasText("文件详情") {
		t.Fatal("docked pane did not show the selected file detail")
	}
	if err := harness.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	harness.settle()
	if harness.ui.activeFileID != "" || !harness.hasText("聊天文件") {
		t.Fatal("Escape did not return file detail to the docked list")
	}
	harness.clickID(harness.ui.fileRowIDs["file-1"])
	harness.settle()
	harness.clickID(harness.ui.ids.fileBack)
	harness.settle()
	if harness.ui.activeFileID != "" {
		t.Fatal("the file detail back button did not return to the list")
	}

	if err := harness.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	harness.settle()
	if harness.ui.drawer != "" || harness.ui.surface.filesPane.Width != 0 {
		t.Fatal("Escape did not close the docked pane and restore the chat column")
	}
	harness.clickID(harness.ui.ids.chatHeaderFile)
	harness.settle()
	harness.clickID(harness.ui.ids.fileClose)
	harness.settle()
	if harness.ui.drawer != "" || harness.ui.surface.filesPane.Width != 0 {
		t.Fatal("the files pane close button did not restore the chat column")
	}
	requireShellLayout(t, harness.snapshot())
}

func TestChatFilesPaneCompressesWhenMaximizedAtMinimumSize(t *testing.T) {
	harness := newChatSurfaceHarness(t, shellTestState(t), 1000, 700)
	if err := harness.driver.SetMaximized(true); err != nil {
		t.Fatal(err)
	}
	if !harness.ui.surface.maximized {
		t.Fatal("maximize state was not reported to the chat surface")
	}
	harness.clickID(harness.ui.ids.chatHeaderFile)
	harness.settle()
	pane := harness.ui.surface.filesPane
	if pane != harness.ui.lastChat {
		t.Fatalf("compact inspector should occupy the workspace: %+v vs %+v", pane, harness.ui.lastChat)
	}
	if harness.hasHit(harness.ui.ids.chatHeaderFile) {
		t.Fatal("compact inspector left hidden chat controls interactive")
	}
	if pane.X+pane.Width > 1000.01 || pane.Y+pane.Height > 700.01 {
		t.Fatalf("maximized pane is outside the window: %+v", pane)
	}
	requireShellLayout(t, harness.snapshot())
}

func TestChatLayoutDarkThemeKeepsPaneAndSplitterHits(t *testing.T) {
	state := shellTestState(t)
	state.Settings.Theme = "dark"
	harness := newChatSurfaceHarness(t, state, 1440, 960)
	harness.clickID(harness.ui.ids.chatHeaderFile)
	harness.settle()
	surface := harness.ui.surface
	if surface.filesPane.Width <= 0 {
		t.Fatal("dark theme did not dock the files pane")
	}
	if _, ok := harness.findHitLabel("调整联系人和聊天区域宽度"); !ok {
		t.Fatal("dark theme lost the sidebar splitter")
	}
	if _, ok := harness.findHitLabel("调整聊天记录和输入框高度"); !ok {
		t.Fatal("dark theme lost the history splitter")
	}
	if !harness.ui.isDark() {
		t.Fatal("dark test state painted with the light palette")
	}
	requireShellLayout(t, harness.snapshot())
}

func BenchmarkChatMainBodyPaint(b *testing.B) {
	now := time.Now()
	state := domain.State{
		Self: domain.Peer{ID: "self", Name: "我", Online: true},
		Peers: []domain.Peer{
			{ID: "peer-a", Name: "Alice", Online: true},
			{ID: "peer-b", Name: "Bob", Online: true},
		},
		Conversations: []domain.Conversation{
			{ID: "conv-a", Kind: "direct", PeerID: "peer-a", Title: "Alice", UpdatedAt: now, Preview: "hello"},
		},
		Messages: []domain.Message{
			{ID: "message-a", ConversationID: "conv-a", SenderID: "peer-a", Kind: "text", Text: "hello", CreatedAt: now, Status: "delivered"},
			{ID: "message-b", ConversationID: "conv-a", SenderID: "self", Kind: "text", Text: "ready", CreatedAt: now.Add(time.Second), Status: "sent"},
		},
		Settings: domain.DefaultSettings(b.TempDir()),
		Revision: 1,
	}
	shell := New(newShellTestBackend(state))
	config := chatSurfaceConfig(shell)
	config.Width, config.Height = 1440, 960
	driver, err := app.NewDriver(config, nil)
	if err != nil {
		shell.Close()
		b.Fatal(err)
	}
	defer driver.Close()
	defer shell.Close()

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		shell.invalidator.Invalidate()
		if err := driver.Pump(); err != nil {
			b.Fatal(err)
		}
	}
}
