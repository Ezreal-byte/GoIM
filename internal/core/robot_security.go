package core

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	robotSignWindowMillis  = int64(5 * 60 * 1000) // ±5 minutes
	robotNonceTTL          = 6 * time.Minute
	robotNonceMapLimit     = 20000
	robotRateMapLimit      = 10000
	robotPreAuthIPLimitMin = 240
	robotPreAuthIPMapLimit = 4096

	robotCodeOK           = 0
	robotCodeBadRequest   = 40001
	robotCodeUnauthorized = 40100
	robotCodeForbidden    = 40301
	robotCodeNotFound     = 40401
	robotCodeRateLimited  = 42901
	robotCodeInternal     = 50000
)

type robotAPIError struct {
	HTTPStatus int
	Code       int
	Message    string
}

func (e *robotAPIError) Error() string {
	return e.Message
}

func newRobotBadRequest(msg string) *robotAPIError {
	return &robotAPIError{HTTPStatus: http.StatusOK, Code: robotCodeBadRequest, Message: msg}
}

func newRobotUnauthorized(msg string) *robotAPIError {
	return &robotAPIError{HTTPStatus: http.StatusUnauthorized, Code: robotCodeUnauthorized, Message: msg}
}

func newRobotForbidden(msg string) *robotAPIError {
	return &robotAPIError{HTTPStatus: http.StatusForbidden, Code: robotCodeForbidden, Message: msg}
}

func newRobotNotFound(msg string) *robotAPIError {
	return &robotAPIError{HTTPStatus: http.StatusNotFound, Code: robotCodeNotFound, Message: msg}
}

func newRobotRateLimited(msg string) *robotAPIError {
	return &robotAPIError{HTTPStatus: http.StatusTooManyRequests, Code: robotCodeRateLimited, Message: msg}
}

type robotSecurityState struct {
	mu          sync.Mutex
	rateWindows map[string][]int64
	ipWindows   map[string][]int64
	nonces      map[string]time.Time
}

func newRobotSecurityState() *robotSecurityState {
	return &robotSecurityState{
		rateWindows: make(map[string][]int64),
		ipWindows:   make(map[string][]int64),
		nonces:      make(map[string]time.Time),
	}
}

// ComputeRobotHMACBase64 computes the standard Synergy IM / DingTalk v1 signature:
// base64(HMAC-SHA256(secret, timestamp + "\n" + secret)).
func ComputeRobotHMACBase64(timestamp int64, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10) + "\n" + secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

// ComputeRobotHMACV2Base64 computes the optional enhanced v2 signature:
// base64(HMAC-SHA256(secret, timestamp + "\n" + nonce + "\n" + lower(bodySha256Hex) + "\n" + secret)).
func ComputeRobotHMACV2Base64(timestamp int64, nonce, bodySHA256Hex, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10) + "\n" + nonce + "\n" + strings.ToLower(bodySHA256Hex) + "\n" + secret))
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func robotSHA256Hex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// enforcePreAuthIPLimit caps raw webhook request rate per source IP prior to
// token/HMAC verification so unauthenticated floods cannot starve the client.
func (s *robotSecurityState) enforcePreAuthIPLimit(remoteAddr string, now time.Time) *robotAPIError {
	addr, ok := normalizeRobotClientIP(remoteAddr)
	if !ok {
		return newRobotForbidden("无法识别调用来源 IP，已拒绝请求")
	}
	key := addr.String()
	nowMs := now.UnixMilli()
	cutoff := nowMs - 60_000

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.ipWindows) >= robotPreAuthIPMapLimit {
		for ip, times := range s.ipWindows {
			if len(times) == 0 || times[len(times)-1] < cutoff {
				delete(s.ipWindows, ip)
			}
		}
		if len(s.ipWindows) >= robotPreAuthIPMapLimit {
			if _, exists := s.ipWindows[key]; !exists {
				return newRobotRateLimited("请求过于频繁，请稍后再试")
			}
		}
	}
	window := s.ipWindows[key]
	keep := 0
	for keep < len(window) && window[keep] < cutoff {
		keep++
	}
	if keep > 0 {
		window = append(window[:0], window[keep:]...)
	}
	if len(window) >= robotPreAuthIPLimitMin {
		s.ipWindows[key] = window
		return newRobotRateLimited("来源 IP 请求频率超限，请稍后再试")
	}
	s.ipWindows[key] = append(window, nowMs)
	return nil
}

func (s *robotSecurityState) verifySignature(robotID, timestampParam, signParam, nonceParam, bodySHA256Header string, rawBody []byte, secret string, now time.Time) *robotAPIError {
	if strings.TrimSpace(secret) == "" {
		return newRobotForbidden("机器人已开启加签但未配置密钥，请联系群主重置密钥")
	}
	tsRaw := strings.TrimSpace(timestampParam)
	signRaw := strings.TrimSpace(signParam)
	if tsRaw == "" || signRaw == "" {
		return newRobotUnauthorized("该机器人已开启加签校验，请提供 timestamp 和 sign 参数")
	}
	ts, err := strconv.ParseInt(tsRaw, 10, 64)
	if err != nil {
		return newRobotBadRequest("timestamp 必须为 13 位毫秒时间戳")
	}
	diff := now.UnixMilli() - ts
	if diff < 0 {
		diff = -diff
	}
	if diff > robotSignWindowMillis {
		return newRobotUnauthorized("签名 timestamp 已过期（与客户端时间差超过 5 分钟）")
	}

	actualBodyHash := ""
	if len(rawBody) > 0 {
		actualBodyHash = robotSHA256Hex(rawBody)
	}
	providedBodyHash := strings.ToLower(strings.TrimSpace(bodySHA256Header))
	if providedBodyHash != "" {
		if subtle.ConstantTimeCompare([]byte(actualBodyHash), []byte(providedBodyHash)) != 1 {
			return newRobotUnauthorized("请求体摘要校验失败（Body-SHA256 不匹配）")
		}
	}

	cleanNonce := strings.TrimSpace(nonceParam)
	if cleanNonce != "" && (len(cleanNonce) < 8 || len(cleanNonce) > 128) {
		return newRobotBadRequest("Nonce 长度须在 8 到 128 字符之间")
	}

	// Verify HMAC BEFORE claiming any nonce so unauthenticated callers cannot
	// pre-claim nonces or exhaust nonce map capacity.
	matchedV2 := false
	if cleanNonce != "" && actualBodyHash != "" {
		expectedV2 := ComputeRobotHMACV2Base64(ts, cleanNonce, actualBodyHash, secret)
		matchedV2 = hmac.Equal([]byte(expectedV2), []byte(signRaw))
	}
	if providedBodyHash != "" {
		// When the caller explicitly requests body-hash binding, require v2.
		if !matchedV2 {
			return newRobotUnauthorized("签名校验失败，请检查加签密钥与 v2 签名算法")
		}
	} else {
		expectedV1 := ComputeRobotHMACBase64(ts, secret)
		matchedV1 := hmac.Equal([]byte(expectedV1), []byte(signRaw))
		if !matchedV1 && !matchedV2 {
			return newRobotUnauthorized("签名校验失败，请检查加签密钥与签名算法")
		}
	}

	if cleanNonce != "" {
		if err := s.claimNonce(robotID, cleanNonce, now); err != nil {
			return err
		}
	}
	return nil
}

func (s *robotSecurityState) claimNonce(robotID, nonce string, now time.Time) *robotAPIError {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := robotID + ":" + nonce
	if exp, exists := s.nonces[key]; exists && exp.After(now) {
		return newRobotUnauthorized("检测到重放请求（Nonce 已被使用）")
	}
	if len(s.nonces) >= robotNonceMapLimit {
		for k, exp := range s.nonces {
			if !exp.After(now) {
				delete(s.nonces, k)
			}
		}
		// Hard cap: refuse unbounded growth even if all entries are still active.
		if len(s.nonces) >= robotNonceMapLimit {
			return newRobotRateLimited("防重放缓存已满，请稍后再试")
		}
	}
	s.nonces[key] = now.Add(robotNonceTTL)
	return nil
}

func (s *robotSecurityState) enforceRateLimit(robotID string, maxPerMin int, now time.Time) *robotAPIError {
	if maxPerMin <= 0 {
		maxPerMin = 20
	}
	nowMs := now.UnixMilli()
	cutoff := nowMs - 60_000

	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.rateWindows) > robotRateMapLimit {
		for id, times := range s.rateWindows {
			if len(times) == 0 || times[len(times)-1] < cutoff {
				delete(s.rateWindows, id)
			}
		}
	}
	window := s.rateWindows[robotID]
	keep := 0
	for keep < len(window) && window[keep] < cutoff {
		keep++
	}
	if keep > 0 {
		window = append(window[:0], window[keep:]...)
	}
	if len(window) >= maxPerMin {
		s.rateWindows[robotID] = window
		return newRobotRateLimited(fmt.Sprintf("机器人发送频率超限（上限 %d 条/分钟），请稍后再试", maxPerMin))
	}
	window = append(window, nowMs)
	s.rateWindows[robotID] = window
	return nil
}

func (s *robotSecurityState) clearRobot(robotID string) {
	if s == nil || robotID == "" {
		return
	}
	prefix := robotID + ":"
	s.mu.Lock()
	delete(s.rateWindows, robotID)
	for k := range s.nonces {
		if strings.HasPrefix(k, prefix) {
			delete(s.nonces, k)
		}
	}
	s.mu.Unlock()
}

func normalizeRobotClientIP(raw string) (netip.Addr, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return netip.Addr{}, false
	}
	if host, _, err := net.SplitHostPort(raw); err == nil {
		raw = host
	}
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		return netip.Addr{}, false
	}
	addr = addr.Unmap()
	return addr, true
}

func validateRobotIPRule(rule string) error {
	r := strings.TrimSpace(rule)
	if r == "" {
		return errors.New("IP 规则不能为空")
	}
	if strings.Contains(r, "/") {
		if _, err := netip.ParsePrefix(r); err != nil {
			return fmt.Errorf("无效的 IP / CIDR 格式: %s", r)
		}
		return nil
	}
	if _, err := netip.ParseAddr(r); err != nil {
		return fmt.Errorf("无效的 IP / CIDR 格式: %s", r)
	}
	return nil
}

func matchesRobotIPRule(addr netip.Addr, rule string) bool {
	r := strings.TrimSpace(rule)
	if r == "" || !addr.IsValid() {
		return false
	}
	addr = addr.Unmap()
	if strings.Contains(r, "/") {
		prefix, err := netip.ParsePrefix(r)
		if err != nil {
			return false
		}
		if prefix.Contains(addr) {
			return true
		}
		if addr.IsLoopback() && prefix.Addr().Is4() && prefix.Contains(netip.MustParseAddr("127.0.0.1")) {
			return true
		}
		return false
	}
	target, err := netip.ParseAddr(r)
	if err != nil {
		return false
	}
	target = target.Unmap()
	if addr == target {
		return true
	}
	if addr.IsLoopback() && target.IsLoopback() {
		return true
	}
	return false
}

func verifyRobotIPWhitelist(remoteAddr string, whitelist []string) *robotAPIError {
	if len(whitelist) == 0 {
		return nil
	}
	addr, ok := normalizeRobotClientIP(remoteAddr)
	if !ok {
		return newRobotForbidden("无法识别调用来源 IP，已拒绝请求")
	}
	for _, rule := range whitelist {
		if matchesRobotIPRule(addr, rule) {
			return nil
		}
	}
	return newRobotForbidden("来源 IP (" + addr.String() + ") 不在机器人白名单中")
}

func isRobotAllowedLANPeer(remoteAddr string, localSubnets []*net.IPNet) bool {
	addr, ok := normalizeRobotClientIP(remoteAddr)
	if !ok {
		return false
	}
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() {
		return true
	}
	ip := net.IP(addr.AsSlice())
	for _, subnet := range localSubnets {
		if subnet != nil && subnet.Contains(ip) {
			return true
		}
	}
	return false
}

// isRobotAllowedHostHeader rejects arbitrary external domain names to mitigate
// DNS rebinding attacks against the local Webhook HTTP server.
func isRobotAllowedHostHeader(rawHost string, boundPort int, localSubnets []*net.IPNet) bool {
	host, portStr, err := net.SplitHostPort(strings.TrimSpace(rawHost))
	if err != nil {
		return false
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || boundPort <= 0 || port != boundPort {
		return false
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() {
		return true
	}
	ip := net.IP(addr.AsSlice())
	for _, subnet := range localSubnets {
		if subnet != nil && subnet.Contains(ip) {
			return true
		}
	}
	return false
}

func verifyRobotKeywords(searchableText string, keywords []string) *robotAPIError {
	if len(keywords) == 0 {
		return nil
	}
	for _, kw := range keywords {
		if kw != "" && strings.Contains(searchableText, kw) {
			return nil
		}
	}
	return newRobotForbidden("消息内容未命中自定义关键词校验（请包含机器人配置的任一关键词）")
}
