package core

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"goim/internal/domain"
)

const maxRobotWebhookBodyBytes = 256 << 10 // 256 KiB

type robotHTTPResponse struct {
	Code      int         `json:"code"`
	Message   string      `json:"message"`
	Data      interface{} `json:"data,omitempty"`
	RequestID string      `json:"requestId"`
	Timestamp string      `json:"timestamp"`
}

type robotSendResponseData struct {
	MsgID      string `json:"msgId"`
	ConvID     string `json:"convId"`
	MsgType    string `json:"msgType"`
	RobotID    string `json:"robotId"`
	RobotName  string `json:"robotName"`
	CreatedAt  string `json:"createdAt"`
	Idempotent bool   `json:"idempotent,omitempty"`
}

func newRobotRequestID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "req_" + hex.EncodeToString(b[:])
}

func writeRobotJSON(w http.ResponseWriter, httpStatus, code int, message string, data interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(httpStatus)
	resp := robotHTTPResponse{
		Code:      code,
		Message:   message,
		Data:      data,
		RequestID: newRobotRequestID(),
		Timestamp: strconv.FormatInt(time.Now().UnixMilli(), 10),
	}
	_ = json.NewEncoder(w).Encode(resp)
}

func (n *Node) hasEnabledOwnedRobotLocked() bool {
	for gid, list := range n.data.OwnedGroupRobots {
		g := n.data.State.Group(gid)
		if g.ID == "" || g.Transport != domain.TransportGoIM || g.Dissolved || g.Left || g.OwnerID != n.data.State.Self.ID || !contains(g.Members, n.data.State.Self.ID) {
			continue
		}
		for _, r := range list {
			if r.Enabled {
				return true
			}
		}
	}
	return false
}

// syncRobotServer starts, rebinds, or stops the local group-robot Webhook HTTP
// server so it listens only while at least one owned group robot is enabled.
// Serialized by n.robotServerMu (always acquired outside n.mu) so concurrent
// callers can never orphan a live server tracked by n.wg.
func (n *Node) syncRobotServer() {
	n.robotServerMu.Lock()
	defer n.robotServerMu.Unlock()

	n.mu.Lock()
	if n.closing {
		n.mu.Unlock()
		return
	}
	need := n.hasEnabledOwnedRobotLocked()
	configuredPort := n.data.State.Settings.RobotWebhook.Port
	effectivePort := n.data.State.Settings.RobotWebhook.EffectivePort()
	useOverride := configuredPort == 0 && n.robotListenOverride != ""
	desiredAddr := net.JoinHostPort("0.0.0.0", strconv.Itoa(effectivePort))
	if useOverride {
		desiredAddr = n.robotListenOverride
	}

	if !need {
		prev := n.robotServer
		changed := prev != nil || n.robotServerErr != ""
		n.robotServer = nil
		n.robotServerAddr = ""
		n.robotServerPort = 0
		n.robotServerUsingOverride = false
		n.robotServerErr = ""
		if changed {
			n.data.State.Revision++
		}
		n.mu.Unlock()
		if prev != nil {
			_ = prev.Close()
		}
		if changed {
			n.signal()
		}
		return
	}

	// Already listening on the right address/mode?
	if n.robotServer != nil {
		if useOverride && n.robotServerUsingOverride && n.robotServerPort > 0 {
			n.mu.Unlock()
			return
		}
		if !useOverride && !n.robotServerUsingOverride && n.robotServerPort == effectivePort {
			n.mu.Unlock()
			return
		}
	}
	// Clear server fields under n.mu before closing prev so Snapshot never reports a closed server as running.
	prev := n.robotServer
	n.robotServer = nil
	n.robotServerAddr = ""
	n.robotServerPort = 0
	n.robotServerUsingOverride = false
	n.mu.Unlock()

	if prev != nil {
		_ = prev.Close()
	}

	listener, err := net.Listen("tcp", desiredAddr)
	if err != nil {
		n.mu.Lock()
		if n.closing {
			n.mu.Unlock()
			return
		}
		n.robotServerErr = fmt.Sprintf("无法监听群机器人端口 %d（可能已被其他程序占用）: %v", effectivePort, err)
		n.data.State.Revision++
		n.mu.Unlock()
		n.signal()
		return
	}

	actualAddr := listener.Addr().String()
	actualPort := effectivePort
	if tcpAddr, ok := listener.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 {
		actualPort = tcpAddr.Port
	}
	server := &http.Server{
		Addr:              actualAddr,
		Handler:           n.robotHTTPHandler(actualPort),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}

	n.mu.Lock()
	if n.closing || !n.hasEnabledOwnedRobotLocked() {
		n.mu.Unlock()
		_ = listener.Close()
		return
	}
	n.robotServer = server
	n.robotServerAddr = actualAddr
	n.robotServerPort = actualPort
	n.robotServerUsingOverride = useOverride
	n.robotServerErr = ""
	n.data.State.Revision++
	n.wg.Add(1)
	go func() {
		defer n.wg.Done()
		_ = server.Serve(listener)
	}()
	n.mu.Unlock()
	n.signal()
}

func (n *Node) stopRobotServer() {
	n.robotServerMu.Lock()
	defer n.robotServerMu.Unlock()

	n.mu.Lock()
	server := n.robotServer
	n.robotServer = nil
	n.robotServerAddr = ""
	n.robotServerPort = 0
	n.robotServerUsingOverride = false
	n.robotServerErr = ""
	n.mu.Unlock()
	if server != nil {
		_ = server.Close()
	}
}

type subnetCache struct {
	mu      sync.Mutex
	subnets []*net.IPNet
	expires time.Time
}

func (c *subnetCache) get() []*net.IPNet {
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if now.Before(c.expires) {
		return c.subnets
	}
	var next []*net.IPNet
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, a := range addrs {
			if network, ok := a.(*net.IPNet); ok {
				next = append(next, network)
			}
		}
	}
	c.subnets = next
	c.expires = now.Add(30 * time.Second)
	return c.subnets
}

func (n *Node) robotHTTPHandler(boundPort int) http.Handler {
	var subnets subnetCache
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		activeSubnets := subnets.get()
		if !isRobotAllowedLANPeer(r.RemoteAddr, activeSubnets) {
			writeRobotJSON(w, http.StatusForbidden, robotCodeForbidden, "仅允许本机或局域网地址调用群机器人接口", nil)
			return
		}
		// Mitigate browser CSRF and DNS rebinding against localhost/LAN webhooks.
		if strings.TrimSpace(r.Header.Get("Origin")) != "" {
			writeRobotJSON(w, http.StatusForbidden, robotCodeForbidden, "拒绝来自浏览器的跨域调用", nil)
			return
		}
		if !isRobotAllowedHostHeader(r.Host, boundPort, activeSubnets) {
			writeRobotJSON(w, http.StatusForbidden, robotCodeForbidden, "无效的 Host 请求头", nil)
			return
		}

		path := r.URL.Path
		if path == "/api/v1/robot/health" {
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				writeRobotJSON(w, http.StatusMethodNotAllowed, robotCodeBadRequest, "仅支持 GET 请求", nil)
				return
			}
			writeRobotJSON(w, http.StatusOK, robotCodeOK, "ok", map[string]string{"status": "ok"})
			return
		}
		if path == "/api/v1/robot/send" {
			if r.Method != http.MethodPost {
				writeRobotJSON(w, http.StatusMethodNotAllowed, robotCodeBadRequest, "仅支持 POST 请求", nil)
				return
			}
			token := strings.TrimSpace(r.URL.Query().Get("access_token"))
			n.handleRobotSendHTTP(w, r, token)
			return
		}
		if suffix, ok := strings.CutPrefix(path, "/api/v1/robot/send/"); ok && suffix != "" && !strings.Contains(suffix, "/") {
			if r.Method != http.MethodPost {
				writeRobotJSON(w, http.StatusMethodNotAllowed, robotCodeBadRequest, "仅支持 POST 请求", nil)
				return
			}
			n.handleRobotSendHTTP(w, r, strings.TrimSpace(suffix))
			return
		}
		writeRobotJSON(w, http.StatusNotFound, robotCodeNotFound, "接口不存在", nil)
	})
}

func (n *Node) lookupOwnedRobotByToken(token string) (ownedGroupRobot, domain.Group, string, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	selfID := n.data.State.Self.ID
	tokenBytes := []byte(token)
	var matched ownedGroupRobot
	var matchedGID string
	found := false
	for gid, list := range n.data.OwnedGroupRobots {
		for _, r := range list {
			if subtle.ConstantTimeCompare([]byte(r.WebhookToken), tokenBytes) == 1 && !found {
				matched = r
				matched.Keywords = slices.Clone(r.Keywords)
				matched.IPWhitelist = slices.Clone(r.IPWhitelist)
				matchedGID = gid
				found = true
			}
		}
	}
	if !found {
		return ownedGroupRobot{}, domain.Group{}, selfID, false
	}
	return matched, n.data.State.Group(matchedGID), selfID, true
}

func (n *Node) handleRobotSendHTTP(w http.ResponseWriter, r *http.Request, token string) {
	now := time.Now()
	if apiErr := n.robotSecurity.enforcePreAuthIPLimit(r.RemoteAddr, now); apiErr != nil {
		writeRobotJSON(w, apiErr.HTTPStatus, apiErr.Code, apiErr.Message, nil)
		return
	}
	if token == "" {
		writeRobotJSON(w, http.StatusOK, robotCodeBadRequest, "缺少 access_token 参数", nil)
		return
	}
	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if !strings.HasPrefix(ct, "application/json") {
		writeRobotJSON(w, http.StatusOK, robotCodeBadRequest, "Content-Type 必须为 application/json", nil)
		return
	}
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxRobotWebhookBodyBytes+1))
	if err != nil {
		writeRobotJSON(w, http.StatusOK, robotCodeBadRequest, "读取请求体失败", nil)
		return
	}
	if len(rawBody) == 0 {
		writeRobotJSON(w, http.StatusOK, robotCodeBadRequest, "请求体不能为空", nil)
		return
	}
	if len(rawBody) > maxRobotWebhookBodyBytes {
		writeRobotJSON(w, http.StatusOK, robotCodeBadRequest, "请求体超过大小限制（最大 256 KB）", nil)
		return
	}

	robot, group, selfID, found := n.lookupOwnedRobotByToken(token)
	if !found {
		writeRobotJSON(w, http.StatusNotFound, robotCodeNotFound, "无效的机器人调用 ID（access_token）", nil)
		return
	}
	if !robot.Enabled {
		writeRobotJSON(w, http.StatusForbidden, robotCodeForbidden, "该群机器人已被停用", nil)
		return
	}
	if group.ID == "" || group.Dissolved || group.Left || group.Transport != domain.TransportGoIM || group.OwnerID != selfID {
		writeRobotJSON(w, http.StatusForbidden, robotCodeForbidden, "群聊已解散或当前设备不再是群主", nil)
		return
	}

	if apiErr := verifyRobotIPWhitelist(r.RemoteAddr, robot.IPWhitelist); apiErr != nil {
		writeRobotJSON(w, apiErr.HTTPStatus, apiErr.Code, apiErr.Message, nil)
		return
	}
	if robot.EnableSign {
		q := r.URL.Query()
		nonce := firstNonEmpty(r.Header.Get("X-GoIM-Nonce"), r.Header.Get("X-Synergy-Nonce"), q.Get("nonce"))
		bodySHA := firstNonEmpty(r.Header.Get("X-GoIM-Body-SHA256"), r.Header.Get("X-Synergy-Body-SHA256"))
		if apiErr := n.robotSecurity.verifySignature(robot.ID, q.Get("timestamp"), q.Get("sign"), nonce, bodySHA, rawBody, robot.SignSecret, now); apiErr != nil {
			writeRobotJSON(w, apiErr.HTTPStatus, apiErr.Code, apiErr.Message, nil)
			return
		}
	}

	parsed, apiErr := parseRobotWebhookBody(rawBody)
	if apiErr != nil {
		writeRobotJSON(w, apiErr.HTTPStatus, apiErr.Code, apiErr.Message, nil)
		return
	}

	if apiErr := verifyRobotKeywords(parsed.SearchableText, robot.Keywords); apiErr != nil {
		writeRobotJSON(w, apiErr.HTTPStatus, apiErr.Code, apiErr.Message, nil)
		return
	}

	if apiErr := n.robotSecurity.enforceRateLimit(robot.ID, robot.RateLimitPerMin, now); apiErr != nil {
		writeRobotJSON(w, apiErr.HTTPStatus, apiErr.Code, apiErr.Message, nil)
		return
	}

	data, dispatchErr := n.dispatchRobotWebhookMessage(robot.GroupID, robot.ID, token, parsed, now)
	if dispatchErr != nil {
		writeRobotJSON(w, dispatchErr.HTTPStatus, dispatchErr.Code, dispatchErr.Message, nil)
		return
	}
	writeRobotJSON(w, http.StatusOK, robotCodeOK, "ok", data)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (n *Node) lookupRobotIdempotent(robotID, robotName, clientMsgID string) (robotSendResponseData, bool) {
	if clientMsgID == "" {
		return robotSendResponseData{}, false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, entry := range n.data.RobotIdempotency[robotID] {
		if entry.ClientMsgID == clientMsgID {
			return robotSendResponseData{
				MsgID:      entry.MsgID,
				ConvID:     entry.ConvID,
				MsgType:    entry.MsgType,
				RobotID:    robotID,
				RobotName:  robotName,
				CreatedAt:  entry.CreatedAt.Format(time.RFC3339Nano),
				Idempotent: true,
			}, true
		}
	}
	return robotSendResponseData{}, false
}

func (n *Node) dispatchRobotWebhookMessage(groupID, robotID, token string, parsed parsedRobotWebhookMsg, now time.Time) (robotSendResponseData, *robotAPIError) {
	// Fast-path idempotency check avoids an unnecessary full bbolt write and UI wake.
	if parsed.ClientMsgID != "" {
		if robot, _, _, found := n.lookupOwnedRobotByToken(token); found && robot.ID == robotID {
			if hit, ok := n.lookupRobotIdempotent(robotID, robot.Name, parsed.ClientMsgID); ok {
				return hit, nil
			}
		}
	}

	var resp robotSendResponseData
	var apiErr *robotAPIError

	err := n.durable(func(p *persisted) []pending {
		s := &p.State
		g := s.Group(groupID)
		if g.ID == "" || g.Dissolved || g.Left || g.Transport != domain.TransportGoIM || g.OwnerID != s.Self.ID {
			apiErr = newRobotForbidden("群聊已解散或当前设备不再是群主")
			return nil
		}
		list := p.OwnedGroupRobots[groupID]
		rIdx := -1
		for i := range list {
			if list[i].ID == robotID && subtle.ConstantTimeCompare([]byte(list[i].WebhookToken), []byte(token)) == 1 {
				rIdx = i
				break
			}
		}
		if rIdx < 0 {
			apiErr = newRobotNotFound("无效的机器人调用 ID（access_token）")
			return nil
		}
		if !list[rIdx].Enabled {
			apiErr = newRobotForbidden("该群机器人已被停用")
			return nil
		}
		robot := &list[rIdx]

		// Double-check idempotency atomically inside durable mutation.
		if parsed.ClientMsgID != "" {
			for _, entry := range p.RobotIdempotency[robot.ID] {
				if entry.ClientMsgID == parsed.ClientMsgID {
					resp = robotSendResponseData{
						MsgID:      entry.MsgID,
						ConvID:     entry.ConvID,
						MsgType:    entry.MsgType,
						RobotID:    robot.ID,
						RobotName:  robot.Name,
						CreatedAt:  entry.CreatedAt.Format(time.RFC3339Nano),
						Idempotent: true,
					}
					return nil
				}
			}
		}

		ensureGroup(s, g)
		convID := "group:" + g.ID
		mentionAll, mentionPeerIDs, mentionLabels := resolveRobotMentions(*s, g, parsed.At)
		robotMsg := &domain.RobotMessage{
			RobotID:        robot.ID,
			RobotName:      robot.Name,
			AvatarIcon:     domain.NormalizeRobotIcon(robot.AvatarIcon),
			AvatarColor:    domain.NormalizeRobotColor(robot.AvatarColor),
			MentionAll:     mentionAll,
			MentionPeerIDs: mentionPeerIDs,
			MentionLabels:  mentionLabels,
			Markdown:       parsed.Markdown,
			Card:           parsed.Card,
			Link:           parsed.Link,
		}

		targets := without(g.Members, s.Self.ID)
		status := "pending"
		if len(targets) == 0 {
			status = "sent"
		}
		msg := domain.Message{
			ID:             newID(),
			ConversationID: convID,
			SenderID:       s.Self.ID,
			Kind:           parsed.Kind,
			Text:           parsed.ContentText,
			Robot:          robotMsg,
			CreatedAt:      now,
			Status:         status,
		}
		for _, v := range s.GroupNicknames {
			if v.GroupID == g.ID && v.PeerID == s.Self.ID {
				msg.Nickname = v.Name
				break
			}
		}

		addMessageState(s, msg)
		p.MessageTargets[msg.ID] = targets
		robot.TotalSentCount++
		robot.LastSentAt = now
		p.OwnedGroupRobots[groupID] = list

		if parsed.ClientMsgID != "" {
			if p.RobotIdempotency == nil {
				p.RobotIdempotency = make(map[string][]robotIdempotentEntry)
			}
			hist := append(p.RobotIdempotency[robot.ID], robotIdempotentEntry{
				ClientMsgID: parsed.ClientMsgID,
				MsgID:       msg.ID,
				ConvID:      convID,
				MsgType:     parsed.MsgTypeUpper,
				CreatedAt:   now,
			})
			if len(hist) > maxRobotIdempotentHistory {
				hist = append([]robotIdempotentEntry(nil), hist[len(hist)-maxRobotIdempotentHistory:]...)
			}
			p.RobotIdempotency[robot.ID] = hist
		}

		resp = robotSendResponseData{
			MsgID:     msg.ID,
			ConvID:    convID,
			MsgType:   parsed.MsgTypeUpper,
			RobotID:   robot.ID,
			RobotName: robot.Name,
			CreatedAt: now.Format(time.RFC3339Nano),
		}

		deliveries := make([]pending, 0, len(targets))
		for _, id := range targets {
			deliveries = append(deliveries, pending{
				PeerID:   id,
				Envelope: envelope{Type: "message", Message: msg},
			})
		}
		return deliveries
	})
	if apiErr != nil {
		return robotSendResponseData{}, apiErr
	}
	if err != nil {
		return robotSendResponseData{}, &robotAPIError{
			HTTPStatus: http.StatusInternalServerError,
			Code:       robotCodeInternal,
			Message:    "消息保存或分发失败: " + err.Error(),
		}
	}
	return resp, nil
}
