package desktop

import (
	"math"
	"testing"

	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
)

func TestSidebarSearchMatchesPeerIP(t *testing.T) {
	state := shellTestState(t)
	state.Peers[2].Address = "18.49.0.7:47842"
	h := newShellTestHarness(t, state)
	h.clickID(h.ui.ids.navContacts)
	h.typeInto(h.ui.ids.sidebarSearch, "18.49")
	if !h.hasHit(h.ui.peerRowIDs["peer-c"]) || h.hasHit(h.ui.peerRowIDs["peer-a"]) || h.hasHit(h.ui.peerRowIDs["peer-b"]) {
		t.Fatal("contact search did not filter by the peer's IP")
	}
	h.replaceFieldText(h.ui.ids.sidebarSearch, "18.49", "192.168.1.21")
	if !h.hasHit(h.ui.peerRowIDs["peer-b"]) || h.hasHit(h.ui.peerRowIDs["peer-a"]) {
		t.Fatal("a full IP did not find exactly its contact")
	}
	h.replaceFieldText(h.ui.ids.sidebarSearch, "192.168.1.21", "7331")
	if h.hasHit(h.ui.peerRowIDs["peer-a"]) || h.hasHit(h.ui.peerRowIDs["peer-b"]) {
		t.Fatal("the port matched as part of the IP")
	}
	if !h.hasText("换一个昵称、分组名称或 IP 试试。") {
		t.Fatal("the empty search did not mention IP")
	}

	h.clickID(h.ui.ids.navMessages)
	h.replaceFieldText(h.ui.ids.sidebarSearch, "7331", "192.168.1.20")
	if !h.hasHit(h.ui.convRowIDs["conv-alice"]) || h.hasHit(h.ui.convRowIDs["conv-group"]) {
		t.Fatal("conversation search did not match the direct peer's IP")
	}
}

func TestTitlebarHoldsStatusSearchAndShellActions(t *testing.T) {
	h := newShellTestHarness(t, shellTestState(t))
	bounds := func(id gfx.ID) gfx.Rect {
		t.Helper()
		hit, ok := h.findHit(id)
		if !ok {
			t.Fatalf("titlebar control %v is missing", id)
		}
		if hit.Bounds.Bottom() > titlebarHeight {
			t.Fatalf("control %v at %v is outside the titlebar", id, hit.Bounds)
		}
		return hit.Bounds
	}
	ids := h.ui.ids
	lan, search := bounds(ids.titleLAN), bounds(ids.titleSearch)
	connect, create, pin := bounds(ids.titleConnect), bounds(ids.titleCreate), bounds(ids.mainPin)
	var wordmark gfx.Rect
	for _, label := range h.snapshot().Texts {
		if label.Value == "GoIM" && label.Bounds.Bottom() <= titlebarHeight {
			wordmark = label.Bounds
		}
	}
	if wordmark.Width == 0 || lan.X < wordmark.Right() || lan.X-wordmark.Right() > 24 {
		t.Fatalf("LAN status %v does not follow the GoIM wordmark %v", lan, wordmark)
	}
	if search.X < lan.Right()+24 || connect.X < search.Right()+24 {
		t.Fatalf("search %v is not set apart between status %v and actions %v", search, lan, connect)
	}
	if middle := search.X + search.Width/2; math.Abs(float64(middle-1440/2)) > 2 {
		t.Fatalf("search %v (center=%.1f) is not visually centered in 1440px titlebar", search, middle)
	}
	themeBtn := bounds(ids.titleTheme)
	lockBtn := bounds(ids.navLock)
	settingsBtn := bounds(ids.navSettings)
	if create.X < connect.Right() || themeBtn.X < create.Right() || lockBtn.X < themeBtn.Right() ||
		settingsBtn.X < lockBtn.Right() || pin.X < settingsBtn.Right() || pin.X-settingsBtn.Right() > 8 {
		t.Fatalf("connect %v, create %v, theme %v, lock %v, settings %v must sit just left of pin %v",
			connect, create, themeBtn, lockBtn, settingsBtn, pin)
	}
	if h.hasHit(ids.navTheme) {
		t.Fatal("left rail should no longer expose duplicate appearance button")
	}
	if h.hasHit(ids.sidebarRefresh) {
		t.Fatal("the messages sidebar kept a footer action")
	}
	requireShellLayout(t, h.snapshot())

	h.clickID(ids.titleConnect)
	if !h.ui.connectOpen {
		t.Fatal("the titlebar connect action did not open the connect dialog")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.clickID(ids.titleCreate)
	if !h.ui.compose.open || h.ui.compose.mode != "create" {
		t.Fatal("the titlebar create action did not open group creation")
	}
}

func TestTitlebarActionsHideWhileLocked(t *testing.T) {
	state := shellTestState(t)
	state.Settings.HasLockPassword = true
	h := newShellTestHarness(t, state)
	h.clickID(h.ui.ids.titleSearch)
	if !h.ui.quickSwitch.open {
		t.Fatal("the titlebar search did not open the quick switcher")
	}
	state.Locked = true
	state.Revision++
	h.publish(state)
	h.settle()
	if h.ui.quickSwitch.open {
		t.Fatal("locking left the quick switcher open")
	}
	for _, id := range []gfx.ID{h.ui.ids.titleSearch, h.ui.ids.titleConnect, h.ui.ids.titleCreate} {
		if h.hasHit(id) {
			t.Fatalf("locked titlebar exposed %v", id)
		}
	}
	if !h.hasHit(h.ui.ids.titleLAN) || !h.hasHit(h.ui.ids.mainPin) {
		t.Fatal("locked titlebar lost its status or pin")
	}
}

func TestQuickSwitchFindsContactsAndGroups(t *testing.T) {
	state := shellTestState(t)
	state.Peers[3].Address = "18.49.2.5:47842"
	h := newShellTestHarness(t, state)
	q := &h.ui.quickSwitch
	handled, err := h.driver.ShortcutChord(gfx.ModifierControl, 'k')
	if err != nil {
		t.Fatal(err)
	}
	if !handled || !q.open || h.snapshot().Focused != q.field {
		t.Fatal("Ctrl+K did not open the quick switcher with its field focused")
	}
	if !h.hasText("联系人") || !h.hasText("群聊") || !h.hasText("最近联系") ||
		len(q.peers) != 1 || q.peers[0].ID != "peer-a" || len(q.groups) != 1 {
		t.Fatalf("an empty query must list recent contacts and groups: %+v %+v", q.peers, q.groups)
	}
	requireShellLayout(t, h.snapshot())

	h.typeInto(q.field, "18.49")
	if len(q.peers) != 1 || q.peers[0].ID != "peer-d" || len(q.groups) != 0 {
		t.Fatalf("IP query results = %+v %+v", q.peers, q.groups)
	}
	if !h.hasText("18.49.2.5") || !h.hasText("发起会话") {
		t.Fatal("the IP result did not show the peer's address and action")
	}
	if err := h.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	if q.open {
		t.Fatal("Enter did not close the quick switcher")
	}
	if command, ok := findShellCommand(h.backend.commandLog(), domain.StartChat); !ok || command.PeerID != "peer-d" {
		t.Fatalf("Enter did not start a chat with the matched peer: %+v", command)
	}

	if _, err := h.driver.ShortcutChord(gfx.ModifierControl, 'k'); err != nil {
		t.Fatal(err)
	}
	if q.query.Text() != "" {
		t.Fatal("the quick switcher kept the previous query")
	}
	h.typeInto(q.field, "a")
	peers := len(q.peers)
	if peers < 2 || len(q.groups) != 0 {
		t.Fatalf("query a = %+v %+v", q.peers, q.groups)
	}
	for range peers {
		if err := h.driver.Key(gfx.KeyDown, 0); err != nil {
			t.Fatal(err)
		}
	}
	if q.selected != 0 || q.query.Text() != "a" {
		t.Fatalf("Down wrapped to %d, query %q", q.selected, q.query.Text())
	}
	if err := h.driver.Key(gfx.KeyUp, 0); err != nil {
		t.Fatal(err)
	}
	if q.selected != peers-1 {
		t.Fatalf("Up from the first result selected %d", q.selected)
	}
	h.settle()
	if hit, ok := h.findHit(q.peerRows.At(peers - 1)); !ok || !hit.Selected {
		t.Fatal("the keyboard selection was not painted on its row")
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if q.open {
		t.Fatal("Escape did not close the quick switcher")
	}

	h.clickID(h.ui.ids.titleSearch)
	h.typeInto(q.field, "讨论")
	if len(q.peers) != 0 || len(q.groups) != 1 {
		t.Fatalf("group query = %+v %+v", q.peers, q.groups)
	}
	h.clickID(q.groupRows.At(0))
	h.settle()
	if q.open || h.ui.selected != "conv-group" || h.ui.section != sectionMessages {
		t.Fatal("clicking a group result did not open the group chat")
	}

	h.clickID(h.ui.ids.titleSearch)
	h.typeInto(q.field, "没有这个人")
	if !h.hasText("无匹配结果") {
		t.Fatal("an unmatched query did not show the empty state")
	}
}

func TestQuickSwitchMatchesPinyinInitials(t *testing.T) {
	state := shellTestState(t)
	state.Peers = append(state.Peers,
		domain.Peer{ID: "peer-zs", Name: "张三", Online: true},
		domain.Peer{ID: "peer-sxx", Name: "Xiong", Remark: "单雄信", Online: true},
	)
	h := newShellTestHarness(t, state)
	q := &h.ui.quickSwitch
	h.clickID(h.ui.ids.titleSearch)
	search := func(query string) {
		t.Helper()
		q.query.SetText("")
		h.typeInto(q.field, query)
	}
	search("ZS")
	if len(q.peers) != 1 || q.peers[0].ID != "peer-zs" {
		t.Fatalf("initials query = %+v", q.peers)
	}
	search("sxx")
	if len(q.peers) != 1 || q.peers[0].ID != "peer-sxx" {
		t.Fatalf("surname reading of a remark = %+v", q.peers)
	}
	search("cptl")
	if len(q.peers) != 0 || len(q.groups) != 1 || q.groups[0].ID != "conv-group" {
		t.Fatalf("group initials query = %+v %+v", q.peers, q.groups)
	}
}

func TestQuickSwitchHidesSelfHiddenAndAliasPeers(t *testing.T) {
	state := shellTestState(t)
	state.Peers = append(state.Peers,
		domain.Peer{ID: "hidden", Name: "Ann 隐藏", ContactHidden: true},
		domain.Peer{ID: "alias", Name: "Ann 别名", CompatibilityAliasOf: "peer-a"},
	)
	h := newShellTestHarness(t, state)
	h.clickID(h.ui.ids.titleSearch)
	h.typeInto(h.ui.quickSwitch.field, "An")
	for _, peer := range h.ui.quickSwitch.peers {
		if peer.ID == "hidden" || peer.ID == "alias" || peer.ID == "self" {
			t.Fatalf("quick switch listed %s", peer.ID)
		}
	}
}
