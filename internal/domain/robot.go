package domain

import (
	"slices"
	"strings"
	"time"
)

const (
	DefaultRobotWebhookPort     = 47843
	MaxRobotsPerGroup           = 20
	DefaultRobotRateLimitPerMin = 20
	MaxRobotRateLimitPerMin     = 120
	MaxRobotKeywords            = 10
	MaxRobotIPWhitelist         = 20
	MaxRobotCardFields          = 12
	MaxRobotCardButtons         = 6

	MessageKindRobotMarkdown = "markdown"
	MessageKindRobotCard     = "card"
	MessageKindRobotLink     = "link"

	DefaultRobotIcon  = "bot"
	DefaultRobotColor = "#2563eb"
)

// RobotIconKeys lists the supported built-in vector icon keys for group robots.
var RobotIconKeys = [...]string{"bot", "bell", "shield", "rocket", "activity", "terminal"}

// RobotColorPresets lists the preset theme hex colors for group robot avatars.
var RobotColorPresets = [...]string{"#2563eb", "#0f766e", "#7c3aed", "#d97706", "#dc2626", "#0284c7"}

type RobotMarkdownPayload struct {
	Title string `json:"title,omitempty"`
	Text  string `json:"text,omitempty"`
}

type RobotCardField struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type RobotCardButton struct {
	Title     string `json:"title"`
	ActionURL string `json:"action_url,omitempty"`
	Style     string `json:"style,omitempty"` // default | primary | danger
}

type RobotCardPayload struct {
	Title          string            `json:"title,omitempty"`
	Text           string            `json:"text,omitempty"`
	HeaderTheme    string            `json:"header_theme,omitempty"`    // default | info | success | warning | danger
	BtnOrientation string            `json:"btn_orientation,omitempty"` // "1" horizontal | "0" vertical
	Fields         []RobotCardField  `json:"fields,omitempty"`
	Buttons        []RobotCardButton `json:"btns,omitempty"`
}

type RobotLinkPayload struct {
	Title      string `json:"title,omitempty"`
	Text       string `json:"text,omitempty"`
	MessageURL string `json:"message_url,omitempty"`
	PicURL     string `json:"pic_url,omitempty"`
}

// RobotMessage stores the immutable snapshot of a group robot's identity,
// mention metadata, and rich message payload carried inside domain.Message.
type RobotMessage struct {
	RobotID        string                `json:"robot_id,omitempty"`
	RobotName      string                `json:"robot_name"`
	AvatarIcon     string                `json:"avatar_icon,omitempty"`
	AvatarColor    string                `json:"avatar_color,omitempty"`
	MentionAll     bool                  `json:"mention_all,omitempty"`
	MentionPeerIDs []string              `json:"mention_peer_ids,omitempty"`
	MentionLabels  []string              `json:"mention_labels,omitempty"`
	Markdown       *RobotMarkdownPayload `json:"markdown,omitempty"`
	Card           *RobotCardPayload     `json:"card,omitempty"`
	Link           *RobotLinkPayload     `json:"link,omitempty"`
}

// Clone returns a deep copy of RobotMessage for detached UI snapshots.
func (r *RobotMessage) Clone() *RobotMessage {
	if r == nil {
		return nil
	}
	out := *r
	out.MentionPeerIDs = slices.Clone(r.MentionPeerIDs)
	out.MentionLabels = slices.Clone(r.MentionLabels)
	if r.Markdown != nil {
		md := *r.Markdown
		out.Markdown = &md
	}
	if r.Card != nil {
		card := *r.Card
		card.Fields = slices.Clone(r.Card.Fields)
		card.Buttons = slices.Clone(r.Card.Buttons)
		out.Card = &card
	}
	if r.Link != nil {
		link := *r.Link
		out.Link = &link
	}
	return &out
}

// GroupRobotSummary is the sanitized public metadata synced to group members
// so non-owners can inspect which robots exist without seeing any credentials.
type GroupRobotSummary struct {
	ID          string    `json:"id"`
	GroupID     string    `json:"group_id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	AvatarIcon  string    `json:"avatar_icon,omitempty"`
	AvatarColor string    `json:"avatar_color,omitempty"`
	Enabled     bool      `json:"enabled"`
	CreatedAt   time.Time `json:"created_at,omitempty"`
}

// GroupRobot is the UI-facing view of a robot in State.GroupRobots.
// Secrets and policy fields are only populated when CanManage is true.
type GroupRobot struct {
	ID              string
	GroupID         string
	Name            string
	Description     string
	AvatarIcon      string
	AvatarColor     string
	Enabled         bool
	CanManage       bool
	EnableSign      bool
	Keywords        []string
	IPWhitelist     []string
	RateLimitPerMin int
	TotalSentCount  uint64
	LastSentAt      time.Time
	CreatedAt       time.Time
	WebhookToken    string
	WebhookURL      string
	LocalWebhookURL string
	SignSecret      string
}

// GroupRobotDraft holds validated user inputs for CreateGroupRobot and UpdateGroupRobot.
type GroupRobotDraft struct {
	Name            string
	Description     string
	AvatarIcon      string
	AvatarColor     string
	EnableSign      bool
	Keywords        []string
	IPWhitelist     []string
	RateLimitPerMin int
	Enabled         *bool // nil preserves default (true on create, unchanged on edit)
}

// RobotWebhookConfig persists the local fixed HTTP port used by owned group robots.
type RobotWebhookConfig struct {
	Port int `json:",omitempty"` // 0 uses DefaultRobotWebhookPort (47843)
}

func (c RobotWebhookConfig) EffectivePort() int {
	if c.Port >= 1 && c.Port <= 65535 {
		return c.Port
	}
	return DefaultRobotWebhookPort
}

// RobotServerStatus describes the live status of this client's local robot HTTP server.
type RobotServerStatus struct {
	Running      bool
	Port         int
	ListenAddr   string
	LANBaseURL   string
	LocalBaseURL string
	Error        string
}

// IsRobot reports whether m was pushed by a group robot.
func (m Message) IsRobot() bool {
	return m.Robot != nil
}

// MentionsPeer reports whether this robot message mentions peerID or @all.
func (m Message) MentionsPeer(peerID string) bool {
	if m.Robot == nil || peerID == "" {
		return false
	}
	if m.Robot.MentionAll {
		return true
	}
	return slices.Contains(m.Robot.MentionPeerIDs, peerID)
}

// RobotNoticeBanner returns the banner line shown at the top of robot messages.
func (r *RobotMessage) NoticeBanner() string {
	if r == nil {
		return ""
	}
	name := strings.TrimSpace(r.RobotName)
	if name == "" {
		return "此消息由机器人发出"
	}
	return "此消息由机器人「" + name + "」发出"
}

// RobotPreview builds a single-line summary for conversation lists, quotes, and desktop notifications.
func (m Message) RobotPreview() string {
	if m.Robot == nil {
		return m.Text
	}
	title := strings.TrimSpace(m.Text)
	switch m.Kind {
	case MessageKindRobotMarkdown:
		if m.Robot.Markdown != nil && strings.TrimSpace(m.Robot.Markdown.Title) != "" {
			title = strings.TrimSpace(m.Robot.Markdown.Title)
		}
		if title != "" {
			return "[机器人] [Markdown] " + title
		}
		return "[机器人] [Markdown]"
	case MessageKindRobotCard:
		if m.Robot.Card != nil && strings.TrimSpace(m.Robot.Card.Title) != "" {
			title = strings.TrimSpace(m.Robot.Card.Title)
		}
		if title != "" {
			return "[机器人] [卡片] " + title
		}
		return "[机器人] [卡片]"
	case MessageKindRobotLink:
		if m.Robot.Link != nil && strings.TrimSpace(m.Robot.Link.Title) != "" {
			title = strings.TrimSpace(m.Robot.Link.Title)
		}
		if title != "" {
			return "[机器人] [链接] " + title
		}
		return "[机器人] [链接]"
	default:
		if title == "" {
			return "[机器人消息]"
		}
		return "[机器人] " + title
	}
}

// RobotSearchText concatenates searchable text fields of a robot message.
func (m Message) RobotSearchText() string {
	if m.Robot == nil {
		return m.Text
	}
	var b strings.Builder
	appendPart := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(s)
	}
	appendPart(m.Robot.RobotName)
	appendPart(m.Text)
	if m.Robot.Markdown != nil {
		appendPart(m.Robot.Markdown.Title)
		appendPart(m.Robot.Markdown.Text)
	}
	if m.Robot.Card != nil {
		appendPart(m.Robot.Card.Title)
		appendPart(m.Robot.Card.Text)
		for _, f := range m.Robot.Card.Fields {
			appendPart(f.Label)
			appendPart(f.Value)
		}
		for _, btn := range m.Robot.Card.Buttons {
			appendPart(btn.Title)
		}
	}
	if m.Robot.Link != nil {
		appendPart(m.Robot.Link.Title)
		appendPart(m.Robot.Link.Text)
	}
	return b.String()
}

// RobotCopyText returns readable plain text suitable for copying from a robot message.
func (m Message) RobotCopyText() string {
	if m.Robot == nil {
		return m.Text
	}
	switch m.Kind {
	case MessageKindRobotMarkdown:
		if m.Robot.Markdown != nil {
			title := strings.TrimSpace(m.Robot.Markdown.Title)
			body := strings.TrimSpace(m.Robot.Markdown.Text)
			if title != "" && body != "" && !strings.HasPrefix(body, title) {
				return title + "\n" + body
			}
			if body != "" {
				return body
			}
			return title
		}
	case MessageKindRobotCard:
		if m.Robot.Card != nil {
			var b strings.Builder
			if title := strings.TrimSpace(m.Robot.Card.Title); title != "" {
				b.WriteString(title)
			}
			if body := strings.TrimSpace(m.Robot.Card.Text); body != "" {
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				b.WriteString(body)
			}
			for _, f := range m.Robot.Card.Fields {
				if f.Label == "" && f.Value == "" {
					continue
				}
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				if f.Label != "" {
					b.WriteString(f.Label)
					b.WriteString(": ")
				}
				b.WriteString(f.Value)
			}
			for _, btn := range m.Robot.Card.Buttons {
				if btn.Title == "" && btn.ActionURL == "" {
					continue
				}
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				b.WriteString(btn.Title)
				if btn.ActionURL != "" {
					b.WriteString(" ")
					b.WriteString(btn.ActionURL)
				}
			}
			if b.Len() > 0 {
				return b.String()
			}
		}
	case MessageKindRobotLink:
		if m.Robot.Link != nil {
			var b strings.Builder
			if title := strings.TrimSpace(m.Robot.Link.Title); title != "" {
				b.WriteString(title)
			}
			if body := strings.TrimSpace(m.Robot.Link.Text); body != "" {
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				b.WriteString(body)
			}
			if u := strings.TrimSpace(m.Robot.Link.MessageURL); u != "" {
				if b.Len() > 0 {
					b.WriteString("\n")
				}
				b.WriteString(u)
			}
			if b.Len() > 0 {
				return b.String()
			}
		}
	}
	return m.Text
}

// RobotCountForGroup returns the number of snapshot robots for groupID without allocating.
func (s State) RobotCountForGroup(groupID string) int {
	if groupID == "" || len(s.GroupRobots) == 0 {
		return 0
	}
	count := 0
	for _, r := range s.GroupRobots {
		if r.GroupID == groupID {
			count++
		}
	}
	return count
}

// RobotsForGroup returns the snapshot robots belonging to groupID.
func (s State) RobotsForGroup(groupID string) []GroupRobot {
	if groupID == "" || len(s.GroupRobots) == 0 {
		return nil
	}
	var out []GroupRobot
	for _, r := range s.GroupRobots {
		if r.GroupID == groupID {
			out = append(out, r)
		}
	}
	return out
}

func NormalizeRobotIcon(raw string) string {
	key := strings.ToLower(strings.TrimSpace(raw))
	for _, valid := range RobotIconKeys {
		if key == valid {
			return valid
		}
	}
	return DefaultRobotIcon
}

func NormalizeRobotColor(raw string) string {
	c := strings.TrimSpace(raw)
	if len(c) == 7 && c[0] == '#' {
		valid := true
		for i := 1; i < 7; i++ {
			ch := c[i]
			if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
				valid = false
				break
			}
		}
		if valid {
			return strings.ToLower(c)
		}
	}
	return DefaultRobotColor
}

func NormalizeRobotCardTheme(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "info", "success", "warning", "danger":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "default"
	}
}

func NormalizeRobotCardButtonStyle(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "primary", "danger":
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return "default"
	}
}

func NormalizeRobotButtonOrientation(raw string) string {
	if strings.TrimSpace(raw) == "0" {
		return "0"
	}
	return "1"
}
