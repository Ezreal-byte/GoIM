package core

import (
	"crypto/ed25519"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"goim/internal/domain"
	"goim/internal/neiwangtong"
)

// A GoIM device that joined a native Neiwangtong group still exchanges group
// traffic on its derived native wire identity (3011). Connecting GoIM TLS must
// not drop that wire route, must fold group members live to the canonical GoIM
// contact, and must repair persisted stale wire IDs in the outbox.
func TestGoIMDeviceKeepsNativeGroupRoute(t *testing.T) {
	pc, other := testNode(t, "pc"), testNode(t, "other-pc")
	const owner = "00112233445566778899aabbccddeeff"
	const wireGroup = "fedcba98765432100123456789abcdef"
	const staleWire = "d99ac107d837fceb93afb3b68f86dd10"
	pc.receiveNeiwangtongPeer(neiwangtong.Peer{ID: owner, Name: "群主", Online: true, Address: "192.0.2.10:9012"})

	otherID := other.Snapshot().Self.ID
	alias := keyIDFromNative(nativeIDForGoIM(otherID))
	if err := pc.change(func(s *domain.State) {
		s.Settings.AutoAcceptGroupInvites = true
	}); err != nil {
		t.Fatal(err)
	}

	// The native group roster arrives before the peer's GoIM TLS link,
	// creating the wire-identified member record.
	selfWire := keyIDFromNative(nativeIDForGoIM(pc.Snapshot().Self.ID))
	roster := neiwangtong.GroupRoster{
		ID: wireGroup, OwnerID: owner, Name: "三方群", InfoVersion: 2, MembersVersion: 2,
		Members: []neiwangtong.GroupMember{
			{ID: owner, Name: "群主"},
			{ID: selfWire, Name: "电脑A"},
			{ID: alias, Name: "电脑B"},
		},
	}
	pc.receiveNeiwangtongGroupRoster(owner, roster)
	id := nativeGroupID(wireGroup)
	eventually(t, "native group installed", func() bool {
		g := pc.Snapshot().Group(id)
		return g.ID == id && slices.Contains(g.Members, alias) && slices.Contains(g.Members, pc.Snapshot().Self.ID)
	})

	// The other GoIM device advertises peer.GoIM on Neiwangtong discovery:
	// register its wire route without adding a duplicate compatibility contact.
	beforePeers := len(pc.Snapshot().Peers)
	pc.receiveNeiwangtongPeer(neiwangtong.Peer{ID: alias, Name: "电脑B", Address: "192.0.2.20:9012", Online: true, GoIM: true})
	if afterPeers := len(pc.Snapshot().Peers); afterPeers != beforePeers {
		t.Fatalf("GoIM wire route created a duplicate contact: %d -> %d", beforePeers, afterPeers)
	}

	// Historical message before GoIM TLS connect is stored under the wire alias.
	if err := pc.receiveNeiwangtongGroupText(alias, neiwangtong.GroupMessage{
		GroupID: wireGroup,
		Message: neiwangtong.DirectMessage{PacketID: 76, Parts: []neiwangtong.MessagePart{{Text: "建联前消息"}}},
	}); err != nil {
		t.Fatalf("native group message before GoIM TLS was rejected: %v", err)
	}

	// GoIM TLS connects: wire route stays online AND group members + historical
	// message sender fold live to the canonical GoIM contact without restart.
	if err := pc.connectVia(domain.TransportAuto, other.Address()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "verified GoIM TLS connection", func() bool { return pc.Snapshot().Peer(otherID).Online })

	pc.mu.Lock()
	route, ok := pc.compatPeers[compatibilityEndpoint{transportNWT, alias}]
	pc.mu.Unlock()
	if !ok || !route.Online {
		t.Fatalf("GoIM TLS connection dropped the native wire route: %+v", route)
	}

	group := pc.Snapshot().Group(id)
	if !slices.Contains(group.Members, otherID) || slices.Contains(group.Members, alias) {
		t.Fatalf("expected live migration from alias %q to canonical %q, got members=%v", alias, otherID, group.Members)
	}
	conversation := "group:" + id
	if !slices.ContainsFunc(pc.Snapshot().ChatMessages(conversation), func(m domain.Message) bool {
		return m.SenderID == otherID && m.Text == "建联前消息"
	}) {
		t.Fatal("historical native group message sender was not migrated live to canonical GoIM contact")
	}

	// Subsequent inbound 3011 from the GoIM device is accepted and attributed to canonical otherID.
	if err := pc.receiveNeiwangtongGroupText(alias, neiwangtong.GroupMessage{
		GroupID: wireGroup,
		Message: neiwangtong.DirectMessage{PacketID: 77, Parts: []neiwangtong.MessagePart{{Text: "建联后消息"}}},
	}); err != nil {
		t.Fatalf("native group message from GoIM device was rejected: %v", err)
	}
	if !slices.ContainsFunc(pc.Snapshot().ChatMessages(conversation), func(m domain.Message) bool {
		return m.SenderID == otherID && m.Text == "建联后消息"
	}) {
		t.Fatal("native group message from GoIM device was not folded to canonical GoIM contact")
	}

	// Native group file serving must recognize the canonical GoIM member via its wire ID.
	if !pc.canServeNativeGroupFile(alias, wireGroup) {
		t.Fatal("canServeNativeGroupFile rejected online GoIM member in native group")
	}

	// Outgoing native group messages to the canonical GoIM peer route via transportNWT + alias.
	pc.mu.Lock()
	transport, wire, online := pc.pendingRouteLocked(pending{
		PeerID:   otherID,
		Envelope: envelope{Type: "message", Message: domain.Message{ID: "out-canonical", ConversationID: conversation}},
	})
	pc.mu.Unlock()
	if transport != transportNWT || wire != alias || !online {
		t.Fatalf("canonical GoIM member in native group did not route via NWT: transport=%q wire=%q online=%t", transport, wire, online)
	}

	// Persisted outbox entries with a stale offline wire peer must repair to the online alias.
	pc.mu.Lock()
	transport, wire, online = pc.pendingRouteLocked(pending{
		PeerID: otherID, WireTransport: transportNWT, WirePeerID: staleWire,
		Envelope: envelope{Type: "message", Message: domain.Message{ID: "out-stale", ConversationID: conversation}},
	})
	pc.mu.Unlock()
	if transport != transportNWT || wire != alias || !online {
		t.Fatalf("stale wire route was not repaired: transport=%q wire=%q online=%t", transport, wire, online)
	}
}

func TestMigrateNativeGroupAliasesUpdatesOwnerMembersMessagesAndOutbox(t *testing.T) {
	pub, _, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	ownerGoIM := keyID(pub)
	ownerWire := keyIDFromNative(nativeIDForGoIM(ownerGoIM))
	const selfID = "self-device-id"
	const wireGroup = "11223344556677889900aabbccddeeff"
	gid := nativeGroupID(wireGroup)
	convID := "group:" + gid

	data := persisted{
		NativeGroups: map[string]nativeGroup{
			gid: {WireID: wireGroup, Owner: ownerWire, InfoVersion: 2, MembersVersion: 2},
		},
		NativeGroupInvites: map[string]nativeGroupInvite{
			"inv-1": {GroupID: gid, WireID: wireGroup, Owner: ownerWire},
		},
		Outbox: map[string]pending{
			"env-1": {
				PeerID:   ownerWire,
				Envelope: envelope{ID: "env-1", Type: "message", Message: domain.Message{ID: "m-out", ConversationID: convID}},
			},
			"env-exit": {
				PeerID:   ownerWire,
				Envelope: envelope{ID: "env-exit", Type: nativeGroupExitDelivery, Target: wireGroup},
			},
		},
		MessageTargets: map[string][]string{
			"m-1": {ownerWire, ownerGoIM},
			"f-1": {ownerWire},
		},
		State: domain.State{
			Self: domain.Peer{ID: selfID, Name: "Me"},
			Peers: []domain.Peer{
				{ID: ownerGoIM, Name: "Owner", Transport: domain.TransportGoIM, PublicKey: pub, Online: true},
				{ID: ownerWire, Name: "Owner", Transport: transportNWT, CompatibilityAliasOf: ownerGoIM},
			},
			Groups: []domain.Group{
				{ID: gid, Name: "原生群", OwnerID: ownerWire, Transport: transportNWT, Members: []string{ownerWire, ownerGoIM, selfID}},
			},
			Messages: []domain.Message{
				{ID: "m-1", ConversationID: convID, SenderID: ownerWire, Text: "hello"},
			},
			Files: []domain.File{
				{ID: "f-1", ConversationID: convID, SenderID: ownerWire, Name: "doc.pdf"},
			},
			Transfers: []domain.Transfer{
				{ID: "t-1", FileID: "f-1", ConversationID: convID, PeerID: ownerWire, Direction: "receive", Status: "offered", LegacyTransport: transportNWT},
			},
			GroupCollab: []domain.GroupCollab{
				{
					GroupID:      gid,
					Announcement: &domain.GroupAnnouncement{Content: "notice", UpdatedBy: ownerWire},
					Pins:         []domain.GroupPinnedMessage{{MessageID: "m-1", SenderID: ownerWire}},
				},
			},
			GroupNicknames: []domain.GroupNickname{
				{GroupID: gid, PeerID: ownerWire, Name: "群主昵称"},
				{GroupID: gid, PeerID: ownerGoIM, Name: "群主昵称"},
			},
			Invitations: []domain.Invitation{
				{ID: "inv-1", GroupID: gid, FromID: ownerWire, Status: "pending"},
			},
		},
	}

	migrateNativeGroupAliases(&data)

	g := data.State.Group(gid)
	if g.OwnerID != ownerGoIM {
		t.Fatalf("group OwnerID = %q, want %q", g.OwnerID, ownerGoIM)
	}
	if len(g.Members) != 2 || !slices.Contains(g.Members, ownerGoIM) || slices.Contains(g.Members, ownerWire) {
		t.Fatalf("group Members not deduplicated/migrated: %v", g.Members)
	}
	if data.State.Messages[0].SenderID != ownerGoIM {
		t.Fatalf("message SenderID = %q, want %q", data.State.Messages[0].SenderID, ownerGoIM)
	}
	if data.State.Files[0].SenderID != ownerGoIM {
		t.Fatalf("file SenderID = %q, want %q", data.State.Files[0].SenderID, ownerGoIM)
	}
	if tr := data.State.Transfers[0]; tr.PeerID != ownerGoIM || tr.RemotePeerID != ownerWire || tr.LegacyTransport != transportNWT {
		t.Fatalf("transfer not migrated cleanly: %+v", tr)
	}
	if targets := data.MessageTargets["m-1"]; len(targets) != 1 || targets[0] != ownerGoIM {
		t.Fatalf("message targets not deduplicated/migrated: %v", targets)
	}
	if targets := data.MessageTargets["f-1"]; len(targets) != 1 || targets[0] != ownerGoIM {
		t.Fatalf("file targets not migrated: %v", targets)
	}
	if data.State.GroupCollab[0].Announcement.UpdatedBy != ownerGoIM || data.State.GroupCollab[0].Pins[0].SenderID != ownerGoIM {
		t.Fatalf("group collab not migrated: %+v", data.State.GroupCollab[0])
	}
	if len(data.State.GroupNicknames) != 1 || data.State.GroupNicknames[0].PeerID != ownerGoIM {
		t.Fatalf("group nicknames not deduplicated/migrated: %+v", data.State.GroupNicknames)
	}
	if data.State.Invitations[0].FromID != ownerGoIM {
		t.Fatalf("invitation FromID = %q, want %q", data.State.Invitations[0].FromID, ownerGoIM)
	}
	out := data.Outbox["env-1"]
	if out.PeerID != ownerGoIM || out.WireTransport != transportNWT || out.WirePeerID != ownerWire {
		t.Fatalf("outbox entry not migrated cleanly: %+v", out)
	}
	outExit := data.Outbox["env-exit"]
	if outExit.PeerID != ownerGoIM || outExit.WireTransport != transportNWT || outExit.WirePeerID != ownerWire {
		t.Fatalf("native group control outbox entry not migrated cleanly: %+v", outExit)
	}
}

func TestNativeGroupSenderRejectsOfflineRouteAndNonMember(t *testing.T) {
	pc, other := testNode(t, "pc"), testNode(t, "other")
	const owner = "00112233445566778899aabbccddeeff"
	const intruder = "aa112233445566778899aabbccddeeff"
	const wireGroup = "1234567890abcdef1234567890abcdef"

	pc.receiveNeiwangtongPeer(neiwangtong.Peer{ID: owner, Name: "群主", Online: true, Address: "192.0.2.10:9012"})
	pc.receiveNeiwangtongPeer(neiwangtong.Peer{ID: intruder, Name: "外部人", Online: true, Address: "192.0.2.30:9012"})
	otherID := other.Snapshot().Self.ID
	alias := keyIDFromNative(nativeIDForGoIM(otherID))
	selfWire := keyIDFromNative(nativeIDForGoIM(pc.Snapshot().Self.ID))
	if err := pc.change(func(s *domain.State) { s.Settings.AutoAcceptGroupInvites = true }); err != nil {
		t.Fatal(err)
	}
	pc.receiveNeiwangtongGroupRoster(owner, neiwangtong.GroupRoster{
		ID: wireGroup, OwnerID: owner, Name: "安全群", InfoVersion: 2, MembersVersion: 2,
		Members: []neiwangtong.GroupMember{
			{ID: owner, Name: "群主"},
			{ID: selfWire, Name: "电脑"},
			{ID: alias, Name: "同事"},
		},
	})
	id := nativeGroupID(wireGroup)
	eventually(t, "native group joined", func() bool { return pc.Snapshot().Group(id).ID == id })

	// GoIM peer connects over TLS, but its NWT wire route is NOT online:
	// inbound 3011 claiming that wire ID must be rejected.
	if err := pc.connectVia(domain.TransportAuto, other.Address()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "GoIM TLS online", func() bool { return pc.Snapshot().Peer(otherID).Online })

	if err := pc.receiveNeiwangtongGroupText(alias, neiwangtong.GroupMessage{
		GroupID: wireGroup,
		Message: neiwangtong.DirectMessage{PacketID: 88, Parts: []neiwangtong.MessagePart{{Text: "未在线线路消息"}}},
	}); err == nil {
		t.Fatal("expected native group text from unobserved/offline wire route to be rejected")
	}

	// Online non-member must also be rejected.
	if err := pc.receiveNeiwangtongGroupText(intruder, neiwangtong.GroupMessage{
		GroupID: wireGroup,
		Message: neiwangtong.DirectMessage{PacketID: 89, Parts: []neiwangtong.MessagePart{{Text: "非成员消息"}}},
	}); err == nil {
		t.Fatal("expected native group text from non-member to be rejected")
	}

	// GoIM wire-only route must NOT leak into direct-chat compatibilitySenderLocked.
	pc.receiveNeiwangtongPeer(neiwangtong.Peer{ID: alias, Name: "同事", Address: "192.0.2.20:9012", Online: true, GoIM: true})
	pc.mu.Lock()
	directSender := pc.compatibilitySenderLocked(transportNWT, alias)
	pc.mu.Unlock()
	if directSender.ID != "" {
		t.Fatalf("GoIM wire route leaked into direct compatibilitySenderLocked: %+v", directSender)
	}

	// Attacker advertising the raw GoIM peer ID on Neiwangtong must NEVER be stored
	// in compatPeers or accepted as a native group sender (H1).
	pc.receiveNeiwangtongPeer(neiwangtong.Peer{ID: otherID, Name: "冒充者", Address: "192.0.2.99:9012", Online: true, GoIM: false})
	pc.receiveNeiwangtongPeer(neiwangtong.Peer{ID: otherID, Name: "冒充者", Address: "192.0.2.99:9012", Online: true, GoIM: true})
	pc.mu.Lock()
	_, rawStored := pc.compatPeers[compatibilityEndpoint{transportNWT, otherID}]
	rawSender := pc.nativeGroupSenderLocked(otherID)
	pc.mu.Unlock()
	if rawStored || rawSender.ID != "" {
		t.Fatalf("raw GoIM peer ID was accepted as NWT route/sender: stored=%t sender=%+v", rawStored, rawSender)
	}
	if err := pc.receiveNeiwangtongGroupText(otherID, neiwangtong.GroupMessage{
		GroupID: wireGroup,
		Message: neiwangtong.DirectMessage{PacketID: 90, Parts: []neiwangtong.MessagePart{{Text: "原始ID伪造"}}},
	}); err == nil {
		t.Fatal("expected native group text from raw GoIM peer ID to be rejected")
	}

	// Cross-IP LAN spoofing of a derived wire ID while TLS is connected from another LAN IP must be rejected.
	pc.mu.Lock()
	if conn := pc.connections[otherID]; conn != nil {
		oldAddr := conn.peer.Address
		conn.peer.Address = "192.0.2.20:47842"
		pc.compatPeers[compatibilityEndpoint{transportNWT, alias}] = domain.Peer{
			ID: alias, Name: "冒充者", Address: "192.0.2.99:9012", Online: true, Transport: transportNWT,
		}
		spoofed := pc.nativeGroupSenderLocked(alias)
		conn.peer.Address = oldAddr
		if spoofed.ID != "" {
			pc.mu.Unlock()
			t.Fatalf("cross-IP NWT route spoofed TLS-verified GoIM peer: %+v", spoofed)
		}
	}
	pc.mu.Unlock()
}

func TestNativeGroupFolderAndControlRoutingForGoIMMembers(t *testing.T) {
	pc, other := testNode(t, "pc"), testNode(t, "other")
	const owner = "00112233445566778899aabbccddeeff"
	const wireGroup = "abcdef0123456789abcdef0123456789"
	pc.receiveNeiwangtongPeer(neiwangtong.Peer{ID: owner, Name: "群主", Online: true, Address: "192.0.2.10:9012"})
	otherID := other.Snapshot().Self.ID
	alias := keyIDFromNative(nativeIDForGoIM(otherID))
	selfWire := keyIDFromNative(nativeIDForGoIM(pc.Snapshot().Self.ID))
	if err := pc.change(func(s *domain.State) { s.Settings.AutoAcceptGroupInvites = true }); err != nil {
		t.Fatal(err)
	}
	if err := pc.connectVia(domain.TransportAuto, other.Address()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "GoIM TLS online", func() bool { return pc.Snapshot().Peer(otherID).Online })
	pc.receiveNeiwangtongPeer(neiwangtong.Peer{ID: alias, Name: "同事", Address: "192.0.2.20:9012", Online: true, GoIM: true})
	pc.receiveNeiwangtongGroupRoster(owner, neiwangtong.GroupRoster{
		ID: wireGroup, OwnerID: owner, Name: "目录测试群", InfoVersion: 2, MembersVersion: 2,
		Members: []neiwangtong.GroupMember{
			{ID: owner, Name: "群主"},
			{ID: selfWire, Name: "电脑"},
			{ID: alias, Name: "同事"},
		},
	})
	id := nativeGroupID(wireGroup)
	convID := "group:" + id
	eventually(t, "native group folded", func() bool {
		return slices.Contains(pc.Snapshot().Group(id).Members, otherID)
	})

	// H3 + M7: Sending a folder to a native group containing a canonical GoIM member succeeds
	// and marks LegacyTransport as transportNWT immediately.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pc.sendNeiwangtongDirectory(convID, dir, "", nil); err != nil {
		t.Fatalf("sendNeiwangtongDirectory failed with folded GoIM member: %v", err)
	}
	foundTransfer := false
	for _, tr := range pc.Snapshot().Transfers {
		if tr.ConversationID == convID && tr.PeerID == otherID && tr.LegacyTransport == transportNWT {
			foundTransfer = true
			break
		}
	}
	if !foundTransfer {
		t.Fatal("outgoing native group folder transfer to GoIM member missing LegacyTransport=neiwangtong")
	}

	// M4: Native exit/dismiss/kick frames must stay on transportNWT even if WireTransport was cleared.
	pc.mu.Lock()
	for _, kind := range []string{nativeGroupExitDelivery, nativeGroupDismissDelivery, nativeGroupKickDelivery} {
		tr, wire, online := pc.pendingRouteLocked(pending{
			PeerID:   otherID,
			Envelope: envelope{Type: kind, Target: wireGroup},
		})
		if tr != transportNWT || wire != alias || !online {
			pc.mu.Unlock()
			t.Fatalf("%s misrouted: transport=%q wire=%q online=%t", kind, tr, wire, online)
		}
	}
	// M1: probeCompatibilityTransport must not erase goim-route cooldown keys.
	if pc.compatProbeAt == nil {
		pc.compatProbeAt = make(map[string]time.Time)
	}
	pc.compatProbeAt["goim-route:"+alias] = time.Now()
	pc.mu.Unlock()
	pc.probePersistedCompatibility(false)
	pc.mu.Lock()
	_, kept := pc.compatProbeAt["goim-route:"+alias]
	pc.mu.Unlock()
	if !kept {
		t.Fatal("probePersistedCompatibility wiped goim-route cooldown key")
	}

	// Native group recall must succeed when a member was folded to its canonical GoIM peer
	// with an active online NWT wire route, and must route message_recall over transportNWT.
	if err := pc.sendText(convID, "可撤回的原生群消息"); err != nil {
		t.Fatalf("sendText in native group failed: %v", err)
	}
	var sentMsgID string
	for _, m := range pc.Snapshot().ChatMessages(convID) {
		if m.Text == "可撤回的原生群消息" {
			sentMsgID = m.ID
			break
		}
	}
	if sentMsgID == "" {
		t.Fatal("missing sent native group message")
	}
	if err := pc.change(func(s *domain.State) {
		if i := peerIndex(s, owner); i >= 0 {
			s.Peers[i].Online = true
			s.Peers[i].Version = "3.4.3055"
		}
		if i := messageIndex(s, convID, sentMsgID); i >= 0 {
			s.Messages[i].Status = "sent"
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := pc.recallMessage(convID, sentMsgID); err != nil {
		t.Fatalf("recallMessage in native group with folded GoIM member failed: %v", err)
	}
	foundRecall := false
	pc.mu.Lock()
	for _, entry := range pc.data.Outbox {
		if entry.Envelope.Type == "message_recall" && entry.PeerID == otherID &&
			entry.WireTransport == transportNWT && entry.WirePeerID == alias {
			foundRecall = true
			break
		}
	}
	pc.mu.Unlock()
	if !foundRecall {
		t.Fatal("native group recall for canonical GoIM member was not queued with WireTransport=neiwangtong and WirePeerID=alias")
	}

	// Low 2: refreshNeiwangtongAvatar must reject canonical GoIM peers.
	if err := pc.refreshNeiwangtongAvatar(otherID); err == nil {
		t.Fatal("refreshNeiwangtongAvatar should reject GoIM peers")
	}
}

func TestGoIMTLSConnectionMigratesNativeGroupOwnerAliases(t *testing.T) {
	pc, other := testNode(t, "pc"), testNode(t, "other")
	selfID := pc.Snapshot().Self.ID
	otherID := other.Snapshot().Self.ID
	alias := keyIDFromNative(nativeIDForGoIM(otherID))
	const groupID = "native-group-live-migration"
	if err := pc.change(func(s *domain.State) {
		s.Peers = append(s.Peers, domain.Peer{ID: alias, Name: "群主设备", Transport: transportNWT})
		s.Groups = append(s.Groups, domain.Group{
			ID: groupID, Name: "迁移群", Transport: transportNWT, OwnerID: alias,
			Members: []string{alias, selfID},
		})
		s.Messages = append(s.Messages, domain.Message{
			ID: "m1", ConversationID: "group:" + groupID, SenderID: alias, Text: "旧消息",
		})
	}); err != nil {
		t.Fatal(err)
	}
	if err := pc.connectVia(domain.TransportAuto, other.Address()); err != nil {
		t.Fatal(err)
	}
	eventually(t, "TLS connection migrates native group owner and member aliases", func() bool {
		s := pc.Snapshot()
		g := s.Group(groupID)
		return s.Peer(otherID).Online && g.OwnerID == otherID &&
			slices.Equal(g.Members, []string{otherID, selfID}) &&
			len(s.Messages) == 1 && s.Messages[0].SenderID == otherID
	})
}
