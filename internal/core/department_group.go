package core

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"goim/internal/domain"
)

const maxAutoDepartmentGroupRunes = 30

// normalizedDepartmentGroup converts a peer's profile department into a safe
// single-level contact group name. Empty, invalid, or reserved values fall back
// to the default ungrouped bucket.
func normalizedDepartmentGroup(raw string) string {
	if !utf8.ValidString(raw) {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	prevSpace := false
	for _, r := range raw {
		if unicode.Is(unicode.Cf, r) {
			continue
		}
		if r < 0x20 || r == 0x7f || unicode.IsSpace(r) {
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
			continue
		}
		b.WriteRune(r)
		prevSpace = false
	}
	name := strings.TrimSpace(b.String())
	if name == "" || name == "未分组" {
		return ""
	}
	if utf8.RuneCountInString(name) > maxAutoDepartmentGroupRunes {
		name = strings.TrimSpace(string([]rune(name)[:maxAutoDepartmentGroupRunes]))
		if name == "" || name == "未分组" {
			return ""
		}
	}
	return name
}

func resolveAutoDepartmentGroup(data *persisted, peerID, raw string) string {
	name := normalizedDepartmentGroup(raw)
	if name == "" || data == nil {
		return name
	}
	for _, existing := range data.State.ContactGroups {
		if existing != "" && strings.EqualFold(existing, name) {
			return existing
		}
	}
	for _, other := range data.State.Peers {
		if other.ID == "" || other.ID == data.State.Self.ID || other.ID == peerID || other.ContactGroup == "" {
			continue
		}
		if strings.EqualFold(other.ContactGroup, name) {
			return other.ContactGroup
		}
	}
	return name
}

func initManualContactGroups(data *persisted) {
	if data.ManualContactGroups == nil {
		data.ManualContactGroups = make(map[string]bool)
		for _, peer := range data.State.Peers {
			if peer.ID == "" || peer.ID == data.State.Self.ID || peer.ContactGroup == "" {
				continue
			}
			if !strings.EqualFold(peer.ContactGroup, normalizedDepartmentGroup(peer.Details.Department)) {
				data.ManualContactGroups[peer.ID] = true
			}
		}
	}
	if !data.State.Settings.DisableAutoDepartmentGroup {
		for i := range data.State.Peers {
			applyAutoDepartmentGroup(data, &data.State.Peers[i])
		}
	}
}

func markManualContactGroup(data *persisted, peerID string) {
	if peerID == "" {
		return
	}
	if data.ManualContactGroups == nil {
		data.ManualContactGroups = make(map[string]bool)
	}
	data.ManualContactGroups[peerID] = true
}

func applyAutoDepartmentGroup(data *persisted, peer *domain.Peer) {
	if data == nil || peer == nil || peer.ID == "" || peer.ID == data.State.Self.ID {
		return
	}
	if data.State.Settings.DisableAutoDepartmentGroup || data.ManualContactGroups[peer.ID] {
		return
	}
	peer.ContactGroup = resolveAutoDepartmentGroup(data, peer.ID, peer.Details.Department)
}

func reconcileAutoDepartmentGroups(data *persisted) {
	if data == nil {
		return
	}
	for i := range data.State.Peers {
		peer := &data.State.Peers[i]
		if peer.ID == "" || peer.ID == data.State.Self.ID || data.ManualContactGroups[peer.ID] {
			continue
		}
		if data.State.Settings.DisableAutoDepartmentGroup {
			peer.ContactGroup = ""
		} else {
			peer.ContactGroup = resolveAutoDepartmentGroup(data, peer.ID, peer.Details.Department)
		}
	}
}
