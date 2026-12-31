package audit

import (
	"encoding/json"
	"maps"
	"strings"
)

// The tools a comment is written with.
const (
	feedbackTool = "manage_feedback"
	projectTool  = "manage_project"
)

// commentTextKey is a comment's text, and in a call of a route the request that
// holds it.
const commentTextKey = "body"

// commentTextKeys are the arguments what somebody writes is sent in: a
// comment's text, and the reason an author gives with a validation, by the
// tool's name for it and by the route's.
var commentTextKeys = []string{commentTextKey, "validation_reason", "reason"}

// pageCommands are manage_project's whose body is a page's text, which the
// record keeps.
var pageCommands = map[string]bool{"add_page": true, "update_page": true}

// commentRoutes are the platform's own routes whose request carries a comment.
var commentRoutes = []string{"/portal/threads"}

// SanitizeCall is SanitizeParameters for a call of a tool whose name is known:
// what a comment says is left out as well (#3742). A comment is read where it
// stands, by whoever may open the item, and never from the audit log.
func SanitizeCall(tool string, params map[string]any) map[string]any {
	out := SanitizeParameters(params)
	if carriesComment(tool, params) {
		return withoutSaid(out)
	}
	return out
}

// carriesComment reports whether the call writes a comment, or was meant to: a
// call that names no command there is is refused and recorded all the same.
func carriesComment(tool string, params map[string]any) bool {
	command, _ := params["command"].(string)
	return tool == feedbackTool || tool == projectTool && !pageCommands[command]
}

// withoutCommentText leaves what a comment says out of a call to one of the
// platform's own routes through an API connection.
func withoutCommentText(params map[string]any) map[string]any {
	if !namesRoute(params, commentRoutes) {
		return params
	}
	switch body := params[commentTextKey].(type) {
	case map[string]any:
		params[commentTextKey] = withoutSaid(maps.Clone(body))
	case string:
		var doc map[string]any
		if json.Unmarshal([]byte(body), &doc) != nil {
			params[commentTextKey] = redactedSentinel
			break
		}
		params[commentTextKey] = withoutSaid(doc)
	}
	return params
}

// withoutSaid replaces the text in one comment's fields. JSON names a field in
// any letter case.
func withoutSaid(m map[string]any) map[string]any {
	for k, v := range m {
		if isCommentText(k) && v != nil && v != "" {
			m[k] = redactedSentinel
		}
	}
	return m
}

func isCommentText(key string) bool {
	for _, k := range commentTextKeys {
		if strings.EqualFold(k, key) {
			return true
		}
	}
	return false
}
