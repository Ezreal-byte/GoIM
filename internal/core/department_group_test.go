package core

import (
	"testing"

	"goim/internal/domain"
	ipmsgproto "goim/internal/ipmsg"
	"goim/internal/neiwangtong"
)

func TestAutoDepartmentGroupForNeiwangtongAndManualOverride(t *testing.T) {
	dir := t.TempDir()
	node, err := New(Options{
		DataDir: dir, Name: "本机", Listen: "127.0.0.1:0",
		DisableDiscovery: true, DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer node.Close()

	// 1. Neiwangtong peer arrives with department -> automatically grouped.
	node.receiveNeiwangtongPeer(neiwangtong.Peer{
		ID: "nwt-alice", Name: "张三", Address: "192.168.1.20:9012", Online: true,
		Department: "研发部", Company: "测试科技", Version: "3.4.3055",
	})
	if got := node.Snapshot().Peer("nwt-alice").ContactGroup; got != "研发部" {
		t.Fatalf("nwt initial ContactGroup = %q, want %q", got, "研发部")
	}

	// 2. Peer updates department -> auto-group follows seamlessly.
	node.receiveNeiwangtongPeer(neiwangtong.Peer{
		ID: "nwt-alice", Name: "张三", Address: "192.168.1.20:9012", Online: true,
		Department: "平台架构组", Company: "测试科技", Version: "3.4.3055",
	})
	if got := node.Snapshot().Peer("nwt-alice").ContactGroup; got != "平台架构组" {
		t.Fatalf("nwt updated ContactGroup = %q, want %q", got, "平台架构组")
	}

	// 3. Peer clears department -> returns to ungrouped.
	node.receiveNeiwangtongPeer(neiwangtong.Peer{
		ID: "nwt-alice", Name: "张三", Address: "192.168.1.20:9012", Online: true,
		Department: "", Version: "3.4.3055",
	})
	if got := node.Snapshot().Peer("nwt-alice").ContactGroup; got != "" {
		t.Fatalf("nwt cleared ContactGroup = %q, want empty", got)
	}

	// 4. Re-assign department, then user manually moves peer to custom group.
	node.receiveNeiwangtongPeer(neiwangtong.Peer{
		ID: "nwt-alice", Name: "张三", Address: "192.168.1.20:9012", Online: true,
		Department: "研发部", Version: "3.4.3055",
	})
	if err := node.execute(domain.Command{Kind: domain.SetContactGroup, PeerID: "nwt-alice", Name: "常用联系人"}); err != nil {
		t.Fatal(err)
	}
	node.receiveNeiwangtongPeer(neiwangtong.Peer{
		ID: "nwt-alice", Name: "张三", Address: "192.168.1.20:9012", Online: true,
		Department: "市场部", Version: "3.4.3055",
	})
	if got := node.Snapshot().Peer("nwt-alice").ContactGroup; got != "常用联系人" {
		t.Fatalf("manual group overwritten by department update: got %q", got)
	}

	// 5. Second NWT peer + FeiQ peer + toggle setting OFF/ON.
	node.receiveNeiwangtongPeer(neiwangtong.Peer{
		ID: "nwt-bob", Name: "李四", Address: "192.168.1.21:9012", Online: true,
		Department: "测试部", Version: "3.4.3055",
	})
	node.receiveLegacyPeer(ipmsgproto.Peer{
		ID: "ipmsg-carol", Name: "王五", Address: "192.168.1.22:2425", Online: true,
		FeiQ: true, Group: "运维部",
	})
	if got := node.Snapshot().Peer("nwt-bob").ContactGroup; got != "测试部" {
		t.Fatalf("nwt-bob ContactGroup = %q, want 测试部", got)
	}
	if got := node.Snapshot().Peer("ipmsg-carol").ContactGroup; got != "运维部" {
		t.Fatalf("ipmsg-carol ContactGroup = %q, want 运维部", got)
	}

	// Disable auto-department grouping: auto-grouped peers return to ungrouped, manual stays.
	if err := node.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_department_group", Bool: false}); err != nil {
		t.Fatal(err)
	}
	snap := node.Snapshot()
	if !snap.Settings.DisableAutoDepartmentGroup {
		t.Fatal("expected DisableAutoDepartmentGroup to be true")
	}
	if got := snap.Peer("nwt-bob").ContactGroup; got != "" {
		t.Fatalf("after disabling auto group, nwt-bob ContactGroup = %q, want empty", got)
	}
	if got := snap.Peer("ipmsg-carol").ContactGroup; got != "" {
		t.Fatalf("after disabling auto group, ipmsg-carol ContactGroup = %q, want empty", got)
	}
	if got := snap.Peer("nwt-alice").ContactGroup; got != "常用联系人" {
		t.Fatalf("after disabling auto group, manual group changed to %q", got)
	}

	// New peer discovered while disabled stays ungrouped.
	node.receiveNeiwangtongPeer(neiwangtong.Peer{
		ID: "nwt-dave", Name: "赵六", Address: "192.168.1.23:9012", Online: true,
		Department: "财务部", Version: "3.4.3055",
	})
	if got := node.Snapshot().Peer("nwt-dave").ContactGroup; got != "" {
		t.Fatalf("peer added while disabled got ContactGroup = %q", got)
	}

	// Re-enable auto-department grouping: all non-manual peers group immediately.
	if err := node.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_department_group", Bool: true}); err != nil {
		t.Fatal(err)
	}
	snap = node.Snapshot()
	if snap.Peer("nwt-bob").ContactGroup != "测试部" || snap.Peer("nwt-dave").ContactGroup != "财务部" || snap.Peer("ipmsg-carol").ContactGroup != "运维部" {
		t.Fatalf("re-enabling auto group did not restore groups: bob=%q dave=%q carol=%q",
			snap.Peer("nwt-bob").ContactGroup, snap.Peer("nwt-dave").ContactGroup, snap.Peer("ipmsg-carol").ContactGroup)
	}
	if got := snap.Peer("nwt-alice").ContactGroup; got != "常用联系人" {
		t.Fatalf("re-enabling auto group overwrote manual group: %q", got)
	}
}

func TestAutoDepartmentGroupForGoIMPeersEndToEnd(t *testing.T) {
	a, err := New(Options{
		DataDir: t.TempDir(), Name: "小甲", Listen: "127.0.0.1:0",
		DisableDiscovery: true, DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := New(Options{
		DataDir: t.TempDir(), Name: "小乙", Listen: "127.0.0.1:0",
		DisableDiscovery: true, DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	if err := b.execute(domain.Command{
		Kind: domain.SetProfile, Name: "小乙",
		Presence:       domain.PresenceOnline,
		ProfileDetails: &domain.ProfileDetails{Department: "核心研发部"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.execute(domain.Command{Kind: domain.Connect, Address: b.Address()}); err != nil {
		t.Fatal(err)
	}

	bID := b.Snapshot().Self.ID
	eventually(t, "initial GoIM department auto group", func() bool {
		p := a.Snapshot().Peer(bID)
		return p.Online && p.ContactGroup == "核心研发部"
	})

	// B updates department -> A updates ContactGroup automatically.
	if err := b.execute(domain.Command{
		Kind: domain.SetProfile, Name: "小乙",
		Presence:       domain.PresenceOnline,
		ProfileDetails: &domain.ProfileDetails{Department: "产品设计部"},
	}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "updated GoIM department auto group", func() bool {
		return a.Snapshot().Peer(bID).ContactGroup == "产品设计部"
	})

	// A explicitly moves B to "未分组" -> treated as manual, B changing department again must not override.
	if err := a.execute(domain.Command{Kind: domain.SetContactGroup, PeerID: bID, Name: "未分组"}); err != nil {
		t.Fatal(err)
	}
	if err := b.execute(domain.Command{
		Kind: domain.SetProfile, Name: "小乙",
		Presence:       domain.PresenceOnline,
		ProfileDetails: &domain.ProfileDetails{Department: "质检部"},
	}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "peer department updated without overriding manual ungrouped", func() bool {
		return a.Snapshot().Peer(bID).Details.Department == "质检部"
	})
	if got := a.Snapshot().Peer(bID).ContactGroup; got != "" {
		t.Fatalf("explicitly ungrouped peer was overridden to %q", got)
	}
}

func TestNormalizedDepartmentGroupSanitizesInvisibleAndLongNames(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", ""},
		{"   \u3000\u200b  ", ""},
		{"未分组", ""},
		{" 研发部\u200b ", "研发部"},
		{"核心\u3000  研发\t部", "核心 研发 部"},
		{"这是一个超过三十个汉字上限的超级无敌特别长长长长长的部门名称测试尾部", "这是一个超过三十个汉字上限的超级无敌特别长长长长长的部门名称"},
	}
	for _, tc := range cases {
		if got := normalizedDepartmentGroup(tc.raw); got != tc.want {
			t.Fatalf("normalizedDepartmentGroup(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestInitManualContactGroupsMigratesLegacyStore(t *testing.T) {
	data := &persisted{
		State: domain.State{
			Self: domain.Peer{ID: "self"},
			Peers: []domain.Peer{
				{ID: "p-manual", ContactGroup: "常用联系人", Details: domain.ProfileDetails{Department: "研发部"}},
				{ID: "p-auto", ContactGroup: "", Details: domain.ProfileDetails{Department: "产品部"}},
				{ID: "p-match", ContactGroup: "市场部", Details: domain.ProfileDetails{Department: "市场部"}},
			},
		},
	}
	initManualContactGroups(data)
	if !data.ManualContactGroups["p-manual"] {
		t.Fatal("expected legacy manually grouped peer to be recorded as manual")
	}
	if data.ManualContactGroups["p-auto"] {
		t.Fatal("expected legacy ungrouped peer not to be marked manual")
	}
	if got := data.State.Peer("p-manual").ContactGroup; got != "常用联系人" {
		t.Fatalf("manual peer group = %q, want 常用联系人", got)
	}
	if got := data.State.Peer("p-auto").ContactGroup; got != "产品部" {
		t.Fatalf("ungrouped peer auto group = %q, want 产品部", got)
	}
	if got := data.State.Peer("p-match").ContactGroup; got != "市场部" {
		t.Fatalf("matching peer group = %q, want 市场部", got)
	}
}

func TestAutoDepartmentGroupFoldsCaseInsensitiveDuplicates(t *testing.T) {
	data := &persisted{
		State: domain.State{
			Self: domain.Peer{ID: "self"},
			Peers: []domain.Peer{
				{ID: "p1", Details: domain.ProfileDetails{Department: "R&D"}},
				{ID: "p2", Details: domain.ProfileDetails{Department: "r&d"}},
			},
		},
		ManualContactGroups: make(map[string]bool),
	}
	applyAutoDepartmentGroup(data, &data.State.Peers[0])
	applyAutoDepartmentGroup(data, &data.State.Peers[1])
	if got := data.State.Peers[0].ContactGroup; got != "R&D" {
		t.Fatalf("p1 group = %q, want R&D", got)
	}
	if got := data.State.Peers[1].ContactGroup; got != "R&D" {
		t.Fatalf("p2 group = %q, want R&D (case-folded to existing group)", got)
	}
}
