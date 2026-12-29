package desktop

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"

	"goim/internal/domain"
)

func writeExtraTestPNG(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	source := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	colors := [...]color.NRGBA{
		{R: 31, G: 96, B: 221, A: 255},
		{R: 229, G: 239, B: 255, A: 255},
		{R: 42, G: 180, B: 96, A: 255},
		{R: 245, G: 176, B: 31, A: 255},
	}
	for y := 0; y < 2; y++ {
		for x := range colors {
			source.SetNRGBA(x, y, colors[x])
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(file, source); err != nil {
		file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDialogActionsUseComfortableTargets(t *testing.T) {
	harness := newShellTestHarnessAtSize(t, shellTestState(t), 1000, 700)
	harness.clickID(harness.ui.ids.profileAvatar)

	for _, id := range []gfx.ID{harness.ui.ids.profileCancel, harness.ui.ids.profileSave} {
		hit, ok := harness.findHit(id)
		if !ok {
			t.Fatalf("profile dialog action %v is not on screen", id)
		}
		if hit.Bounds.Height < 40 || hit.Bounds.Width < 72 {
			t.Fatalf("profile dialog action %v is %.1fx%.1f, want at least 72x40",
				id, hit.Bounds.Width, hit.Bounds.Height)
		}
	}

	confirmationHarness := newShellTestHarnessAtSize(t, shellTestState(t), 1000, 700)
	confirmationHarness.ui.confirm = confirmation{open: true, title: "退出 GoIM？", body: "确认退出。"}
	confirmationHarness.ui.invalidator.Invalidate()
	confirmationHarness.settle()
	for _, id := range []gfx.ID{confirmationHarness.ui.ids.confirmCancel, confirmationHarness.ui.ids.confirmRun} {
		hit, ok := confirmationHarness.findHit(id)
		if !ok {
			t.Fatalf("confirmation action %v is not on screen", id)
		}
		if hit.Bounds.Height < 40 || hit.Bounds.Width < 72 {
			t.Fatalf("confirmation action %v is %.1fx%.1f, want at least 72x40",
				id, hit.Bounds.Width, hit.Bounds.Height)
		}
	}
}

func TestProfileEditorSavesNicknameAndChosenAvatar(t *testing.T) {
	harness := newShellTestHarnessAtSize(t, shellTestState(t), 1000, 700)
	avatar := writeExtraTestPNG(t, "头像.png")
	if err := harness.driver.QueueOpenFiles([]string{avatar}, nil); err != nil {
		t.Fatal(err)
	}

	harness.clickID(harness.ui.ids.profileAvatar)
	if !harness.ui.profile.open || !harness.hasText("个人资料") {
		t.Fatal("own avatar did not open the profile editor")
	}
	requireShellLayout(t, harness.snapshot())

	harness.clickID(harness.ui.ids.profileField)
	if err := harness.driver.SelectText(0, utf8.RuneCountInString(harness.ui.profile.nickname.Text())); err != nil {
		t.Fatal(err)
	}
	if err := harness.driver.Type("新昵称"); err != nil {
		t.Fatal(err)
	}
	harness.clickID(harness.ui.ids.profileGender.At(2))
	harness.typeInto(harness.ui.ids.profileDetails[0], "示例单位")
	harness.typeInto(harness.ui.ids.profileDetails[4], "test@example.com")
	harness.clickID(harness.ui.ids.profileChooseImage)
	if (!harness.ui.profile.crop.open && !harness.ui.profile.crop.pending) || harness.ui.profile.avatar == avatar {
		t.Fatalf("avatar crop did not open before commit: crop=%v avatar=%q", harness.ui.profile.crop.open, harness.ui.profile.avatar)
	}
	request, ok := harness.driver.LastOpenFilesRequest()
	if !ok || request.AllowMultiple || request.Title != "选择头像" ||
		len(request.Filters) == 0 || request.Filters[0].Pattern != "*.png;*.jpg;*.jpeg;*.gif;*.webp" {
		t.Fatalf("profile image picker request = %+v", request)
	}
	harness.waitFor(func() bool {
		return bitmapReady(harness.ui.imageCache[avatar]) && harness.ui.profile.crop.layout.Ready
	})
	if bitmap := harness.ui.imageCache[avatar]; !bitmapReady(bitmap) {
		t.Fatal("chosen avatar was not decoded outside Paint")
	}

	harness.ui.profile.crop.state.Zoom = 2
	harness.ui.profile.crop.state.CenterX = .125
	harness.ui.profile.crop.state.CenterY = .5
	harness.clickID(harness.ui.ids.profileCropConfirm)
	harness.waitFor(func() bool {
		return !harness.ui.profile.crop.open && bitmapReady(harness.ui.profile.avatarPreview)
	})
	if harness.ui.profile.avatar != avatar || harness.ui.profile.avatarPreview.Width != 256 ||
		harness.ui.profile.avatarPreview.Height != 256 {
		t.Fatalf("committed avatar crop = path %q, bitmap %dx%d", harness.ui.profile.avatar,
			harness.ui.profile.avatarPreview.Width, harness.ui.profile.avatarPreview.Height)
	}
	round := harness.ui.profile.avatarPreviewRound
	if !bitmapReady(round) {
		t.Fatal("committed avatar has no circular display bitmap")
	}
	if round.Pix[3] != 0 || round.Pix[(128*round.Stride)+128*4+3] != 255 {
		t.Fatal("committed avatar corners are not transparent around an opaque center")
	}

	// Cancelling a second edit must preserve the first confirmed draft.
	other := writeExtraTestPNG(t, "second-avatar.png")
	if err := harness.driver.QueueOpenFiles([]string{other}, nil); err != nil {
		t.Fatal(err)
	}
	harness.clickID(harness.ui.ids.profileChooseImage)
	harness.waitFor(func() bool {
		return harness.ui.profile.crop.source == other && harness.ui.profile.crop.layout.Ready
	})
	harness.clickID(harness.ui.ids.profileCropCancel)
	if harness.ui.profile.crop.open || harness.ui.profile.avatar != avatar || harness.ui.profile.avatarPreviewRound.ID != round.ID {
		t.Fatal("cancelling a replacement did not preserve the previously staged avatar")
	}

	harness.clickID(harness.ui.ids.profileSave)
	command := harness.lastCommand()
	if command.Kind != domain.SetProfile || command.Name != "新昵称" || command.Value != avatar {
		t.Fatalf("profile command = %+v", command)
	}
	if details := command.ProfileDetails; details == nil || details.Gender != "female" ||
		details.Company != "示例单位" || details.Email != "test@example.com" {
		t.Fatal("profile details did not reach the save command")
	}
	if command.AvatarSize != 256 || len(command.AvatarBGRA) != 256*256*4 {
		t.Fatalf("profile avatar preview = %d bytes at size %d", len(command.AvatarBGRA), command.AvatarSize)
	}
	if pixel := command.AvatarBGRA[:4]; pixel[0] != 221 || pixel[1] != 96 || pixel[2] != 31 || pixel[3] != 255 {
		t.Fatalf("profile avatar used the unstaged center crop: %v", pixel)
	}
	if harness.ui.profile.open {
		t.Fatal("profile editor stayed open after saving")
	}
}

func TestProfileAvatarCropCancelKeepsCurrentAvatar(t *testing.T) {
	harness := newShellTestHarnessAtSize(t, shellTestState(t), 1000, 700)
	avatar := writeExtraTestPNG(t, "cancel-avatar.png")
	if err := harness.driver.QueueOpenFiles([]string{avatar}, nil); err != nil {
		t.Fatal(err)
	}
	harness.clickID(harness.ui.ids.profileAvatar)
	previous := harness.ui.profile.avatar
	harness.clickID(harness.ui.ids.profileChooseImage)
	harness.waitFor(func() bool {
		return bitmapReady(harness.ui.imageCache[avatar]) && harness.ui.profile.crop.layout.Ready
	})
	if !harness.ui.profile.crop.open || harness.ui.profile.avatar != previous {
		t.Fatal("choosing an image changed the avatar before confirmation")
	}
	harness.clickID(harness.ui.ids.profileCropCancel)
	if harness.ui.profile.crop.open || harness.ui.profile.avatar != previous ||
		bitmapReady(harness.ui.profile.avatarPreview) || bitmapReady(harness.ui.profile.avatarPreviewRound) {
		t.Fatal("cancelling the crop left staged avatar state")
	}
	if !harness.ui.profile.open {
		t.Fatal("cancelling the crop closed the profile editor")
	}
}

func TestProfileAvatarCropCanRestageTheCurrentSource(t *testing.T) {
	avatar := writeExtraTestPNG(t, "current-avatar.png")
	state := shellTestState(t)
	state.Self.Avatar = avatar
	state.Settings.Avatar = avatar
	harness := newShellTestHarnessAtSize(t, state, 1000, 700)
	harness.waitFor(func() bool {
		return bitmapReady(harness.ui.avatarBitmap(avatar))
	})
	if err := harness.driver.QueueOpenFiles([]string{avatar}, nil); err != nil {
		t.Fatal(err)
	}
	harness.clickID(harness.ui.ids.profileAvatar)
	harness.clickID(harness.ui.ids.profileChooseImage)
	harness.waitFor(func() bool {
		return bitmapReady(harness.ui.imageCache[avatar]) && harness.ui.profile.crop.layout.Ready
	})
	harness.clickID(harness.ui.ids.profileCropConfirm)
	harness.waitFor(func() bool {
		return !harness.ui.profile.crop.open && bitmapReady(harness.ui.profile.avatarPreview)
	})
	if !bitmapReady(harness.ui.profile.avatarPreviewRound) {
		t.Fatal("restaged current avatar has no circular display bitmap")
	}

	harness.clickID(harness.ui.ids.profileSave)
	command := harness.lastCommand()
	if command.Kind != domain.SetProfile || command.Value != avatar ||
		command.AvatarSize != 256 || len(command.AvatarBGRA) != 256*256*4 {
		t.Fatalf("restaged current avatar command = %+v", command)
	}
}

func TestOwnerCanCropAndSubmitGroupAvatar(t *testing.T) {
	harness := newShellTestHarnessAtSize(t, shellTestState(t), 1000, 700)
	avatar := writeExtraTestPNG(t, "group-avatar.png")
	if err := harness.driver.QueueOpenFiles([]string{avatar}, nil); err != nil {
		t.Fatal(err)
	}

	harness.clickID(harness.ui.ids.chatHeaderMembers)
	harness.settle()
	harness.clickID(harness.ui.ids.memberAvatar)
	if (!harness.ui.groupAvatar.open && !harness.ui.groupAvatar.pending) || harness.ui.avatarGroup != "group-1" {
		t.Fatalf("group avatar crop state = %+v for %q", harness.ui.groupAvatar, harness.ui.avatarGroup)
	}
	request, ok := harness.driver.LastOpenFilesRequest()
	if !ok || request.Title != "选择群头像" || request.AllowMultiple {
		t.Fatalf("group avatar picker request = %+v", request)
	}
	harness.waitFor(func() bool {
		return bitmapReady(harness.ui.imageCache[avatar]) && harness.ui.groupAvatar.layout.Ready
	})

	harness.ui.groupAvatar.state.Zoom = 2
	harness.ui.groupAvatar.state.CenterX = .125
	harness.ui.groupAvatar.state.CenterY = .5
	harness.clickID(harness.ui.ids.groupAvatarConfirm)
	harness.waitFor(func() bool { return !harness.ui.groupAvatar.open })

	command := harness.lastCommand()
	if command.Kind != domain.SetGroupAvatar || command.GroupID != "group-1" ||
		command.AvatarSize != 256 || len(command.AvatarBGRA) != 256*256*4 {
		t.Fatalf("group avatar command = %+v", command)
	}
	if pixel := command.AvatarBGRA[:4]; pixel[0] != 221 || pixel[1] != 96 || pixel[2] != 31 || pixel[3] != 255 {
		t.Fatalf("group avatar used the unstaged center crop: %v", pixel)
	}

	state := harness.backend.Snapshot()
	state.Groups[0].Avatar = avatar
	state.Revision++
	harness.publish(state)
	harness.waitFor(func() bool { return bitmapReady(harness.ui.avatarBitmap(avatar)) })
	requireShellLayout(t, harness.snapshot())
}

func TestStateAvatarsAreDecodedOnWake(t *testing.T) {
	selfAvatar := writeExtraTestPNG(t, "我的头像.png")
	peerAvatar := writeExtraTestPNG(t, "联系人头像.png")
	harness := newShellTestHarness(t, shellTestState(t))

	state := shellTestState(t)
	state.Self.Avatar = selfAvatar
	state.Peers[0].Avatar = peerAvatar
	harness.publish(state)
	harness.waitFor(func() bool {
		for _, path := range []string{selfAvatar, peerAvatar} {
			bitmap := harness.ui.avatarBitmap(path)
			if bitmap.Width <= 1 || bitmap.Height <= 1 {
				return false
			}
		}
		return true
	})

	for _, path := range []string{selfAvatar, peerAvatar} {
		if bitmap := harness.ui.avatarBitmap(path); bitmap.Width <= 0 || bitmap.Height <= 0 {
			t.Fatalf("avatar %q was not decoded on wake", path)
		}
	}
}

func TestEmojiPickerInsertsUnicodeTextWithoutSending(t *testing.T) {
	harness := newShellTestHarness(t, shellTestState(t))
	harness.clickLabel("消息输入框")
	harness.clickID(harness.ui.ids.chatEmoji)
	if !harness.ui.emojiOpen || !harness.hasHit(harness.ui.emojiIDs["grin"]) {
		t.Fatal("emoji button did not open the emoji picker")
	}
	requireShellLayout(t, harness.snapshot())

	harness.clickID(harness.ui.emojiIDs["grin"])
	if got := harness.ui.chatEditor.String(); got != "😀" {
		t.Fatalf("editor after emoji insertion = %q", got)
	}
	if harness.ui.emojiOpen {
		t.Fatal("emoji picker stayed open after selection")
	}
	emojiLabels := 0
	for _, label := range harness.snapshot().Labels {
		if label.Value == "😀" {
			emojiLabels++
		}
	}
	if emojiLabels != 1 {
		t.Fatalf("focused composer painted %d copies of the selected emoji", emojiLabels)
	}
	emojiTexts := 0
	for _, text := range harness.snapshot().Texts {
		if text.Value == "😀" {
			emojiTexts++
		}
	}
	if emojiTexts != 1 {
		t.Fatalf("focused composer declared %d copies of the selected emoji", emojiTexts)
	}
	if snapshot := harness.snapshot(); snapshot.Editor == nil || snapshot.Editor.Value != "😀" ||
		!snapshot.Editor.HideNativeOverlays {
		t.Fatalf("focused composer native editor did not mirror one hidden emoji: %+v", snapshot.Editor)
	}
	requireShellLayout(t, harness.snapshot())
	if cmd := harness.lastCommand(); cmd.Kind != domain.RememberEmoji || cmd.Text != "😀" {
		t.Fatalf("recent emoji was not persisted: %+v", cmd)
	}
	harness.clickID(harness.ui.ids.chatEmoji)
	if !harness.hasText("最近使用") || !harness.hasHit(harness.ui.emojiRecentIDs["grin"]) {
		t.Fatal("recent emoji did not appear when reopening the picker")
	}
	firstRow, firstOK := harness.findHit(harness.ui.emojiIDs["grin"])
	secondRow, secondOK := harness.findHit(harness.ui.emojiIDs["star-eyes"])
	if !firstOK || !secondOK || secondRow.Bounds.Y <= firstRow.Bounds.Y {
		t.Fatal("test emoji is not on the second row")
	}
	harness.clickHit(secondRow)
	if snapshot := harness.snapshot(); snapshot.Editor == nil || snapshot.Editor.Value != "😀🤩" {
		t.Fatalf("second-row selection did not insert once and restore focus: %+v", snapshot.Editor)
	}
	harness.clickID(harness.ui.ids.sidebarSearch)
	if harness.snapshot().Focused == harness.ui.ids.chatEditorField || harness.ui.chatEditor.String() != "😀🤩" {
		t.Fatal("blurring the composer changed the selected emoji")
	}

	for _, command := range harness.backend.commandLog() {
		if command.Kind == domain.SendText {
			t.Fatalf("emoji selection sent the message: %+v", command)
		}
	}
}

func TestComposerActionsExposeTooltipHintsAndComfortableTargets(t *testing.T) {
	harness := newShellTestHarnessAtSize(t, shellTestState(t), 1000, 700)
	tests := []struct {
		id   gfx.ID
		hint string
	}{
		{id: harness.ui.ids.chatEmoji, hint: "插入表情"},
		{id: harness.ui.ids.chatImage, hint: "发送图片"},
		{id: harness.ui.ids.chatFile, hint: "发送文件"},
		{id: harness.ui.ids.chatScreenshot, hint: "截图标注  Alt+A"},
	}
	for _, test := range tests {
		hit, ok := harness.findHit(test.id)
		if !ok {
			t.Fatalf("composer action %v is missing", test.id)
		}
		if hit.Hint != test.hint {
			t.Fatalf("composer action %v hint = %q, want %q", test.id, hit.Hint, test.hint)
		}
		if hit.Bounds.Width < 34 || hit.Bounds.Height < 34 {
			t.Fatalf("composer action %v is %.1fx%.1f, want at least 34x34",
				test.id, hit.Bounds.Width, hit.Bounds.Height)
		}
	}
	if !harness.hasText("Enter 发送，Shift+Enter 换行") {
		t.Fatal("composer does not show the configured send shortcut")
	}
	requireShellLayout(t, harness.snapshot())
}

func TestMentionAutocompleteSupportsTypingKeyboardSelectionAndEscape(t *testing.T) {
	harness := newShellTestHarness(t, shellTestState(t))
	harness.clickLabel("消息输入框")
	if err := harness.driver.Type("@A"); err != nil {
		t.Fatal(err)
	}
	if !harness.ui.mention.open || len(harness.ui.mention.candidates) != 1 ||
		harness.ui.mention.candidates[0].name != "Alice" {
		t.Fatalf("filtered mention candidates = %+v", harness.ui.mention.candidates)
	}
	requireShellLayout(t, harness.snapshot())

	if err := harness.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := harness.ui.chatEditor.String(); got != "@Alice " {
		t.Fatalf("editor after mention selection = %q", got)
	}

	if err := harness.driver.Type("@"); err != nil {
		t.Fatal(err)
	}
	if !harness.ui.mention.open || len(harness.ui.mention.candidates) < 3 ||
		harness.ui.mention.candidates[0].peerID != mentionAllPeerID {
		t.Fatalf("mention candidates = %+v", harness.ui.mention.candidates)
	}
	if err := harness.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if err := harness.driver.Key(gfx.KeyDown, 0); err != nil {
		t.Fatal(err)
	}
	if harness.ui.mention.selected != 2 {
		t.Fatalf("selected mention = %d, want 2", harness.ui.mention.selected)
	}
	if err := harness.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := harness.ui.chatEditor.String(); got != "@Alice @Bob " {
		t.Fatalf("editor after keyboard mention = %q", got)
	}

	if err := harness.driver.Type("@"); err != nil {
		t.Fatal(err)
	}
	if !harness.ui.mention.open {
		t.Fatal("typing @ did not reopen mention suggestions")
	}
	if err := harness.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}
	if harness.ui.mention.open {
		t.Fatal("Escape did not close mention suggestions")
	}
	if got := harness.ui.chatEditor.String(); got != "@Alice @Bob @" {
		t.Fatalf("Escape changed the editor text: %q", got)
	}

	if err := harness.driver.Type("A"); err != nil {
		t.Fatal(err)
	}
	if !harness.ui.mention.open {
		t.Fatal("typing a mention query did not reopen suggestions")
	}
	if err := harness.driver.Key(gfx.KeyEnter, gfx.ModifierShift); err != nil {
		t.Fatal(err)
	}
	if got := harness.ui.chatEditor.String(); got != "@Alice @Bob @A\n" {
		t.Fatalf("Shift+Enter selected a mention instead of inserting a line break: %q", got)
	}
	for _, command := range harness.backend.commandLog() {
		if command.Kind == domain.SendText {
			t.Fatalf("Shift+Enter sent a message while mentions were open: %+v", command)
		}
	}

	if err := harness.driver.Type("@B"); err != nil {
		t.Fatal(err)
	}
	beforeComposition := harness.ui.chatEditor.String()
	if err := harness.driver.Compose("ni"); err != nil {
		t.Fatal(err)
	}
	if err := harness.driver.Key(gfx.KeyEnter, 0); err != nil {
		t.Fatal(err)
	}
	if got := harness.ui.chatEditor.String(); got != beforeComposition+"ni" {
		t.Fatalf("Enter during IME composition selected a mention: %q", got)
	}
}

func TestGroupNicknameEditAndRenderedNames(t *testing.T) {
	state := shellTestState(t)
	state.GroupNicknames = []domain.GroupNickname{
		{GroupID: "group-1", PeerID: "self", Name: "我的群名"},
		{GroupID: "group-1", PeerID: "peer-a", Name: "艾小A"},
		{GroupID: "group-1", PeerID: "peer-b", Name: "小B"},
	}
	state.Messages[0].Nickname = "快照昵称"
	state.Messages = append(state.Messages, domain.Message{
		ID: "message-group-nickname", ConversationID: "conv-group", SenderID: "peer-b",
		Kind: "text", Text: "群昵称消息", CreatedAt: time.Now(), Status: "delivered",
	})
	harness := newShellTestHarness(t, state)

	if !harness.hasText("快照昵称") {
		t.Fatal("Message.Nickname was not rendered for a group sender")
	}
	if !harness.hasText("小B") {
		t.Fatal("State.GroupNicknames was not rendered for a group sender")
	}

	harness.clickID(harness.ui.ids.chatHeaderMembers)
	harness.settle()
	if !harness.hasText("艾小A") || !harness.hasText("我的群名") {
		t.Fatal("member list did not use group nicknames")
	}
	harness.clickID(harness.ui.ids.memberStartNickname)
	harness.clickID(harness.ui.ids.memberNickname)
	if err := harness.driver.SelectText(0, utf8.RuneCountInString(harness.ui.nicknameField.Text())); err != nil {
		t.Fatal(err)
	}
	if err := harness.driver.Type("项目群昵称"); err != nil {
		t.Fatal(err)
	}
	harness.clickID(harness.ui.ids.memberSaveNickname)
	command := harness.lastCommand()
	if command.Kind != domain.SetGroupNickname || command.GroupID != "group-1" ||
		command.Value != "项目群昵称" {
		t.Fatalf("group nickname command = %+v", command)
	}
	requireShellLayout(t, harness.snapshot())
}

func TestInvitationFilteringWithdrawPendingAndReinviteRejected(t *testing.T) {
	state := shellTestState(t)
	for index := range state.Peers {
		if state.Peers[index].ID == "peer-d" {
			state.Peers[index].Online = true
		}
	}
	state.Invitations = append(state.Invitations,
		domain.Invitation{
			ID: "invite-self", GroupID: "group-3", GroupName: "可见邀请", FromID: "peer-a",
			FromName: "Alice", Status: "pending", ToID: "self", CreatedAt: time.Now(),
		},
		domain.Invitation{
			ID: "invite-other", GroupID: "group-4", GroupName: "他人邀请", FromID: "peer-b",
			FromName: "Bob", Status: "pending", ToID: "peer-a", CreatedAt: time.Now(),
		},
		domain.Invitation{
			ID: "invite-pending", GroupID: "group-1", GroupName: "产品讨论组", FromID: "self",
			Status: "pending", ToID: "peer-c", CreatedAt: time.Now(),
		},
		domain.Invitation{
			ID: "invite-rejected", GroupID: "group-1", GroupName: "产品讨论组", FromID: "self",
			Status: "rejected", ToID: "peer-d", CreatedAt: time.Now(),
		},
	)
	harness := newShellTestHarness(t, state)

	// Messages sidebar stays clean without bulky inline invitation cards.
	if harness.hasHit(harness.ui.inviteAcceptIDs["invite-1"]) {
		t.Fatal("messages sidebar should not show bulky inline invitation cards")
	}
	harness.clickID(harness.ui.ids.navContacts)
	harness.settle()
	harness.clickID(harness.ui.ids.pendingInvitesRow)
	harness.settle()

	if !harness.hasHit(harness.ui.inviteAcceptIDs["invite-1"]) ||
		!harness.hasHit(harness.ui.inviteAcceptIDs["invite-self"]) {
		t.Fatal("received pending invitations addressed to self were not shown in pending requests view")
	}
	for _, hidden := range []string{"invite-other", "invite-pending", "invite-rejected"} {
		if harness.hasHit(harness.ui.inviteAcceptIDs[hidden]) {
			t.Fatalf("outgoing or foreign invitation %q was shown as received", hidden)
		}
	}

	harness.clickID(harness.ui.ids.navMessages)
	harness.settle()
	harness.clickID(harness.ui.ids.chatHeaderMembers)
	harness.settle()
	withdrawID := harness.ui.inviteWithdrawIDs[groupInviteKey("group-1", "peer-c")]
	if !harness.hasHit(withdrawID) {
		t.Fatal("owner cannot withdraw a pending invitation")
	}
	harness.clickID(withdrawID)
	command := harness.lastCommand()
	if command.Kind != domain.WithdrawInvite || command.GroupID != "group-1" ||
		command.PeerID != "peer-c" || command.InvitationID != "invite-pending" {
		t.Fatalf("withdraw command = %+v", command)
	}

	reinviteID := harness.ui.inviteReinviteIDs[groupInviteKey("group-1", "peer-d")]
	if !harness.hasHit(reinviteID) {
		t.Fatal("owner cannot re-invite a contact who rejected an invitation")
	}
	harness.clickID(reinviteID)
	command = harness.lastCommand()
	if command.Kind != domain.InviteMembers || command.GroupID != "group-1" ||
		len(command.IDs) != 1 || command.IDs[0] != "peer-d" {
		t.Fatalf("re-invite command = %+v", command)
	}
	requireShellLayout(t, harness.snapshot())
}

func TestOwnershipInvitationsUseExplicitConsentAndStayOutOfMemberInvites(t *testing.T) {
	for _, action := range []string{"accept", "reject"} {
		t.Run("incoming "+action, func(t *testing.T) {
			state := shellTestState(t)
			state.Invitations = []domain.Invitation{{
				ID: "ownership-in", GroupID: "group-2", GroupName: "工程同步",
				FromID: "peer-b", FromName: "Bob", ToID: "self", Kind: "ownership",
				Status: "pending", CreatedAt: time.Now(),
			}}
			state.Groups = append(state.Groups, domain.Group{
				ID: "group-2", Name: "工程同步", OwnerID: "peer-b",
				Members: []string{"self", "peer-a", "peer-b"},
			})
			harness := newShellTestHarness(t, state)
			harness.clickID(harness.ui.ids.navContacts)
			harness.settle()
			harness.clickID(harness.ui.ids.pendingInvitesRow)
			harness.settle()
			if !harness.hasText("提议将群主转让给你") || !harness.hasText("接受转让") {
				t.Fatal("ownership invitation did not explain the ownership transfer")
			}
			if harness.hasText("邀请你加入") {
				t.Fatal("ownership invitation was presented as a join invitation")
			}
			id := harness.ui.inviteAcceptIDs["ownership-in"]
			want := domain.AcceptInvite
			if action == "reject" {
				id = harness.ui.inviteRejectIDs["ownership-in"]
				want = domain.RejectInvite
			}
			harness.clickID(id)
			command := harness.lastCommand()
			if command.Kind != want || command.InvitationID != "ownership-in" {
				t.Fatalf("ownership %s command = %+v", action, command)
			}
		})
	}

	t.Run("outgoing", func(t *testing.T) {
		state := shellTestState(t)
		state.Groups[0].Pending = nil
		state.Invitations = []domain.Invitation{
			{
				ID: "ownership-out", GroupID: "group-1", GroupName: "产品讨论组",
				FromID: "self", ToID: "peer-a", Kind: "ownership", Status: "pending",
				CreatedAt: time.Now(),
			},
			{
				ID: "ownership-rejected", GroupID: "group-1", GroupName: "产品讨论组",
				FromID: "self", ToID: "peer-b", Kind: "ownership", Status: "rejected",
				CreatedAt: time.Now().Add(-time.Minute),
			},
		}
		harness := newShellTestHarness(t, state)
		harness.clickID(harness.ui.ids.chatHeaderMembers)
		harness.settle()

		if !harness.hasText("群主转让给 Alice") ||
			!harness.hasText("等待 Alice 接受群主转让") ||
			!harness.hasText("Bob 已拒绝群主转让") {
			t.Fatal("outgoing ownership invitations were not shown separately with their state")
		}
		if harness.hasText("待确认邀请") || harness.hasText("已拒绝邀请") {
			t.Fatal("ownership invitations leaked into member invitation counts")
		}
		for _, peerID := range []string{"peer-a", "peer-b"} {
			key := groupInviteKey("group-1", peerID)
			if harness.hasHit(harness.ui.inviteWithdrawIDs[key]) ||
				harness.hasHit(harness.ui.inviteReinviteIDs[key]) {
				t.Fatalf("ownership invitation for %s exposed member-invite actions", peerID)
			}
		}
	})
}

func TestJoinInvitationListsCurrentMembers(t *testing.T) {
	state := shellTestState(t)
	state.Groups = append(state.Groups, domain.Group{
		ID: "group-2", Name: "工程同步", OwnerID: "peer-b",
		Members: []string{"peer-a", "peer-b"},
		Pending: []string{"self"},
	})
	state.Invitations = []domain.Invitation{{
		ID: "join-members", GroupID: "group-2", GroupName: "工程同步",
		FromID: "peer-b", FromName: "Bob", ToID: "self", Kind: "join",
		Status: "pending", CreatedAt: time.Now(),
	}}
	harness := newShellTestHarness(t, state)
	harness.clickID(harness.ui.ids.navContacts)
	harness.settle()
	harness.clickID(harness.ui.ids.pendingInvitesRow)
	harness.settle()
	if !harness.hasText("当前成员（2）：Alice、Bob") {
		t.Fatal("join invitation did not expose the group's current members")
	}
}

func TestContactsPendingInvitesEdgeCasesAndRefreshSlot(t *testing.T) {
	state := shellTestState(t)
	state.Peers[1].Remark = "老鲍勃"
	state.Peers = append(state.Peers, domain.Peer{
		ID: "peer-hidden", Name: "隐藏同事", ContactHidden: true,
	})
	state.Invitations = append(state.Invitations, domain.Invitation{
		ID: "ownership-edge", GroupID: "group-1", GroupName: "产品讨论组",
		FromID: "peer-b", FromName: "Bob", ToID: "self", Kind: "ownership",
		Status: "pending", CreatedAt: time.Now(),
	})
	h := newShellTestHarnessAtSize(t, state, 1000, 680)
	h.clickID(h.ui.ids.navContacts)
	h.settle()

	// Refresh addon carries a tooltip hint and reflects pending state via Disabled.
	refreshHit, ok := h.findHit(h.ui.ids.sidebarRefresh)
	if !ok || refreshHit.Hint == "" || refreshHit.Disabled {
		t.Fatalf("unexpected idle refresh hit: ok=%v hint=%q disabled=%v", ok, refreshHit.Hint, refreshHit.Disabled)
	}
	state.ContactRefresh = domain.ContactRefresh{Pending: true, Sequence: 1}
	state.Revision++
	h.publish(state)
	h.settle()
	refreshHit, ok = h.findHit(h.ui.ids.sidebarRefresh)
	if !ok || !refreshHit.Disabled {
		t.Fatalf("refresh button should be disabled while pending: ok=%v disabled=%v", ok, refreshHit.Disabled)
	}
	state.ContactRefresh = domain.ContactRefresh{Pending: false, Sequence: 2}
	state.Revision++
	h.publish(state)
	h.settle()

	// Searching by pending entry title or inviter remark must not show the empty-search message.
	for _, query := range []string{"待确认", "工程同步", "老鲍勃"} {
		h.ui.sidebarSearch.SetText(query)
		h.wake()
		if !h.hasHit(h.ui.ids.pendingInvitesRow) {
			t.Fatalf("query %q hid pending invites row", query)
		}
		if h.hasText("没有匹配的联系人") {
			t.Fatalf("query %q showed contradictory empty-contacts message alongside pending invites row", query)
		}
	}
	h.ui.sidebarSearch.SetText("")
	h.wake()

	// Switching to hidden contacts clears contactPendingInvites selection.
	h.clickID(h.ui.ids.pendingInvitesRow)
	h.settle()
	if !h.ui.contactPendingInvites {
		t.Fatal("expected pending invites view active")
	}
	h.clickID(h.ui.ids.filterHidden)
	h.settle()
	if h.ui.contactPendingInvites {
		t.Fatal("switching to hidden contacts filter should clear pending invites selection")
	}

	// Narrow viewport + maximum English font size with ownership invitation must lay out cleanly.
	state.Settings.Language = "en"
	state.Settings.InterfaceFontSize = domain.InterfaceFontSizeMaximum
	state.Revision++
	h.publish(state)
	h.clickID(h.ui.ids.filterAll)
	h.clickID(h.ui.ids.pendingInvitesRow)
	h.settle()
	requireShellLayout(t, h.snapshot())
}

func TestFailedInvitationsOfferRetryOnlineAndOffline(t *testing.T) {
	state := shellTestState(t)
	state.Peers = append(state.Peers, domain.Peer{
		ID: "peer-e", Name: "Eve", ContactGroup: "工程团队", Online: true,
	})
	state.Groups[0].Pending = []string{"peer-c", "peer-e"}
	state.Invitations = []domain.Invitation{
		{
			ID: "failed-c", GroupID: "group-1", GroupName: "产品讨论组",
			FromID: "self", ToID: "peer-c", Kind: "join", Status: "failed",
			CreatedAt: time.Now(),
		},
		{
			ID: "failed-e", GroupID: "group-1", GroupName: "产品讨论组",
			FromID: "self", ToID: "peer-e", Kind: "join", Status: "failed",
			CreatedAt: time.Now(),
		},
	}
	harness := newShellTestHarness(t, state)
	harness.clickID(harness.ui.ids.chatHeaderMembers)
	harness.settle()

	if !harness.hasText("发送失败的邀请") || harness.hasText("待确认邀请") {
		t.Fatal("failed invitations were still counted as pending")
	}
	offlineID := harness.ui.inviteReinviteIDs[groupInviteKey("group-1", "peer-c")]
	onlineID := harness.ui.inviteReinviteIDs[groupInviteKey("group-1", "peer-e")]
	offline, ok := harness.findHit(offlineID)
	if !ok || !offline.Disabled || !strings.Contains(offline.Label, "离线") {
		t.Fatalf("offline failed invitation retry = %+v", offline)
	}
	online, ok := harness.findHit(onlineID)
	if !ok || online.Disabled || online.Label != "重试" {
		t.Fatalf("online failed invitation retry = %+v", online)
	}
	for _, peerID := range []string{"peer-c", "peer-e"} {
		if harness.hasHit(harness.ui.inviteWithdrawIDs[groupInviteKey("group-1", peerID)]) {
			t.Fatalf("failed invitation for %s still offered withdraw", peerID)
		}
	}

	harness.clickID(onlineID)
	command := harness.lastCommand()
	if command.Kind != domain.InviteMembers || command.GroupID != "group-1" ||
		len(command.IDs) != 1 || command.IDs[0] != "peer-e" {
		t.Fatalf("retry command = %+v", command)
	}
}

func TestConfiguredApplicationShortcutReplacesHardcodedDefault(t *testing.T) {
	state := shellTestState(t)
	for index := range state.Settings.Shortcuts {
		if state.Settings.Shortcuts[index].Action == shortcutActionOpenSettings {
			state.Settings.Shortcuts[index].Keys = "Ctrl+Shift+,"
		}
	}
	harness := newShellTestHarness(t, state)

	handled, err := harness.driver.ShortcutChord(gfx.ModifierControl, ',')
	if err != nil {
		t.Fatal(err)
	}
	if handled || harness.ui.section == sectionSettings {
		t.Fatal("the replaced Ctrl+, default still opened settings")
	}
	handled, err = harness.driver.ShortcutChord(gfx.ModifierControl|gfx.ModifierShift, ',')
	if err != nil {
		t.Fatal(err)
	}
	if !handled || harness.ui.section != sectionSettings {
		t.Fatal("configured Ctrl+Shift+, did not open settings")
	}
}

func TestNewInteractionOverlaysRemainCleanAtMinimumWindow(t *testing.T) {
	harness := newShellTestHarnessAtSize(t, shellTestState(t), 1000, 700)

	harness.clickID(harness.ui.ids.profileAvatar)
	harness.settle()
	requireShellLayout(t, harness.snapshot())
	if err := harness.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	harness.clickID(harness.ui.ids.chatEmoji)
	harness.settle()
	requireShellLayout(t, harness.snapshot())
	if err := harness.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	harness.clickLabel("消息输入框")
	if err := harness.driver.Type("@"); err != nil {
		t.Fatal(err)
	}
	harness.settle()
	requireShellLayout(t, harness.snapshot())
	if err := harness.driver.Key(gfx.KeyEscape, 0); err != nil {
		t.Fatal(err)
	}

	harness.clickID(harness.ui.ids.chatHeaderMembers)
	harness.settle()
	requireShellLayout(t, harness.snapshot())
}
