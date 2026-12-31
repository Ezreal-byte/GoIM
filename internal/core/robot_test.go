package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"goim/internal/domain"
)

func testRobotNode(t *testing.T, name string) *Node {
	t.Helper()
	n, err := New(Options{
		DataDir:              t.TempDir(),
		Listen:               "127.0.0.1:0",
		RobotListen:          "127.0.0.1:0",
		Name:                 name,
		DisableDiscovery:     true,
		DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = n.Close() })
	return n
}

func setupThreePeerRobotGroup(t *testing.T) (owner, member1, member2 *Node, groupID string) {
	t.Helper()
	owner = testRobotNode(t, "群主甲")
	member1 = testRobotNode(t, "成员乙")
	member2 = testRobotNode(t, "成员丙")
	connectNodes(t, owner, member1)
	connectNodes(t, owner, member2)
	connectNodes(t, member1, member2)

	if err := member1.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_accept_group_invites", Bool: true}); err != nil {
		t.Fatal(err)
	}
	if err := member2.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_accept_group_invites", Bool: true}); err != nil {
		t.Fatal(err)
	}
	if err := owner.execute(domain.Command{
		Kind: domain.CreateGroup,
		Name: "研发通知群",
		IDs:  []string{member1.Snapshot().Self.ID, member2.Snapshot().Self.ID},
	}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "all members join group", func() bool {
		for _, g := range owner.Snapshot().Groups {
			if g.Name == "研发通知群" && contains(g.Members, member1.Snapshot().Self.ID) && contains(g.Members, member2.Snapshot().Self.ID) {
				groupID = g.ID
				g1 := member1.Snapshot().Group(g.ID)
				g2 := member2.Snapshot().Group(g.ID)
				return contains(g1.Members, member1.Snapshot().Self.ID) && contains(g2.Members, member2.Snapshot().Self.ID)
			}
		}
		return false
	})
	return owner, member1, member2, groupID
}

func postRobotJSON(t *testing.T, endpoint string, body interface{}, headers map[string]string) (int, map[string]interface{}) {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var parsed map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		t.Fatalf("decode response failed: %v", err)
	}
	return resp.StatusCode, parsed
}

func signedRobotURL(baseURL, token, secret string, now time.Time) string {
	ts := fmt.Sprintf("%d", now.UnixMilli())
	sign := url.QueryEscape(ComputeRobotHMACBase64(now.UnixMilli(), secret))
	return fmt.Sprintf("%s/api/v1/robot/send?access_token=%s&timestamp=%s&sign=%s", baseURL, token, ts, sign)
}

func TestRobotSecurityValidationAndRateLimit(t *testing.T) {
	sec := newRobotSecurityState()
	now := time.Now()
	secret := "SECtestsecret123456"

	// Valid v1 signature
	tsStr := fmt.Sprintf("%d", now.UnixMilli())
	sig := ComputeRobotHMACBase64(now.UnixMilli(), secret)
	if err := sec.verifySignature("r1", tsStr, sig, "", "", []byte(`{}`), secret, now); err != nil {
		t.Fatalf("expected valid v1 signature, got %v", err)
	}

	// Expired timestamp (>5m)
	oldTs := fmt.Sprintf("%d", now.Add(-10*time.Minute).UnixMilli())
	oldSig := ComputeRobotHMACBase64(now.Add(-10*time.Minute).UnixMilli(), secret)
	if err := sec.verifySignature("r1", oldTs, oldSig, "", "", []byte(`{}`), secret, now); err == nil || err.Code != robotCodeUnauthorized {
		t.Fatalf("expected expired timestamp error, got %v", err)
	}

	// Wrong signature
	if err := sec.verifySignature("r1", tsStr, "bad-sign", "", "", []byte(`{}`), secret, now); err == nil || err.Code != robotCodeUnauthorized {
		t.Fatalf("expected invalid signature error, got %v", err)
	}

	// Valid v2 signature with nonce + body hash, and nonce replay rejection
	body := []byte(`{"msgtype":"text","text":{"content":"hi"}}`)
	bodyHash := robotSHA256Hex(body)
	nonce := "nonce-12345678"
	sigV2 := ComputeRobotHMACV2Base64(now.UnixMilli(), nonce, bodyHash, secret)

	// Invalid signature MUST NOT pre-claim the nonce (H1 regression check).
	if err := sec.verifySignature("r1", tsStr, "forged-sig", nonce, bodyHash, body, secret, now); err == nil || err.Code != robotCodeUnauthorized {
		t.Fatalf("expected invalid signature rejection, got %v", err)
	}
	// Body-SHA256 header with v1 signature must not downgrade (L2 regression check).
	if err := sec.verifySignature("r1", tsStr, sig, nonce, bodyHash, body, secret, now); err == nil || err.Code != robotCodeUnauthorized {
		t.Fatalf("expected v1 downgrade rejection when body hash present, got %v", err)
	}
	// Legitimate v2 call with the same nonce MUST still succeed.
	if err := sec.verifySignature("r1", tsStr, sigV2, nonce, bodyHash, body, secret, now); err != nil {
		t.Fatalf("expected valid v2 signature after forged attempt, got %v", err)
	}
	// Replay of the now-claimed nonce MUST fail.
	if err := sec.verifySignature("r1", tsStr, sigV2, nonce, bodyHash, body, secret, now); err == nil || err.Code != robotCodeUnauthorized {
		t.Fatalf("expected nonce replay rejection, got %v", err)
	}

	// IP / CIDR whitelist
	if err := verifyRobotIPWhitelist("192.168.31.42:51234", []string{"192.168.31.0/24"}); err != nil {
		t.Fatalf("expected CIDR match, got %v", err)
	}
	if err := verifyRobotIPWhitelist("10.0.0.5:51234", []string{"192.168.31.0/24"}); err == nil || err.Code != robotCodeForbidden {
		t.Fatalf("expected IP rejection, got %v", err)
	}

	// Keyword check
	if err := verifyRobotKeywords("生产环境告警触发", []string{"告警", "发布"}); err != nil {
		t.Fatalf("expected keyword match, got %v", err)
	}
	if err := verifyRobotKeywords("普通消息", []string{"告警", "发布"}); err == nil || err.Code != robotCodeForbidden {
		t.Fatalf("expected keyword rejection, got %v", err)
	}

	// Rate limit
	if err := sec.enforceRateLimit("r-rate", 2, now); err != nil {
		t.Fatal(err)
	}
	if err := sec.enforceRateLimit("r-rate", 2, now); err != nil {
		t.Fatal(err)
	}
	if err := sec.enforceRateLimit("r-rate", 2, now); err == nil || err.Code != robotCodeRateLimited {
		t.Fatalf("expected 42901 rate limit, got %v", err)
	}
}

func TestRobotEndToEndAllFormatsSyncDraftRecallAndFallback(t *testing.T) {
	owner, member1, member2, groupID := setupThreePeerRobotGroup(t)

	// Non-owner cannot create robots.
	if err := member1.execute(domain.Command{
		Kind:       domain.CreateGroupRobot,
		GroupID:    groupID,
		RobotDraft: &domain.GroupRobotDraft{Name: "越权机器人", EnableSign: true},
	}); err == nil {
		t.Fatal("non-owner should not be allowed to create group robot")
	}

	// Owner creates a robot with HMAC + keyword + IP whitelist.
	if err := owner.execute(domain.Command{
		Kind:    domain.CreateGroupRobot,
		GroupID: groupID,
		RobotDraft: &domain.GroupRobotDraft{
			Name:            "发布助手",
			Description:     "CI/CD 与监控告警通知",
			AvatarIcon:      "rocket",
			AvatarColor:     "#0f766e",
			EnableSign:      true,
			Keywords:        []string{"发布", "告警", "报告", "测试"},
			IPWhitelist:     []string{"127.0.0.1/32"},
			RateLimitPerMin: 20,
		},
	}); err != nil {
		t.Fatal(err)
	}

	ownerSnap := owner.Snapshot()
	if !ownerSnap.RobotServer.Running || ownerSnap.RobotServer.Port <= 0 {
		t.Fatalf("expected robot server running, got %+v", ownerSnap.RobotServer)
	}
	robots := ownerSnap.RobotsForGroup(groupID)
	if len(robots) != 1 || !robots[0].CanManage || robots[0].WebhookToken == "" || robots[0].SignSecret == "" {
		t.Fatalf("unexpected owner robots: %+v", robots)
	}
	bot := robots[0]

	// Member receives sanitized read-only robot summary without secrets.
	eventually(t, "member receives sanitized group robot list", func() bool {
		list := member1.Snapshot().RobotsForGroup(groupID)
		return len(list) == 1 && list[0].Name == "发布助手"
	})
	m1Bot := member1.Snapshot().RobotsForGroup(groupID)[0]
	if m1Bot.CanManage || m1Bot.WebhookToken != "" || m1Bot.SignSecret != "" {
		t.Fatalf("member received sensitive robot fields: %+v", m1Bot)
	}

	// Owner saves an unsent draft in the group conversation; webhook pushes must NOT clear it.
	convID := "group:" + groupID
	if err := owner.execute(domain.Command{Kind: domain.SaveDraft, ConversationID: convID, Text: "正在编辑的群公告草稿"}); err != nil {
		t.Fatal(err)
	}

	// Simulate member2 being an older GoIM client (RobotSupported = false).
	owner.mu.Lock()
	if idx := peerIndex(&owner.data.State, member2.Snapshot().Self.ID); idx >= 0 {
		owner.data.State.Peers[idx].RobotSupported = false
	}
	owner.mu.Unlock()

	baseURL := ownerSnap.RobotServer.LocalBaseURL

	// 1. Unknown token -> 404 / 40401
	status, res := postRobotJSON(t, baseURL+"/api/v1/robot/send?access_token=goimbot_missing", map[string]interface{}{
		"msgtype": "text",
		"text":    map[string]string{"content": "测试"},
	}, nil)
	if status != http.StatusNotFound || int(res["code"].(float64)) != robotCodeNotFound {
		t.Fatalf("unknown token response = %d %+v", status, res)
	}

	// 2. Missing signature -> 401 / 40100
	status, res = postRobotJSON(t, baseURL+"/api/v1/robot/send/"+bot.WebhookToken, map[string]interface{}{
		"msgtype": "text",
		"text":    map[string]string{"content": "测试"},
	}, nil)
	if status != http.StatusUnauthorized || int(res["code"].(float64)) != robotCodeUnauthorized {
		t.Fatalf("missing sign response = %d %+v", status, res)
	}

	// 3. Invalid URL scheme -> 200 / 40001
	status, res = postRobotJSON(t, signedRobotURL(baseURL, bot.WebhookToken, bot.SignSecret, time.Now()), map[string]interface{}{
		"msgtype": "link",
		"link": map[string]string{
			"title":      "测试链接",
			"text":       "非法协议",
			"messageUrl": "javascript:alert(1)",
		},
	}, nil)
	if status != http.StatusOK || int(res["code"].(float64)) != robotCodeBadRequest {
		t.Fatalf("bad url response = %d %+v", status, res)
	}

	// 4. Send TEXT with idempotency key and @member1 (via path token + query sign).
	now := time.Now()
	pathURL := fmt.Sprintf("%s/api/v1/robot/send/%s?timestamp=%d&sign=%s",
		baseURL, bot.WebhookToken, now.UnixMilli(), url.QueryEscape(ComputeRobotHMACBase64(now.UnixMilli(), bot.SignSecret)))
	textBody := map[string]interface{}{
		"msgtype":     "text",
		"clientMsgId": "idem-001",
		"text":        map[string]string{"content": "【告警】数据库连接池使用率 92%"},
		"at":          map[string]interface{}{"isAtAll": false, "atUsernames": []string{"成员乙"}},
	}
	status, res = postRobotJSON(t, pathURL, textBody, nil)
	if status != http.StatusOK || int(res["code"].(float64)) != robotCodeOK {
		t.Fatalf("text send failed = %d %+v", status, res)
	}
	firstMsgID := res["data"].(map[string]interface{})["msgId"].(string)

	// Replay same clientMsgId -> idempotent: true & same msgId
	status, res = postRobotJSON(t, signedRobotURL(baseURL, bot.WebhookToken, bot.SignSecret, time.Now()), textBody, nil)
	if status != http.StatusOK || int(res["code"].(float64)) != robotCodeOK {
		t.Fatalf("idempotent replay failed = %d %+v", status, res)
	}
	replayData := res["data"].(map[string]interface{})
	if replayData["idempotent"] != true || replayData["msgId"].(string) != firstMsgID {
		t.Fatalf("expected idempotent replay of %s, got %+v", firstMsgID, replayData)
	}

	// 5. Send MARKDOWN
	status, res = postRobotJSON(t, signedRobotURL(baseURL, bot.WebhookToken, bot.SignSecret, time.Now()), map[string]interface{}{
		"msgtype": "markdown",
		"markdown": map[string]string{
			"title": "告警汇总",
			"text":  "### 告警详情\n- 服务：`order-api`\n- 状态：**异常**",
		},
		"at": map[string]interface{}{"isAtAll": true},
	}, nil)
	if status != http.StatusOK || int(res["code"].(float64)) != robotCodeOK {
		t.Fatalf("markdown send failed = %d %+v", status, res)
	}

	// 6. Send ACTION CARD with fields & buttons
	status, res = postRobotJSON(t, signedRobotURL(baseURL, bot.WebhookToken, bot.SignSecret, time.Now()), map[string]interface{}{
		"msgtype": "actionCard",
		"actionCard": map[string]interface{}{
			"title":          "v0.4.0 生产发布完成",
			"text":           "冒烟测试全部通过，P99 **21ms**。",
			"headerTheme":    "success",
			"btnOrientation": "1",
			"fields": []map[string]string{
				{"label": "环境", "value": "生产集群"},
				{"label": "耗时", "value": "36 秒"},
			},
			"btns": []map[string]string{
				{"title": "查看日志", "actionURL": "https://ci.local/job/1", "style": "primary"},
				{"title": "回滚", "actionURL": "https://ci.local/rollback/1", "style": "danger"},
			},
		},
	}, nil)
	if status != http.StatusOK || int(res["code"].(float64)) != robotCodeOK {
		t.Fatalf("card send failed = %d %+v", status, res)
	}

	// 7. Send LINK
	status, res = postRobotJSON(t, signedRobotURL(baseURL, bot.WebhookToken, bot.SignSecret, time.Now()), map[string]interface{}{
		"msgtype": "link",
		"link": map[string]string{
			"title":      "Q4 压测报告",
			"text":       "点击查看完整性能指标。",
			"messageUrl": "https://docs.local/q4",
			"picUrl":     "https://docs.local/thumb.png",
		},
	}, nil)
	if status != http.StatusOK || int(res["code"].(float64)) != robotCodeOK {
		t.Fatalf("link send failed = %d %+v", status, res)
	}

	// Owner draft must still be intact!
	if got := owner.Snapshot().Conversation(convID).Draft; got != "正在编辑的群公告草稿" {
		t.Fatalf("owner draft was cleared by webhook push: %q", got)
	}

	// Member1 (RobotSupported = true) receives all 4 rich messages under owner's SenderID.
	eventually(t, "member1 receives all 4 rich robot messages", func() bool {
		return len(member1.Snapshot().ChatMessages(convID)) == 4
	})
	m1Msgs := member1.Snapshot().ChatMessages(convID)
	if m1Msgs[0].SenderID != owner.Snapshot().Self.ID || !m1Msgs[0].IsRobot() || !m1Msgs[0].MentionsPeer(member1.Snapshot().Self.ID) {
		t.Fatalf("unexpected member1 text robot message: %+v", m1Msgs[0])
	}
	if m1Msgs[1].Kind != domain.MessageKindRobotMarkdown || m1Msgs[1].Robot.Markdown == nil || !m1Msgs[1].Robot.MentionAll {
		t.Fatalf("unexpected member1 markdown message: %+v", m1Msgs[1])
	}
	if m1Msgs[2].Kind != domain.MessageKindRobotCard || m1Msgs[2].Robot.Card == nil || len(m1Msgs[2].Robot.Card.Fields) != 2 || len(m1Msgs[2].Robot.Card.Buttons) != 2 {
		t.Fatalf("unexpected member1 card message: %+v", m1Msgs[2])
	}
	if m1Msgs[3].Kind != domain.MessageKindRobotLink || m1Msgs[3].Robot.Link == nil || m1Msgs[3].Robot.Link.MessageURL != "https://docs.local/q4" {
		t.Fatalf("unexpected member1 link message: %+v", m1Msgs[3])
	}

	// Member2 (simulated legacy GoIM with RobotSupported = false) receives 4 plain text fallback messages!
	eventually(t, "legacy member2 receives 4 plain text fallback messages", func() bool {
		return len(member2.Snapshot().ChatMessages(convID)) == 4
	})
	m2Msgs := member2.Snapshot().ChatMessages(convID)
	for i, msg := range m2Msgs {
		if msg.Kind != "text" || msg.Robot != nil {
			t.Fatalf("legacy peer msg[%d] should downgrade to plain text, got kind=%q robot=%+v", i, msg.Kind, msg.Robot)
		}
		if !strings.Contains(msg.Text, "【此消息由机器人「发布助手」发出】") {
			t.Fatalf("legacy peer msg[%d] missing robot notice prefix: %q", i, msg.Text)
		}
	}

	// Owner can recall a robot message like any other owner-sent message.
	if err := owner.execute(domain.Command{Kind: domain.RecallMessage, ConversationID: convID, MessageID: firstMsgID}); err != nil {
		t.Fatalf("owner recall of robot message failed: %v", err)
	}
	eventually(t, "member1 observes recalled robot message", func() bool {
		for _, m := range member1.Snapshot().ChatMessages(convID) {
			if m.ID == firstMsgID && m.Recalled {
				return true
			}
		}
		return false
	})

	// Non-owner forging a robot message must be rejected by receiveMessage.
	forgedErr := member1.receiveMessage(member2.Snapshot().Self.ID, envelope{
		Type: "message",
		Message: domain.Message{
			ID:             newID(),
			ConversationID: convID,
			SenderID:       member2.Snapshot().Self.ID,
			Kind:           domain.MessageKindRobotCard,
			Text:           "伪造卡片",
			Robot: &domain.RobotMessage{
				RobotName: "假机器人",
				Card:      &domain.RobotCardPayload{Title: "伪造", Text: "恶意内容"},
			},
		},
	})
	if forgedErr == nil {
		t.Fatal("expected forged robot message from non-owner to be rejected")
	}

	// Port rebind via SetRobotWebhookPort.
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	customPort := probe.Addr().(*net.TCPAddr).Port
	_ = probe.Close()
	if err := owner.execute(domain.Command{Kind: domain.SetRobotWebhookPort, RobotPort: customPort}); err != nil {
		t.Fatal(err)
	}
	reboundSnap := owner.Snapshot()
	if !reboundSnap.RobotServer.Running || reboundSnap.RobotServer.Port != customPort {
		t.Fatalf("expected robot server on port %d, got %+v", customPort, reboundSnap.RobotServer)
	}
	respHealth, err := (&http.Client{Timeout: 3 * time.Second}).Get(fmt.Sprintf("http://127.0.0.1:%d/api/v1/robot/health", customPort))
	if err != nil || respHealth.StatusCode != http.StatusOK {
		t.Fatalf("health check on custom port %d failed: %v", customPort, err)
	}
	_ = respHealth.Body.Close()

	// Disable robot -> HTTP listener stops automatically.
	disabled := false
	if err := owner.execute(domain.Command{
		Kind:       domain.UpdateGroupRobot,
		GroupID:    groupID,
		RobotID:    bot.ID,
		RobotDraft: &domain.GroupRobotDraft{Enabled: &disabled},
	}); err != nil {
		t.Fatal(err)
	}
	if owner.Snapshot().RobotServer.Running {
		t.Fatal("expected robot server to stop when no enabled robots remain")
	}

	// Re-enable, then dissolve group -> credentials purged & listener stopped.
	enabled := true
	if err := owner.execute(domain.Command{
		Kind:       domain.UpdateGroupRobot,
		GroupID:    groupID,
		RobotID:    bot.ID,
		RobotDraft: &domain.GroupRobotDraft{Enabled: &enabled},
	}); err != nil {
		t.Fatal(err)
	}
	if !owner.Snapshot().RobotServer.Running {
		t.Fatal("expected robot server running after re-enable")
	}
	if err := owner.execute(domain.Command{Kind: domain.DissolveGroup, GroupID: groupID}); err != nil {
		t.Fatal(err)
	}
	if owner.Snapshot().RobotServer.Running {
		t.Fatal("expected robot server stopped after group dissolved")
	}
}

func TestRobotInvalidatedAfterOwnershipTransfer(t *testing.T) {
	owner, member1, _, groupID := setupThreePeerRobotGroup(t)
	if err := owner.execute(domain.Command{
		Kind:       domain.CreateGroupRobot,
		GroupID:    groupID,
		RobotDraft: &domain.GroupRobotDraft{Name: "旧群主机器人", EnableSign: false},
	}); err != nil {
		t.Fatal(err)
	}
	if !owner.Snapshot().RobotServer.Running {
		t.Fatal("expected robot server running before transfer")
	}

	// Transfer group ownership from owner -> member1
	if err := owner.execute(domain.Command{Kind: domain.TransferOwner, GroupID: groupID, PeerID: member1.Snapshot().Self.ID}); err != nil {
		t.Fatal(err)
	}
	var invID string
	eventually(t, "member1 receives ownership offer", func() bool {
		for _, v := range member1.Snapshot().Invitations {
			if v.GroupID == groupID && v.Kind == "ownership" && v.Status == "pending" {
				invID = v.ID
				return true
			}
		}
		return false
	})
	if err := member1.execute(domain.Command{Kind: domain.AcceptInvite, InvitationID: invID}); err != nil {
		t.Fatal(err)
	}
	eventually(t, "ownership transfer completes on both nodes", func() bool {
		return owner.Snapshot().Group(groupID).OwnerID == member1.Snapshot().Self.ID &&
			member1.Snapshot().Group(groupID).OwnerID == member1.Snapshot().Self.ID
	})
	if owner.Snapshot().RobotServer.Running {
		t.Fatal("expected old owner robot HTTP server stopped after ownership transfer")
	}
	if len(owner.Snapshot().RobotsForGroup(groupID)) != 0 {
		t.Fatalf("expected old owner robots purged after transfer, got %+v", owner.Snapshot().RobotsForGroup(groupID))
	}
}

func TestRobotHardeningHostOriginContentTypeLegacyOutboxAndRestart(t *testing.T) {
	dir := t.TempDir()
	owner, err := New(Options{
		DataDir:              dir,
		Listen:               "127.0.0.1:0",
		RobotListen:          "127.0.0.1:0",
		Name:                 "群主重启测试",
		DisableDiscovery:     true,
		DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	member1 := testRobotNode(t, "旧版成员")
	member2 := testRobotNode(t, "新版成员")
	connectNodes(t, owner, member1)
	connectNodes(t, owner, member2)
	_ = member1.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_accept_group_invites", Bool: true})
	_ = member2.execute(domain.Command{Kind: domain.SetSetting, Setting: "auto_accept_group_invites", Bool: true})
	if err := owner.execute(domain.Command{
		Kind: domain.CreateGroup,
		Name: "持久化加固群",
		IDs:  []string{member1.Snapshot().Self.ID, member2.Snapshot().Self.ID},
	}); err != nil {
		t.Fatal(err)
	}
	var groupID string
	eventually(t, "group formed", func() bool {
		for _, g := range owner.Snapshot().Groups {
			if g.Name == "持久化加固群" && contains(g.Members, member1.Snapshot().Self.ID) && contains(g.Members, member2.Snapshot().Self.ID) {
				groupID = g.ID
				return true
			}
		}
		return false
	})

	// Mark member1 as legacy GoIM (RobotSupported = false) BEFORE creating robot (H5 regression check).
	owner.mu.Lock()
	if idx := peerIndex(&owner.data.State, member1.Snapshot().Self.ID); idx >= 0 {
		owner.data.State.Peers[idx].RobotSupported = false
	}
	owner.mu.Unlock()

	if err := owner.execute(domain.Command{
		Kind:    domain.CreateGroupRobot,
		GroupID: groupID,
		RobotDraft: &domain.GroupRobotDraft{
			Name:       "持久化机器人",
			EnableSign: false,
		},
	}); err != nil {
		t.Fatal(err)
	}

	// Outbox for legacy member1 must drain without leaving poisoned group_robots entries.
	eventually(t, "legacy peer group_robots outbox drained cleanly", func() bool {
		owner.mu.Lock()
		defer owner.mu.Unlock()
		for _, p := range owner.data.Outbox {
			if p.PeerID == member1.Snapshot().Self.ID && p.Envelope.Type == "group_robots" {
				return false
			}
		}
		return true
	})

	snap := owner.Snapshot()
	bot := snap.RobotsForGroup(groupID)[0]
	endpoint := snap.RobotServer.LocalBaseURL + "/api/v1/robot/send?access_token=" + bot.WebhookToken

	// H2: Browser Origin header rejected (CSRF)
	status, res := postRobotJSON(t, endpoint, map[string]interface{}{"msgtype": "text", "text": map[string]string{"content": "hi"}}, map[string]string{"Origin": "https://evil.example"})
	if status != http.StatusForbidden || int(res["code"].(float64)) != robotCodeForbidden {
		t.Fatalf("expected Origin rejection, got %d %+v", status, res)
	}

	// H2: External Host header rejected (DNS rebinding)
	reqRebind, _ := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader([]byte(`{"msgtype":"text","text":{"content":"hi"}}`)))
	reqRebind.Header.Set("Content-Type", "application/json")
	reqRebind.Host = fmt.Sprintf("evil.example:%d", snap.RobotServer.Port)
	respRebind, err := (&http.Client{Timeout: 3 * time.Second}).Do(reqRebind)
	if err != nil {
		t.Fatal(err)
	}
	_ = respRebind.Body.Close()
	if respRebind.StatusCode != http.StatusForbidden {
		t.Fatalf("expected DNS rebinding Host rejection 403, got %d", respRebind.StatusCode)
	}

	// H2: Empty Content-Type rejected
	reqNoCT, _ := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader([]byte(`{"msgtype":"text","text":{"content":"hi"}}`)))
	respNoCT, err := (&http.Client{Timeout: 3 * time.Second}).Do(reqNoCT)
	if err != nil {
		t.Fatal(err)
	}
	var noCTBody map[string]interface{}
	_ = json.NewDecoder(respNoCT.Body).Decode(&noCTBody)
	_ = respNoCT.Body.Close()
	if int(noCTBody["code"].(float64)) != robotCodeBadRequest {
		t.Fatalf("expected missing Content-Type rejection 40001, got %+v", noCTBody)
	}

	// Send one valid message with idempotency key before restart.
	status, res = postRobotJSON(t, endpoint, map[string]interface{}{
		"msgtype":     "text",
		"clientMsgId": "persist-key-1",
		"text":        map[string]string{"content": "重启前消息"},
	}, nil)
	if status != http.StatusOK || int(res["code"].(float64)) != robotCodeOK {
		t.Fatalf("pre-restart send failed: %d %+v", status, res)
	}
	preMsgID := res["data"].(map[string]interface{})["msgId"].(string)

	// Close & reopen owner node at same dir: verify persistence & auto-start!
	if err := owner.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(Options{
		DataDir:              dir,
		Listen:               "127.0.0.1:0",
		RobotListen:          "127.0.0.1:0",
		Name:                 "群主重启测试",
		DisableDiscovery:     true,
		DisableCompatibility: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()

	rsnap := reopened.Snapshot()
	if !rsnap.RobotServer.Running {
		t.Fatalf("expected robot server auto-started on reopen, got %+v", rsnap.RobotServer)
	}
	rbots := rsnap.RobotsForGroup(groupID)
	if len(rbots) != 1 || rbots[0].WebhookToken != bot.WebhookToken || rbots[0].TotalSentCount != 1 {
		t.Fatalf("robots did not persist across restart: %+v", rbots)
	}

	// Background reconnects can advance the global revision independently of this request.
	// Check HTTP replay against robot-owned state, then test the no-write fast path
	// on an isolated copy with no background workers.
	reopened.mu.Lock()
	persistedJSON, cloneErr := json.Marshal(reopened.data)
	reopened.mu.Unlock()
	if cloneErr != nil {
		t.Fatal(cloneErr)
	}
	probe := &Node{}
	if err := json.Unmarshal(persistedJSON, &probe.data); err != nil {
		t.Fatal(err)
	}
	newEndpoint := rsnap.RobotServer.LocalBaseURL + "/api/v1/robot/send?access_token=" + bot.WebhookToken
	status, res = postRobotJSON(t, newEndpoint, map[string]interface{}{
		"msgtype":     "text",
		"clientMsgId": "persist-key-1",
		"text":        map[string]string{"content": "重启前消息"},
	}, nil)
	if status != http.StatusOK || res["data"].(map[string]interface{})["idempotent"] != true || res["data"].(map[string]interface{})["msgId"].(string) != preMsgID {
		t.Fatalf("expected post-restart idempotent replay of %s, got %d %+v", preMsgID, status, res)
	}
	if got := reopened.Snapshot().RobotsForGroup(groupID)[0].TotalSentCount; got != 1 {
		t.Fatalf("idempotent replay changed robot send count to %d", got)
	}
	parsed := parsedRobotWebhookMsg{ClientMsgID: "persist-key-1"}
	revBefore := probe.data.State.Revision
	data, replayErr := probe.dispatchRobotWebhookMessage(groupID, bot.ID, bot.WebhookToken, parsed, time.Now())
	if replayErr != nil || !data.Idempotent || data.MsgID != preMsgID {
		t.Fatalf("isolated idempotent replay failed: %+v %v", data, replayErr)
	}
	if probe.data.State.Revision != revBefore {
		t.Fatalf("idempotent replay unnecessarily bumped revision from %d to %d", revBefore, probe.data.State.Revision)
	}

	// Reset token -> old token rejected, new token accepted.
	if err := reopened.execute(domain.Command{
		Kind:            domain.ResetGroupRobotCredential,
		GroupID:         groupID,
		RobotID:         bot.ID,
		RobotResetToken: true,
	}); err != nil {
		t.Fatal(err)
	}
	status, _ = postRobotJSON(t, newEndpoint, map[string]interface{}{"msgtype": "text", "text": map[string]string{"content": "old"}}, nil)
	if status != http.StatusNotFound {
		t.Fatalf("expected old token 404 after reset, got %d", status)
	}
	updatedBot := reopened.Snapshot().RobotsForGroup(groupID)[0]
	if updatedBot.WebhookToken == bot.WebhookToken {
		t.Fatal("expected WebhookToken to change after reset")
	}
}
