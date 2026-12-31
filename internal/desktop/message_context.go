package desktop

import (
	"errors"
	"github.com/vivaui/viva/gfx"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"

	"goim/internal/domain"
	"goim/internal/i18n"
)

const maxRecalledTextEntries = 64

func (u *UI) rememberRecalledText(conversationID, messageID, body string) {
	if messageID == "" || strings.TrimSpace(body) == "" {
		return
	}
	if u.recalledText == nil {
		u.recalledText = make(map[string]string)
	}
	if u.recalledConv == nil {
		u.recalledConv = make(map[string]string)
	}
	if _, exists := u.recalledText[messageID]; !exists {
		u.recalledOrder = append(u.recalledOrder, messageID)
		for len(u.recalledOrder) > maxRecalledTextEntries {
			evict := u.recalledOrder[0]
			u.recalledOrder = slices.Delete(u.recalledOrder, 0, 1)
			delete(u.recalledReeditIDs, evict)
			delete(u.recalledText, evict)
			delete(u.recalledConv, evict)
		}
	}
	u.recalledText[messageID] = body
	u.recalledConv[messageID] = conversationID
	u.ensureID(u.recalledReeditIDs, u.ids.chat, "message-reedit:", messageID)
}

func (u *UI) forgetRecalledText(messageID string) {
	if messageID == "" || len(u.recalledText) == 0 {
		return
	}
	delete(u.recalledText, messageID)
	delete(u.recalledConv, messageID)
	delete(u.recalledReeditIDs, messageID)
	if i := slices.Index(u.recalledOrder, messageID); i >= 0 {
		u.recalledOrder = slices.Delete(u.recalledOrder, i, i+1)
	}
}

func (u *UI) clearRecalledTextForConversation(conversationID string) {
	if conversationID == "" || len(u.recalledText) == 0 {
		return
	}
	for id, conv := range u.recalledConv {
		if conv == conversationID {
			u.forgetRecalledText(id)
		}
	}
}

func (u *UI) clearAllRecalledText() {
	clear(u.recalledText)
	clear(u.recalledConv)
	clear(u.recalledReeditIDs)
	clear(u.recalledOrder)
	u.recalledOrder = u.recalledOrder[:0]
}

func (u *UI) recallOwnMessage(m domain.Message) {
	if m.ID == "" || m.Recalled {
		return
	}
	if m.SenderID == u.state.Self.ID && !m.IsRobot() && m.Kind == "text" && strings.TrimSpace(m.Text) != "" {
		u.rememberRecalledText(m.ConversationID, m.ID, m.Text)
	}
	u.submit(domain.Command{Kind: domain.RecallMessage, ConversationID: m.ConversationID, MessageID: m.ID, OnResult: func(err error) {
		if err != nil {
			u.postUI(func() { u.forgetRecalledText(m.ID) })
		}
	}})
}

func (u *UI) requestDeleteMessage(m domain.Message) {
	if m.ID == "" {
		return
	}
	u.confirm = confirmation{open: true, title: i18n.T("删除这条消息？"), body: i18n.T("只会从本机的聊天记录删除。"), action: func() {
		u.forgetRecalledText(m.ID)
		u.submit(domain.Command{Kind: domain.DeleteMessage, ConversationID: m.ConversationID, MessageID: m.ID})
	}}
}

func (u *UI) reeditRecalledMessage(body string) {
	if u.chatEditor == nil || u.selected == "" || body == "" {
		return
	}
	if u.chatReadOnlyReason(u.state.Conversation(u.selected)) != "" {
		return
	}
	existing := u.chatEditor.String()
	if strings.TrimSpace(existing) == "" {
		u.setChatEditorText(body)
		u.drafts[u.selected] = u.chatEditor.String()
	} else {
		n := u.chatEditor.RuneCount()
		u.chatEditor.SetSelection(text.Range{Start: n, End: n})
		u.insertChatText("\n" + body)
	}
	u.syncMention()
	u.focusChat = true
	u.invalidator.Invalidate()
}

func (u *UI) messageContextPointer(c *gfx.Canvas, id gfx.ID, m domain.Message) {
	if id.IsZero() || m.ID == "" || (m.Kind == "system" && !isRecordMessage(m)) {
		return
	}
	if event, ok := c.PointerOn(id); ok && event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonSecondary {
		u.openShellMenu(shellMenuMessage, m.ID, event.X, event.Y)
		u.shellMenu.messageText = id == u.messageTextIDs[m.ID]
		c.Consume()
		c.RequestFrame()
	}
}

func (u *UI) drawRecalledMessage(c domain.Conversation, m domain.Message) {
	id := u.messageIDs[m.ID]
	label := i18n.T("你撤回了一条消息")
	if m.SenderID != u.state.Self.ID {
		label = u.messageSenderName(c, m) + i18n.T(" 撤回了一条消息")
	}
	orig := ""
	if m.SenderID == u.state.Self.ID && u.chatReadOnlyReason(c) == "" {
		orig = u.recalledText[m.ID]
	}
	ui.Row().FillWidth().Justify(ui.Center).Items(ui.Center).Children(func() {
		ui.Row().PadSides(4, 12, 4, 12).Radius(99).Background(u.palette.mutedAvatar).Items(ui.Center).Gap(6).
			HitWith(id, label, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true}).Children(func() {
			ui.Text(label).FontSize(textSize(11)).Muted()
			if orig != "" {
				reeditID := u.recalledReeditIDs[m.ID]
				btn := ui.Row().PadSides(1, 6, 1, 6).Radius(6).Items(ui.Center).
					Hover(ui.Look{}.Background(u.palette.selected)).
					HitWith(reeditID, i18n.T("重新编辑"), gfx.HitOptions{
						Role:      gfx.RoleButton,
						Cursor:    gfx.PointerCursorHand,
						SkipFocus: true,
						Hint:      i18n.T("将已撤回的消息填回输入框"),
					}).Children(func() {
					ui.Text(i18n.T("重新编辑")).FontSize(textSize(11)).Weight(gfx.WeightMedium).Color(u.theme.Primary)
				})
				if btn.Clicked() {
					u.reeditRecalledMessage(orig)
				}
			}
		})
	})
	u.messageContextPointer(ui.Canvas(), id, m)
}

func (u *UI) drawMessageContextMenu(c *gfx.Canvas, viewport ui.Rect) {
	var m domain.Message
	for _, candidate := range u.messages {
		if candidate.ID == u.shellMenu.target {
			m = candidate
			break
		}
	}
	if m.ID == "" || m.ConversationID != u.selected || u.isPanelSection() {
		u.closeShellMenu()
		return
	}
	conv := u.state.Conversation(m.ConversationID)
	peer := u.state.Peer(conv.PeerID)
	isVoice := !m.Recalled && isVoiceRecord(m)
	isRD := !m.Recalled && m.RemoteDesktop != nil
	canRecall := !m.Recalled && m.Kind != "system" && m.SenderID == u.state.Self.ID && u.canRecallMessage(conv, peer, m)
	canQuote := !m.Recalled && m.Kind != "system" && u.chatReadOnlyReason(conv) == ""
	canPin, pinLocalOnly := u.canPinInGroup(conv)
	canPin = canPin && !m.Recalled && m.Kind != "system"
	isPinned := canPin && u.isMessagePinnedInGroup(conv.GroupID, m.ID)
	f := u.state.File(m.FileID)
	isAttachment := !m.Recalled && (m.Kind == "file" || m.Kind == "image")
	copyFile := isAttachment && !u.shellMenu.messageText
	copyText := m.Text
	if m.IsRobot() {
		copyText = m.RobotCopyText()
	} else if isVoice {
		copyText = voiceRecordLabel(m)
	} else if isRD {
		copyText = remoteDesktopRecordLabel(*m.RemoteDesktop)
	}
	if u.shellMenu.messageText && u.textSelection.id == u.messageTextIDs[m.ID] {
		if selection := u.textSelection.selected(); selection != "" {
			copyText = selection
		}
	}
	path := u.fileLocalPath[f.ID]
	available := path != "" && u.fileAvailable[f.ID]
	canFavoriteSticker := !m.Recalled && available && !f.Folder && isSupportedStickerFile(f, path)
	var offer domain.Transfer
	if isAttachment && !available {
		for _, t := range u.transfersFor[f.ID] {
			if (t.Direction == "receive" && (t.Status == "offered" || t.Status == "waiting") && !t.Revoked) || t.CanRelocateFailedReceive() {
				offer = t
				break
			}
		}
	}
	rows := 1 // Delete is also available for a recall placeholder.
	if !m.Recalled {
		rows++
	}
	if canQuote {
		rows++
	}
	if canPin {
		rows++
	}
	var link string
	if !m.Recalled {
		link = u.shellMenu.link
	}
	if link != "" {
		rows++
	}
	if isAttachment {
		rows++
	}
	if canFavoriteSticker {
		rows++
	}
	if isVoice {
		rows++
	}
	if canRecall {
		rows++
	}
	menu := u.beginShellMenu(c, viewport, rows, 0)
	if !m.Recalled {
		menu.AddItem(components.ContextMenuItem{ID: u.ids.messageMenuCopy, Label: i18n.T("复制"), Icon: Copy,
			Disabled: copyFile && !available || !copyFile && copyText == ""})
	}
	if isVoice {
		menu.AddItem(components.ContextMenuItem{ID: u.ids.messageMenuCallDetail, Label: i18n.T("查看通话详情"), Icon: u.iconPhone})
	}
	if canQuote {
		menu.AddItem(components.ContextMenuItem{ID: u.ids.messageMenuQuote, Label: i18n.T("引用"), Icon: Reply})
	}
	if canPin {
		pinLabel := i18n.T("置顶消息")
		pinIcon := Pin
		if pinLocalOnly {
			pinLabel = i18n.T("本机置顶")
		}
		if isPinned {
			pinLabel = i18n.T("取消置顶")
			pinIcon = collabIconPinOff
			if pinLocalOnly {
				pinLabel = i18n.T("取消本机置顶")
			}
		}
		menu.AddItem(components.ContextMenuItem{ID: u.ids.collab.messageMenuPin, Label: pinLabel, Icon: pinIcon})
	}
	if link != "" {
		menu.AddItem(components.ContextMenuItem{ID: u.ids.messageMenuCopyLink, Label: i18n.T("复制链接"), Icon: Link})
	}
	if isAttachment {
		menu.AddItem(components.ContextMenuItem{ID: u.ids.messageMenuSave, Label: i18n.T("另存为…"), Icon: Download, Disabled: !available && offer.ID == ""})
	}
	if canFavoriteSticker {
		menu.AddItem(components.ContextMenuItem{ID: u.ids.messageMenuFavoriteSticker, Label: i18n.T("添加到表情包"), Icon: Heart})
	}
	if canRecall {
		menu.AddItem(components.ContextMenuItem{ID: u.ids.messageMenuRecall, Label: i18n.T("撤回"), Icon: RotateCcw})
	}
	menu.AddItem(components.ContextMenuItem{ID: u.ids.messageMenuDelete, Label: i18n.T("删除"), Icon: Trash2, Variant: components.ContextMenuItemDestructive})
	menu.End()
	switch {
	case c.Clicked(u.ids.messageMenuCopy):
		u.closeShellMenu()
		var err error
		if copyFile && available {
			err = app.SetClipboardFiles([]string{path})
		} else if !copyFile && !m.Recalled {
			err = app.SetClipboardText(copyText)
		}
		if err != nil {
			u.submit(domain.Command{Kind: domain.ReportError, Text: i18n.T("复制失败：") + err.Error()})
		}
	case c.Clicked(u.ids.messageMenuQuote):
		u.closeShellMenu()
		if canQuote {
			u.setReplyTarget(m.ConversationID, m.ID)
			u.focusChat = true
		}
	case c.Clicked(u.ids.collab.messageMenuPin):
		u.closeShellMenu()
		if canPin {
			if isPinned {
				u.submit(domain.Command{Kind: domain.UnpinGroupMessage, ConversationID: m.ConversationID, MessageID: m.ID})
			} else {
				u.submit(domain.Command{Kind: domain.PinGroupMessage, ConversationID: m.ConversationID, MessageID: m.ID})
			}
		}
	case c.Clicked(u.ids.messageMenuCopyLink):
		u.closeShellMenu()
		if err := app.SetClipboardText(link); err != nil {
			u.submit(domain.Command{Kind: domain.ReportError, Text: i18n.T("复制失败：") + err.Error()})
		}
	case c.Clicked(u.ids.messageMenuSave):
		u.closeShellMenu()
		if available {
			u.saveMessageAttachment(c, f, path)
		} else if offer.ID != "" {
			u.chooseTransferDestination(c, offer)
		}
	case c.Clicked(u.ids.messageMenuFavoriteSticker):
		u.closeShellMenu()
		if canFavoriteSticker {
			u.submit(domain.Command{Kind: domain.ImportStickers, Paths: []string{path}})
		}
	case c.Clicked(u.ids.messageMenuCallDetail):
		u.closeShellMenu()
		if isVoice {
			u.closeDrawer()
			u.activeVoiceRecord = m
			u.drawer = "files"
		}
	case c.Clicked(u.ids.messageMenuRecall):
		u.closeShellMenu()
		if canRecall {
			u.recallOwnMessage(m)
		}
	case c.Clicked(u.ids.messageMenuDelete):
		u.closeShellMenu()
		u.requestDeleteMessage(m)
	case c.Clicked(u.ids.shellMenuDismiss):
		u.closeShellMenu()
	}
}

func isSupportedStickerFile(f domain.File, path string) bool {
	switch strings.ToLower(strings.TrimSpace(f.MIME)) {
	case "image/png", "image/jpeg", "image/jpg", "image/gif", "image/webp":
		return true
	}
	switch strings.ToLower(filepath.Ext(f.Name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

func (u *UI) canRecallMessage(conv domain.Conversation, peer domain.Peer, m domain.Message) bool {
	if group := u.state.Group(conv.GroupID); group.Transport == domain.TransportNeiwangtong {
		if group.Left || group.Dissolved || !m.CanRecallNeiwangtongText(time.Now()) {
			return false
		}
		for _, id := range group.Members {
			if id != u.state.Self.ID {
				p := u.state.Peer(id)
				if !p.Online || (!p.SupportsNeiwangtongRecall() && p.Transport != domain.TransportGoIM) {
					return false
				}
			}
		}
		return true
	}
	switch peer.Transport {
	case domain.TransportIPMSG:
		return false
	case domain.TransportNeiwangtong:
		return peer.Online && peer.SupportsNeiwangtongRecall() && m.CanRecallNeiwangtongText(time.Now())
	default:
		return true
	}
}

func safeSaveBaseName(name, fallback string) string {
	for _, raw := range []string{name, fallback} {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		base := filepath.Base(raw)
		if base == "" || base == "." || base == ".." || base == string(filepath.Separator) || strings.ContainsAny(base, `/\`) {
			continue
		}
		return base
	}
	return ""
}

func saveDefaultExtension(name string) string {
	base := safeSaveBaseName(name, "")
	if base == "" {
		return ""
	}
	if strings.HasPrefix(base, ".") && strings.Count(base, ".") == 1 {
		return ""
	}
	ext := strings.TrimPrefix(filepath.Ext(base), ".")
	if ext == "" || strings.ContainsAny(ext, "*?[]/\\;\x00 \t\r\n") {
		return ""
	}
	return ext
}

func (u *UI) saveMessageAttachment(canvas *gfx.Canvas, file domain.File, source string) {
	if u.filePickerOpen {
		return
	}
	u.filePickerOpen = true
	canvas.AfterPaint(func() {
		defer func() { u.filePickerOpen = false; canvas.RequestFrame() }()
		name := safeSaveBaseName(file.Name, source)
		directory := isDirectoryFile(file)
		if !directory {
			if info, err := os.Stat(source); err == nil && info.IsDir() {
				directory = true
			}
		}
		var path string
		var err error
		if directory {
			parentDir, pickErr := app.OpenDirectory(app.OpenDirectoryOptions{
				Title: i18n.T("选择保存目录"),
			})
			err = pickErr
			if err == nil && strings.TrimSpace(parentDir) != "" && name != "" {
				path = filepath.Join(parentDir, name)
			}
		} else {
			path, err = app.SaveFile(app.SaveFileOptions{
				Title:            i18n.T("另存为…"),
				SuggestedName:    name,
				DefaultExtension: saveDefaultExtension(name),
			})
		}
		if errors.Is(err, app.ErrCanceled) || errors.Is(err, app.ErrNoDriverResponse) || (err == nil && strings.TrimSpace(path) == "") {
			return
		}
		if err != nil {
			u.submit(domain.Command{Kind: domain.ReportError, Text: i18n.T("无法保存文件：") + filePickerProblem(err)})
			return
		}
		go func() {
			var copyErr error
			if directory {
				copyErr = copySavedDirectory(source, path)
			} else {
				copyErr = copyViewerImage(source, path)
			}
			if copyErr != nil {
				u.submit(domain.Command{Kind: domain.ReportError, Text: i18n.T("无法保存文件：") + copyErr.Error()})
				return
			}
			u.postUI(func() {
				u.showToast(i18n.T("已另存为"), path, components.ToastSuccess)
			})
		}()
	})
}

func isPathSameOrChild(base, target string) bool {
	if runtime.GOOS == "windows" {
		base = strings.ToLower(base)
		target = strings.ToLower(target)
	}
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func copySavedDirectory(source, destination string) error {
	srcAbs, err := filepath.Abs(source)
	if err != nil {
		return err
	}
	dstAbs, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	srcInfo, err := os.Stat(srcAbs)
	if err != nil {
		return err
	}
	if !srcInfo.IsDir() {
		return copyViewerImage(srcAbs, dstAbs)
	}
	if existing, err := os.Stat(dstAbs); err == nil {
		if os.SameFile(srcInfo, existing) {
			return nil
		}
		return errors.New(i18n.T("目标位置已存在同名文件夹"))
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	srcReal := srcAbs
	if resolved, err := filepath.EvalSymlinks(srcAbs); err == nil {
		srcReal = resolved
	}
	dstParent := filepath.Dir(dstAbs)
	if err := os.MkdirAll(dstParent, 0o755); err != nil {
		return err
	}
	dstReal := dstAbs
	if resolvedParent, err := filepath.EvalSymlinks(dstParent); err == nil {
		dstReal = filepath.Join(resolvedParent, filepath.Base(dstAbs))
	}
	if isPathSameOrChild(srcReal, dstReal) {
		return errors.New(i18n.T("目标文件夹不能位于源文件夹内"))
	}
	if err := os.Mkdir(dstAbs, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return errors.New(i18n.T("目标位置已存在同名文件夹"))
		}
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(dstAbs)
		}
	}()
	err = filepath.WalkDir(srcAbs, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(srcAbs, path)
		if err != nil || rel == "." {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		target := filepath.Join(dstAbs, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		return copyViewerImage(path, target)
	})
	if err != nil {
		return err
	}
	cleanup = false
	return nil
}
