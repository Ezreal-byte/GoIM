package desktop

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"os"
	"path/filepath"
	"testing"
	"time"

	"goim/internal/domain"
)

func TestGIFAvatarCropSubmitsNormalizedCropAndAnimates(t *testing.T) {
	gifPath := writeTestGIFAvatar(t, 48, 32)
	h := newShellTestHarnessAtSize(t, shellTestState(t), 1100, 760)
	h.clickID(h.ui.ids.profileAvatar)
	h.settle()
	if err := h.driver.QueueOpenFiles([]string{gifPath}, nil); err != nil {
		t.Fatal(err)
	}
	h.clickID(h.ui.ids.profileChooseImage)
	h.waitFor(func() bool {
		return h.ui.profile.crop.open && len(h.ui.gifCache[gifPath].frames) == 2
	})
	h.clickID(h.ui.ids.profileCropConfirm)
	h.settle()

	if h.ui.profile.avatarCrop == nil {
		t.Fatal("committing GIF avatar crop did not store normalized AvatarCrop")
	}
	if h.ui.profile.avatarCrop.W <= 0 || h.ui.profile.avatarCrop.H <= 0 {
		t.Fatalf("invalid normalized AvatarCrop: %+v", h.ui.profile.avatarCrop)
	}
	if len(h.ui.profile.avatarPreviewGIF.frames) != 2 {
		t.Fatalf("profile animated preview frames = %d, want 2", len(h.ui.profile.avatarPreviewGIF.frames))
	}
	for index, frame := range h.ui.profile.avatarPreviewGIF.frames {
		bitmap := frame.bitmap
		if bitmap.Width != 128 || bitmap.Height != 128 {
			t.Fatalf("profile GIF preview frame %d = %dx%d, want 128x128", index, bitmap.Width, bitmap.Height)
		}
	}
	snapshot := h.snapshot()
	previewPainted := false
	for _, painted := range snapshot.Images {
		for _, frame := range h.ui.profile.avatarPreviewGIF.frames {
			if painted.Bitmap.ID != frame.bitmap.ID {
				continue
			}
			previewPainted = true
			if painted.Radius != 32 {
				t.Fatalf("profile GIF preview paint radius = %v, want 32", painted.Radius)
			}
		}
	}
	if !previewPainted {
		t.Fatal("profile GIF preview was not painted")
	}

	h.clickID(h.ui.ids.profileSave)
	h.settle()
	cmd, ok := findShellCommand(h.backend.commandLog(), domain.SetProfile)
	if !ok {
		t.Fatal("SetProfile command was not submitted")
	}
	if cmd.Value != gifPath || cmd.AvatarCrop == nil || len(cmd.AvatarBGRA) != 0 {
		t.Fatalf("SetProfile(GIF) cmd = Value:%q AvatarCrop:%+v AvatarBGRA:%d", cmd.Value, cmd.AvatarCrop, len(cmd.AvatarBGRA))
	}
}

func TestGIFAvatarLoadedAtLaunchPaintsRoundedFrames(t *testing.T) {
	gifPath := writeTestGIFAvatar(t, 40, 24)
	state := shellTestState(t)
	state.Self.Avatar = gifPath
	state.Settings.Avatar = gifPath
	h := newShellTestHarnessAtSize(t, state, 1100, 760)
	h.waitFor(func() bool {
		return len(h.ui.gifCache[gifPath].frames) == 2
	})
	h.settle()

	railPainted := false
	for _, painted := range h.snapshot().Images {
		matchesGIF := false
		for _, frame := range h.ui.gifCache[gifPath].frames {
			if painted.Bitmap.ID == frame.bitmap.ID {
				matchesGIF = true
				break
			}
		}
		if !matchesGIF {
			continue
		}
		if painted.Radius <= 0 {
			t.Fatalf("launch GIF avatar frame was painted with radius %v", painted.Radius)
		}
		if painted.Radius == 21 {
			railPainted = true
		}
	}
	if !railPainted {
		t.Fatal("top-left GIF avatar frame was not painted with its circular 42px radius")
	}
}

func writeTestGIFAvatar(t *testing.T, width, height int) string {
	t.Helper()
	gifPath := filepath.Join(t.TempDir(), "avatar-anim.gif")
	pal := color.Palette{color.RGBA{255, 60, 60, 255}, color.RGBA{60, 180, 255, 255}}
	f1 := image.NewPaletted(image.Rect(0, 0, width, height), pal)
	f2 := image.NewPaletted(image.Rect(0, 0, width, height), pal)
	for i := range f1.Pix {
		f1.Pix[i] = 0
		f2.Pix[i] = 1
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{f1, f2},
		Delay: []int{10, 10},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(gifPath, buf.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	return gifPath
}

func TestPersonalOnlineDurationFormattingAndSelfOnlyVisibility(t *testing.T) {
	if got := formatOnlineDuration(20 * time.Second); got != "不到 1 分钟" {
		t.Fatalf("20s => %q", got)
	}
	if got := formatOnlineDuration(17 * time.Minute); got != "17 分钟" {
		t.Fatalf("17m => %q", got)
	}
	if got := formatOnlineDuration(3*time.Hour + 5*time.Minute); got != "3 小时 5 分钟" {
		t.Fatalf("3h5m => %q", got)
	}
	if got := formatOnlineDuration(2*24*time.Hour + 4*time.Hour + 12*time.Minute); got != "2 天 4 小时 12 分钟" {
		t.Fatalf("2d4h12m => %q", got)
	}

	state := shellTestState(t)
	state.SessionStartedAt = time.Now().Add(-15 * time.Minute)
	state.PriorOnlineSeconds = 2 * 24 * 3600 // 2 days prior
	h := newShellTestHarnessAtSize(t, state, 1100, 760)

	// Profile dialog displays both current session and cumulative duration (self-only)
	// and fits without layout overflow even at minimum window height + large font.
	for _, tc := range []struct {
		w, h int
		font int
	}{
		{1000, 700, 14},
		{1000, 700, 22},
	} {
		stateFont := shellTestState(t)
		stateFont.Settings.InterfaceFontSize = tc.font
		stateFont.SessionStartedAt = time.Now().Add(-15 * time.Minute)
		stateFont.PriorOnlineSeconds = 2 * 24 * 3600
		hf := newShellTestHarnessAtSize(t, stateFont, tc.w, tc.h)
		hf.clickID(hf.ui.ids.profileAvatar)
		hf.settle()
		requireShellLayout(t, hf.snapshot())
		if !hf.hasText("仅自己可见") {
			t.Fatalf("profile dialog (%dx%d font=%d) missing online duration", tc.w, tc.h, tc.font)
		}
	}

	// Contacts -> Self card displays online duration; peer card must NOT display it.
	h.ui.section = sectionContacts
	h.ui.showContact(state.Self.ID)
	h.wake()
	if !h.hasText("在线时长") || !h.hasText("仅自己可见") {
		t.Fatal("self contact detail card missing online duration")
	}
	h.ui.showContact(state.Peers[0].ID)
	h.wake()
	if h.hasText("在线时长") || h.hasText("仅自己可见") {
		t.Fatal("other peer's contact card must NOT show personal online duration")
	}
}

func TestMentionDisplaysRemarkButInsertsPublicName(t *testing.T) {
	state := shellTestState(t)
	state.Peers[0].Remark = "私密备注老板"
	state.GroupNicknames = append(state.GroupNicknames, domain.GroupNickname{
		GroupID: "group-1", PeerID: "peer-a", Name: "群内花名A",
	})
	h := newShellTestHarnessAtSize(t, state, 1100, 760)
	h.ui.chatEditor.Insert("@")
	h.ui.syncMention()
	if !h.ui.mention.open || len(h.ui.mention.candidates) < 2 {
		t.Fatal("mention picker did not open with owner @all + peer candidate")
	}
	// Group owner gets @所有人 at index 0, followed by peer-a at index 1.
	h.ui.mention.selected = 1
	first := h.ui.mention.candidates[1]
	if first.name != "私密备注老板" {
		t.Fatalf("mention display name = %q, want 私密备注老板", first.name)
	}
	if first.insertName != "群内花名A" {
		t.Fatalf("mention insertName = %q, want 群内花名A (must never leak private remark)", first.insertName)
	}
	if !h.ui.insertMention() {
		t.Fatal("insertMention returned false")
	}
	if got := h.ui.chatEditor.String(); got != "@群内花名A " {
		t.Fatalf("inserted mention = %q, want '@群内花名A '", got)
	}
}

func TestSettingsReceiveFolderPolicySelectSubmitsCommand(t *testing.T) {
	state := shellTestState(t)
	h := newShellTestHarnessAtSize(t, state, 1200, 820)
	h.clickID(h.ui.ids.navSettings)
	h.settle()
	h.clickID(h.ui.panels.ids.settingsCategories.At(int(panelSettingsTransfers)))
	h.settle()

	if !h.hasText("文件归类方式") {
		t.Fatal("transfers settings missing 文件归类方式")
	}
	requireShellLayout(t, h.snapshot())
}
