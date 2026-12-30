package core

import (
	"crypto/ed25519"
	"slices"
	"testing"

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
	if data.State.Invitations[0].FromID != ownerGoIM {
		t.Fatalf("invitation FromID = %q, want %q", data.State.Invitations[0].FromID, ownerGoIM)
	}
	out := data.Outbox["env-1"]
	if out.PeerID != ownerGoIM || out.WireTransport != transportNWT || out.WirePeerID != ownerWire {
		t.Fatalf("outbox entry not migrated cleanly: %+v", out)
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
}
