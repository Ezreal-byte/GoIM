package desktop

import (
	"errors"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	vivaheadless "github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
	"goim/internal/domain"
)

func TestContactRightClickSelectsContactAndHighlightsContextTarget(t *testing.T) {
	state := shellTestState(t)
	h := newShellTestHarness(t, state)
	h.clickID(h.ui.ids.navContacts)
	h.settle()

	if h.ui.contactPeer != "" {
		t.Fatalf("expected no initial contact selection, got %q", h.ui.contactPeer)
	}
	h.rightClickID(h.ui.peerRowIDs["peer-a"])
	h.settle()
	if !h.ui.shellMenu.open || h.ui.shellMenu.kind != shellMenuContact || h.ui.shellMenu.target != "peer-a" {
		t.Fatalf("expected contact context menu for peer-a, got %+v", h.ui.shellMenu)
	}
	if h.ui.contactPeer != "peer-a" {
		t.Fatalf("right-clicking contact did not select peer-a: contactPeer=%q", h.ui.contactPeer)
	}
	hit, ok := h.findHit(h.ui.peerRowIDs["peer-a"])
	if !ok || !hit.Selected {
		t.Fatalf("right-clicked contact row not marked selected: ok=%v selected=%v", ok, hit.Selected)
	}
	requireShellLayout(t, h.snapshot())

	// Dismiss first menu, then right-clicking another contact switches selection to that contact.
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()
	h.rightClickID(h.ui.peerRowIDs["peer-b"])
	h.settle()
	if h.ui.contactPeer != "peer-b" {
		t.Fatalf("right-clicking peer-b did not update selection: contactPeer=%q", h.ui.contactPeer)
	}
	hitB, ok := h.findHit(h.ui.peerRowIDs["peer-b"])
	if !ok || !hitB.Selected {
		t.Fatalf("peer-b row not selected after right-click: ok=%v selected=%v", ok, hitB.Selected)
	}
	if err := h.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	h.settle()

	// Right-clicking a conversation highlights it while the menu is open without switching active chat.
	h.clickID(h.ui.ids.navMessages)
	h.settle()
	prevConv := h.ui.selected
	otherConv := "conv-alice"
	if prevConv == otherConv {
		otherConv = "conv-group"
	}
	h.rightClickID(h.ui.convRowIDs[otherConv])
	h.settle()
	if h.ui.selected != prevConv {
		t.Fatalf("right-clicking conversation switched active chat from %q to %q", prevConv, h.ui.selected)
	}
	convHit, ok := h.findHit(h.ui.convRowIDs[otherConv])
	if !ok || !convHit.Selected {
		t.Fatalf("right-clicked conversation not highlighted while menu open: ok=%v selected=%v", ok, convHit.Selected)
	}
}

func TestInitialsAvatarOnlineBlueOfflineGrayAndCustomAvatarUnchanged(t *testing.T) {
	dir := t.TempDir()
	// Create a bright green custom avatar PNG for an offline user to ensure custom images are NOT grayed out.
	customAvatarPath := filepath.Join(dir, "custom-offline.png")
	src := image.NewRGBA(image.Rect(0, 0, 32, 32))
	customGreen := color.RGBA{R: 34, G: 197, B: 94, A: 255}
	for y := range 32 {
		for x := range 32 {
			src.SetRGBA(x, y, customGreen)
		}
	}
	f, err := os.Create(customAvatarPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, src); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	state := shellTestState(t)
	state.Settings.ColorScheme = "cobalt"
	state.Peers = []domain.Peer{
		{ID: "peer-online", Name: "Alice", Online: true, Presence: domain.PresenceOnline, ContactGroup: "研发部"},
		{ID: "peer-offline", Name: "Bob", Online: false, ContactGroup: "研发部"},
		{ID: "peer-custom-off", Name: "Carol", Online: false, Avatar: customAvatarPath, ContactGroup: "研发部"},
	}
	state.Conversations = nil
	state.Messages = nil

	shell, session := openShellQA(t, state, 1100, 720)
	shellQAClick(t, session, shell.ids.navContacts)
	// Wait for the offline user's custom green avatar bitmap to decode.
	if err := session.WaitFor(func(_ app.Snapshot) bool {
		return bitmapReady(shell.avatarBitmap(customAvatarPath))
	}, 2*time.Second); err != nil {
		t.Fatalf("custom avatar did not load: %v", err)
	}
	// Verify initials avatar color helper directly across light & dark.
	onlineBg, onlineFg := shell.initialsAvatarColors(true)
	offlineBg, offlineFg := shell.initialsAvatarColors(false)
	if onlineBg != ui.RGB(37, 99, 235) || onlineFg != ui.RGB(255, 255, 255) {
		t.Fatalf("online initials colors = bg:%+v fg:%+v, want blue/white", onlineBg, onlineFg)
	}
	if offlineBg != shell.palette.mutedAvatar || offlineFg != shell.palette.secondaryText {
		t.Fatalf("offline initials colors = bg:%+v fg:%+v, want muted gray", offlineBg, offlineFg)
	}

	// Verify rendered initials text colors in snapshot for online (white) vs offline (muted gray).
	snap := session.Snapshot()
	onlineHit := shellQAHit(t, session, shell.peerRowIDs["peer-online"])
	offlineHit := shellQAHit(t, session, shell.peerRowIDs["peer-offline"])
	checkInitialColor := func(label string, row ui.Rect, want ui.Color) {
		t.Helper()
		for _, txt := range snap.Texts {
			if txt.Value == label && txt.Bounds.Y >= row.Y && txt.Bounds.Bottom() <= row.Bottom() {
				if txt.Style.Color != want {
					t.Fatalf("initial %q color = %+v, want %+v", label, txt.Style.Color, want)
				}
				return
			}
		}
		t.Fatalf("missing initial %q in row %+v", label, row)
	}
	checkInitialColor("ce", onlineHit.Bounds, onlineFg)
	checkInitialColor("ob", offlineHit.Bounds, offlineFg)

	// Right-click online contact and optionally capture screenshot for visual QA.
	shellQARightClick(t, session, shell.peerRowIDs["peer-online"])
	if err := session.Expect("layout", "clean"); err != nil {
		t.Fatal(err)
	}

	img, err := session.Image()
	if errors.Is(err, vivaheadless.ErrNoRenderer) {
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if shotDir := os.Getenv("GOIM_ISSUE89_90_QA"); shotDir != "" {
		if err := os.MkdirAll(shotDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := session.Screenshot(filepath.Join(shotDir, "contacts-issue89-90.png")); err != nil {
			t.Fatal(err)
		}
	}

	// Sample pixel in online initials avatar (blue) vs offline initials avatar (gray).
	// Avatar sits at left edge of row: x = row.X + 7 + 17 (center), sample near top-inner rim to avoid glyph stroke.
	sampleBlue := color.RGBAModel.Convert(img.At(int(onlineHit.Bounds.X+7+17), int(onlineHit.Bounds.Y+14))).(color.RGBA)
	if sampleBlue.B < 180 || sampleBlue.B <= sampleBlue.R+80 {
		t.Fatalf("online initials avatar pixel = %v, want blue background", sampleBlue)
	}
	sampleGray := color.RGBAModel.Convert(img.At(int(offlineHit.Bounds.X+7+17), int(offlineHit.Bounds.Y+14))).(color.RGBA)
	if absDiffU8(sampleGray.R, sampleGray.B) > 20 {
		t.Fatalf("offline initials avatar pixel = %v, want neutral gray background", sampleGray)
	}
	customHit := shellQAHit(t, session, shell.peerRowIDs["peer-custom-off"])
	sampleCustom := color.RGBAModel.Convert(img.At(int(customHit.Bounds.X+7+17), int(customHit.Bounds.Y+customHit.Bounds.Height/2))).(color.RGBA)
	if sampleCustom.G < 160 || sampleCustom.G <= sampleCustom.R+80 {
		t.Fatalf("offline custom avatar pixel = %v, want preserved green (not grayed)", sampleCustom)
	}
}
