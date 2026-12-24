package domain

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const (
	DefaultSubnetScanBatchSize       = 64
	MinSubnetScanBatchSize           = 8
	MaxSubnetScanBatchSize           = 255
	DefaultSubnetScanIntervalSeconds = 2
	MinSubnetScanIntervalSeconds     = 1
	MaxSubnetScanIntervalSeconds     = 30
	MaxSubnetScanRangeIPs            = 1024
	MaxSubnetScanTotalIPs            = 4096
)

// SubnetScanRange represents an inclusive IPv4 address range [Start, End].
// For a single host, Start == End.
type SubnetScanRange struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Count returns the number of IPv4 addresses covered by this range, or 0 if invalid.
func (r SubnetScanRange) Count() int {
	a, b, ok := r.bounds()
	if !ok {
		return 0
	}
	diff := uint64(b) - uint64(a) + 1
	if diff > MaxSubnetScanTotalIPs {
		return MaxSubnetScanTotalIPs
	}
	return int(diff)
}

// Label formats the range for display or export.
func (r SubnetScanRange) Label() string {
	if r.Start == r.End || r.End == "" {
		return r.Start
	}
	return r.Start + " - " + r.End
}

func (r SubnetScanRange) bounds() (uint32, uint32, bool) {
	a, err1 := netip.ParseAddr(strings.TrimSpace(r.Start))
	b, err2 := netip.ParseAddr(strings.TrimSpace(r.End))
	if err1 != nil || err2 != nil {
		return 0, 0, false
	}
	a, b = a.Unmap(), b.Unmap()
	if !a.Is4() || !b.Is4() {
		return 0, 0, false
	}
	u1, u2 := ipv4ToUint32(a), ipv4ToUint32(b)
	if u1 > u2 {
		return 0, 0, false
	}
	return u1, u2, true
}

// SubnetScanConfig configures FeiQ-style batched unicast cross-subnet scanning.
type SubnetScanConfig struct {
	Enabled         bool              `json:",omitempty"`
	Ranges          []SubnetScanRange `json:",omitempty"`
	BatchSize       int               `json:",omitempty"` // default 64, range 8..255
	IntervalSeconds int               `json:",omitempty"` // default 2, range 1..30
	PeriodicRefresh bool              `json:",omitempty"` // re-scan offline IPs every 5 min
}

// Equal reports whether two normalized SubnetScanConfig values are identical.
func (c SubnetScanConfig) Equal(other SubnetScanConfig) bool {
	return c.Enabled == other.Enabled &&
		c.BatchSize == other.BatchSize &&
		c.IntervalSeconds == other.IntervalSeconds &&
		c.PeriodicRefresh == other.PeriodicRefresh &&
		slices.Equal(c.Ranges, other.Ranges)
}

func (c SubnetScanConfig) EffectiveBatchSize() int {
	if c.BatchSize <= 0 {
		return DefaultSubnetScanBatchSize
	}
	return min(max(c.BatchSize, MinSubnetScanBatchSize), MaxSubnetScanBatchSize)
}

func (c SubnetScanConfig) EffectiveIntervalSeconds() int {
	if c.IntervalSeconds <= 0 {
		return DefaultSubnetScanIntervalSeconds
	}
	return min(max(c.IntervalSeconds, MinSubnetScanIntervalSeconds), MaxSubnetScanIntervalSeconds)
}

// SubnetScanStatus is the live, non-persisted snapshot of cross-subnet scanning.
type SubnetScanStatus struct {
	Scanning   bool
	TotalIPs   int
	ScannedIPs int
	LastScanAt time.Time
	LastError  string
}

func ipv4ToUint32(a netip.Addr) uint32 {
	b := a.As4()
	return binary.BigEndian.Uint32(b[:])
}

func uint32ToIPv4(v uint32) netip.Addr {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], v)
	return netip.AddrFrom4(b)
}

func isAllowedScanIPv4(a netip.Addr) bool {
	a = a.Unmap()
	if !a.Is4() || a.IsUnspecified() || a.IsMulticast() {
		return false
	}
	if a.IsPrivate() || a.IsLoopback() {
		return true
	}
	return false
}

// ParseSubnetScanRange parses a start/end pair or a single CIDR/range expression.
// If endRaw is empty, startRaw may be a single IP, a "start - end" range, or an IPv4 CIDR.
func ParseSubnetScanRange(startRaw, endRaw string) (SubnetScanRange, error) {
	startRaw = strings.TrimSpace(startRaw)
	endRaw = strings.TrimSpace(endRaw)
	if startRaw == "" {
		return SubnetScanRange{}, errors.New("请输入起始 IP 或网段（例如 172.16.10.1 - 172.16.10.254 或 172.16.10.0/24）")
	}
	if endRaw == "" {
		return ParseSubnetScanLine(startRaw)
	}
	return buildSubnetScanRange(startRaw, endRaw)
}

// ParseSubnetScanLine parses one line supporting:
//   - "172.16.10.1 - 172.16.10.254" (or "172.16.10.1-172.16.10.254")
//   - "172.16.10.0/24" (skips network .0 and broadcast .255 for prefix <= 30)
//   - "172.16.10.88" (single IP)
func ParseSubnetScanLine(line string) (SubnetScanRange, error) {
	s := strings.TrimSpace(line)
	if s == "" {
		return SubnetScanRange{}, errors.New("网段不能为空")
	}
	if strings.Contains(s, "/") {
		prefix, err := netip.ParsePrefix(s)
		if err != nil {
			return SubnetScanRange{}, fmt.Errorf("无效的 CIDR 网段 %q", s)
		}
		addr := prefix.Addr().Unmap()
		if !addr.Is4() {
			return SubnetScanRange{}, fmt.Errorf("跨网段扫描仅支持 IPv4 网段：%q", s)
		}
		bits := prefix.Bits()
		if bits < 22 || bits > 32 {
			return SubnetScanRange{}, fmt.Errorf("CIDR 前缀长度须在 /22 到 /32 之间（单段最多 %d 个 IP）", MaxSubnetScanRangeIPs)
		}
		masked := netip.PrefixFrom(addr, bits).Masked()
		base := ipv4ToUint32(masked.Addr())
		hostCount := uint32(1) << (32 - bits)
		first, last := base, base+hostCount-1
		if bits <= 30 {
			// Skip network address and subnet broadcast address.
			first++
			last--
		}
		return buildSubnetScanRange(uint32ToIPv4(first).String(), uint32ToIPv4(last).String())
	}
	if left, right, ok := strings.Cut(s, "-"); ok {
		return buildSubnetScanRange(left, right)
	}
	return buildSubnetScanRange(s, s)
}

func buildSubnetScanRange(startStr, endStr string) (SubnetScanRange, error) {
	start, err := netip.ParseAddr(strings.TrimSpace(startStr))
	if err != nil || !start.Unmap().Is4() {
		return SubnetScanRange{}, fmt.Errorf("无效的起始 IPv4 地址：%q", strings.TrimSpace(startStr))
	}
	end, err := netip.ParseAddr(strings.TrimSpace(endStr))
	if err != nil || !end.Unmap().Is4() {
		return SubnetScanRange{}, fmt.Errorf("无效的结束 IPv4 地址：%q", strings.TrimSpace(endStr))
	}
	start, end = start.Unmap(), end.Unmap()
	if !sameAllowedScanPrefix(start, end) {
		return SubnetScanRange{}, errors.New("仅允许扫描局域网私网 IPv4 网段（10.x / 172.16-31.x / 192.168.x），且起止地址不能跨公网段")
	}
	u1, u2 := ipv4ToUint32(start), ipv4ToUint32(end)
	if u1 > u2 {
		return SubnetScanRange{}, errors.New("起始 IP 不能大于结束 IP")
	}
	count := uint64(u2) - uint64(u1) + 1
	if count > MaxSubnetScanRangeIPs {
		return SubnetScanRange{}, fmt.Errorf("单条网段最多包含 %d 个 IP（当前 %d 个）", MaxSubnetScanRangeIPs, count)
	}
	return SubnetScanRange{Start: start.String(), End: end.String()}, nil
}

var allowedScanPrefixes = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("127.0.0.0/8"),
}

func sameAllowedScanPrefix(start, end netip.Addr) bool {
	for _, p := range allowedScanPrefixes {
		if p.Contains(start) && p.Contains(end) {
			return true
		}
	}
	return false
}

// ParseSubnetScanText parses multi-line text (ignoring empty lines and '#' comments)
// such as exported range files or FeiQ IP lists.
func ParseSubnetScanText(text string) ([]SubnetScanRange, error) {
	var out []SubnetScanRange
	seen := make(map[SubnetScanRange]bool)
	for _, raw := range strings.Split(text, "\n") {
		line := strings.TrimSpace(strings.TrimPrefix(raw, "\xEF\xBB\xBF"))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") {
			continue
		}
		// Strip inline comments after '#' if present.
		if idx := strings.IndexByte(line, '#'); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
			if line == "" {
				continue
			}
		}
		r, err := ParseSubnetScanLine(line)
		if err != nil {
			return nil, err
		}
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	return out, nil
}

// FormatSubnetScanText serializes ranges to a human-readable line-per-range format.
func FormatSubnetScanText(ranges []SubnetScanRange) string {
	var lines []string
	for _, r := range ranges {
		lines = append(lines, r.Label())
	}
	if len(lines) == 0 {
		return ""
	}
	return strings.Join(lines, "\n") + "\n"
}

// Normalized validates and canonicalizes a SubnetScanConfig.
func (c SubnetScanConfig) Normalized() (SubnetScanConfig, error) {
	out := SubnetScanConfig{
		Enabled:         c.Enabled,
		BatchSize:       c.EffectiveBatchSize(),
		IntervalSeconds: c.EffectiveIntervalSeconds(),
		PeriodicRefresh: c.PeriodicRefresh,
	}
	if c.BatchSize != 0 && (c.BatchSize < MinSubnetScanBatchSize || c.BatchSize > MaxSubnetScanBatchSize) {
		return SubnetScanConfig{}, fmt.Errorf("每批发送 IP 数须在 %d 到 %d 之间", MinSubnetScanBatchSize, MaxSubnetScanBatchSize)
	}
	if c.IntervalSeconds != 0 && (c.IntervalSeconds < MinSubnetScanIntervalSeconds || c.IntervalSeconds > MaxSubnetScanIntervalSeconds) {
		return SubnetScanConfig{}, fmt.Errorf("批次间隔须在 %d 到 %d 秒之间", MinSubnetScanIntervalSeconds, MaxSubnetScanIntervalSeconds)
	}
	seenRange := make(map[SubnetScanRange]bool, len(c.Ranges))
	seenIP := make(map[uint32]struct{})
	for _, r := range c.Ranges {
		clean, err := buildSubnetScanRange(r.Start, r.End)
		if err != nil {
			return SubnetScanConfig{}, err
		}
		if seenRange[clean] {
			continue
		}
		seenRange[clean] = true
		u1, u2, _ := clean.bounds()
		for ip := u1; ; ip++ {
			seenIP[ip] = struct{}{}
			if len(seenIP) > MaxSubnetScanTotalIPs {
				return SubnetScanConfig{}, fmt.Errorf("所有网段展开后的总 IP 数不能超过 %d 个", MaxSubnetScanTotalIPs)
			}
			if ip == u2 {
				break
			}
		}
		out.Ranges = append(out.Ranges, clean)
	}
	return out, nil
}

// ExpandIPs returns the deduplicated list of IPv4 targets in configured order.
func (c SubnetScanConfig) ExpandIPs() []netip.Addr {
	seen := make(map[uint32]struct{})
	var out []netip.Addr
	for _, r := range c.Ranges {
		u1, u2, ok := r.bounds()
		if !ok {
			continue
		}
		for ip := u1; ; ip++ {
			if _, exists := seen[ip]; !exists {
				addr := uint32ToIPv4(ip)
				if isAllowedScanIPv4(addr) {
					seen[ip] = struct{}{}
					out = append(out, addr)
					if len(out) >= MaxSubnetScanTotalIPs {
						return out
					}
				}
			}
			if ip == u2 {
				break
			}
		}
	}
	return out
}
