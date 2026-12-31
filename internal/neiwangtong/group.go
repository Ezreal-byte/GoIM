package neiwangtong

import (
	"bytes"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const (
	CmdGroupInvite     uint32 = 3000
	CmdGroupInviteRsp  uint32 = 3001
	CmdGroupInfo       uint32 = 3002
	CmdGroupRoster     uint32 = 3003
	CmdGroupReqInfo    uint32 = 3004
	CmdGroupReqInfoRsp uint32 = 3005
	CmdGroupReqUser    uint32 = 3006
	CmdGroupReqUserRsp uint32 = 3007
	CmdGroupDismiss    uint32 = 3008
	CmdGroupExit       uint32 = 3009
	CmdGroupKick       uint32 = 3010
	CmdGroupText       uint32 = 3011
)

const (
	GroupInviteAccept  uint32 = 1
	GroupInviteDecline uint32 = 2
)

const (
	GroupQueryNotFound  uint32 = 10
	GroupQueryNotMember uint32 = 12
	GroupQueryOK        uint32 = 20
)

type GroupMember struct {
	ID   string `xml:",chardata"`
	Name string `xml:"name,attr"`
}

type GroupRoster struct {
	ID, Name, OwnerID           string
	Announcement                string
	AnnouncementPresent         bool
	InfoVersion, MembersVersion uint64
	PhotoMD5                    string
	Members                     []GroupMember
}

type GroupMessage struct {
	GroupID string
	Message DirectMessage
}

type GroupInviteInfo struct {
	ID                  string
	Name                string
	OwnerID             string
	Intro               string
	Announcement        string
	AnnouncementPresent bool
	InfoVersion         uint64
	MembersVersion      uint64
	PhotoMD5            string
}

type GroupInviteReply struct {
	GroupID  string
	UserName string
	Action   uint32
}

type GroupQueryReply struct {
	Kind    uint32
	Ret     uint32
	GroupID string
	Info    *GroupInviteInfo
	Roster  *GroupRoster
}

func normalizeGroupXML(data []byte) []byte {
	// The stock client can close this specific field without its Q prefix.
	// Keep the rest of the record under the normal strict XML decoder.
	return bytes.ReplaceAll(data, []byte("</GROUP_INFO_VER>"), []byte("</QGROUP_INFO_VER>"))
}

func (info groupInfoWire) announcement() string {
	if info.Announcement == nil {
		return ""
	}
	return normalizeNativeLineEndings(strings.TrimSpace(*info.Announcement))
}

func (info groupInfoWire) toInviteInfo() (GroupInviteInfo, error) {
	out := GroupInviteInfo{
		ID:                  strings.ToLower(strings.TrimSpace(info.ID)),
		Name:                strings.TrimSpace(info.Name),
		OwnerID:             strings.ToLower(strings.TrimSpace(info.OwnerID)),
		Intro:               normalizeNativeLineEndings(strings.TrimSpace(info.Intro)),
		Announcement:        info.announcement(),
		AnnouncementPresent: info.Announcement != nil,
		InfoVersion:         info.InfoVersion,
		MembersVersion:      info.MembersVersion,
		PhotoMD5:            strings.ToLower(strings.TrimSpace(info.PhotoMD5)),
	}
	if !validNativeID(out.ID) || !validNativeID(out.OwnerID) || out.Name == "" ||
		len(out.Name) > 160 || !utf8.ValidString(out.Name) {
		return GroupInviteInfo{}, errors.New("invalid native group info")
	}
	if out.PhotoMD5 != "" {
		digest, err := hex.DecodeString(out.PhotoMD5)
		if err != nil || len(digest) != 16 {
			return GroupInviteInfo{}, errors.New("invalid native group photo digest")
		}
	}
	return out, nil
}

// InviteInfo keeps all group commands consistent. An omitted announcement
// leaves the recipient's copy intact, while an explicit empty value clears it.
func (r GroupRoster) InviteInfo() GroupInviteInfo {
	return GroupInviteInfo{
		ID:                  r.ID,
		Name:                r.Name,
		OwnerID:             r.OwnerID,
		Announcement:        r.Announcement,
		AnnouncementPresent: r.AnnouncementPresent,
		InfoVersion:         r.InfoVersion,
		MembersVersion:      r.MembersVersion,
		PhotoMD5:            r.PhotoMD5,
	}
}

func (info GroupInviteInfo) toWire() groupInfoWire {
	var ann *string
	if info.AnnouncementPresent || info.Announcement != "" {
		ann = &info.Announcement
	}
	return groupInfoWire{
		ID:             strings.ToLower(info.ID),
		Name:           info.Name,
		OwnerID:        strings.ToLower(info.OwnerID),
		Intro:          info.Intro,
		Announcement:   ann,
		InfoVersion:    info.InfoVersion,
		MembersVersion: info.MembersVersion,
		PhotoMD5:       strings.ToLower(info.PhotoMD5),
	}
}

func FormatGroupInvite(info GroupInviteInfo) ([]byte, error) {
	if _, err := info.toWire().toInviteInfo(); err != nil {
		return nil, err
	}
	return xml.Marshal(struct {
		XMLName xml.Name      `xml:"X_QGROUP_INVITE"`
		DocVer  string        `xml:"docver,attr"`
		Info    groupInfoWire `xml:"INFO"`
	}{DocVer: "1", Info: info.toWire()})
}

func ParseGroupInvite(data []byte) (GroupInviteInfo, error) {
	var wire struct {
		Info groupInfoWire `xml:"INFO"`
	}
	if err := decodeNativeXML(normalizeGroupXML(data), "X_QGROUP_INVITE", &wire); err != nil {
		return GroupInviteInfo{}, err
	}
	return wire.Info.toInviteInfo()
}

func FormatGroupInviteReply(groupID, userName string, action uint32) ([]byte, error) {
	if !validNativeID(groupID) || (action != GroupInviteAccept && action != GroupInviteDecline) {
		return nil, errors.New("invalid native group invite reply")
	}
	return xml.Marshal(struct {
		XMLName  xml.Name `xml:"X_QGROUP_INVITE_RSP"`
		DocVer   string   `xml:"docver,attr"`
		GroupID  string   `xml:"QGROUP_ID"`
		UserName string   `xml:"USER_NAME"`
		Action   uint32   `xml:"ACTION"`
	}{DocVer: "1", GroupID: strings.ToLower(groupID), UserName: userName, Action: action})
}

func ParseGroupInviteReply(data []byte) (GroupInviteReply, error) {
	var wire struct {
		GroupID  string `xml:"QGROUP_ID"`
		UserName string `xml:"USER_NAME"`
		Action   uint32 `xml:"ACTION"`
	}
	if err := decodeNativeXML(data, "X_QGROUP_INVITE_RSP", &wire); err != nil {
		return GroupInviteReply{}, err
	}
	if !validNativeID(wire.GroupID) || (wire.Action != GroupInviteAccept && wire.Action != GroupInviteDecline) {
		return GroupInviteReply{}, errors.New("invalid native group invite reply")
	}
	return GroupInviteReply{
		GroupID:  strings.ToLower(wire.GroupID),
		UserName: strings.TrimSpace(wire.UserName),
		Action:   wire.Action,
	}, nil
}

func groupQueryRoot(kind uint32) (string, error) {
	switch kind {
	case CmdGroupReqInfo:
		return "X_QGROUP_REQ_INFO", nil
	case CmdGroupReqUser:
		return "X_QGROUP_REQ_USER", nil
	default:
		return "", errors.New("unsupported native group query")
	}
}

func groupQueryReplyRoot(kind uint32) (string, error) {
	switch kind {
	case CmdGroupReqInfoRsp:
		return "X_QGROUP_REQ_INFO_RSP", nil
	case CmdGroupReqUserRsp:
		return "X_QGROUP_REQ_USER_RSP", nil
	default:
		return "", errors.New("unsupported native group query reply")
	}
}

func FormatGroupQuery(kind uint32, groupID string) ([]byte, error) {
	root, err := groupQueryRoot(kind)
	if err != nil || !validNativeID(groupID) {
		return nil, errors.New("invalid native group query")
	}
	return []byte(fmt.Sprintf(`<%s docver="1"><QGROUP_ID>%s</QGROUP_ID></%s>`, root, strings.ToLower(groupID), root)), nil
}

func ParseGroupQuery(kind uint32, data []byte) (string, error) {
	root, err := groupQueryRoot(kind)
	if err != nil {
		return "", err
	}
	var body struct {
		ID string `xml:"QGROUP_ID"`
	}
	if err := decodeNativeXML(data, root, &body); err != nil {
		return "", err
	}
	if !validNativeID(body.ID) {
		return "", errors.New("invalid native group ID")
	}
	return strings.ToLower(body.ID), nil
}

func FormatGroupQueryReply(reply GroupQueryReply) ([]byte, error) {
	root, err := groupQueryReplyRoot(reply.Kind)
	if err != nil || !validNativeID(reply.GroupID) {
		return nil, errors.New("invalid native group query reply")
	}
	groupID := strings.ToLower(reply.GroupID)
	if reply.Ret != GroupQueryOK {
		if reply.Ret != GroupQueryNotFound && reply.Ret != GroupQueryNotMember {
			return nil, errors.New("invalid native group query status")
		}
		return []byte(fmt.Sprintf(`<%s docver="1"><RET>%d</RET><QGROUP_ID>%s</QGROUP_ID></%s>`, root, reply.Ret, groupID, root)), nil
	}
	if reply.Kind == CmdGroupReqInfoRsp {
		if reply.Info == nil {
			return nil, errors.New("missing native group info")
		}
		infoWire := reply.Info.toWire()
		if _, err := infoWire.toInviteInfo(); err != nil {
			return nil, err
		}
		return xml.Marshal(struct {
			XMLName xml.Name      `xml:"X_QGROUP_REQ_INFO_RSP"`
			DocVer  string        `xml:"docver,attr"`
			Ret     uint32        `xml:"RET"`
			GroupID string        `xml:"QGROUP_ID"`
			Info    groupInfoWire `xml:"INFO"`
		}{DocVer: "1", Ret: GroupQueryOK, GroupID: groupID, Info: infoWire})
	}
	if reply.Roster == nil {
		return nil, errors.New("missing native group roster")
	}
	if err := reply.Roster.validate(); err != nil {
		return nil, err
	}
	infoWire := reply.Roster.InviteInfo().toWire()
	return xml.Marshal(struct {
		XMLName xml.Name      `xml:"X_QGROUP_REQ_USER_RSP"`
		DocVer  string        `xml:"docver,attr"`
		Ret     uint32        `xml:"RET"`
		GroupID string        `xml:"QGROUP_ID"`
		Info    groupInfoWire `xml:"INFO"`
		Members []GroupMember `xml:"USER>ID"`
	}{DocVer: "1", Ret: GroupQueryOK, GroupID: groupID, Info: infoWire, Members: reply.Roster.Members})
}

func ParseGroupQueryReply(kind uint32, data []byte) (GroupQueryReply, error) {
	root, err := groupQueryReplyRoot(kind)
	if err != nil {
		return GroupQueryReply{}, err
	}
	var wire struct {
		Ret     uint32         `xml:"RET"`
		GroupID string         `xml:"QGROUP_ID"`
		Info    *groupInfoWire `xml:"INFO"`
		Members []GroupMember  `xml:"USER>ID"`
	}
	if err := decodeNativeXML(normalizeGroupXML(data), root, &wire); err != nil {
		return GroupQueryReply{}, err
	}
	groupID := strings.ToLower(strings.TrimSpace(wire.GroupID))
	if groupID == "" && wire.Info != nil {
		groupID = strings.ToLower(strings.TrimSpace(wire.Info.ID))
	}
	if !validNativeID(groupID) {
		return GroupQueryReply{}, errors.New("invalid native group ID")
	}
	out := GroupQueryReply{Kind: kind, Ret: wire.Ret, GroupID: groupID}
	if wire.Ret != GroupQueryOK {
		if wire.Ret != GroupQueryNotFound && wire.Ret != GroupQueryNotMember {
			return GroupQueryReply{}, errors.New("unexpected native group query status")
		}
		return out, nil
	}
	if wire.Info == nil {
		return GroupQueryReply{}, errors.New("missing native group info")
	}
	if strings.TrimSpace(wire.Info.ID) == "" {
		wire.Info.ID = groupID
	}
	info, err := wire.Info.toInviteInfo()
	if err != nil {
		return GroupQueryReply{}, err
	}
	if groupID != info.ID {
		return GroupQueryReply{}, errors.New("inconsistent native group ID")
	}
	out.Info = &info
	if kind == CmdGroupReqUserRsp {
		for i := range wire.Members {
			wire.Members[i].ID = strings.ToLower(strings.TrimSpace(wire.Members[i].ID))
		}
		roster := GroupRoster{
			ID:           info.ID,
			Name:         info.Name,
			OwnerID:      info.OwnerID,
			Announcement: info.Announcement, AnnouncementPresent: info.AnnouncementPresent,
			InfoVersion:    info.InfoVersion,
			MembersVersion: info.MembersVersion,
			PhotoMD5:       info.PhotoMD5,
			Members:        wire.Members,
		}
		if err := roster.validate(); err != nil {
			return GroupQueryReply{}, err
		}
		out.Roster = &roster
	}
	return out, nil
}

func (s *Service) SendGroupInvite(peerID string, info GroupInviteInfo) error {
	if strings.ToLower(info.OwnerID) != s.selfID {
		return errors.New("cannot invite to another device's native group")
	}
	body, err := FormatGroupInvite(info)
	if err != nil {
		return err
	}
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	return s.enet.SendAppCommand(control, CmdGroupInvite, body)
}

func (s *Service) SendGroupInviteReply(peerID, groupID, userName string, action uint32) error {
	body, err := FormatGroupInviteReply(groupID, userName, action)
	if err != nil {
		return err
	}
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	return s.enet.SendAppCommand(control, CmdGroupInviteRsp, body)
}

func (s *Service) SendGroupQuery(peerID string, kind uint32, groupID string) error {
	body, err := FormatGroupQuery(kind, groupID)
	if err != nil {
		return err
	}
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	return s.enet.SendAppCommand(control, kind, body)
}

func (s *Service) SendGroupQueryReply(peerID string, reply GroupQueryReply) error {
	body, err := FormatGroupQueryReply(reply)
	if err != nil {
		return err
	}
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	return s.enet.SendAppCommand(control, reply.Kind, body)
}

func (s *Service) SendGroupExit(peerID, groupID string) error {
	return s.sendGroupDeparture(peerID, groupID, CmdGroupExit)
}

func (s *Service) SendGroupDismiss(peerID, groupID string) error {
	return s.sendGroupDeparture(peerID, groupID, CmdGroupDismiss)
}

func (s *Service) SendGroupKick(peerID, groupID string) error {
	// The original sends this only to the removed member. Other members
	// receive an updated roster from the owner.
	return s.sendGroupDeparture(peerID, groupID, CmdGroupKick)
}

func (s *Service) sendGroupDeparture(peerID, groupID string, kind uint32) error {
	if !validNativeID(groupID) {
		return errors.New("invalid native group ID")
	}
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	root := groupDepartureRoot(kind)
	body := []byte(fmt.Sprintf(`<%s docver="1"><QGROUP_ID>%s</QGROUP_ID></%s>`, root, groupID, root))
	return s.enet.SendAppCommand(control, kind, body)
}

func groupDepartureRoot(kind uint32) string {
	switch kind {
	case CmdGroupDismiss:
		return "X_QGROUP_DISMISS"
	case CmdGroupKick:
		return "X_QGROUP_KICK"
	default:
		return "X_QGROUP_EXIT"
	}
}

func parseGroupDeparture(data []byte, kind uint32) (string, error) {
	var body struct {
		ID string `xml:"QGROUP_ID"`
	}
	if err := decodeNativeXML(data, groupDepartureRoot(kind), &body); err != nil {
		return "", err
	}
	if !validNativeID(body.ID) {
		return "", errors.New("invalid native group ID")
	}
	return strings.ToLower(body.ID), nil
}

type groupRosterWire struct {
	XMLName xml.Name      `xml:"X_QGROUP_PUSH_USER"`
	DocVer  string        `xml:"docver,attr"`
	Info    groupInfoWire `xml:"INFO"`
	Members []GroupMember `xml:"USER>ID"`
}

type groupInfoWire struct {
	ID             string  `xml:"QGROUP_ID"`
	Name           string  `xml:"QGROUP_NAME"`
	OwnerID        string  `xml:"QGROUP_MASTER"`
	Intro          string  `xml:"QGROUP_INTR"`
	Announcement   *string `xml:"QGROUP_ANN"`
	InfoVersion    uint64  `xml:"QGROUP_INFO_VER"`
	MembersVersion uint64  `xml:"QGROUP_USER_VER"`
	AllowInvite    int     `xml:"QGROUP_ALLOW_OTHER_ADD"`
	PhotoMD5       string  `xml:"QGROUP_PHOTO_MD5"`
}

func (s *Service) SendGroupRoster(peerID string, roster GroupRoster) error {
	return s.sendGroupInfo(peerID, roster, CmdGroupRoster)
}

func (s *Service) SendGroupPhoto(peerID string, roster GroupRoster) error {
	return s.sendGroupInfo(peerID, roster, CmdGroupInfo)
}

// SendGroupInfo pushes group metadata (name, announcement, photo MD5, info version)
// via X_QGROUP_PUSH_INFO (3002) to a member of a native group owned by this node.
func (s *Service) SendGroupInfo(peerID string, roster GroupRoster) error {
	return s.sendGroupInfo(peerID, roster, CmdGroupInfo)
}

// ParseGroupInfo decodes an incoming X_QGROUP_PUSH_INFO (3002) packet carrying
// group name, announcement (<QGROUP_ANN>), photo MD5, and info version.
func ParseGroupInfo(data []byte) (GroupInviteInfo, error) {
	var wire struct {
		Info groupInfoWire `xml:"INFO"`
	}
	if err := decodeNativeXML(normalizeGroupXML(data), "X_QGROUP_PUSH_INFO", &wire); err != nil {
		return GroupInviteInfo{}, err
	}
	return wire.Info.toInviteInfo()
}

func (s *Service) sendGroupInfo(peerID string, roster GroupRoster, kind uint32) error {
	if roster.OwnerID != s.selfID {
		return errors.New("cannot announce another device's native group")
	}
	if err := roster.validate(); err != nil {
		return err
	}
	member := false
	for _, m := range roster.Members {
		member = member || m.ID == peerID
	}
	if !member {
		return errors.New("native group recipient is not a member")
	}
	wire := groupRosterWire{DocVer: "1", Info: roster.InviteInfo().toWire(), Members: roster.Members}
	var payload any = wire
	if kind == CmdGroupInfo {
		payload = struct {
			XMLName xml.Name      `xml:"X_QGROUP_PUSH_INFO"`
			DocVer  string        `xml:"docver,attr"`
			Info    groupInfoWire `xml:"INFO"`
		}{DocVer: "1", Info: wire.Info}
	}
	data, err := xml.Marshal(payload)
	if err != nil {
		return err
	}
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	return s.enet.SendAppCommand(control, kind, data)
}

func ParseGroupMessage(data []byte) (GroupMessage, error) {
	var wire struct {
		ID      string `xml:"QGROUP_ID"`
		Packet  uint64 `xml:"MSG_ID"`
		Content string `xml:"MSG"`
	}
	if err := decodeNativeXML(data, "X_QGROUP_SEND_MSG", &wire); err != nil {
		return GroupMessage{}, err
	}
	if !validNativeID(wire.ID) || wire.Packet == 0 {
		return GroupMessage{}, errors.New("invalid native group message")
	}
	message, err := parseChatParts(wire.Packet, wire.Content, true)
	return GroupMessage{GroupID: strings.ToLower(wire.ID), Message: message}, err
}

func (s *Service) SendGroupText(peerID, groupID string, packet uint64, id, text string) error {
	if text == "" {
		return errors.New("invalid native group message")
	}
	body, err := formatChatPayload(id, nativeTextPartsForPeer(text, s.isStockPeer(peerID)))
	if err != nil {
		return err
	}
	payload, err := formatGroupBody(groupID, packet, body)
	if err != nil {
		return err
	}
	return s.sendGroupPayload(peerID, payload)
}

func (s *Service) SendGroupTextRecall(peerID, groupID string, packet uint64, id, targetID string) error {
	body, err := formatRecallPayload(id, targetID)
	if err != nil {
		return err
	}
	payload, err := formatGroupBody(groupID, packet, body)
	if err != nil {
		return err
	}
	return s.sendGroupPayload(peerID, payload)
}

func (s *Service) sendGroupPayload(peerID string, payload []byte) error {
	control, _, err := s.control(peerID)
	if err != nil {
		return err
	}
	// Unlike direct chat, stock 3.4.3055 did not return an application
	// receipt here. The outbox can record "sent" after ENet accepts it.
	return s.enet.SendAppCommand(control, CmdGroupText, payload)
}

func (s *Service) SendGroupImage(peerID, groupID string, packet uint64, id string, taskID, fileID uint64, size int64, digest [16]byte, path string) error {
	part, err := chatImagePart(fileID, size, digest)
	if err != nil {
		return err
	}
	payload, err := formatGroupMessage(groupID, packet, id, part)
	if err != nil {
		return err
	}
	control, err := s.prepareFileOffer(peerID, taskID, fileID, size, path)
	if err != nil {
		return err
	}
	if err = s.enet.SendAppCommand(control, CmdGroupText, payload); err != nil && !errors.Is(err, ErrDeliveryUncertain) {
		s.dropFile(taskID)
	}
	return err
}

func formatGroupMessage(groupID string, packet uint64, id string, part MsgDataTxt) ([]byte, error) {
	body, err := formatChatPayload(id, []MsgDataTxt{part})
	if err != nil {
		return nil, err
	}
	return formatGroupBody(groupID, packet, body)
}

func formatGroupBody(groupID string, packet uint64, body string) ([]byte, error) {
	if !validNativeID(groupID) || packet == 0 {
		return nil, errors.New("invalid native group message")
	}
	return []byte(fmt.Sprintf(
		`<X_QGROUP_SEND_MSG docver="1"><QGROUP_ID>%s</QGROUP_ID><MSG_ID>%d</MSG_ID><MSG>%s</MSG><HIDE_RECORD>0</HIDE_RECORD></X_QGROUP_SEND_MSG>`,
		groupID, packet, body)), nil
}

func ParseGroupRoster(data []byte) (GroupRoster, error) {
	var wire groupRosterWire
	if err := decodeNativeXML(normalizeGroupXML(data), "X_QGROUP_PUSH_USER", &wire); err != nil {
		return GroupRoster{}, err
	}
	for i := range wire.Members {
		member := &wire.Members[i]
		member.ID = strings.ToLower(strings.TrimSpace(member.ID))
	}
	info := wire.Info
	roster := GroupRoster{ID: strings.ToLower(info.ID), Name: strings.TrimSpace(info.Name),
		OwnerID: strings.ToLower(info.OwnerID), Announcement: info.announcement(), AnnouncementPresent: info.Announcement != nil,
		InfoVersion:    info.InfoVersion,
		MembersVersion: info.MembersVersion, PhotoMD5: strings.ToLower(strings.TrimSpace(info.PhotoMD5)),
		Members: wire.Members}
	if err := roster.validate(); err != nil {
		return GroupRoster{}, err
	}
	return roster, nil
}

func (r GroupRoster) validate() error {
	if !validNativeID(r.ID) || !validNativeID(r.OwnerID) || strings.TrimSpace(r.Name) == "" ||
		len(r.Name) > 160 || !utf8.ValidString(r.Name) ||
		r.InfoVersion == 0 || r.MembersVersion == 0 || len(r.Members) == 0 || len(r.Members) > 256 {
		return errors.New("invalid native group roster")
	}
	if r.PhotoMD5 != "" {
		digest, err := hex.DecodeString(r.PhotoMD5)
		if err != nil || len(digest) != 16 || strings.ToLower(r.PhotoMD5) != r.PhotoMD5 {
			return errors.New("invalid native group photo digest")
		}
	}
	members := make(map[string]bool, len(r.Members))
	for _, member := range r.Members {
		id := strings.ToLower(member.ID)
		if !validNativeID(id) || members[id] || !utf8.ValidString(member.Name) ||
			len(member.Name) > 160 {
			return errors.New("invalid native group member")
		}
		members[id] = true
	}
	if !members[strings.ToLower(r.OwnerID)] {
		return errors.New("native group owner is not a member")
	}
	return nil
}

func validNativeID(id string) bool {
	value, err := hex.DecodeString(id)
	return err == nil && len(value) == 16
}
