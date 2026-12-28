package core

import (
	"slices"
	"strings"
	"testing"
	"time"

	"goim/internal/domain"
	ipmsgproto "goim/internal/ipmsg"
	"goim/internal/neiwangtong"
)

func TestMessageReactionDirectAndGroupSyncAndLegacyGuard(t *testing.T) {
	owner, m1, m2, groupID := setupThreePeerRobotGroup(t)
	convGroup := "group:" + groupID

	// 1. Group message + reactions from owner and m1 sync to all 3 nodes.
	if err := owner.execute(domain.Command{Kind: domain.SendText, ConversationID: convGroup, Text: "请确认发版计划"}); err != nil {
		t.Fatal(err)
	}
	var msgID string
	eventually(t, "group message arrives on all members", func() bool {
		msgs := owner.Snapshot().ChatMessages(convGroup)
		if len(msgs) == 0 {
			return false
		}
		msgID = msgs[len(msgs)-1].ID
		return len(m1.Snapshot().ChatMessages(convGroup)) == 1 && len(m2.Snapshot().ChatMessages(convGroup)) == 1
	})

	if err := m1.execute(domain.Command{Kind: domain.ToggleMessageReaction, ConversationID: convGroup, MessageID: msgID, Value: "👍"}); err != nil {
		t.Fatalf("m1 toggle reaction failed: %v", err)
	}
	if err := m2.execute(domain.Command{Kind: domain.ToggleMessageReaction, ConversationID: convGroup, MessageID: msgID, Value: "👍"}); err != nil {
		t.Fatalf("m2 toggle reaction failed: %v", err)
	}
	eventually(t, "owner sees 2 thumbs-up reactions", func() bool {
		msgs := owner.Snapshot().ChatMessages(convGroup)
		if len(msgs) == 0 || len(msgs[0].Reactions) != 1 {
			return false
		}
		rx := msgs[0].Reactions[0]
		return rx.Emoji == "👍" && len(rx.PeerIDs) == 2 &&
			slices.Contains(rx.PeerIDs, m1.Snapshot().Self.ID) &&
			slices.Contains(rx.PeerIDs, m2.Snapshot().Self.ID)
	})

	// Toggle again by m1 -> removes m1's reaction, leaving only m2.
	if err := m1.execute(domain.Command{Kind: domain.ToggleMessageReaction, ConversationID: convGroup, MessageID: msgID, Value: "👍"}); err != nil {
		t.Fatalf("m1 untoggle reaction failed: %v", err)
	}
	eventually(t, "owner sees reaction reduced to 1 peer", func() bool {
		msgs := owner.Snapshot().ChatMessages(convGroup)
		return len(msgs) == 1 && len(msgs[0].Reactions) == 1 &&
			len(msgs[0].Reactions[0].PeerIDs) == 1 && msgs[0].Reactions[0].PeerIDs[0] == m2.Snapshot().Self.ID
	})

	// Recalling message clears reactions cleanly on sender and receivers.
	if err := owner.execute(domain.Command{Kind: domain.RecallMessage, ConversationID: convGroup, MessageID: msgID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "recalled message has no reactions", func() bool {
		msgs := m1.Snapshot().ChatMessages(convGroup)
		return len(msgs) == 1 && msgs[0].Recalled && len(msgs[0].Reactions) == 0
	})

	// 2. Direct chat reaction syncs both ways.
	if err := owner.execute(domain.Command{Kind: domain.StartChat, PeerID: m1.Snapshot().Self.ID}); err != nil {
		t.Fatal(err)
	}
	directConv := directID(owner.Snapshot().Self.ID, m1.Snapshot().Self.ID)
	if err := owner.execute(domain.Command{Kind: domain.SendText, ConversationID: directConv, Text: "单聊消息"}); err != nil {
		t.Fatal(err)
	}
	var directMsgID string
	eventually(t, "direct message delivered", func() bool {
		msgs := m1.Snapshot().ChatMessages(directConv)
		if len(msgs) == 0 {
			return false
		}
		directMsgID = msgs[0].ID
		return true
	})
	if err := m1.execute(domain.Command{Kind: domain.ToggleMessageReaction, ConversationID: directConv, MessageID: directMsgID, Value: "❤"}); err != nil {
		t.Fatalf("direct reaction failed: %v", err)
	}
	eventually(t, "owner receives normalized heart reaction", func() bool {
		msgs := owner.Snapshot().ChatMessages(directConv)
		return len(msgs) == 1 && len(msgs[0].Reactions) == 1 && msgs[0].Reactions[0].Emoji == "❤️"
	})

	// 3. Neiwangtong & FeiQ direct chats reject reactions cleanly (no spam/garbled wire packets).
	nwtPeer := "11112222333344445555666677778888"
	owner.receiveNeiwangtongPeer(neiwangtong.Peer{ID: nwtPeer, Name: "内网通同事", Online: true})
	_ = owner.execute(domain.Command{Kind: domain.StartChat, PeerID: nwtPeer})
	nwtConv := directID(owner.Snapshot().Self.ID, nwtPeer)
	_ = owner.durable(func(p *persisted) []pending {
		addMessageState(&p.State, domain.Message{ID: "nwt-m1", ConversationID: nwtConv, SenderID: nwtPeer, Kind: "text", Text: "hi", CreatedAt: time.Now(), Status: "delivered"})
		return nil
	})
	if err := owner.execute(domain.Command{Kind: domain.ToggleMessageReaction, ConversationID: nwtConv, MessageID: "nwt-m1", Value: "👍"}); err == nil {
		t.Fatal("expected Neiwangtong direct chat to reject emoji reaction")
	}

	feiqPeer := "ipmsg-0123456789abcdef0123456789abcdef"
	owner.receiveLegacyPeer(ipmsgproto.Peer{ID: feiqPeer, Name: "飞秋同事", Online: true, FeiQ: true, Address: "192.168.1.50:2425"})
	_ = owner.execute(domain.Command{Kind: domain.StartChat, PeerID: feiqPeer})
	feiqConv := directID(owner.Snapshot().Self.ID, feiqPeer)
	_ = owner.durable(func(p *persisted) []pending {
		addMessageState(&p.State, domain.Message{ID: "feiq-m1", ConversationID: feiqConv, SenderID: feiqPeer, Kind: "text", Text: "hello", CreatedAt: time.Now(), Status: "delivered"})
		return nil
	})
	if err := owner.execute(domain.Command{Kind: domain.ToggleMessageReaction, ConversationID: feiqConv, MessageID: "feiq-m1", Value: "👍"}); err == nil {
		t.Fatal("expected FeiQ direct chat to reject emoji reaction")
	}
}

func TestGroupCollabAnnouncementAndPinsSyncAndLegacyCompat(t *testing.T) {
	owner, m1, m2, groupID := setupThreePeerRobotGroup(t)
	convGroup := "group:" + groupID

	// Non-owner cannot set announcement.
	if err := m1.execute(domain.Command{Kind: domain.SetGroupAnnouncement, GroupID: groupID, Text: "越权公告", Bool: false}); err == nil {
		t.Fatal("non-owner should not be able to edit GoIM group announcement")
	}

	// Owner publishes announcement with notifyChat = true.
	if err := owner.execute(domain.Command{
		Kind: domain.SetGroupAnnouncement, GroupID: groupID,
		Text: "本周五 16:00 发布 v0.4.0，请提前合并代码", Bool: true,
	}); err != nil {
		t.Fatalf("SetGroupAnnouncement failed: %v", err)
	}
	eventually(t, "all members receive announcement and notification message", func() bool {
		c1 := m1.Snapshot().GroupCollabFor(groupID)
		c2 := m2.Snapshot().GroupCollabFor(groupID)
		msgs1 := m1.Snapshot().ChatMessages(convGroup)
		return c1.Announcement != nil && c1.Announcement.Content == "本周五 16:00 发布 v0.4.0，请提前合并代码" &&
			c2.Announcement != nil && c2.Announcement.Content == c1.Announcement.Content &&
			len(msgs1) == 1 && strings.HasPrefix(msgs1[0].Text, "【群公告】")
	})

	// Verify signed domain.Group remains 100% untouched for legacy GoIM <0.4 Ed25519 verification!
	if !verifyGroup(owner.Snapshot().Group(groupID)) || !verifyGroup(m1.Snapshot().Group(groupID)) {
		t.Fatal("domain.Group Ed25519 signature verification must stay intact")
	}

	// Send 2 messages, owner pins both -> m1/m2 see newest pinned first.
	if err := owner.execute(domain.Command{Kind: domain.SendText, ConversationID: convGroup, Text: "测试环境：http://10.0.0.8:8080"}); err != nil {
		t.Fatal(err)
	}
	if err := m1.execute(domain.Command{Kind: domain.SendText, ConversationID: convGroup, Text: "值班表已更新"}); err != nil {
		t.Fatal(err)
	}
	var msgEnvID, msgDutyID string
	eventually(t, "both messages synced", func() bool {
		msgs := owner.Snapshot().ChatMessages(convGroup)
		for _, m := range msgs {
			if strings.Contains(m.Text, "测试环境") {
				msgEnvID = m.ID
			}
			if strings.Contains(m.Text, "值班表") {
				msgDutyID = m.ID
			}
		}
		return msgEnvID != "" && msgDutyID != "" && len(m2.Snapshot().ChatMessages(convGroup)) >= 3
	})

	// Non-owner cannot pin in GoIM group.
	if err := m1.execute(domain.Command{Kind: domain.PinGroupMessage, ConversationID: convGroup, MessageID: msgEnvID}); err == nil {
		t.Fatal("non-owner should not be able to pin GoIM group message")
	}

	if err := owner.execute(domain.Command{Kind: domain.PinGroupMessage, ConversationID: convGroup, MessageID: msgEnvID}); err != nil {
		t.Fatalf("pin msgEnv failed: %v", err)
	}
	if err := owner.execute(domain.Command{Kind: domain.PinGroupMessage, ConversationID: convGroup, MessageID: msgDutyID}); err != nil {
		t.Fatalf("pin msgDuty failed: %v", err)
	}
	eventually(t, "m2 receives 2 synced pins newest-first", func() bool {
		pins := m2.Snapshot().GroupCollabFor(groupID).Pins
		return len(pins) == 2 && pins[0].MessageID == msgDutyID && pins[1].MessageID == msgEnvID && !pins[0].LocalOnly
	})

	// Forged group_collab sent by non-owner m1 to m2 must be rejected.
	forged := envelope{
		Type: "group_collab",
		GroupCollab: &wireGroupCollab{
			GroupID: groupID, OwnerID: owner.Snapshot().Self.ID, Revision: 99,
			Announcement: &domain.GroupAnnouncement{Content: "伪造公告"},
		},
	}
	if err := m2.receiveGroupCollab(m1.Snapshot().Self.ID, forged); err == nil {
		t.Fatal("forged group_collab from non-owner was not rejected")
	}

	// Recalling pinned message (msgEnvID) auto-unpins it across all members!
	if err := owner.execute(domain.Command{Kind: domain.RecallMessage, ConversationID: convGroup, MessageID: msgEnvID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "recalled pinned message auto-unpinned on m2", func() bool {
		pins := m2.Snapshot().GroupCollabFor(groupID).Pins
		return len(pins) == 1 && pins[0].MessageID == msgDutyID
	})

	// Late-joining 4th member receives existing announcement & pins automatically upon joining!
	m3 := testRobotNode(t, "新成员丁")
	connectNodes(t, owner, m3)
	connectNodes(t, m1, m3)
	connectNodes(t, m2, m3)
	_ = m3.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_accept_group_invites", Bool: true})
	if err := owner.execute(domain.Command{Kind: domain.InviteMembers, GroupID: groupID, IDs: []string{m3.Snapshot().Self.ID}}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "newly joined member receives group announcement and pins", func() bool {
		c := m3.Snapshot().GroupCollabFor(groupID)
		return c.Announcement != nil && c.Announcement.Content == "本周五 16:00 发布 v0.4.0，请提前合并代码" &&
			len(c.Pins) == 1 && c.Pins[0].MessageID == msgDutyID
	})

	// Legacy GoIM peer (!GroupCollabSupported) cleans outbox without blocking subsequent messages.
	owner.mu.Lock()
	for i := range owner.data.State.Peers {
		if owner.data.State.Peers[i].ID == m2.Snapshot().Self.ID {
			owner.data.State.Peers[i].GroupCollabSupported = false
		}
	}
	owner.mu.Unlock()
	if err := owner.execute(domain.Command{Kind: domain.SetGroupAnnouncement, GroupID: groupID, Text: "清理旧端出站测试", Bool: false}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "legacy peer outbox drops unsupported group_collab cleanly", func() bool {
		owner.mu.Lock()
		defer owner.mu.Unlock()
		for _, p := range owner.data.Outbox {
			if p.PeerID == m2.Snapshot().Self.ID && p.Envelope.Type == "group_collab" {
				return false
			}
		}
		return true
	})
}

func TestNeiwangtongGroupAnnouncementBidirectionalAndLocalPins(t *testing.T) {
	n := testNode(t, "GoIM NWT Collab")
	const nwtPeer = "aaaa1111bbbb2222cccc3333dddd4444"
	n.receiveNeiwangtongPeer(neiwangtong.Peer{ID: nwtPeer, Name: "内网通同事", Online: true, Version: "3.4.3055"})

	// 1. GoIM-owned Neiwangtong group: editing announcement queues CmdGroupInfo (3002) and persists in roster.
	if err := n.execute(domain.Command{Kind: domain.CreateGroup, Name: "内网通项目群", IDs: []string{nwtPeer}}); err != nil {
		t.Fatalf("create native group failed: %v", err)
	}
	var nwtGroupID string
	for _, g := range n.Snapshot().Groups {
		if g.Transport == transportNWT {
			nwtGroupID = g.ID
			break
		}
	}
	if nwtGroupID == "" {
		t.Fatal("native group not created")
	}
	if err := n.execute(domain.Command{
		Kind: domain.SetGroupAnnouncement, GroupID: nwtGroupID,
		Text: "内网通原生同步公告", Bool: false,
	}); err != nil {
		t.Fatalf("SetGroupAnnouncement on NWT group failed: %v", err)
	}
	roster, err := n.nativeRosterForDelivery(nwtGroupID, nwtPeer)
	if err != nil {
		t.Fatalf("nativeRosterForDelivery failed: %v", err)
	}
	if roster.Announcement != "内网通原生同步公告" {
		t.Fatalf("native roster announcement = %q, want 内网通原生同步公告", roster.Announcement)
	}
	hasInfoDelivery := false
	n.mu.Lock()
	for _, p := range n.data.Outbox {
		if p.PeerID == nwtPeer && p.Envelope.Type == nativeGroupInfoDelivery && p.Envelope.Target == nwtGroupID {
			hasInfoDelivery = true
			break
		}
	}
	n.mu.Unlock()
	if !hasInfoDelivery {
		t.Fatal("expected nativeGroupInfoDelivery (3002) queued for Neiwangtong member")
	}

	// 2. Local-only pin in NWT group -> LocalOnly == true, ZERO network outbox entries!
	nwtConv := "group:" + nwtGroupID
	_ = n.durable(func(p *persisted) []pending {
		addMessageState(&p.State, domain.Message{ID: "nwt-g-m1", ConversationID: nwtConv, SenderID: nwtPeer, Kind: "text", Text: "服务器 IP: 10.0.0.99", CreatedAt: time.Now(), Status: "delivered"})
		return nil
	})
	outboxBefore := 0
	n.mu.Lock()
	outboxBefore = len(n.data.Outbox)
	n.mu.Unlock()
	if err := n.execute(domain.Command{Kind: domain.PinGroupMessage, ConversationID: nwtConv, MessageID: "nwt-g-m1"}); err != nil {
		t.Fatalf("local pin in NWT group failed: %v", err)
	}
	n.mu.Lock()
	outboxAfter := len(n.data.Outbox)
	n.mu.Unlock()
	if outboxAfter != outboxBefore {
		t.Fatalf("local pin in NWT group should not queue network delivery: before=%d after=%d", outboxBefore, outboxAfter)
	}
	pins := n.Snapshot().GroupCollabFor(nwtGroupID).Pins
	if len(pins) != 1 || !pins[0].LocalOnly || pins[0].MessageID != "nwt-g-m1" {
		t.Fatalf("unexpected NWT local pins: %+v", pins)
	}

	// An owner clearing the announcement must still emit QGROUP_ANN.
	if err := n.setGroupAnnouncement(nwtGroupID, "", false); err != nil {
		t.Fatal(err)
	}
	cleared, err := n.nativeRosterForDelivery(nwtGroupID, nwtPeer)
	if err != nil {
		t.Fatal(err)
	}
	if !cleared.AnnouncementPresent || cleared.Announcement != "" || cleared.InfoVersion <= roster.InfoVersion {
		t.Fatalf("missing explicit announcement clear: %+v", cleared)
	}
	if len(n.Snapshot().GroupCollabFor(nwtGroupID).Pins) != 1 {
		t.Fatal("announcement clear removed a local pin")
	}

	// 3. Remote-owned Neiwangtong group: receiving 3003 roster & 3002 push info syncs <QGROUP_ANN> while preserving local pins!
	const remoteWireGroup = "99998888777766665555444433332222"
	selfWire := keyIDFromNative(nativeIDForGoIM(n.Snapshot().Self.ID))
	_ = n.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_accept_group_invites", Bool: true})
	n.receiveNeiwangtongGroupRoster(nwtPeer, neiwangtong.GroupRoster{
		ID: remoteWireGroup, Name: "对端内网通群", OwnerID: nwtPeer,
		Announcement: "初始内网通公告", InfoVersion: 2, MembersVersion: 2,
		Members: []neiwangtong.GroupMember{{ID: nwtPeer, Name: "内网通同事"}, {ID: selfWire, Name: "我"}},
	})
	remoteGID := nativeGroupID(remoteWireGroup)
	if ann := n.Snapshot().GroupCollabFor(remoteGID).Announcement; ann == nil || ann.Content != "初始内网通公告" {
		t.Fatalf("expected announcement from 3003 roster, got %+v", ann)
	}
	// Pin a message locally, then receive a 3002 announcement update -> announcement updates AND local pin survives!
	remoteConv := "group:" + remoteGID
	_ = n.durable(func(p *persisted) []pending {
		addMessageState(&p.State, domain.Message{ID: "rem-m1", ConversationID: remoteConv, SenderID: nwtPeer, Kind: "text", Text: "关键地址", CreatedAt: time.Now(), Status: "delivered"})
		return nil
	})
	if err := n.execute(domain.Command{Kind: domain.PinGroupMessage, ConversationID: remoteConv, MessageID: "rem-m1"}); err != nil {
		t.Fatal(err)
	}
	n.receiveNeiwangtongGroupInfo(nwtPeer, neiwangtong.GroupInviteInfo{
		ID: remoteWireGroup, Name: "对端内网通群", OwnerID: nwtPeer,
		Announcement: "更新后的内网通公告", InfoVersion: 3, MembersVersion: 2,
	})
	collab := n.Snapshot().GroupCollabFor(remoteGID)
	if collab.Announcement == nil || collab.Announcement.Content != "更新后的内网通公告" {
		t.Fatalf("3002 push info did not update announcement: %+v", collab)
	}
	if len(collab.Pins) != 1 || !collab.Pins[0].LocalOnly || collab.Pins[0].MessageID != "rem-m1" {
		t.Fatalf("3002 announcement update must preserve local-only pins: %+v", collab.Pins)
	}

	// 4. FeiQ group: rejects announcement, supports local-only pin, and ClearConversationHistory cleans local pins!
	const feiqPeer = "ipmsg-fedcba9876543210fedcba9876543210"
	n.receiveLegacyPeer(ipmsgproto.Peer{ID: feiqPeer, Name: "飞秋同事", Online: true, FeiQ: true, Address: "192.168.1.51:2425"})
	n.receiveLegacyQunMessage(ipmsgproto.QunMessage{QunID: "aabb1122", SenderPeerID: feiqPeer, SenderName: "飞秋同事", Packet: 1, Text: "飞秋群通知"})
	feiqGID := "feiq-aabb1122"
	feiqConv := "group:" + feiqGID
	if err := n.execute(domain.Command{Kind: domain.SetGroupAnnouncement, GroupID: feiqGID, Text: "不允许"}); err == nil {
		t.Fatal("FeiQ group must reject group announcement")
	}
	feiqMsgs := n.Snapshot().ChatMessages(feiqConv)
	if len(feiqMsgs) != 1 {
		t.Fatalf("expected 1 FeiQ group message, got %d", len(feiqMsgs))
	}
	if err := n.execute(domain.Command{Kind: domain.PinGroupMessage, ConversationID: feiqConv, MessageID: feiqMsgs[0].ID}); err != nil {
		t.Fatalf("local pin in FeiQ group failed: %v", err)
	}
	if got := n.Snapshot().GroupCollabFor(feiqGID).Pins; len(got) != 1 || !got[0].LocalOnly {
		t.Fatalf("expected 1 local-only pin in FeiQ group, got %+v", got)
	}
	if err := n.execute(domain.Command{Kind: domain.ClearConversationHistory, ConversationID: feiqConv}); err != nil {
		t.Fatal(err)
	}
	if got := n.Snapshot().GroupCollabFor(feiqGID).Pins; len(got) != 0 {
		t.Fatalf("ClearConversationHistory should clear local-only pins, got %+v", got)
	}
}

func TestTypingIndicatorGoIMAndFeiQAndExpiry(t *testing.T) {
	a := testNode(t, "Alice")
	b := testNode(t, "Bob")
	connectNodes(t, a, b)

	aID, bID := a.Snapshot().Self.ID, b.Snapshot().Self.ID
	if err := a.execute(domain.Command{Kind: domain.StartChat, PeerID: bID}); err != nil {
		t.Fatal(err)
	}
	directConv := directID(aID, bID)

	// 1. GoIM typing start -> arrives on Bob; never persisted in Outbox.
	if err := a.execute(domain.Command{Kind: domain.ReportTyping, ConversationID: directConv, Bool: true}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob sees Alice typing", func() bool {
		return b.Snapshot().IsPeerTyping(aID)
	})
	a.mu.Lock()
	for _, p := range a.data.Outbox {
		if p.Envelope.Type == "typing" {
			a.mu.Unlock()
			t.Fatal("typing frame must never enter persistent Outbox")
		}
	}
	a.mu.Unlock()

	// Sending a text message immediately clears typing state on Bob.
	if err := a.execute(domain.Command{Kind: domain.SendText, ConversationID: directConv, Text: "发好了"}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "incoming message clears Alice typing on Bob", func() bool {
		return !b.Snapshot().IsPeerTyping(aID) && len(b.Snapshot().ChatMessages(directConv)) == 1
	})

	// Explicit typing stop clears immediately and stops timer (zero idle timers).
	a.mu.Lock()
	a.typingSentAt[bID] = time.Now().Add(-10 * time.Second)
	a.typingSentActive[bID] = false
	a.mu.Unlock()
	if err := a.execute(domain.Command{Kind: domain.ReportTyping, ConversationID: directConv, Bool: true}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob sees Alice typing again", func() bool {
		return b.Snapshot().IsPeerTyping(aID)
	})
	if err := a.execute(domain.Command{Kind: domain.ReportTyping, ConversationID: directConv, Bool: false}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "Bob clears Alice typing on stop", func() bool {
		return !b.Snapshot().IsPeerTyping(aID)
	})
	b.mu.Lock()
	timerStillActive := b.typingExpiryTimer != nil
	b.mu.Unlock()
	if timerStillActive {
		t.Fatal("typingExpiryTimer must be nil when no peers are actively typing")
	}

	// 2. FeiQ peer incoming typing -> visible on GoIM, cleared on message or offline.
	const feiqWire = "ipmsg-11223344556677881122334455667788"
	b.receiveLegacyPeer(ipmsgproto.Peer{ID: feiqWire, Name: "飞秋同事", Online: true, FeiQ: true, Address: "192.168.1.60:2425"})
	b.receiveLegacyTyping(feiqWire, true)
	if !b.Snapshot().IsPeerTyping(feiqWire) {
		t.Fatal("expected FeiQ typing indicator active")
	}
	b.receiveLegacyPeer(ipmsgproto.Peer{ID: feiqWire, Name: "飞秋同事", Online: true, FeiQ: true, Address: "192.168.1.61:2425"})
	if b.Snapshot().IsPeerTyping(feiqWire) {
		t.Fatal("typing should expire on address change")
	}
	b.receiveLegacyTyping(feiqWire, true)
	b.receiveLegacyPeer(ipmsgproto.Peer{ID: feiqWire, Name: "飞秋同事", Online: false, FeiQ: true, Address: "192.168.1.60:2425"})
	if b.Snapshot().IsPeerTyping(feiqWire) {
		t.Fatal("FeiQ peer going offline must clear typing indicator")
	}
}

func TestSanitizeAnnouncementContentNormalizesControlBreaks(t *testing.T) {
	got, err := sanitizeAnnouncementContent("第一行\r\n第二行\r第三行\v第四行\f第五行\u0085第六行\u2028第七行\u2029第八行")
	if err != nil {
		t.Fatalf("sanitizeAnnouncementContent failed: %v", err)
	}
	want := "第一行\n第二行\n第三行\n第四行\n第五行\n第六行\n第七行\n第八行"
	if got != want {
		t.Fatalf("sanitizeAnnouncementContent = %q, want %q", got, want)
	}
}
