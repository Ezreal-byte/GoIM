package neiwangtong

import (
	"strings"
	"testing"
)

func TestGroupInviteAndQueryWireCodecs(t *testing.T) {
	const (
		groupID = "44444444444444444444444444444444"
		ownerID = "11111111111111111111111111111111"
		peerID  = "22222222222222222222222222222222"
	)

	// Stock 3000 X_QGROUP_INVITE with </GROUP_INFO_VER> closing-tag quirk.
	rawInvite := []byte(`<X_QGROUP_INVITE docver="1"><INFO><QGROUP_ID>` + groupID + `</QGROUP_ID><QGROUP_NAME>测试邀请群</QGROUP_NAME><QGROUP_MASTER>` + ownerID + `</QGROUP_MASTER><QGROUP_INFO_VER>3</GROUP_INFO_VER><QGROUP_USER_VER>4</QGROUP_USER_VER></INFO></X_QGROUP_INVITE>`)
	info, err := ParseGroupInvite(rawInvite)
	if err != nil {
		t.Fatalf("ParseGroupInvite: %v", err)
	}
	if info.ID != groupID || info.OwnerID != ownerID || info.Name != "测试邀请群" || info.InfoVersion != 3 || info.MembersVersion != 4 {
		t.Fatalf("unexpected invite info: %+v", info)
	}
	encodedInvite, err := FormatGroupInvite(info)
	if err != nil {
		t.Fatalf("FormatGroupInvite: %v", err)
	}
	roundTripInvite, err := ParseGroupInvite(encodedInvite)
	if err != nil || roundTripInvite != info {
		t.Fatalf("invite round-trip mismatch: %+v, err=%v", roundTripInvite, err)
	}

	// 3001 X_QGROUP_INVITE_RSP accept & decline.
	for _, action := range []uint32{GroupInviteAccept, GroupInviteDecline} {
		data, err := FormatGroupInviteReply(groupID, "Alice & <Bob>", action)
		if err != nil {
			t.Fatalf("FormatGroupInviteReply(%d): %v", action, err)
		}
		reply, err := ParseGroupInviteReply(data)
		if err != nil || reply.GroupID != groupID || reply.UserName != "Alice & <Bob>" || reply.Action != action {
			t.Fatalf("ParseGroupInviteReply(%d) = %+v, err=%v", action, reply, err)
		}
	}

	// 3004 & 3006 queries.
	for _, kind := range []uint32{CmdGroupReqInfo, CmdGroupReqUser} {
		q, err := FormatGroupQuery(kind, groupID)
		if err != nil {
			t.Fatalf("FormatGroupQuery(%d): %v", kind, err)
		}
		gotID, err := ParseGroupQuery(kind, q)
		if err != nil || gotID != groupID {
			t.Fatalf("ParseGroupQuery(%d) = %q, err=%v", kind, gotID, err)
		}
	}

	// 3005 / 3007 RET=10 (not found / dissolved) and RET=12 (not member / kicked).
	for _, ret := range []uint32{GroupQueryNotFound, GroupQueryNotMember} {
		data, err := FormatGroupQueryReply(GroupQueryReply{Kind: CmdGroupReqUserRsp, Ret: ret, GroupID: groupID})
		if err != nil {
			t.Fatalf("FormatGroupQueryReply(ret=%d): %v", ret, err)
		}
		parsed, err := ParseGroupQueryReply(CmdGroupReqUserRsp, data)
		if err != nil || parsed.Ret != ret || parsed.GroupID != groupID {
			t.Fatalf("ParseGroupQueryReply(ret=%d) = %+v, err=%v", ret, parsed, err)
		}
	}

	// 3007 RET=20 with full roster and stock closing-tag typo.
	roster := GroupRoster{
		ID: groupID, Name: "同步群", OwnerID: ownerID, InfoVersion: 5, MembersVersion: 6,
		Members: []GroupMember{{ID: ownerID, Name: "群主"}, {ID: peerID, Name: "成员"}},
	}
	okData, err := FormatGroupQueryReply(GroupQueryReply{Kind: CmdGroupReqUserRsp, Ret: GroupQueryOK, GroupID: groupID, Roster: &roster})
	if err != nil {
		t.Fatalf("FormatGroupQueryReply(OK): %v", err)
	}
	quirky := []byte(strings.ReplaceAll(string(okData), "</QGROUP_INFO_VER>", "</GROUP_INFO_VER>"))
	parsedOK, err := ParseGroupQueryReply(CmdGroupReqUserRsp, quirky)
	if err != nil || parsedOK.Ret != GroupQueryOK || parsedOK.Roster == nil || len(parsedOK.Roster.Members) != 2 {
		t.Fatalf("ParseGroupQueryReply(OK) = %+v, err=%v", parsedOK, err)
	}
}
