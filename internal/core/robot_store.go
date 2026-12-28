package core

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"goim/internal/domain"
)

const maxRobotIdempotentHistory = 256

// ownedGroupRobot is persisted only on the group owner's device. Its secrets
// never enter domain.State serialization or P2P wire messages.
type ownedGroupRobot struct {
	ID              string
	GroupID         string
	Name            string
	Description     string `json:",omitempty"`
	AvatarIcon      string `json:",omitempty"`
	AvatarColor     string `json:",omitempty"`
	EnableSign      bool   `json:",omitempty"`
	WebhookToken    string
	SignSecret      string   `json:",omitempty"`
	Keywords        []string `json:",omitempty"`
	IPWhitelist     []string `json:",omitempty"`
	RateLimitPerMin int
	Enabled         bool
	TotalSentCount  uint64    `json:",omitempty"`
	LastSentAt      time.Time `json:",omitzero"`
	CreatedAt       time.Time
}

func (r ownedGroupRobot) summary() domain.GroupRobotSummary {
	return domain.GroupRobotSummary{
		ID:          r.ID,
		GroupID:     r.GroupID,
		Name:        r.Name,
		Description: r.Description,
		AvatarIcon:  domain.NormalizeRobotIcon(r.AvatarIcon),
		AvatarColor: domain.NormalizeRobotColor(r.AvatarColor),
		Enabled:     r.Enabled,
		CreatedAt:   r.CreatedAt,
	}
}

// groupRobotDirectory is synced over P2P from the group owner to members for
// read-only inspection in the group drawer.
type groupRobotDirectory struct {
	GroupID  string                     `json:"group_id"`
	OwnerID  string                     `json:"owner_id"`
	Revision uint64                     `json:"revision"`
	Robots   []domain.GroupRobotSummary `json:"robots,omitempty"`
}

type robotIdempotentEntry struct {
	ClientMsgID string
	MsgID       string
	ConvID      string
	MsgType     string
	CreatedAt   time.Time
}

func generateRobotToken() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return "goimbot_" + hex.EncodeToString(b[:])
}

func generateRobotSecret() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return "SEC" + hex.EncodeToString(b[:])
}

func normalizeRobotDraft(draft *domain.GroupRobotDraft, existing *ownedGroupRobot) (ownedGroupRobot, error) {
	if draft == nil {
		return ownedGroupRobot{}, errors.New("缺少机器人配置")
	}
	var out ownedGroupRobot
	if existing != nil {
		out = *existing
		out.Keywords = slices.Clone(existing.Keywords)
		out.IPWhitelist = slices.Clone(existing.IPWhitelist)
	}

	name := strings.TrimSpace(draft.Name)
	if name == "" {
		return ownedGroupRobot{}, errors.New("请输入机器人名称")
	}
	if utf8.RuneCountInString(name) > robotMaxNameRunes {
		return ownedGroupRobot{}, fmt.Errorf("机器人名称不能超过 %d 个字符", robotMaxNameRunes)
	}
	out.Name = name
	out.Description = truncateRunes(strings.TrimSpace(draft.Description), robotMaxDescRunes)
	out.AvatarIcon = domain.NormalizeRobotIcon(draft.AvatarIcon)
	out.AvatarColor = domain.NormalizeRobotColor(draft.AvatarColor)
	out.EnableSign = draft.EnableSign

	var keywords []string
	seenKW := make(map[string]bool)
	for _, raw := range draft.Keywords {
		kw := truncateRunes(strings.TrimSpace(raw), robotMaxKeywordRunes)
		if kw == "" || seenKW[kw] {
			continue
		}
		seenKW[kw] = true
		keywords = append(keywords, kw)
		if len(keywords) >= domain.MaxRobotKeywords {
			break
		}
	}
	out.Keywords = keywords

	var ips []string
	seenIP := make(map[string]bool)
	for _, raw := range draft.IPWhitelist {
		rule := strings.TrimSpace(raw)
		if rule == "" || seenIP[rule] {
			continue
		}
		if err := validateRobotIPRule(rule); err != nil {
			return ownedGroupRobot{}, err
		}
		seenIP[rule] = true
		ips = append(ips, rule)
		if len(ips) >= domain.MaxRobotIPWhitelist {
			break
		}
	}
	out.IPWhitelist = ips

	rate := draft.RateLimitPerMin
	if rate <= 0 {
		if existing != nil && existing.RateLimitPerMin > 0 {
			rate = existing.RateLimitPerMin
		} else {
			rate = domain.DefaultRobotRateLimitPerMin
		}
	}
	out.RateLimitPerMin = min(max(rate, 1), domain.MaxRobotRateLimitPerMin)

	if draft.Enabled != nil {
		out.Enabled = *draft.Enabled
	} else if existing == nil {
		out.Enabled = true
	}

	if out.EnableSign && strings.TrimSpace(out.SignSecret) == "" {
		out.SignSecret = generateRobotSecret()
	}
	return out, nil
}

func requireOwnedGoIMGroup(s domain.State, groupID string) (domain.Group, error) {
	g := s.Group(groupID)
	if g.ID == "" || g.Dissolved || g.Left {
		return domain.Group{}, errors.New("群聊已不可用")
	}
	if g.Transport != domain.TransportGoIM {
		return domain.Group{}, errors.New("仅 GoIM 原生群聊支持群机器人")
	}
	if g.OwnerID != s.Self.ID {
		return domain.Group{}, errors.New("只有群主可以管理群机器人")
	}
	return g, nil
}

func buildOwnedRobotDirectoryLocked(p *persisted, groupID string) groupRobotDirectory {
	list := p.OwnedGroupRobots[groupID]
	rev := p.GroupRobotRevisions[groupID] + 1
	p.GroupRobotRevisions[groupID] = rev
	summaries := make([]domain.GroupRobotSummary, 0, len(list))
	for _, r := range list {
		summaries = append(summaries, r.summary())
	}
	return groupRobotDirectory{
		GroupID:  groupID,
		OwnerID:  p.State.Self.ID,
		Revision: rev,
		Robots:   summaries,
	}
}

func groupRobotDeliveriesLocked(p *persisted, groupID string, dir groupRobotDirectory) []pending {
	g := p.State.Group(groupID)
	if g.ID == "" || g.Dissolved || g.Left || g.OwnerID != p.State.Self.ID {
		return nil
	}
	var out []pending
	for _, memberID := range g.Members {
		if memberID == "" || memberID == p.State.Self.ID {
			continue
		}
		copyDir := dir
		copyDir.Robots = slices.Clone(dir.Robots)
		out = append(out, pending{
			PeerID: memberID,
			Envelope: envelope{
				Type:        "group_robots",
				GroupRobots: &copyDir,
			},
		})
	}
	return out
}

func (n *Node) createGroupRobot(groupID string, draft *domain.GroupRobotDraft) error {
	var validation error
	err := n.durable(func(p *persisted) []pending {
		g, err := requireOwnedGoIMGroup(p.State, groupID)
		if err != nil {
			validation = err
			return nil
		}
		if len(p.OwnedGroupRobots[g.ID]) >= domain.MaxRobotsPerGroup {
			validation = fmt.Errorf("每个群最多添加 %d 个机器人", domain.MaxRobotsPerGroup)
			return nil
		}
		record, err := normalizeRobotDraft(draft, nil)
		if err != nil {
			validation = err
			return nil
		}
		record.ID = newID()
		record.GroupID = g.ID
		record.WebhookToken = generateRobotToken()
		record.CreatedAt = time.Now()
		if p.OwnedGroupRobots == nil {
			p.OwnedGroupRobots = make(map[string][]ownedGroupRobot)
		}
		if p.GroupRobotRevisions == nil {
			p.GroupRobotRevisions = make(map[string]uint64)
		}
		p.OwnedGroupRobots[g.ID] = append([]ownedGroupRobot{record}, p.OwnedGroupRobots[g.ID]...)
		p.State.Error = ""
		p.State.Notice = "已创建群机器人「" + record.Name + "」"
		p.State.NoticeSeq++
		dir := buildOwnedRobotDirectoryLocked(p, g.ID)
		return groupRobotDeliveriesLocked(p, g.ID, dir)
	})
	if err != nil {
		return err
	}
	if validation != nil {
		return validation
	}
	n.syncRobotServer()
	return nil
}

func (n *Node) updateGroupRobot(groupID, robotID string, draft *domain.GroupRobotDraft) error {
	var validation error
	err := n.durable(func(p *persisted) []pending {
		g, err := requireOwnedGoIMGroup(p.State, groupID)
		if err != nil {
			validation = err
			return nil
		}
		list := p.OwnedGroupRobots[g.ID]
		idx := -1
		for i := range list {
			if list[i].ID == robotID {
				idx = i
				break
			}
		}
		if idx < 0 {
			validation = errors.New("群机器人不存在")
			return nil
		}
		// Allow partial enabled-only toggle when draft.Name is empty and Enabled != nil.
		if draft != nil && strings.TrimSpace(draft.Name) == "" && draft.Enabled != nil {
			list[idx].Enabled = *draft.Enabled
			p.OwnedGroupRobots[g.ID] = list
			p.State.Error = ""
			if list[idx].Enabled {
				p.State.Notice = "已启用群机器人「" + list[idx].Name + "」"
			} else {
				p.State.Notice = "已停用群机器人「" + list[idx].Name + "」"
			}
			p.State.NoticeSeq++
			dir := buildOwnedRobotDirectoryLocked(p, g.ID)
			return groupRobotDeliveriesLocked(p, g.ID, dir)
		}
		updated, err := normalizeRobotDraft(draft, &list[idx])
		if err != nil {
			validation = err
			return nil
		}
		list[idx] = updated
		p.OwnedGroupRobots[g.ID] = list
		p.State.Error = ""
		p.State.Notice = "已更新群机器人「" + updated.Name + "」"
		p.State.NoticeSeq++
		dir := buildOwnedRobotDirectoryLocked(p, g.ID)
		return groupRobotDeliveriesLocked(p, g.ID, dir)
	})
	if err != nil {
		return err
	}
	if validation != nil {
		return validation
	}
	n.syncRobotServer()
	return nil
}

func (n *Node) resetGroupRobotCredential(groupID, robotID string, resetToken, resetSecret bool) error {
	var validation error
	err := n.durable(func(p *persisted) []pending {
		g, err := requireOwnedGoIMGroup(p.State, groupID)
		if err != nil {
			validation = err
			return nil
		}
		list := p.OwnedGroupRobots[g.ID]
		idx := -1
		for i := range list {
			if list[i].ID == robotID {
				idx = i
				break
			}
		}
		if idx < 0 {
			validation = errors.New("群机器人不存在")
			return nil
		}
		if !resetToken && !resetSecret {
			resetToken = true
		}
		if resetToken {
			list[idx].WebhookToken = generateRobotToken()
		}
		if resetSecret {
			list[idx].SignSecret = generateRobotSecret()
		}
		p.OwnedGroupRobots[g.ID] = list
		p.State.Error = ""
		if resetToken && !resetSecret {
			p.State.Notice = "调用 ID 已重置，旧凭证立即失效"
		} else if resetSecret && !resetToken {
			p.State.Notice = "加签密钥已重置，请更新调用方配置"
		} else {
			p.State.Notice = "机器人凭证已重置"
		}
		p.State.NoticeSeq++
		return nil
	})
	if err != nil {
		return err
	}
	return validation
}

func (n *Node) deleteGroupRobot(groupID, robotID string) error {
	var validation error
	var removedID string
	err := n.durable(func(p *persisted) []pending {
		g, err := requireOwnedGoIMGroup(p.State, groupID)
		if err != nil {
			validation = err
			return nil
		}
		list := p.OwnedGroupRobots[g.ID]
		idx := -1
		for i := range list {
			if list[i].ID == robotID {
				idx = i
				break
			}
		}
		if idx < 0 {
			validation = errors.New("群机器人不存在")
			return nil
		}
		name := list[idx].Name
		removedID = list[idx].ID
		list = append(list[:idx], list[idx+1:]...)
		if len(list) == 0 {
			delete(p.OwnedGroupRobots, g.ID)
		} else {
			p.OwnedGroupRobots[g.ID] = list
		}
		delete(p.RobotIdempotency, removedID)
		p.State.Error = ""
		p.State.Notice = "已移除群机器人「" + name + "」"
		p.State.NoticeSeq++
		dir := buildOwnedRobotDirectoryLocked(p, g.ID)
		return groupRobotDeliveriesLocked(p, g.ID, dir)
	})
	if err != nil {
		return err
	}
	if validation != nil {
		return validation
	}
	if n.robotSecurity != nil && removedID != "" {
		n.robotSecurity.clearRobot(removedID)
	}
	n.syncRobotServer()
	return nil
}

func (n *Node) setRobotWebhookPort(port int) error {
	if port < 0 || port > 65535 {
		return errors.New("端口须在 1 到 65535 之间（留空或填 0 使用默认端口 47843）")
	}
	effective := (domain.RobotWebhookConfig{Port: port}).EffectivePort()
	if n.listener != nil {
		if _, p2pPortStr, err := net.SplitHostPort(n.listener.Addr().String()); err == nil {
			if p2pPort, err := strconv.Atoi(p2pPortStr); err == nil && p2pPort == effective {
				return fmt.Errorf("端口 %d 已用于 GoIM 通信", effective)
			}
		}
	}
	n.mu.Lock()
	mirrorPort := int(n.updateMirrorPort)
	webAddr := n.webAddress
	n.mu.Unlock()
	if mirrorPort > 0 && mirrorPort == effective {
		return fmt.Errorf("端口 %d 已用于局域网更新源服务", effective)
	}
	if webAddr != "" {
		if _, webPortStr, err := net.SplitHostPort(webAddr); err == nil {
			if webPort, err := strconv.Atoi(webPortStr); err == nil && webPort == effective {
				return fmt.Errorf("端口 %d 已用于局域网文件共享服务", effective)
			}
		}
	}
	if err := n.change(func(s *domain.State) {
		s.Settings.RobotWebhook.Port = port
		s.Error = ""
		s.Notice = fmt.Sprintf("群机器人接口端口已设为 %d", effective)
		s.NoticeSeq++
	}); err != nil {
		return err
	}
	n.syncRobotServer()
	return nil
}

func (n *Node) receiveGroupRobots(peer string, e envelope) error {
	if e.GroupRobots == nil {
		return errors.New("无效群机器人清单")
	}
	dir := *e.GroupRobots
	if dir.GroupID == "" || dir.OwnerID != peer || len(dir.Robots) > domain.MaxRobotsPerGroup {
		return errors.New("无效群机器人清单")
	}
	clean := make([]domain.GroupRobotSummary, 0, len(dir.Robots))
	for _, r := range dir.Robots {
		if r.ID == "" || strings.TrimSpace(r.Name) == "" {
			continue
		}
		clean = append(clean, domain.GroupRobotSummary{
			ID:          truncateRunes(strings.TrimSpace(r.ID), 64),
			GroupID:     dir.GroupID,
			Name:        truncateRunes(strings.TrimSpace(r.Name), robotMaxNameRunes),
			Description: truncateRunes(strings.TrimSpace(r.Description), robotMaxDescRunes),
			AvatarIcon:  domain.NormalizeRobotIcon(r.AvatarIcon),
			AvatarColor: domain.NormalizeRobotColor(r.AvatarColor),
			Enabled:     r.Enabled,
			CreatedAt:   r.CreatedAt,
		})
	}
	dir.Robots = clean
	return n.durable(func(p *persisted) []pending {
		g := p.State.Group(dir.GroupID)
		if g.ID == "" || g.Transport != domain.TransportGoIM || g.Dissolved || g.Left || g.OwnerID != peer || !contains(g.Members, p.State.Self.ID) {
			return nil
		}
		if p.GroupRobotSummaries == nil {
			p.GroupRobotSummaries = make(map[string]groupRobotDirectory)
		}
		prev := p.GroupRobotSummaries[dir.GroupID]
		if prev.OwnerID == peer && dir.Revision < prev.Revision {
			return nil
		}
		p.GroupRobotSummaries[dir.GroupID] = dir
		return nil
	})
}

func (n *Node) sendOwnedGroupRobotsToPeer(peerID string) {
	if peerID == "" {
		return
	}
	n.mu.Lock()
	if n.closing {
		n.mu.Unlock()
		return
	}
	var dirs []groupRobotDirectory
	for _, g := range n.data.State.Groups {
		if g.Transport != domain.TransportGoIM || g.Dissolved || g.Left || g.OwnerID != n.data.State.Self.ID {
			continue
		}
		if !contains(g.Members, peerID) {
			continue
		}
		list := n.data.OwnedGroupRobots[g.ID]
		if len(list) == 0 && n.data.GroupRobotRevisions[g.ID] == 0 {
			continue
		}
		summaries := make([]domain.GroupRobotSummary, 0, len(list))
		for _, r := range list {
			summaries = append(summaries, r.summary())
		}
		dirs = append(dirs, groupRobotDirectory{
			GroupID:  g.ID,
			OwnerID:  n.data.State.Self.ID,
			Revision: n.data.GroupRobotRevisions[g.ID],
			Robots:   summaries,
		})
	}
	n.mu.Unlock()
	for i := range dirs {
		copyDir := dirs[i]
		_ = n.send(peerID, envelope{Type: "group_robots", GroupRobots: &copyDir})
	}
}

// cleanupNonOwnedGroupRobotsLocked purges stale owned robot credentials and
// outdated summaries whenever a group dissolves, changes owner, or removes Self.
// Returns the purged owned robot IDs so callers can evict in-memory security entries.
func cleanupNonOwnedGroupRobotsLocked(p *persisted) []string {
	var purged []string
	for gid := range p.OwnedGroupRobots {
		g := p.State.Group(gid)
		if g.ID == "" || g.Dissolved || g.Left || g.OwnerID != p.State.Self.ID || !contains(g.Members, p.State.Self.ID) {
			for _, r := range p.OwnedGroupRobots[gid] {
				delete(p.RobotIdempotency, r.ID)
				purged = append(purged, r.ID)
			}
			delete(p.OwnedGroupRobots, gid)
		}
	}
	for gid, dir := range p.GroupRobotSummaries {
		g := p.State.Group(gid)
		if g.ID == "" || g.Dissolved || g.Left || g.OwnerID != dir.OwnerID || !contains(g.Members, p.State.Self.ID) {
			delete(p.GroupRobotSummaries, gid)
		}
	}
	return purged
}

func (n *Node) clearPurgedRobotsSecurity(ids []string) {
	if n.robotSecurity == nil {
		return
	}
	for _, id := range ids {
		n.robotSecurity.clearRobot(id)
	}
}

// attachGroupRobotsLocked populates snapshot-only State.GroupRobots and State.RobotServer.
// Caller holds n.mu.
func (n *Node) attachGroupRobotsLocked(s *domain.State) {
	effectivePort := s.Settings.RobotWebhook.EffectivePort()
	activePort := n.robotServerPort
	if activePort <= 0 {
		activePort = effectivePort
	}
	lanIP := n.localIP
	if lanIP == "" {
		lanIP = "127.0.0.1"
	}
	lanBase := "http://" + net.JoinHostPort(lanIP, strconv.Itoa(activePort))
	localBase := "http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(activePort))
	s.RobotServer = domain.RobotServerStatus{
		Running:      n.robotServer != nil,
		Port:         activePort,
		ListenAddr:   n.robotServerAddr,
		LANBaseURL:   lanBase,
		LocalBaseURL: localBase,
		Error:        n.robotServerErr,
	}

	var out []domain.GroupRobot
	for _, g := range s.Groups {
		if g.Transport != domain.TransportGoIM || g.Dissolved || g.Left || !contains(g.Members, s.Self.ID) {
			continue
		}
		if g.OwnerID == s.Self.ID {
			for _, r := range n.data.OwnedGroupRobots[g.ID] {
				path := "/api/v1/robot/send?access_token=" + r.WebhookToken
				item := domain.GroupRobot{
					ID:              r.ID,
					GroupID:         g.ID,
					Name:            r.Name,
					Description:     r.Description,
					AvatarIcon:      domain.NormalizeRobotIcon(r.AvatarIcon),
					AvatarColor:     domain.NormalizeRobotColor(r.AvatarColor),
					Enabled:         r.Enabled,
					CanManage:       true,
					EnableSign:      r.EnableSign,
					Keywords:        slices.Clone(r.Keywords),
					IPWhitelist:     slices.Clone(r.IPWhitelist),
					RateLimitPerMin: r.RateLimitPerMin,
					TotalSentCount:  r.TotalSentCount,
					LastSentAt:      r.LastSentAt.Round(0),
					CreatedAt:       r.CreatedAt.Round(0),
					WebhookToken:    r.WebhookToken,
					WebhookURL:      lanBase + path,
					LocalWebhookURL: localBase + path,
				}
				if r.EnableSign {
					item.SignSecret = r.SignSecret
				}
				out = append(out, item)
			}
		} else if dir, ok := n.data.GroupRobotSummaries[g.ID]; ok && dir.OwnerID == g.OwnerID {
			for _, r := range dir.Robots {
				out = append(out, domain.GroupRobot{
					ID:          r.ID,
					GroupID:     g.ID,
					Name:        r.Name,
					Description: r.Description,
					AvatarIcon:  domain.NormalizeRobotIcon(r.AvatarIcon),
					AvatarColor: domain.NormalizeRobotColor(r.AvatarColor),
					Enabled:     r.Enabled,
					CanManage:   false,
					CreatedAt:   r.CreatedAt.Round(0),
				})
			}
		}
	}
	s.GroupRobots = out
}
