package desktop

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

const (
	shortcutActionSearchInConversation = "会话内搜索"
	shortcutActionQuickFind            = "快速查找"
	shortcutActionCreateGroup          = "创建群聊"
	shortcutActionOpenSettings         = "打开设置"
)

func (u *UI) openProfile() {
	u.closeShellMenu()
	u.closeOrganize()
	u.closeChatPickers()
	u.profile.open = true
	u.profile.err = ""
	u.profile.nickname.SetText(u.selfDisplayName())
	u.profile.signature.SetText(u.state.Settings.Signature)
	details := u.state.Settings.ProfileDetails
	u.profile.gender = max(0, slices.Index(profileGenderValues[:], details.Gender))
	for i, value := range profileDetailValues(details) {
		u.profile.details[i].SetText(value)
	}
	u.profile.presence = u.state.Settings.Presence
	if u.profile.presence == "" {
		u.profile.presence = domain.PresenceOnline
	}
	u.profile.avatar = u.selfAvatarPath()
	u.profile.avatarPreview = gfx.Bitmap{}
	u.profile.avatarPreviewRound = gfx.Bitmap{}
	u.profile.avatarPreviewGIF = animatedBitmap{}
	u.profile.avatarCrop = nil
	u.profile.builtinOpen = false
	u.profile.builtinID = ""
	u.profile.crop = profileAvatarCropState{}
}

func (u *UI) closeProfile() {
	u.profile.open = false
	u.profile.err = ""
	u.profile.avatarPreview = gfx.Bitmap{}
	u.profile.avatarPreviewRound = gfx.Bitmap{}
	u.profile.avatarPreviewGIF = animatedBitmap{}
	u.profile.avatarCrop = nil
	u.profile.builtinOpen = false
	u.profile.builtinID = ""
	u.profile.crop = profileAvatarCropState{}
}

func (u *UI) chooseProfileAvatar() {
	paths, err := u.openFilePicker(app.OpenFileOptions{
		Title:         i18n.T("选择头像"),
		AllowMultiple: false,
		Filters: []app.FileFilter{
			{Name: i18n.T("图片"), Pattern: "*.png;*.jpg;*.jpeg;*.gif;*.webp"},
			{Name: i18n.T("所有文件"), Pattern: "*.*"},
		},
	})
	if err != nil {
		if errors.Is(err, app.ErrCanceled) || errors.Is(err, app.ErrNoDriverResponse) {
			return
		}
		u.profile.err = i18n.T("无法打开图片选择器") + "：" + filePickerProblem(err)
		return
	}
	if len(paths) == 0 || strings.TrimSpace(paths[0]) == "" {
		return
	}
	path := paths[0]
	u.profile.crop = profileAvatarCropState{pending: true, source: path}
	u.requestAvatarImage(path)
	u.profile.err = ""
}

func (u *UI) requestAvatarImage(path string) {
	// Supersede any thumbnail probe already in flight. Its result must not
	// enter the editor before the newly selected source has been validated.
	delete(u.mediaImageQueued, path)
	u.ensureImage(path)
}

func (u *UI) saveProfile() {
	name := strings.TrimSpace(u.profile.nickname.Text())
	count := utf8.RuneCountInString(name)
	if count == 0 || count > 40 {
		u.profile.err = i18n.T("昵称需为 1 至 40 个字符")
		return
	}
	avatar := u.profile.avatar
	signature := strings.TrimSpace(u.profile.signature.Text())
	if utf8.RuneCountInString(signature) > 80 || strings.ContainsAny(signature, "\r\n\x00") {
		u.profile.err = i18n.T("个性签名最多 80 个字符，请保持单行。")
		return
	}
	var values [5]string
	for i := range u.profile.details {
		value := strings.TrimSpace(u.profile.details[i].Text())
		if utf8.RuneCountInString(value) > 80 || strings.ContainsAny(value, "\r\n\x00") {
			u.profile.err = i18n.T("个人资料字段需为单行，最多 80 个字符")
			return
		}
		values[i] = value
	}
	details := &domain.ProfileDetails{Gender: profileGenderValues[u.profile.gender],
		Company: values[0], Department: values[1], Phone: values[2], Mobile: values[3], Email: values[4]}
	cmd := domain.Command{Kind: domain.SetProfile, Name: name, Value: avatar, Signature: signature, Presence: u.profile.presence, ProfileDetails: details,
		RemoveAvatar: avatar == "" && u.selfAvatarPath() != ""}
	if avatar != "" && u.profile.avatarCrop != nil {
		cropCopy := *u.profile.avatarCrop
		cmd.AvatarCrop = &cropCopy
	} else if avatar != "" && bitmapReady(u.profile.avatarPreview) {
		cmd.AvatarBGRA, cmd.AvatarSize = u.profile.avatarPreview.Pix, u.profile.avatarPreview.Width
	} else if avatar != "" && avatar != u.selfAvatarPath() {
		if !bitmapReady(u.profile.avatarPreview) {
			u.profile.err = i18n.T("请先完成头像裁切")
			return
		}
	}
	u.submit(cmd)
	u.closeProfile()
}

func (u *UI) drawProfileDialog(canvas *gfx.Canvas, viewport ui.Rect) {
	dialog := components.BeginDialog(canvas, u.theme, viewport, components.DialogOptions{
		Layer: 74, Scope: u.ids.profileScope, DismissID: u.ids.profileDismiss,
		CloseID: u.ids.profileClose, InitialFocusID: u.ids.profileField,
		ContentSize: ui.Size{Width: 584}, FitBody: true, BodyHeight: 506,
		ButtonSize: dialogActionButtonSize,
	})
	layout := dialog.Begin(i18n.T("个人资料"), i18n.T("已填写的资料对已连接的 GoIM 和内网通联系人可见。"))
	var chooseClicked, submitted bool
	u.dialogPage.Draw(canvas, layout.Body, func() {
		ui.Part("profile-dialog-body")
		ui.Scroll().Fill().Scrollbars().Children(func() {
			ui.Column().FillWidth().Gap(8).Children(func() {
				ui.Row().Items(ui.Center).Gap(14).Children(func() {
					avatarName := strings.TrimSpace(u.profile.nickname.Text())
					if avatarName == "" {
						avatarName = u.state.Self.Name
					}
					avatar := ui.Row().Size(72, 72).Pad(4).Radius(36).Items(ui.Center).Justify(ui.Center).
						Hover(ui.Look{}.Background(u.palette.hover)).
						HitWith(u.ids.profileChooseImage, i18n.T("更换头像"), gfx.HitOptions{
							Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand, Hint: i18n.T("选择图片并调整裁切"),
						})
					avatar.Children(func() {
						u.withAnimatedAvatar(func() {
							u.avatarPresence(avatarName, u.profile.avatar, 64, u.profile.presence, true, u.palette.chat)
						})
					})
					if avatar.Clicked() {
						chooseClicked = true
					}
					ui.Column().Grow(1).Gap(6).Children(func() {
						ui.Text(i18n.T("头像")).FontSize(textSize(12)).Weight(gfx.WeightMedium)
						ui.Row().Gap(6).Children(func() {
							if namedButton(u.ids.profileBuiltinButton, i18n.T("内置头像")).XSmall().Outline().Clicked() {
								u.profile.builtinOpen = true
								u.profile.err = ""
							}
							if u.profile.avatar != "" && namedButton(u.ids.profileRemoveImage, i18n.T("移除头像")).XSmall().Ghost().Clicked() {
								u.profile.avatar = ""
								u.profile.builtinID = ""
								u.profile.avatarPreview = gfx.Bitmap{}
								u.profile.avatarPreviewRound = gfx.Bitmap{}
								u.profile.avatarPreviewGIF = animatedBitmap{}
								u.profile.avatarCrop = nil
								u.profile.err = ""
							}
						})
						ui.Text(i18n.T("点击头像上传图片（支持 GIF 动图），或选用内置小动物头像。")).FontSize(textSize(10.5)).Muted()
					})
				})
				ui.Row().FillWidth().Gap(16).Children(func() {
					profileFormColumn(i18n.T("昵称"), func() {
						submitted = ui.TextField(&u.profile.nickname, i18n.T("昵称"), i18n.T("输入昵称"), ui.WithID(u.ids.profileField)).
							Height(38).FillWidth().Submitted()
					})
					profileFormColumn(i18n.T("个性签名"), func() {
						submitted = ui.TextField(&u.profile.signature, i18n.T("个性签名"), i18n.T("写一句介绍，最多 80 字"), ui.WithID(u.ids.profileSignature)).
							Height(38).FillWidth().Submitted() || submitted
					})
				})
				ui.Row().Items(ui.Center).Gap(8).Children(func() {
					ui.Text(i18n.T("状态")).FontSize(textSize(12)).Weight(gfx.WeightMedium)
					ui.Text(i18n.T(profilePresenceName(u.profile.presence))).FontSize(textSize(11)).Muted()
				})
				ui.Row().FillWidth().Gap(8).Children(func() {
					for index, presence := range profilePresences {
						active := presence.value == u.profile.presence
						tint := presence.color
						if u.isDark() {
							tint = tint.Mix(ui.RGB(255, 255, 255), 0.32)
						}
						label := i18n.T(presence.label)
						button := ui.Row().Size(42, 36).Radius(8).Items(ui.Center).Justify(ui.Center).
							Hover(ui.Look{}.Background(u.palette.hover)).
							HitWith(u.ids.profilePresence.At(index), label, gfx.HitOptions{Role: gfx.RoleButton, Selected: active, Hint: label})
						if active {
							button.Background(u.palette.selected).Stroke(1, u.palette.selectedText)
						}
						if ui.Canvas().FocusVisible() == u.ids.profilePresence.At(index) {
							button.Stroke(1.5, u.theme.Ring)
						}
						button.Children(func() { ui.Icon(presence.icon).Size(19, 19).Color(tint) })
						if button.Clicked() {
							u.profile.presence = presence.value
						}
					}
				})
				u.drawProfileDetails()
				ui.Row().FillWidth().Gap(16).Children(func() {
					ui.Text(i18n.T("版本") + "  " + defaultIfEmpty(u.state.Self.Version, "—")).FontSize(textSize(11)).Muted().Grow(1).Ellipsis()
					ui.Text("IP  " + defaultIfEmpty(u.state.LocalIP, "—")).FontSize(textSize(11)).Muted().Grow(1).Ellipsis()
				})
				if sessionText, totalText, ok := u.selfOnlineDurationSummary(time.Now()); ok {
					ui.Text(i18n.T("在线时长") + "  " + i18n.T("本次 ") + sessionText + " · " + i18n.T("累计 ") + totalText + i18n.T("（仅自己可见）")).
						FontSize(textSize(11)).Muted().Ellipsis()
					canvas.RequestFrameIn(30 * time.Second)
				}
				if u.profile.err != "" {
					ui.Text(u.profile.err).FontSize(textSize(11)).Color(u.palette.danger).MaxLines(2)
				} else {
					ui.Text(i18n.T("隐身时不广播上线，已连接的会话仍可收发。")).FontSize(textSize(10.5)).Muted()
				}
			})
		})
	})
	paintDialogActions(canvas, u.theme, layout.Footer,
		components.ButtonAction{ID: u.ids.profileCancel, Label: i18n.T("取消"), Outline: true},
		components.ButtonAction{ID: u.ids.profileSave, Label: i18n.T("保存")},
	)
	dialog.End()
	switch {
	case canvas.Clicked(u.ids.profileDismiss), canvas.Clicked(u.ids.profileClose),
		canvas.Clicked(u.ids.profileCancel):
		u.closeProfile()
	case chooseClicked:
		u.chooseProfileAvatar()
	case submitted, canvas.Clicked(u.ids.profileSave):
		u.saveProfile()
	}
}

func (u *UI) syncProfileAvatarCrop(path string) {
	if (!u.profile.crop.open && !u.profile.crop.pending) || u.profile.crop.source != path {
		return
	}
	if bitmap, ok := u.imageCache[path]; ok && bitmapReady(bitmap) {
		u.profile.crop.open, u.profile.crop.pending = true, false
		u.profile.crop.err = ""
	}
}

func (u *UI) closeProfileAvatarEditor() {
	u.profile.crop = profileAvatarCropState{}
}

func (u *UI) rejectAvatarImage(path string, err error) {
	selected := false
	if u.profile.crop.source == path && (u.profile.crop.pending || u.profile.crop.open) {
		u.closeProfileAvatarEditor()
		selected = true
	}
	if u.groupAvatar.source == path && (u.groupAvatar.pending || u.groupAvatar.open) {
		u.closeGroupAvatarEditor()
		selected = true
	}
	if selected {
		message := i18n.T("无法读取图片，请检查文件是否存在或有读取权限。")
		if err != nil {
			message = i18n.T(err.Error())
		}
		u.showToast(i18n.T("无法选择头像"), message, components.ToastError)
	}
}

func (u *UI) activeAvatarCrop() *profileAvatarCropState {
	if u.groupAvatar.open {
		return &u.groupAvatar
	}
	if u.profile.crop.open {
		return &u.profile.crop
	}
	return nil
}

func (u *UI) drawProfileAvatarEditor(canvas *gfx.Canvas, viewport ui.Rect) {
	crop := &u.profile.crop
	bitmap := u.liveBitmap(canvas, crop.source)
	stageSize := float32(456)
	controlHeight := max(float32(32), u.theme.Metrics.ControlHeight)
	dialog := components.BeginDialog(canvas, u.theme, viewport, components.DialogOptions{
		Layer:          78,
		Scope:          u.ids.profileCropScope,
		DismissID:      u.ids.profileCropDismiss,
		CloseID:        u.ids.profileCropClose,
		InitialFocusID: u.ids.profileCropCanvas,
		ContentSize:    ui.Size{Width: 520},
		FitBody:        true,
		BodyHeight:     stageSize + controlHeight + 12,
		ButtonSize:     dialogActionButtonSize,
	})
	dialogLayout := dialog.Begin(i18n.T("裁剪图片"), "")
	options := components.AvatarEditorOptions{
		IDs: components.AvatarEditorIDs{
			Canvas: u.ids.profileCropCanvas, Zoom: u.ids.profileCropZoom,
			ZoomOut: u.ids.profileCropOut, ZoomIn: u.ids.profileCropIn,
		},
		Labels: components.AvatarEditorLabels{
			Hint:        i18n.T("拖动图片调整位置，滚轮、滑杆或按钮缩放；方形区域将作为头像。"),
			Canvas:      i18n.T("头像裁切区域"),
			Zoom:        i18n.T("缩放"),
			ZoomOut:     i18n.T("缩小"),
			ZoomIn:      i18n.T("放大"),
			Loading:     i18n.T("正在读取图片…"),
			Unavailable: i18n.T("无法读取这张图片"),
		},
		Bitmap:       bitmap,
		State:        crop.state,
		Backdrop:     u.theme.Popover,
		MaxStageSize: stageSize,
		Circular:     true,
		Loading:      !bitmapReady(bitmap) && crop.err == "",
		Error:        crop.err,
	}
	layout := components.BeginAvatarEditor(canvas, u.theme, dialogLayout.Body, options).Paint()
	crop.state, crop.layout = layout.State, layout
	paintDialogActions(canvas, u.theme, dialogLayout.Footer,
		components.ButtonAction{ID: u.ids.profileCropConfirm, Label: i18n.T("保存"), Disabled: !layout.Ready},
		components.ButtonAction{ID: u.ids.profileCropCancel, Label: i18n.T("取消"), Outline: true},
	)
	dialog.End()
	switch {
	case canvas.Clicked(u.ids.profileCropDismiss), canvas.Clicked(u.ids.profileCropClose),
		canvas.Clicked(u.ids.profileCropCancel):
		u.closeProfileAvatarEditor()
	case canvas.Clicked(u.ids.profileCropConfirm) && layout.Ready:
		canvas.AfterPaint(func() {
			u.commitProfileAvatarCrop()
			canvas.RequestFrame()
		})
	}
}

func (u *UI) commitProfileAvatarCrop() {
	crop := &u.profile.crop
	source, ok := u.imageCache[crop.source]
	if !ok || !crop.layout.Ready || !bitmapReady(source) {
		crop.err = i18n.T("头像还在处理中，请稍候")
		return
	}
	preview, ok := cropScaledBitmap(source, crop.layout.Crop, 256)
	if !ok {
		crop.err = i18n.T("无法读取这张图片")
		return
	}
	round, ok := circularBitmap(preview)
	if !ok {
		crop.err = i18n.T("无法读取这张图片")
		return
	}
	u.nextImageID++
	preview.ID, preview.Version = u.nextImageID, 1
	u.nextImageID++
	round.ID, round.Version = u.nextImageID, 1
	u.profile.avatar = crop.source
	u.profile.builtinID = ""
	u.profile.avatarPreview = preview
	u.profile.avatarPreviewRound = round
	u.profile.avatarPreviewGIF = animatedBitmap{}
	u.profile.avatarCrop = nil
	if anim, ok := u.gifCache[crop.source]; ok && len(anim.frames) > 1 && source.Width > 0 && source.Height > 0 {
		u.profile.avatarCrop = &domain.AvatarCrop{
			X: float64(crop.layout.Crop.X) / float64(source.Width),
			Y: float64(crop.layout.Crop.Y) / float64(source.Height),
			W: float64(crop.layout.Crop.Width) / float64(source.Width),
			H: float64(crop.layout.Crop.Height) / float64(source.Height),
		}
		previewFrames := make([]animatedBitmapFrame, 0, len(anim.frames))
		var total time.Duration
		for _, f := range anim.frames {
			cropped, ok := cropScaledBitmap(f.bitmap, crop.layout.Crop, 128)
			if !ok {
				continue
			}
			u.nextImageID++
			cropped.ID, cropped.Version = u.nextImageID, 1
			previewFrames = append(previewFrames, animatedBitmapFrame{bitmap: cropped, delay: f.delay})
			total += f.delay
		}
		if len(previewFrames) > 1 {
			u.profile.avatarPreviewGIF = animatedBitmap{frames: previewFrames, total: total}
		}
	}
	u.profile.err = ""
	u.markAvatarImage(crop.source)
	u.closeProfileAvatarEditor()
}

var profileDetailNames = [...]string{"company", "department", "phone", "mobile", "email"}
var profileDetailLabels = [...]string{"单位", "部门", "电话", "手机", "邮箱"}
var profileGenderValues = [...]string{"", "male", "female"}
var profileGenderLabels = [...]string{"不填写", "男", "女"}

func profileDetailValues(details domain.ProfileDetails) [5]string {
	return [5]string{details.Company, details.Department, details.Phone, details.Mobile, details.Email}
}

func profileFormColumn(label string, control func()) {
	ui.Column().Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
		ui.Text(label).FontSize(textSize(12)).Weight(gfx.WeightMedium)
		control()
	})
}

func formatOnlineDuration(d time.Duration) string {
	if d < time.Minute {
		return i18n.T("不到 1 分钟")
	}
	totalMinutes := int(d / time.Minute)
	days := totalMinutes / (24 * 60)
	hours := (totalMinutes % (24 * 60)) / 60
	mins := totalMinutes % 60
	var parts []string
	if days > 0 {
		parts = append(parts, intString(days)+" "+i18n.T("天"))
	}
	if hours > 0 {
		parts = append(parts, intString(hours)+" "+i18n.T("小时"))
	}
	if mins > 0 || len(parts) == 0 {
		parts = append(parts, intString(mins)+" "+i18n.T("分钟"))
	}
	return strings.Join(parts, " ")
}

func (u *UI) selfOnlineDurationSummary(now time.Time) (sessionText, totalText string, ok bool) {
	if u.state.SessionStartedAt.IsZero() && u.state.PriorOnlineSeconds <= 0 {
		return "", "", false
	}
	var session time.Duration
	if !u.state.SessionStartedAt.IsZero() {
		session = now.Sub(u.state.SessionStartedAt)
		if session < 0 {
			session = 0
		}
	}
	total := time.Duration(max(int64(0), u.state.PriorOnlineSeconds))*time.Second + session
	return formatOnlineDuration(session), formatOnlineDuration(total), true
}

func (u *UI) drawProfileDetails() {
	field := func(i int) {
		label := i18n.T(profileDetailLabels[i])
		profileFormColumn(label, func() {
			ui.TextField(&u.profile.details[i], label, i18n.T("选填"), ui.WithID(u.ids.profileDetails[i])).Height(34).FillWidth()
		})
	}
	ui.Divider()
	ui.Row().FillWidth().Gap(16).Children(func() {
		profileFormColumn(i18n.T("性别"), func() {
			ui.Row().Height(34).Gap(5).Items(ui.Center).Children(func() {
				for i, label := range profileGenderLabels {
					button := namedButton(u.ids.profileGender.At(i), i18n.T(label)).XSmall()
					if i != u.profile.gender {
						button.Outline()
					}
					if button.Clicked() {
						u.profile.gender = i
					}
				}
			})
		})
		field(0)
	})
	ui.Row().FillWidth().Gap(16).Children(func() { field(1); field(2) })
	ui.Row().FillWidth().Gap(16).Children(func() { field(3); field(4) })
}

var profilePresences = [...]struct {
	value domain.Presence
	label string
	icon  gfx.Icon
	color ui.Color
}{
	{domain.PresenceOnline, "在线", CircleCheck, ui.RGB(31, 139, 83)},
	{domain.PresenceAway, "离开", Clock, ui.RGB(168, 103, 28)},
	{domain.PresenceBusy, "工作中", presenceBriefcase, ui.RGB(174, 63, 68)},
	{domain.PresenceInvisible, "隐身", presenceHidden, ui.RGB(100, 109, 130)},
}

func profilePresenceName(value domain.Presence) string {
	for _, p := range profilePresences {
		if p.value == value {
			return p.label
		}
	}
	return profilePresences[0].label
}

var presenceBriefcase = viewerLineIcon(
	gfx.MoveTo(3, 7), gfx.LineTo(21, 7), gfx.LineTo(21, 20), gfx.LineTo(3, 20), gfx.ClosePath(),
	gfx.MoveTo(8, 7), gfx.LineTo(8, 4), gfx.LineTo(16, 4), gfx.LineTo(16, 7), gfx.MoveTo(3, 12), gfx.LineTo(21, 12),
)
var presenceHidden = viewerLineIcon(
	gfx.MoveTo(3, 3), gfx.LineTo(21, 21),
	gfx.MoveTo(10, 5.5), gfx.CubicTo(15, 3, 20, 8, 22, 12), gfx.QuadTo(20, 15, 18, 16.5),
	gfx.MoveTo(6, 7), gfx.QuadTo(3, 9, 2, 12), gfx.CubicTo(6, 18, 12, 21, 16, 18),
)

func peerPresenceLabel(peer domain.Peer) string {
	if !peer.VisibleOnline() {
		return i18n.T("离线")
	}
	for _, status := range profilePresences {
		if peer.Presence == status.value {
			return i18n.T(status.label)
		}
	}
	return i18n.T("在线")
}

func (u *UI) closeChatPickers() {
	u.closeEmojiPicker()
	u.closeMention()
}

func (u *UI) closeMention() {
	u.mention.open = false
	u.mention.start = 0
	u.mention.query = ""
	u.mention.selected = 0
	u.mention.candidates = u.mention.candidates[:0]
}

func (u *UI) syncMention() {
	if u.chatEditor == nil {
		u.closeMention()
		return
	}
	conversation := u.state.Conversation(u.selected)
	if conversation.Kind != "group" || u.chatReadOnlyReason(conversation) != "" {
		u.closeMention()
		return
	}
	start, query, ok := mentionQuery(u.chatEditor)
	if !ok {
		u.closeMention()
		return
	}
	queryChanged := !u.mention.open || u.mention.start != start || u.mention.query != query
	u.mention.open = true
	u.mention.start = start
	u.mention.query = query
	if queryChanged {
		u.mention.selected = 0
	}
	group := u.state.Group(conversation.GroupID)
	candidates := u.mention.candidates[:0]
	if group.OwnerID != "" && group.OwnerID == u.state.Self.ID {
		if query == "" || containsFold("所有人", query) || strings.EqualFold(query, "all") {
			candidates = append(candidates, mentionCandidate{
				peerID:     mentionAllPeerID,
				name:       i18n.T("所有人"),
				insertName: "所有人",
				online:     true,
			})
		}
	}
	for _, peer := range orderedMembers(u, group) {
		if peer.ID == "" || peer.ID == u.state.Self.ID {
			continue
		}
		name := u.groupMemberName(group.ID, peer.ID)
		nick := u.groupNickname(group.ID, peer.ID)
		if name == "" || query != "" && !containsFold(name, query) && !containsFold(peer.Name, query) && !containsFold(nick, query) {
			continue
		}
		// Never leak private local contact remarks into outgoing @mention text.
		insertName := nick
		if insertName == "" {
			insertName = peer.Name
		}
		if insertName == "" {
			insertName = name
		}
		candidates = append(candidates, mentionCandidate{
			peerID: peer.ID, name: name, insertName: insertName, online: peer.Online, avatar: peer.Avatar,
		})
		if len(candidates) >= 8 {
			break
		}
	}
	u.mention.candidates = candidates
	if len(candidates) == 0 {
		u.mention.selected = 0
	} else if u.mention.selected >= len(candidates) {
		u.mention.selected = len(candidates) - 1
	}
}

func mentionQuery(editor *text.Editor) (int, string, bool) {
	if editor == nil {
		return 0, "", false
	}
	runes := []rune(editor.String())
	caret := min(max(editor.Caret(), 0), len(runes))
	if caret == 0 {
		return 0, "", false
	}
	for index := caret - 1; index >= 0; index-- {
		char := runes[index]
		if char == '\n' || unicode.IsSpace(char) {
			return 0, "", false
		}
		if char != '@' {
			continue
		}
		if index > 0 && !unicode.IsSpace(runes[index-1]) {
			return 0, "", false
		}
		return index, string(runes[index+1 : caret]), true
	}
	return 0, "", false
}

func (u *UI) moveMention(delta int) {
	if !u.mention.open || len(u.mention.candidates) == 0 {
		return
	}
	next := u.mention.selected + delta
	if next < 0 {
		next = len(u.mention.candidates) - 1
	}
	if next >= len(u.mention.candidates) {
		next = 0
	}
	u.mention.selected = next
}

func (u *UI) insertMention() bool {
	if !u.mention.open || len(u.mention.candidates) == 0 || u.chatEditor == nil {
		return false
	}
	selected := u.mention.selected
	if selected < 0 || selected >= len(u.mention.candidates) {
		selected = 0
	}
	choice := u.mention.candidates[selected]
	end := u.chatEditor.Caret()
	if u.mention.start < 0 || end < u.mention.start {
		u.closeMention()
		return false
	}
	defer u.beginDraftEdit()()
	u.chatEditor.SetSelection(text.Range{Start: u.mention.start, End: end})
	mentionText := choice.insertName
	if mentionText == "" {
		mentionText = choice.name
	}
	u.chatEditor.Insert("@" + mentionText + " ")
	u.closeMention()
	if u.selected != "" {
		u.drafts[u.selected] = u.chatEditor.String()
	}
	u.syncChatInput(true)
	return true
}

func (u *UI) drawMentionPicker(canvas *gfx.Canvas, viewport ui.Rect) {
	if !u.mention.open {
		return
	}
	if !u.composerBox.Valid() || !u.mentionEditor.Valid() {
		u.closeMention()
		return
	}
	conversation := u.state.Conversation(u.selected)
	anchor := u.composerBox.Rect()
	if anchor.Width <= 0 {
		anchor = u.mentionEditor.Rect()
	}
	if conversation.Kind != "group" || anchor.Width <= 0 {
		u.closeMention()
		return
	}
	bodyHeight := float32(42)
	if len(u.mention.candidates) > 0 {
		bodyHeight = float32(min(len(u.mention.candidates), 8) * 38)
	}
	popover := components.BeginPopover(canvas, u.theme, viewport, anchor, components.PopoverOptions{
		Layer: 58, Scope: u.ids.mentionScope, DismissID: u.ids.mentionDismiss,
		Side: components.PopoverTop, Align: components.PopoverAlignStart,
		SideOffset: 8, ContentSize: ui.Size{Width: 390}, BodyHeight: bodyHeight,
	})
	layout := popover.Begin(i18n.T("提及成员"), i18n.T("↑↓ 选择 · Enter 插入 · Esc 关闭"))
	u.mentionPage.Draw(canvas, layout.Body, func() {
		ui.Column().Fill().Gap(2).Children(func() {
			if len(u.mention.candidates) == 0 {
				u.emptyListMessage(i18n.T("没有匹配的成员"), i18n.T("换一个群昵称或昵称试试。"))
				return
			}
			for index, candidate := range u.mention.candidates {
				background := ui.Color{}
				if index == u.mention.selected {
					background = u.palette.selected
				}
				row := ui.Row().FillWidth().Height(36).PadSides(7, 8, 7, 8).Radius(radiusControl).
					Background(background).Hover(ui.Look{}.Background(u.palette.hover)).
					HitWith(u.mentionCandidateIDs[candidate.peerID], i18n.T("提及 ")+candidate.name,
						gfx.HitOptions{Role: gfx.RoleButton, Selected: index == u.mention.selected}).
					Children(func() {
						if candidate.peerID == mentionAllPeerID {
							ui.Row().Size(26, 26).Radius(13).Background(u.theme.Primary.WithAlpha(0.14)).
								Center().Shrink(0).Children(func() {
								ui.Icon(u.iconAt).Size(13.5, 13.5).Color(u.theme.Primary)
							})
							ui.Text(candidate.name).FontSize(textSize(12.5)).Weight(gfx.WeightSemibold).Color(u.theme.Primary).Grow(1).Ellipsis()
							ui.Text(i18n.T("提醒群内所有成员")).FontSize(textSize(10.5)).Muted().Ellipsis()
						} else {
							u.avatarStatus(candidate.name, candidate.avatar, 26, candidate.online)
							ui.Text(candidate.name).FontSize(textSize(12.5)).Weight(gfx.WeightMedium).Grow(1).Ellipsis()
							ui.Text("@" + candidate.name).FontSize(textSize(10.5)).Muted().Ellipsis()
						}
					})
				if row.Clicked() {
					u.mention.selected = index
					u.insertMention()
				}
			}
		})
	})
	popover.End()
	if canvas.Clicked(u.ids.mentionDismiss) {
		u.closeMention()
	}
}

func (u *UI) avatarStatus(name, path string, size float32, online bool) {
	u.avatarStatusOn(name, path, size, online, u.palette.chat)
}

func (u *UI) avatarStatusOn(name, path string, size float32, online bool, ring ui.Color) {
	u.avatarWithPresence(name, path, size, online, true, ring)
}

func (u *UI) avatarWithPresence(name, path string, size float32, online, presence bool, ring ui.Color) {
	status := domain.PresenceOffline
	if online {
		status = domain.PresenceOnline
	}
	u.avatarPresence(name, path, size, status, presence, ring)
}

func visiblePeerPresence(peer domain.Peer) domain.Presence {
	if !peer.VisibleOnline() {
		return domain.PresenceOffline
	}
	if peer.Presence == "" {
		return domain.PresenceOnline
	}
	return peer.Presence
}

func (u *UI) peerAvatarStatus(name, path string, size float32, peer domain.Peer, ring ui.Color) {
	u.avatarPresence(name, path, size, visiblePeerPresence(peer), true, ring)
}

var presenceOffline = viewerLineIcon(
	gfx.MoveTo(21, 12), gfx.CubicTo(21, 17, 17, 21, 12, 21),
	gfx.CubicTo(7, 21, 3, 17, 3, 12), gfx.CubicTo(3, 7, 7, 3, 12, 3),
	gfx.CubicTo(17, 3, 21, 7, 21, 12), gfx.ClosePath(),
	gfx.MoveTo(8, 12), gfx.LineTo(16, 12),
)

func (u *UI) initialsAvatarColors(online bool) (bg, fg ui.Color) {
	if online {
		return ui.RGB(37, 99, 235), ui.RGB(255, 255, 255)
	}
	return u.palette.mutedAvatar, u.palette.secondaryText
}

func (u *UI) avatarPresence(name, path string, size float32, status domain.Presence, presence bool, ring ui.Color) {
	if status == "" {
		status = domain.PresenceOnline
	}
	if name == "" {
		name = "?"
	}
	online := status != domain.PresenceOffline && status != domain.PresenceInvisible
	ui.Stack().Size(size, size).Shrink(0).Children(func() {
		bitmap := u.liveAvatarBitmap(ui.Canvas(), path)
		if path != "" && path == u.profile.avatar {
			if len(u.profile.avatarPreviewGIF.frames) > 1 {
				frame, delay := u.profile.avatarPreviewGIF.frameAt(time.Now())
				if bitmapReady(frame) {
					if c := ui.Canvas(); c != nil && delay > 0 && !u.avatarTimelineMode {
						c.RequestFrameIn(delay)
					}
					bitmap = frame
				}
			} else if bitmapReady(u.profile.avatarPreviewRound) {
				bitmap = u.profile.avatarPreviewRound
			}
		}
		hasCustom := bitmapReady(bitmap)
		bg, fg := u.palette.mutedAvatar, u.palette.avatarText
		if !hasCustom {
			bg, fg = u.initialsAvatarColors(online)
		}
		avatar := ui.Stack().Size(size, size).Radius(size / 2).Clip().
			Background(bg)
		avatar.Children(func() {
			if hasCustom {
				ui.Image(bitmap).Fill().Radius(size / 2)
				return
			}
			ui.Row().Fill().Items(ui.Center).Justify(ui.Center).Children(func() {
				u.avatarInitialColor(name, size, fg)
			})
		})
		if !presence {
			return
		}
		dot := max(12, size*0.32)
		color := u.palette.secondaryText
		icon := presenceOffline
		for _, entry := range profilePresences {
			if status == entry.value {
				icon, color = entry.icon, entry.color
				break
			}
		}
		ui.Stack().Size(dot, dot).Absolute().Right(0).Bottom(0).Radius(dot / 2).
			Background(ring).Items(ui.Center).Justify(ui.Center).Children(func() {
			ui.Icon(icon).Size(dot-2, dot-2).Color(color)
		})
	})
}

func (u *UI) groupNickname(groupID, peerID string) string {
	return u.groupNicknames[groupInviteKey(groupID, peerID)]
}

func (u *UI) groupMemberName(groupID, peerID string) string {
	peer := u.state.Peer(peerID)
	if peer.Remark != "" {
		return peer.Remark
	}
	if name := u.groupNickname(groupID, peerID); name != "" {
		return name
	}
	return peer.DisplayName()
}

func (u *UI) messageSenderName(conversation domain.Conversation, message domain.Message) string {
	if conversation.Kind == "group" {
		if peer := u.state.Peer(message.SenderID); peer.Remark != "" {
			return peer.Remark
		}
		if name := strings.TrimSpace(message.Nickname); name != "" {
			return name
		}
		return u.groupMemberName(conversation.GroupID, message.SenderID)
	}
	return u.state.Peer(message.SenderID).DisplayName()
}

func (u *UI) openGroupNicknameEdit(group domain.Group) {
	u.nicknameOpen = true
	u.nicknameGroup = group.ID
	u.nicknameErr = ""
	u.nicknameField.SetText(u.groupNickname(group.ID, u.state.Self.ID))
}

func (u *UI) saveGroupNickname(group domain.Group) {
	value := strings.TrimSpace(u.nicknameField.Text())
	if utf8.RuneCountInString(value) > 30 {
		u.nicknameErr = i18n.T("群昵称最多 30 个字符")
		return
	}
	u.submit(domain.Command{Kind: domain.SetGroupNickname, GroupID: group.ID, Value: value})
	u.nicknameOpen = false
	u.nicknameErr = ""
}

func (u *UI) drawGroupNicknameEditor(group domain.Group) {
	if u.nicknameGroup != "" && u.nicknameGroup != group.ID {
		u.nicknameOpen = false
		u.nicknameErr = ""
	}
	current := u.groupNickname(group.ID, u.state.Self.ID)
	display := current
	if display == "" {
		display = i18n.T("使用本名")
	}
	if !u.nicknameOpen {
		ui.Row().Height(40).Items(ui.Center).Gap(10).Children(func() {
			ui.Column().Grow(1).Gap(2).Children(func() {
				ui.Text(i18n.T("我在群里的昵称")).FontSize(textSize(13))
				ui.Text(display).FontSize(textSize(10.5)).Muted().Ellipsis()
			})
			edit := u.iconButton(u.ids.memberStartNickname, u.iconPencil, i18n.T("修改我的群昵称"), 28)
			if edit.Clicked() {
				u.openGroupNicknameEdit(group)
			}
		})
		return
	}
	ui.Column().FillWidth().Gap(5).Children(func() {
		ui.Row().Height(36).Items(ui.Center).Gap(8).Children(func() {
			field := ui.TextField(&u.nicknameField, i18n.T("我在群里的昵称"), i18n.T("留空使用本名"), ui.WithID(u.ids.memberNickname)).
				Height(36).Grow(1)
			if namedButton(u.ids.memberCancelNickname, i18n.T("取消")).XSmall().Outline().Clicked() {
				u.nicknameOpen = false
				u.nicknameErr = ""
			}
			if namedButton(u.ids.memberSaveNickname, i18n.T("保存")).XSmall().Clicked() || field.Submitted() {
				u.saveGroupNickname(group)
			}
		})
		if u.nicknameErr != "" {
			ui.Text(u.nicknameErr).FontSize(textSize(10.5)).Color(u.palette.danger)
		}
	})
}

func groupInviteKey(groupID, peerID string) string {
	return groupID + "/" + peerID
}

func (u *UI) outgoingInvitation(groupID, peerID string, statuses ...string) (domain.Invitation, bool) {
	for _, invitation := range u.outgoingInvites {
		if invitation.GroupID != groupID || invitation.ToID != peerID {
			continue
		}
		for _, status := range statuses {
			if invitation.Status == status || status == "pending" && invitation.Status == "" {
				return invitation, true
			}
		}
	}
	return domain.Invitation{}, false
}

func (u *UI) inviteWithdraw(group domain.Group, peer domain.Peer, invitation domain.Invitation) {
	u.submit(domain.Command{
		Kind:         domain.WithdrawInvite,
		GroupID:      group.ID,
		PeerID:       peer.ID,
		InvitationID: invitation.ID,
	})
}

func (u *UI) inviteAgain(group domain.Group, peer domain.Peer) {
	u.submit(domain.Command{Kind: domain.InviteMembers, GroupID: group.ID, IDs: []string{peer.ID}})
}

func (u *UI) drawGroupInvitations(group domain.Group, owner bool) {
	u.drawOutgoingOwnershipInvites(group, owner)

	pending := 0
	for _, peerID := range group.Pending {
		if peerID == "" {
			continue
		}
		if invitation, found := u.outgoingInvitation(group.ID, peerID, "pending", "failed"); found &&
			invitation.Status == "failed" {
			continue
		}
		pending++
	}
	for _, invitation := range u.outgoingInvites {
		if invitation.GroupID == group.ID && invitation.ToID != "" &&
			(invitation.Status == "" || invitation.Status == "pending") &&
			!containsString(group.Pending, invitation.ToID) {
			pending++
		}
	}
	if pending > 0 {
		ui.Row().Height(30).Items(ui.Center).Gap(8).Children(func() {
			ui.Text(i18n.T("待确认邀请")).FontSize(textSize(12)).Weight(gfx.WeightSemibold)
			u.badgeText(intString(pending), false)
		})
		for _, peerID := range group.Pending {
			if peerID == "" {
				continue
			}
			invitation, _ := u.outgoingInvitation(group.ID, peerID, "pending", "failed")
			u.drawOutgoingInviteRow(group, peerID, invitation, i18n.T("待确认"), owner, "withdraw")
		}
		for _, invitation := range u.outgoingInvites {
			if invitation.GroupID != group.ID || invitation.ToID == "" ||
				containsString(group.Pending, invitation.ToID) {
				continue
			}
			if invitation.Status != "" && invitation.Status != "pending" {
				continue
			}
			u.drawOutgoingInviteRow(group, invitation.ToID, invitation, i18n.T("待确认"), owner, "withdraw")
		}
	}

	failed := 0
	for _, peerID := range group.Pending {
		if peerID == "" {
			continue
		}
		if invitation, found := u.outgoingInvitation(group.ID, peerID, "failed"); found &&
			invitation.Status == "failed" {
			failed++
		}
	}
	for _, invitation := range u.outgoingInvites {
		if invitation.GroupID == group.ID && invitation.Status == "failed" &&
			invitation.ToID != "" && !containsString(group.Pending, invitation.ToID) {
			failed++
		}
	}
	if failed > 0 {
		ui.Row().Height(30).Items(ui.Center).Gap(8).Children(func() {
			ui.Text(i18n.T("发送失败的邀请")).FontSize(textSize(12)).Weight(gfx.WeightSemibold)
			u.badgeText(intString(failed), false)
		})
		for _, peerID := range group.Pending {
			if peerID == "" {
				continue
			}
			invitation, found := u.outgoingInvitation(group.ID, peerID, "failed")
			if !found || invitation.Status != "failed" {
				continue
			}
			u.drawOutgoingInviteRow(group, peerID, invitation, i18n.T("发送失败"), owner, "retry")
		}
		for _, invitation := range u.outgoingInvites {
			if invitation.GroupID != group.ID || invitation.Status != "failed" ||
				invitation.ToID == "" || containsString(group.Pending, invitation.ToID) {
				continue
			}
			u.drawOutgoingInviteRow(group, invitation.ToID, invitation, i18n.T("发送失败"), owner, "retry")
		}
	}

	rejected := 0
	for _, invitation := range u.outgoingInvites {
		if invitation.GroupID == group.ID && invitation.Status == "rejected" && invitation.ToID != "" {
			rejected++
		}
	}
	if rejected > 0 {
		ui.Row().Height(30).Items(ui.Center).Gap(8).Children(func() {
			ui.Text(i18n.T("已拒绝邀请")).FontSize(textSize(12)).Weight(gfx.WeightSemibold)
			u.badgeText(intString(rejected), false)
		})
		for _, invitation := range u.outgoingInvites {
			if invitation.GroupID != group.ID || invitation.Status != "rejected" || invitation.ToID == "" {
				continue
			}
			u.drawOutgoingInviteRow(group, invitation.ToID, invitation, i18n.T("已拒绝"), owner, "retry")
		}
	}
}

func (u *UI) drawOutgoingOwnershipInvites(group domain.Group, owner bool) {
	if !owner {
		return
	}
	count := 0
	for _, invitation := range u.ownershipInvites {
		if invitation.GroupID == group.ID && invitation.ToID != "" {
			count++
		}
	}
	if count == 0 {
		return
	}
	ui.Row().Height(30).Items(ui.Center).Gap(8).Children(func() {
		ui.Text(i18n.T("群主转让")).FontSize(textSize(12)).Weight(gfx.WeightSemibold)
		u.badgeText(intString(count), false)
	})
	for _, invitation := range u.ownershipInvites {
		if invitation.GroupID != group.ID || invitation.ToID == "" {
			continue
		}
		peer := u.state.Peer(invitation.ToID)
		peerLabel := u.groupMemberName(group.ID, peer.ID)
		if peerLabel == "" {
			peerLabel = peer.DisplayName()
		}
		status := i18n.T("等待 ") + peerLabel + i18n.T(" 接受群主转让")
		switch invitation.Status {
		case "failed":
			status = i18n.T("群主转让邀请发送失败")
		case "rejected":
			status = peerLabel + i18n.T(" 已拒绝群主转让")
		case "accepted":
			status = i18n.T("已接受，正在完成群主转让")
		case "completed":
			status = i18n.T("群主转让已完成")
		case "expired":
			status = i18n.T("群主转让邀请已过期")
		}
		ui.Row().FillWidth().MinHeight(42).PadX(8).Items(ui.Center).Gap(9).Children(func() {
			u.avatarStatus(peerLabel, peer.Avatar, 26, peerOnline(u, peer.ID))
			ui.Column().Grow(1).Gap(2).Children(func() {
				ui.Text(i18n.T("群主转让给 ") + peerLabel).FontSize(textSize(12)).Weight(gfx.WeightMedium).Ellipsis()
				ui.Text(status).FontSize(textSize(10.5)).Muted().Ellipsis()
			})
		})
	}
}

func (u *UI) drawOutgoingInviteRow(group domain.Group, peerID string,
	invitation domain.Invitation, status string, owner bool, action string) {
	peer := u.state.Peer(peerID)
	peerLabel := u.groupMemberName(group.ID, peer.ID)
	if peerLabel == "" {
		peerLabel = peer.DisplayName()
	}
	key := groupInviteKey(group.ID, peerID)
	ui.Row().Height(42).PadX(8).Items(ui.Center).Gap(9).Children(func() {
		u.avatarStatus(peerLabel, peer.Avatar, 26, peerOnline(u, peer.ID))
		ui.Column().Grow(1).Gap(2).Children(func() {
			ui.Text(peerLabel).FontSize(textSize(12)).Weight(gfx.WeightMedium).Ellipsis()
			ui.Text(status).FontSize(textSize(10.5)).Muted().Ellipsis()
		})
		if !owner {
			return
		}
		if action == "withdraw" {
			withdraw := namedButton(u.inviteWithdrawIDs[key], i18n.T("撤回")).XSmall().Outline()
			if withdraw.Clicked() {
				u.inviteWithdraw(group, peer, invitation)
			}
			return
		}
		if action != "retry" {
			return
		}
		label := i18n.T("重试")
		if status == i18n.T("已拒绝") {
			label = i18n.T("重新邀请")
		}
		if !peer.Online {
			label += i18n.T("（离线）")
		}
		again := namedButton(u.inviteReinviteIDs[key], label).XSmall().Outline().
			Disabled(!peer.Online)
		if again.Clicked() && peer.Online {
			u.inviteAgain(group, peer)
		}
	})
}

func (u *UI) configuredShortcut(action string) (string, bool) {
	for _, shortcut := range u.state.Settings.Shortcuts {
		if shortcut.Action == action {
			return shortcut.Keys, true
		}
	}
	return "", false
}

func (u *UI) shortcutTriggered(action, fallback string, event gfx.KeyEvent) bool {
	keys, found := u.configuredShortcut(action)
	if !found {
		keys = fallback
	}
	return shortcutMatches(keys, event)
}

func shortcutMatches(keys string, event gfx.KeyEvent) bool {
	if event.Release {
		return false
	}
	configured, ok := canonicalShortcut(keys)
	if !ok {
		return false
	}
	actual, ok := canonicalEventShortcut(event)
	return ok && configured == actual
}

func canonicalEventShortcut(event gfx.KeyEvent) (string, bool) {
	name := ""
	switch event.Key {
	case gfx.KeyEnter:
		name = "ENTER"
	case gfx.KeySpace:
		name = "SPACE"
	case gfx.KeyTab:
		name = "TAB"
	case gfx.KeyBackspace:
		name = "BACKSPACE"
	case gfx.KeyDelete:
		name = "DELETE"
	case gfx.KeyHome:
		name = "HOME"
	case gfx.KeyEnd:
		name = "END"
	case gfx.KeyPageUp:
		name = "PAGEUP"
	case gfx.KeyPageDown:
		name = "PAGEDOWN"
	case gfx.KeyInsert:
		name = "INSERT"
	case gfx.KeyLeft, gfx.KeyRight, gfx.KeyUp, gfx.KeyDown:
		name = map[gfx.Key]string{
			gfx.KeyLeft: "LEFT", gfx.KeyRight: "RIGHT", gfx.KeyUp: "UP", gfx.KeyDown: "DOWN",
		}[event.Key]
	case gfx.KeyF1, gfx.KeyF2, gfx.KeyF3, gfx.KeyF4, gfx.KeyF5, gfx.KeyF6,
		gfx.KeyF7, gfx.KeyF8, gfx.KeyF9, gfx.KeyF10, gfx.KeyF11, gfx.KeyF12:
		name = "F" + intString(int(event.Key-gfx.KeyF1)+1)
	default:
		name = strings.ToUpper(strings.TrimSpace(event.Text))
		if utf8.RuneCountInString(name) == 1 {
			// Keep the character identity; modifier matching below is case-insensitive.
		}
	}
	if name == "" {
		return "", false
	}
	var parts []string
	if event.Modifiers&gfx.ModifierControl != 0 {
		parts = append(parts, "CTRL")
	}
	if event.Modifiers&gfx.ModifierAlt != 0 {
		parts = append(parts, "ALT")
	}
	if event.Modifiers&gfx.ModifierShift != 0 {
		parts = append(parts, "SHIFT")
	}
	if event.Modifiers&gfx.ModifierMeta != 0 {
		parts = append(parts, "META")
	}
	parts = append(parts, name)
	return strings.Join(parts, "+"), true
}

func canonicalShortcut(keys string) (string, bool) {
	keys = strings.TrimSpace(keys)
	if keys == "" {
		return "", false
	}
	key := ""
	prefix := keys
	if strings.HasSuffix(keys, "++") {
		key = "+"
		prefix = strings.TrimSuffix(keys, "++")
	} else {
		index := strings.LastIndexByte(keys, '+')
		if index < 0 {
			key = keys
			prefix = ""
		} else {
			key = strings.TrimSpace(keys[index+1:])
			prefix = keys[:index]
		}
	}
	key = shortcutKeyName(key)
	if key == "" {
		return "", false
	}
	var modifiers []string
	if strings.TrimSpace(prefix) != "" {
		for _, part := range strings.Split(prefix, "+") {
			switch strings.ToLower(strings.TrimSpace(part)) {
			case "ctrl", "control":
				modifiers = append(modifiers, "CTRL")
			case "alt", "option":
				modifiers = append(modifiers, "ALT")
			case "shift":
				modifiers = append(modifiers, "SHIFT")
			case "meta", "cmd", "command", "win", "super":
				modifiers = append(modifiers, "META")
			default:
				return "", false
			}
		}
	}
	modifiers = append(modifiers, key)
	return strings.Join(modifiers, "+"), true
}

func shortcutKeyName(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	switch strings.ToLower(key) {
	case "enter", "return":
		return "ENTER"
	case "space", "spacebar":
		return "SPACE"
	case "tab":
		return "TAB"
	case "backspace":
		return "BACKSPACE"
	case "delete", "del":
		return "DELETE"
	case "home":
		return "HOME"
	case "end":
		return "END"
	case "pageup":
		return "PAGEUP"
	case "pagedown":
		return "PAGEDOWN"
	case "insert":
		return "INSERT"
	case "left":
		return "LEFT"
	case "right":
		return "RIGHT"
	case "up":
		return "UP"
	case "down":
		return "DOWN"
	case "esc", "escape":
		return "ESCAPE"
	}
	lower := strings.ToLower(key)
	if len(lower) > 1 && lower[0] == 'f' {
		number := 0
		valid := true
		for _, char := range lower[1:] {
			if char < '0' || char > '9' {
				valid = false
				break
			}
			number = number*10 + int(char-'0')
		}
		if valid && number >= 1 && number <= 12 {
			return "F" + intString(number)
		}
	}
	if utf8.RuneCountInString(key) != 1 {
		return ""
	}
	return strings.ToUpper(key)
}
