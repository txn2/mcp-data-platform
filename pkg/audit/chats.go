package audit

import (
	"slices"
	"strings"
)

// chatTool is the tool an assistant reads and writes chats with (#3605).
const chatTool = "manage_chat"

// chatKept are the arguments of manage_chat that a record keeps: what was done and
// in which chat. Every other one is left out, one that the tool does not have
// included, since what somebody wrote can stand under any of them.
var chatKept = []string{"command", "chat", "message", "reply_to", "after", "before", "seq", "limit", "wait_seconds", "new", "file", "reaction", "on", "go_on", "session_id"}

// chatRoutes are the routes of chats. What is sent to one is refused to every tool
// but manage_chat, and the refused call is recorded all the same.
var chatRoutes = []string{"/portal/chats"}

// SaidOf is what a record keeps of a text that a call of tool was given or answered
// beside its arguments: why it was called, and why it was refused. Of a call of
// manage_chat that is nothing. Either can repeat what stands in a chat, or say whom
// somebody writes to.
func SaidOf(tool, text string) string {
	if tool != chatTool || text == "" {
		return text
	}
	return notKept
}

const notKept = "not kept: it was about a chat"

// withoutChat is a call of manage_chat without what is said in the chat (#3602):
// a chat is read in the portal by who is in it, and never from the audit log.
func withoutChat(params map[string]any) map[string]any {
	for k, v := range params {
		if v != nil && v != "" && !slices.Contains(chatKept, k) {
			params[k] = redactedSentinel
		}
	}
	return params
}

// withoutChatText leaves what is said in a chat, and what is searched for in one,
// out of a call to its routes through an API connection.
func withoutChatText(params map[string]any) map[string]any {
	if !namesRoute(params, chatRoutes) {
		return params
	}
	if path, ok := params[pathKey].(string); ok {
		params[pathKey], _, _ = strings.Cut(path, "?")
	}
	for k, v := range params {
		if sent := k == "body" || strings.HasPrefix(k, "query"); sent && v != nil && v != "" {
			params[k] = redactedSentinel
		}
	}
	return params
}
