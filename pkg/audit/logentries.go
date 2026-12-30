package audit

import (
	"encoding/json"
	"maps"
	"strings"
)

// The arguments an entry of a log is sent in (#3712): what it holds by the
// field's key, its note, and several entries in one call.
const (
	entryValuesKey = "values"
	entryNoteKey   = "note"
	entriesKey     = "entries"
)

// logRoutes are the platform's own routes whose request carries what an entry
// holds, or names a row of a report by it.
var logRoutes = []string{"/log-entries", "/log-report"}

// figureKeys name a figure of a report by what its entries hold (#3714).
var figureKeys = []string{"row", "column"}

// withoutLogValues keeps which log, item, person and fields a call records or
// reports on, and none of the values, notes and texts (#3712): what an entry
// holds is read from it, by whoever may, and never from the audit log.
func withoutLogValues(params map[string]any) map[string]any {
	if isLogCall(params) {
		return withoutEntryText(params)
	}
	if !namesRoute(params, logRoutes) {
		return params
	}
	for k, v := range params {
		if k != pathKey && k != operationKey {
			params[k] = withoutEntryTextIn(v)
		}
	}
	if path, ok := params[pathKey].(string); ok {
		params[pathKey], _, _ = strings.Cut(path, "?")
	}
	return params
}

// isLogCall reports whether a tool call is one of manage_project's about logs,
// or was meant as one: a call that names no command there is is refused and
// recorded all the same.
func isLogCall(params map[string]any) bool {
	command, _ := params["command"].(string)
	if strings.HasPrefix(command, "log") || command == "report" {
		return true
	}
	_, values := params[entryValuesKey]
	_, several := params[entriesKey]
	_, log := params["log"]
	return log && (values || several)
}

// withoutEntryTextIn is a request's body or query without what entries hold.
// Text that is no JSON object may hold one and is replaced whole.
func withoutEntryTextIn(v any) any {
	if text, isText := v.(string); isText && strings.HasPrefix(strings.TrimSpace(text), "{") {
		var doc map[string]any
		if json.Unmarshal([]byte(text), &doc) != nil {
			return redactedSentinel
		}
		v = doc
	}
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	return withoutEntryText(maps.Clone(m))
}

// withoutEntryText replaces what one entry holds, and what each of several does.
func withoutEntryText(m map[string]any) map[string]any {
	if v, sent := m[entryValuesKey]; sent {
		m[entryValuesKey] = attributeNames(v)
	}
	for _, k := range append([]string{entryNoteKey}, figureKeys...) {
		if v, sent := m[k]; sent && v != nil && v != "" {
			m[k] = redactedSentinel
		}
	}
	if v, sent := m[entriesKey]; sent {
		m[entriesKey] = withoutTextInEach(v)
	}
	return m
}

// withoutTextInEach is a list of entries, or the list as a string of JSON.
// Anything in it that is no entry is replaced whole.
func withoutTextInEach(v any) any {
	if text, isText := v.(string); isText {
		var doc []any
		if json.Unmarshal([]byte(text), &doc) != nil {
			return redactedSentinel
		}
		v = doc
	}
	list, ok := v.([]any)
	if !ok {
		return redactedSentinel
	}
	out := make([]any, len(list))
	for i, e := range list {
		out[i] = redactedSentinel
		if m, isEntry := e.(map[string]any); isEntry {
			out[i] = withoutEntryText(maps.Clone(m))
		}
	}
	return out
}
