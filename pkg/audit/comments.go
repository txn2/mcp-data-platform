package audit

import (
	"encoding/json"
	"maps"
	"slices"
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

// topicTextKeys are what somebody writes of a topic of a project beside its
// messages (#3597). manage_project's title and tags are those of a thing.
var topicTextKeys = []string{"title", "tags"}

// pageCommands are manage_project's whose body is a page's text, which the
// record keeps.
var pageCommands = map[string]bool{"add_page": true, "update_page": true}

// commentRoutes are the platform's own routes whose request carries a comment
// or a topic.
var commentRoutes = []string{"/portal/threads", "/portal/projects/{}/topics"}

// SanitizeCall is SanitizeParameters for a call of a tool whose name is known:
// what a comment says is left out as well (#3742). A comment is read where it
// stands, by whoever may open the item, and never from the audit log.
func SanitizeCall(tool string, params map[string]any) map[string]any {
	out := SanitizeParameters(params)
	switch {
	case tool == chatTool:
		return withoutChat(out)
	case tool == feedbackTool:
		return withoutTopicText(out)
	case carriesComment(tool, params):
		return withoutSaid(out, commentTextKeys)
	}
	return out
}

// carriesComment reports whether a call of manage_project writes a comment, or
// was meant to: a call that names no command there is is refused and recorded
// all the same.
func carriesComment(tool string, params map[string]any) bool {
	command, _ := params["command"].(string)
	return tool == projectTool && !pageCommands[command]
}

func withoutTopicText(m map[string]any) map[string]any {
	return withoutSaid(withoutSaid(m, commentTextKeys), topicTextKeys)
}

// withoutCommentText leaves what a comment says out of a call to one of the
// platform's own routes through an API connection.
func withoutCommentText(params map[string]any) map[string]any {
	if !namesRoute(params, commentRoutes) {
		return params
	}
	switch body := params[commentTextKey].(type) {
	case map[string]any:
		params[commentTextKey] = withoutTopicText(maps.Clone(body))
	case string:
		var doc map[string]any
		if json.Unmarshal([]byte(body), &doc) != nil {
			params[commentTextKey] = redactedSentinel
			break
		}
		params[commentTextKey] = withoutTopicText(doc)
	}
	return params
}

// withoutSaid replaces the text in one comment's fields. JSON names a field in
// any letter case.
func withoutSaid(m map[string]any, keys []string) map[string]any {
	for k, v := range m {
		if namesText(k, keys) && v != nil && v != "" {
			m[k] = redactedSentinel
		}
	}
	return m
}

func namesText(key string, keys []string) bool {
	return slices.ContainsFunc(keys, func(k string) bool { return strings.EqualFold(k, key) })
}
