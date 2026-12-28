package i18n

func init() {
	for label, english := range map[string]string{
		"消息不存在或已撤回":    "Message missing or recalled",
		"重新编辑":         "Re-edit",
		"将已撤回的消息填回输入框": "Restore recalled text to composer",
		"清空聊天记录":       "Clear chat history",
		"清空聊天记录？":      "Clear chat history?",
		"清空与「":         "Clear local history with \"",
		"」的本地聊天记录？仅清除本机历史消息，保留当前会话，不影响对方。": "\"? Only messages on this device are removed; the conversation is kept and the other side is unaffected.",
		"将清空「": "Clear all local chat history in \"",
		"」在本机的所有聊天记录，但保留会话和草稿。待发消息与文件传输将继续，对方的记录不受影响。": "\" while keeping the conversation and draft. Queued messages and file transfers will continue. The other side is unaffected.",
		"聊天记录已清空":  "Chat history cleared",
		"确认清空":     "Clear",
		"所有人":      "All",
		"提醒群内所有成员": "Notify everyone in this group",
		"点击查看大图":   "Click to view full image",
		"查看联系人资料":  "View contact profile",
		"已复制":      "Copied",
		"[有人@我]":   "[@You]",
		"[有人@我] ":  "[@You] ",
	} {
		if _, exists := en[label]; !exists {
			en[label] = english
		}
	}
}
