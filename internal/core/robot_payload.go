package core

import (
	"encoding/json"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode/utf8"

	"goim/internal/domain"
)

const (
	robotMaxTextRunes        = 4000
	robotMaxTitleRunes       = 128
	robotMaxMarkdownRunes    = 8000
	robotMaxLinkTextRunes    = 1000
	robotMaxFieldLabelRunes  = 40
	robotMaxFieldValueRunes  = 120
	robotMaxButtonTitleRunes = 40
	robotMaxClientMsgIDRunes = 64
	robotMaxURLBytes         = 2048
	robotMaxNameRunes        = 40
	robotMaxDescRunes        = 160
	robotMaxKeywordRunes     = 32
)

type robotWebhookEnvelope struct {
	MsgType      string                  `json:"msgtype"`
	MsgTypeCamel string                  `json:"msgType"`
	ClientMsgID  string                  `json:"clientMsgId"`
	MsgKey       string                  `json:"msgKey"`
	Content      string                  `json:"content"`
	Text         *robotWebhookText       `json:"text"`
	Markdown     *robotWebhookMarkdown   `json:"markdown"`
	ActionCard   *robotWebhookActionCard `json:"actionCard"`
	Card         *robotWebhookActionCard `json:"card"`
	Link         *robotWebhookLink       `json:"link"`
	At           *robotWebhookAt         `json:"at"`
}

type robotWebhookText struct {
	Content string `json:"content"`
}

type robotWebhookMarkdown struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

type robotWebhookCardField struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type robotWebhookCardBtn struct {
	Title     string `json:"title"`
	ActionURL string `json:"actionURL"`
	Style     string `json:"style"`
}

type robotWebhookActionCard struct {
	Title          string                  `json:"title"`
	Text           string                  `json:"text"`
	HeaderTheme    string                  `json:"headerTheme"`
	BtnOrientation string                  `json:"btnOrientation"`
	SingleTitle    string                  `json:"singleTitle"`
	SingleURL      string                  `json:"singleURL"`
	Fields         []robotWebhookCardField `json:"fields"`
	Btns           []robotWebhookCardBtn   `json:"btns"`
}

type robotWebhookLink struct {
	Title      string `json:"title"`
	Text       string `json:"text"`
	MessageURL string `json:"messageUrl"`
	PicURL     string `json:"picUrl"`
}

type robotWebhookAt struct {
	IsAtAll     bool     `json:"isAtAll"`
	AtUserIds   []string `json:"atUserIds"`
	AtPeerIds   []string `json:"atPeerIds"`
	AtUsernames []string `json:"atUsernames"`
	AtNames     []string `json:"atNames"`
	AtMobiles   []string `json:"atMobiles"`
}

type parsedRobotWebhookMsg struct {
	Kind           string
	MsgTypeUpper   string
	ContentText    string
	SearchableText string
	ClientMsgID    string
	Markdown       *domain.RobotMarkdownPayload
	Card           *domain.RobotCardPayload
	Link           *domain.RobotLinkPayload
	At             *robotWebhookAt
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	return string(runes[:maxRunes])
}

func validateRobotHTTPURL(rawURL, fieldName string) (string, *robotAPIError) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || len(trimmed) > robotMaxURLBytes {
		return "", newRobotBadRequest(fieldName + " 不是有效的 URL")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return "", newRobotBadRequest(fieldName + " 不是有效的 URL")
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", newRobotBadRequest(fieldName + " 仅支持 http:// 或 https:// 协议链接")
	}
	if parsed.User != nil || strings.TrimSpace(parsed.Hostname()) == "" {
		return "", newRobotBadRequest(fieldName + " 不是有效的 URL")
	}
	return trimmed, nil
}

func parseRobotWebhookBody(raw []byte) (parsedRobotWebhookMsg, *robotAPIError) {
	var body robotWebhookEnvelope
	if err := json.Unmarshal(raw, &body); err != nil {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("请求体不是合法的 JSON 格式")
	}

	rawType := strings.TrimSpace(body.MsgType)
	if rawType == "" {
		rawType = strings.TrimSpace(body.MsgTypeCamel)
	}
	if rawType == "" {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("缺少 msgtype 字段（支持 text / markdown / actionCard / link）")
	}

	clientMsgID := strings.TrimSpace(body.ClientMsgID)
	if clientMsgID == "" {
		clientMsgID = strings.TrimSpace(body.MsgKey)
	}
	if utf8.RuneCountInString(clientMsgID) > robotMaxClientMsgIDRunes {
		clientMsgID = truncateRunes(clientMsgID, robotMaxClientMsgIDRunes)
	}

	var parsed parsedRobotWebhookMsg
	var apiErr *robotAPIError
	switch strings.ToLower(rawType) {
	case "text":
		parsed, apiErr = parseRobotTextMessage(&body)
	case "markdown":
		parsed, apiErr = parseRobotMarkdownMessage(&body)
	case "actioncard", "card":
		parsed, apiErr = parseRobotActionCardMessage(&body)
	case "link":
		parsed, apiErr = parseRobotLinkMessage(&body)
	default:
		return parsedRobotWebhookMsg{}, newRobotBadRequest("不支持的消息类型: " + rawType + "（支持 text / markdown / actionCard / link）")
	}
	if apiErr != nil {
		return parsedRobotWebhookMsg{}, apiErr
	}
	parsed.ClientMsgID = clientMsgID
	parsed.At = body.At
	return parsed, nil
}

func parseRobotTextMessage(body *robotWebhookEnvelope) (parsedRobotWebhookMsg, *robotAPIError) {
	content := body.Content
	if body.Text != nil {
		content = body.Text.Content
	}
	if strings.TrimSpace(content) == "" {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("text.content 不能为空")
	}
	if utf8.RuneCountInString(content) > robotMaxTextRunes {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("text.content 不能超过 4000 字符")
	}
	return parsedRobotWebhookMsg{
		Kind:           "text",
		MsgTypeUpper:   "TEXT",
		ContentText:    content,
		SearchableText: content,
	}, nil
}

func parseRobotMarkdownMessage(body *robotWebhookEnvelope) (parsedRobotWebhookMsg, *robotAPIError) {
	if body.Markdown == nil {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("缺少 markdown 对象")
	}
	title := strings.TrimSpace(body.Markdown.Title)
	text := body.Markdown.Text
	if title == "" {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("markdown.title 不能为空")
	}
	title = truncateRunes(title, robotMaxTitleRunes)
	if strings.TrimSpace(text) == "" {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("markdown.text 不能为空")
	}
	if utf8.RuneCountInString(text) > robotMaxMarkdownRunes {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("markdown.text 不能超过 8000 字符")
	}
	return parsedRobotWebhookMsg{
		Kind:           domain.MessageKindRobotMarkdown,
		MsgTypeUpper:   "MARKDOWN",
		ContentText:    title,
		SearchableText: title + "\n" + text,
		Markdown: &domain.RobotMarkdownPayload{
			Title: title,
			Text:  text,
		},
	}, nil
}

func parseRobotActionCardMessage(body *robotWebhookEnvelope) (parsedRobotWebhookMsg, *robotAPIError) {
	cardObj := body.ActionCard
	if cardObj == nil {
		cardObj = body.Card
	}
	if cardObj == nil {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("缺少 actionCard 对象")
	}
	title := strings.TrimSpace(cardObj.Title)
	text := cardObj.Text
	if title == "" {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("actionCard.title 不能为空")
	}
	title = truncateRunes(title, robotMaxTitleRunes)
	if strings.TrimSpace(text) == "" {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("actionCard.text 不能为空")
	}
	if utf8.RuneCountInString(text) > robotMaxMarkdownRunes {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("actionCard.text 不能超过 8000 字符")
	}

	headerTheme := domain.NormalizeRobotCardTheme(cardObj.HeaderTheme)
	btnOrientation := domain.NormalizeRobotButtonOrientation(cardObj.BtnOrientation)

	var searchBuf strings.Builder
	searchBuf.WriteString(title)
	searchBuf.WriteByte('\n')
	searchBuf.WriteString(text)

	var fields []domain.RobotCardField
	for _, f := range cardObj.Fields {
		if len(fields) >= domain.MaxRobotCardFields {
			break
		}
		label := truncateRunes(strings.TrimSpace(f.Label), robotMaxFieldLabelRunes)
		value := truncateRunes(strings.TrimSpace(f.Value), robotMaxFieldValueRunes)
		if label == "" && value == "" {
			continue
		}
		fields = append(fields, domain.RobotCardField{Label: label, Value: value})
		searchBuf.WriteByte('\n')
		searchBuf.WriteString(label)
		searchBuf.WriteByte(' ')
		searchBuf.WriteString(value)
	}

	var btns []domain.RobotCardButton
	singleTitle := strings.TrimSpace(cardObj.SingleTitle)
	singleURL := strings.TrimSpace(cardObj.SingleURL)
	if singleTitle != "" || singleURL != "" {
		if singleTitle == "" || singleURL == "" {
			return parsedRobotWebhookMsg{}, newRobotBadRequest("actionCard.singleTitle 与 singleURL 必须同时填写")
		}
		safeURL, err := validateRobotHTTPURL(singleURL, "actionCard.singleURL")
		if err != nil {
			return parsedRobotWebhookMsg{}, err
		}
		singleTitle = truncateRunes(singleTitle, robotMaxButtonTitleRunes)
		btns = append(btns, domain.RobotCardButton{
			Title:     singleTitle,
			ActionURL: safeURL,
			Style:     "primary",
		})
		searchBuf.WriteByte('\n')
		searchBuf.WriteString(singleTitle)
	} else {
		for _, b := range cardObj.Btns {
			if len(btns) >= domain.MaxRobotCardButtons {
				break
			}
			bt := strings.TrimSpace(b.Title)
			bu := strings.TrimSpace(b.ActionURL)
			if bt == "" || bu == "" {
				return parsedRobotWebhookMsg{}, newRobotBadRequest("actionCard.btns 中每项必须包含 title 与 actionURL")
			}
			safeURL, err := validateRobotHTTPURL(bu, "actionCard.btns[].actionURL")
			if err != nil {
				return parsedRobotWebhookMsg{}, err
			}
			bt = truncateRunes(bt, robotMaxButtonTitleRunes)
			btns = append(btns, domain.RobotCardButton{
				Title:     bt,
				ActionURL: safeURL,
				Style:     domain.NormalizeRobotCardButtonStyle(b.Style),
			})
			searchBuf.WriteByte('\n')
			searchBuf.WriteString(bt)
		}
	}

	return parsedRobotWebhookMsg{
		Kind:           domain.MessageKindRobotCard,
		MsgTypeUpper:   "CARD",
		ContentText:    title,
		SearchableText: searchBuf.String(),
		Card: &domain.RobotCardPayload{
			Title:          title,
			Text:           text,
			HeaderTheme:    headerTheme,
			BtnOrientation: btnOrientation,
			Fields:         fields,
			Buttons:        btns,
		},
	}, nil
}

func parseRobotLinkMessage(body *robotWebhookEnvelope) (parsedRobotWebhookMsg, *robotAPIError) {
	if body.Link == nil {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("缺少 link 对象")
	}
	title := strings.TrimSpace(body.Link.Title)
	text := strings.TrimSpace(body.Link.Text)
	messageURL := strings.TrimSpace(body.Link.MessageURL)
	picURL := strings.TrimSpace(body.Link.PicURL)

	if title == "" {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("link.title 不能为空")
	}
	title = truncateRunes(title, robotMaxTitleRunes)
	if text == "" {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("link.text 不能为空")
	}
	if utf8.RuneCountInString(text) > robotMaxLinkTextRunes {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("link.text 不能超过 1000 字符")
	}
	if messageURL == "" {
		return parsedRobotWebhookMsg{}, newRobotBadRequest("link.messageUrl 不能为空")
	}
	safeMsgURL, err := validateRobotHTTPURL(messageURL, "link.messageUrl")
	if err != nil {
		return parsedRobotWebhookMsg{}, err
	}
	safePicURL := ""
	if picURL != "" {
		safePicURL, err = validateRobotHTTPURL(picURL, "link.picUrl")
		if err != nil {
			return parsedRobotWebhookMsg{}, err
		}
	}
	return parsedRobotWebhookMsg{
		Kind:           domain.MessageKindRobotLink,
		MsgTypeUpper:   "LINK",
		ContentText:    title,
		SearchableText: title + "\n" + text,
		Link: &domain.RobotLinkPayload{
			Title:      title,
			Text:       text,
			MessageURL: safeMsgURL,
			PicURL:     safePicURL,
		},
	}, nil
}

func resolveRobotMentions(s domain.State, group domain.Group, at *robotWebhookAt) (mentionAll bool, peerIDs []string, labels []string) {
	if at == nil {
		return false, nil, nil
	}
	mentionAll = at.IsAtAll
	if mentionAll {
		labels = append(labels, "@所有人")
	}

	idSet := make(map[string]bool)
	for _, raw := range append(append([]string(nil), at.AtUserIds...), at.AtPeerIds...) {
		if v := strings.TrimSpace(raw); v != "" {
			idSet[v] = true
		}
	}
	nameSet := make(map[string]bool)
	for _, raw := range append(append([]string(nil), at.AtUsernames...), at.AtNames...) {
		if v := strings.ToLower(strings.TrimSpace(raw)); v != "" {
			nameSet[v] = true
		}
	}
	mobileSet := make(map[string]bool)
	for _, raw := range at.AtMobiles {
		if v := strings.TrimSpace(raw); v != "" {
			mobileSet[v] = true
		}
	}

	if len(idSet) == 0 && len(nameSet) == 0 && len(mobileSet) == 0 {
		return mentionAll, nil, labels
	}

	nickByPeer := make(map[string]string)
	for _, gn := range s.GroupNicknames {
		if gn.GroupID == group.ID && strings.TrimSpace(gn.Name) != "" {
			nickByPeer[gn.PeerID] = strings.TrimSpace(gn.Name)
		}
	}

	for _, memberID := range group.Members {
		peer, ok := s.LookupPeer(memberID)
		if !ok || peer.ID == "" {
			continue
		}
		groupNick := nickByPeer[memberID]
		matched := idSet[peer.ID] ||
			(peer.Name != "" && nameSet[strings.ToLower(strings.TrimSpace(peer.Name))]) ||
			(groupNick != "" && nameSet[strings.ToLower(groupNick)]) ||
			(peer.Details.Mobile != "" && mobileSet[strings.TrimSpace(peer.Details.Mobile)]) ||
			(peer.Details.Phone != "" && mobileSet[strings.TrimSpace(peer.Details.Phone)])
		if !matched {
			continue
		}
		if slices.Contains(peerIDs, peer.ID) {
			continue
		}
		peerIDs = append(peerIDs, peer.ID)
		display := groupNick
		if display == "" {
			display = peer.Name
		}
		if display == "" {
			display = peer.ID
		}
		if len(labels) < 32 {
			labels = append(labels, "@"+truncateRunes(display, 32))
		}
	}
	return mentionAll, peerIDs, labels
}

// sanitizeRobotMessage validates and normalizes a wire-received RobotMessage on a group member node.
func sanitizeRobotMessage(kind string, incoming *domain.RobotMessage) (string, *domain.RobotMessage, error) {
	if incoming == nil {
		return "", nil, errors.New("无效机器人消息")
	}
	clean := &domain.RobotMessage{
		RobotID:     truncateRunes(strings.TrimSpace(incoming.RobotID), 64),
		RobotName:   truncateRunes(strings.TrimSpace(incoming.RobotName), robotMaxNameRunes),
		AvatarIcon:  domain.NormalizeRobotIcon(incoming.AvatarIcon),
		AvatarColor: domain.NormalizeRobotColor(incoming.AvatarColor),
		MentionAll:  incoming.MentionAll,
	}
	for _, id := range incoming.MentionPeerIDs {
		if len(clean.MentionPeerIDs) >= 256 {
			break
		}
		if v := truncateRunes(strings.TrimSpace(id), 128); v != "" {
			clean.MentionPeerIDs = append(clean.MentionPeerIDs, v)
		}
	}
	for _, lbl := range incoming.MentionLabels {
		if len(clean.MentionLabels) >= 32 {
			break
		}
		if v := truncateRunes(strings.TrimSpace(lbl), 40); v != "" {
			clean.MentionLabels = append(clean.MentionLabels, v)
		}
	}

	switch kind {
	case "text":
		return "text", clean, nil
	case domain.MessageKindRobotMarkdown:
		if incoming.Markdown == nil {
			return "", nil, errors.New("无效 Markdown 机器人消息")
		}
		title := truncateRunes(strings.TrimSpace(incoming.Markdown.Title), robotMaxTitleRunes)
		text := truncateRunes(incoming.Markdown.Text, robotMaxMarkdownRunes)
		if title == "" && strings.TrimSpace(text) == "" {
			return "", nil, errors.New("无效 Markdown 机器人消息")
		}
		clean.Markdown = &domain.RobotMarkdownPayload{Title: title, Text: text}
		return domain.MessageKindRobotMarkdown, clean, nil
	case domain.MessageKindRobotCard:
		if incoming.Card == nil {
			return "", nil, errors.New("无效卡片机器人消息")
		}
		title := truncateRunes(strings.TrimSpace(incoming.Card.Title), robotMaxTitleRunes)
		text := truncateRunes(incoming.Card.Text, robotMaxMarkdownRunes)
		if title == "" && strings.TrimSpace(text) == "" {
			return "", nil, errors.New("无效卡片机器人消息")
		}
		card := &domain.RobotCardPayload{
			Title:          title,
			Text:           text,
			HeaderTheme:    domain.NormalizeRobotCardTheme(incoming.Card.HeaderTheme),
			BtnOrientation: domain.NormalizeRobotButtonOrientation(incoming.Card.BtnOrientation),
		}
		for _, f := range incoming.Card.Fields {
			if len(card.Fields) >= domain.MaxRobotCardFields {
				break
			}
			l := truncateRunes(strings.TrimSpace(f.Label), robotMaxFieldLabelRunes)
			v := truncateRunes(strings.TrimSpace(f.Value), robotMaxFieldValueRunes)
			if l != "" || v != "" {
				card.Fields = append(card.Fields, domain.RobotCardField{Label: l, Value: v})
			}
		}
		for _, b := range incoming.Card.Buttons {
			if len(card.Buttons) >= domain.MaxRobotCardButtons {
				break
			}
			bt := truncateRunes(strings.TrimSpace(b.Title), robotMaxButtonTitleRunes)
			safeURL, urlErr := validateRobotHTTPURL(b.ActionURL, "actionURL")
			if bt == "" || urlErr != nil {
				continue
			}
			card.Buttons = append(card.Buttons, domain.RobotCardButton{
				Title:     bt,
				ActionURL: safeURL,
				Style:     domain.NormalizeRobotCardButtonStyle(b.Style),
			})
		}
		clean.Card = card
		return domain.MessageKindRobotCard, clean, nil
	case domain.MessageKindRobotLink:
		if incoming.Link == nil {
			return "", nil, errors.New("无效链接机器人消息")
		}
		title := truncateRunes(strings.TrimSpace(incoming.Link.Title), robotMaxTitleRunes)
		text := truncateRunes(strings.TrimSpace(incoming.Link.Text), robotMaxLinkTextRunes)
		safeURL, urlErr := validateRobotHTTPURL(incoming.Link.MessageURL, "messageUrl")
		if title == "" || urlErr != nil {
			return "", nil, errors.New("无效链接机器人消息")
		}
		safePic := ""
		if strings.TrimSpace(incoming.Link.PicURL) != "" {
			if u, picErr := validateRobotHTTPURL(incoming.Link.PicURL, "picUrl"); picErr == nil {
				safePic = u
			}
		}
		clean.Link = &domain.RobotLinkPayload{
			Title:      title,
			Text:       text,
			MessageURL: safeURL,
			PicURL:     safePic,
		}
		return domain.MessageKindRobotLink, clean, nil
	default:
		return "", nil, errors.New("不支持的机器人消息类型")
	}
}

// formatRobotFallbackText formats a robot message into readable plain text for
// older GoIM peers that do not advertise RobotSupported.
func formatRobotFallbackText(m domain.Message) string {
	if m.Robot == nil {
		return m.Text
	}
	var b strings.Builder
	b.WriteString("【")
	b.WriteString(m.Robot.NoticeBanner())
	b.WriteString("】")
	if len(m.Robot.MentionLabels) > 0 {
		b.WriteByte(' ')
		b.WriteString(strings.Join(m.Robot.MentionLabels, " "))
	}
	body := strings.TrimSpace(m.RobotCopyText())
	if body != "" {
		b.WriteByte('\n')
		b.WriteString(body)
	}
	return b.String()
}
