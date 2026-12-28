package neiwangtong

import (
	"encoding/xml"
	"strings"
	"testing"
)

func TestGroupAnnouncementCodecsAcrossAllNativeCommands(t *testing.T) {
	const (
		groupID = "11112222333344445555666677778888"
		ownerID = "aaaa1111bbbb2222cccc3333dddd4444"
		peerID  = "eeee5555ffff66667777888899990000"
		ann     = "每周五下午 4 点发布，请关注构建状态"
	)

	// 1. X_QGROUP_PUSH_INFO (CmdGroupInfo = 3002) carries QGROUP_ANN & tolerates </GROUP_INFO_VER>.
	pushInfoRaw := []byte(`<X_QGROUP_PUSH_INFO docver="1"><INFO>` +
		`<QGROUP_ID>` + groupID + `</QGROUP_ID>` +
		`<QGROUP_NAME>研发群</QGROUP_NAME>` +
		`<QGROUP_MASTER>` + ownerID + `</QGROUP_MASTER>` +
		`<QGROUP_ANN>` + ann + `</QGROUP_ANN>` +
		`<QGROUP_INFO_VER>5</GROUP_INFO_VER>` +
		`<QGROUP_USER_VER>3</QGROUP_USER_VER>` +
		`</INFO></X_QGROUP_PUSH_INFO>`)
	info, err := ParseGroupInfo(pushInfoRaw)
	if err != nil {
		t.Fatalf("ParseGroupInfo failed: %v", err)
	}
	if info.ID != groupID || info.OwnerID != ownerID || info.Announcement != ann || info.InfoVersion != 5 {
		t.Fatalf("ParseGroupInfo = %+v, want announcement %q", info, ann)
	}

	// 2. X_QGROUP_PUSH_USER (CmdGroupRoster = 3003) preserves QGROUP_ANN.
	rosterWire := groupRosterWire{
		DocVer: "1",
		Info: groupInfoWire{
			ID: groupID, Name: "研发群", OwnerID: ownerID,
			Announcement: new(ann), InfoVersion: 5, MembersVersion: 3,
		},
		Members: []GroupMember{{ID: ownerID, Name: "群主"}, {ID: peerID, Name: "成员"}},
	}
	rosterData, err := xml.Marshal(rosterWire)
	if err != nil {
		t.Fatal(err)
	}
	parsedRoster, err := ParseGroupRoster(rosterData)
	if err != nil {
		t.Fatalf("ParseGroupRoster failed: %v", err)
	}
	if parsedRoster.Announcement != ann {
		t.Fatalf("ParseGroupRoster announcement = %q, want %q", parsedRoster.Announcement, ann)
	}

	// 3. CmdGroupReqUserRsp (3007) round-trips QGROUP_ANN.
	replyBytes, err := FormatGroupQueryReply(GroupQueryReply{
		Kind: CmdGroupReqUserRsp, Ret: GroupQueryOK, GroupID: groupID,
		Roster: &parsedRoster,
	})
	if err != nil {
		t.Fatalf("FormatGroupQueryReply failed: %v", err)
	}
	if !strings.Contains(string(replyBytes), "<QGROUP_ANN>"+ann+"</QGROUP_ANN>") {
		t.Fatalf("query reply missing QGROUP_ANN: %s", string(replyBytes))
	}
	parsedReply, err := ParseGroupQueryReply(CmdGroupReqUserRsp, replyBytes)
	if err != nil {
		t.Fatalf("ParseGroupQueryReply failed: %v", err)
	}
	if parsedReply.Roster == nil || parsedReply.Roster.Announcement != ann {
		t.Fatalf("parsed query reply lost announcement: %+v", parsedReply)
	}

	// 4. Bare CR / Unicode line breaks in QGROUP_ANN normalize to LF.
	crAnnRaw := []byte(`<X_QGROUP_PUSH_INFO docver="1"><INFO>` +
		`<QGROUP_ID>` + groupID + `</QGROUP_ID>` +
		`<QGROUP_NAME>研发群</QGROUP_NAME>` +
		`<QGROUP_MASTER>` + ownerID + `</QGROUP_MASTER>` +
		`<QGROUP_ANN>第一行&#13;第二行` + "\u2028" + `第三行</QGROUP_ANN>` +
		`<QGROUP_INFO_VER>6</QGROUP_INFO_VER>` +
		`<QGROUP_USER_VER>3</QGROUP_USER_VER>` +
		`</INFO></X_QGROUP_PUSH_INFO>`)
	crInfo, err := ParseGroupInfo(crAnnRaw)
	if err != nil {
		t.Fatalf("ParseGroupInfo(crAnnRaw) failed: %v", err)
	}
	if crInfo.Announcement != "第一行\n第二行\n第三行" {
		t.Fatalf("crInfo.Announcement = %q, want normalized LF", crInfo.Announcement)
	}
}

func TestGroupInviteAndInfoReplyAnnouncementPresence(t *testing.T) {
	const owner = "aaaa1111bbbb2222cccc3333dddd4444"
	const group = "eeee5555ffff66667777888899990000"
	for _, ann := range []string{"", "研发 <A&B> 🚀\n第二行"} {
		for _, present := range []bool{false, true} {
			if ann != "" && !present {
				continue
			}
			info := GroupInviteInfo{ID: group, OwnerID: owner, Name: "研发", InfoVersion: 2, MembersVersion: 1, Announcement: ann, AnnouncementPresent: present}
			data, err := FormatGroupInvite(info)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := ParseGroupInvite(data)
			if err != nil || decoded != info {
				t.Fatalf("3000: got %+v err=%v", decoded, err)
			}
			data, err = FormatGroupQueryReply(GroupQueryReply{Kind: CmdGroupReqInfoRsp, GroupID: group, Info: &info, Ret: GroupQueryOK})
			if err != nil {
				t.Fatal(err)
			}
			reply, err := ParseGroupQueryReply(CmdGroupReqInfoRsp, data)
			if err != nil || reply.Info == nil || *reply.Info != info {
				t.Fatalf("3005: got %+v err=%v", reply.Info, err)
			}
		}
	}
}

func TestRosterAnnouncementPresenceAcrossPushAndQuery(t *testing.T) {
	const owner = "aaaa1111bbbb2222cccc3333dddd4444"
	const group = "eeee5555ffff66667777888899990000"
	for _, tc := range []struct {
		name  string
		input *string
		want  string
	}{
		{"omitted", nil, ""},
		{"cleared", new(""), ""},
		{"multiline", new("首行\r第二行\u2028末行 <&>"), "首行\n第二行\n末行 <&>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			push, err := xml.Marshal(groupRosterWire{DocVer: "1",
				Info:    groupInfoWire{ID: group, OwnerID: owner, Name: "研发", InfoVersion: 2, MembersVersion: 1, Announcement: tc.input},
				Members: []GroupMember{{ID: owner, Name: "群主"}},
			})
			if err != nil {
				t.Fatal(err)
			}
			roster, err := ParseGroupRoster(push)
			if err != nil {
				t.Fatal(err)
			}
			data, err := FormatGroupQueryReply(GroupQueryReply{Kind: CmdGroupReqUserRsp, Ret: GroupQueryOK, GroupID: group, Roster: &roster})
			if err != nil {
				t.Fatal(err)
			}
			reply, err := ParseGroupQueryReply(CmdGroupReqUserRsp, data)
			if err != nil {
				t.Fatal(err)
			}
			for _, got := range []*GroupRoster{&roster, reply.Roster} {
				if got == nil || got.AnnouncementPresent != (tc.input != nil) || got.Announcement != tc.want {
					t.Fatalf("3003/3007 announcement mismatch: %+v", got)
				}
			}
		})
	}
}
