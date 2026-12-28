package domain

import (
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxGroupAnnouncementRunes = 1000
	MaxGroupPinnedMessages    = 10
	MaxReactionsPerMessage    = 12
	MaxReactionEmojiBytes     = 16
	MaxPinPreviewRunes        = 160
)

// QuickReactionEmojis lists the 6 default workplace quick reactions, each
// backed by an embedded color PNG bitmap in internal/desktop/emoji_art.go.
var QuickReactionEmojis = [...]string{"👍", "❤️", "😂", "🥳", "👏", "🫡"}

// MessageReaction aggregates which peers reacted to a message with Emoji.
type MessageReaction struct {
	Emoji   string
	PeerIDs []string
}

// GroupAnnouncement stores the active group announcement and its metadata.
type GroupAnnouncement struct {
	Content   string
	UpdatedBy string    `json:",omitempty"`
	UpdatedAt time.Time `json:",omitzero"`
}

// GroupPinnedMessage holds a bounded snapshot of a pinned group message so
// newly joined members still see a legible summary even without old history.
type GroupPinnedMessage struct {
	MessageID  string
	SenderID   string
	SenderName string    `json:",omitempty"`
	Kind       string    `json:",omitempty"` // text, image, file, print, markdown, card, link
	Preview    string    `json:",omitempty"`
	PinnedBy   string    `json:",omitempty"`
	PinnedAt   time.Time `json:",omitzero"`
	LocalOnly  bool      `json:",omitempty"` // true for local-only pins in Neiwangtong/FeiQ groups
}

// GroupCollab stores group collaboration metadata outside signed domain.Group
// so legacy GoIM (<0.4) Ed25519 group verification remains 100% compatible.
type GroupCollab struct {
	GroupID      string
	Revision     uint64               `json:",omitempty"`
	Announcement *GroupAnnouncement   `json:",omitempty"`
	Pins         []GroupPinnedMessage `json:",omitempty"`
}

// NormalizeReactionEmoji canonicalizes common variation-selector variants
// (such as "❤" -> "❤️") and trims surrounding whitespace.
func NormalizeReactionEmoji(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "❤" {
		return "❤️"
	}
	return s
}

// ValidReactionEmoji checks that emoji is a bounded, non-control UTF-8 token
// suitable for message reactions.
func ValidReactionEmoji(emoji string) bool {
	if emoji == "" || len(emoji) > MaxReactionEmojiBytes || !utf8.ValidString(emoji) {
		return false
	}
	if strings.ContainsFunc(emoji, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r)
	}) {
		return false
	}
	if slices.Contains(QuickReactionEmojis[:], emoji) {
		return true
	}
	// Reject plain ASCII letters/digits/punctuation so arbitrary text cannot pose as an emoji.
	hasNonASCII := false
	for _, r := range emoji {
		if r > 0x7f {
			hasNonASCII = true
			break
		}
	}
	return hasNonASCII
}

// CloneMessageReactions deep-copies a slice of MessageReaction.
func CloneMessageReactions(src []MessageReaction) []MessageReaction {
	if len(src) == 0 {
		return nil
	}
	out := make([]MessageReaction, len(src))
	for i, r := range src {
		out[i] = MessageReaction{
			Emoji:   r.Emoji,
			PeerIDs: slices.Clone(r.PeerIDs),
		}
	}
	return out
}

// CloneGroupCollab deep-copies a GroupCollab entry.
func (c GroupCollab) Clone() GroupCollab {
	out := GroupCollab{
		GroupID:  c.GroupID,
		Revision: c.Revision,
	}
	if c.Announcement != nil {
		ann := *c.Announcement
		ann.UpdatedAt = ann.UpdatedAt.Round(0)
		out.Announcement = &ann
	}
	if len(c.Pins) > 0 {
		out.Pins = make([]GroupPinnedMessage, len(c.Pins))
		for i, p := range c.Pins {
			p.PinnedAt = p.PinnedAt.Round(0)
			out.Pins[i] = p
		}
	}
	return out
}

// GroupCollabFor returns the collaboration metadata for groupID, or a zero value.
func (s State) GroupCollabFor(groupID string) GroupCollab {
	if groupID == "" {
		return GroupCollab{}
	}
	for _, c := range s.GroupCollab {
		if c.GroupID == groupID {
			return c
		}
	}
	return GroupCollab{}
}

// IsPeerTyping reports whether peerID is currently typing in a direct chat.
func (s State) IsPeerTyping(peerID string) bool {
	if peerID == "" || len(s.TypingPeers) == 0 {
		return false
	}
	return slices.Contains(s.TypingPeers, peerID)
}
