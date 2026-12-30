// Package changewords is what the Change Log calls the things, fields and
// kinds of change it records (#3447): the words of the page each one is set
// on. It names, and never repeats a value: a field nothing here knows and that
// is not written like a field's name is shown as other fields.
package changewords

import (
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/configlog"
)

// The kinds of thing a person tells apart. The log's own kind "platform" is
// four of them, by the key.
const (
	Setting      = configlog.KindSetting
	Connection   = configlog.KindConnection
	Persona      = configlog.KindPersona
	ToolText     = "tool_description"
	HiddenTools  = "hidden_tools"
	Instructions = "agent_instructions"
	Description  = "description"
	// Other is an entry of a release that kept more texts here. Its text is
	// not shown.
	Other = "other"
)

// The keys of the platform's own texts.
const (
	KeyDescription  = "server.description"
	KeyInstructions = "server.agent_instructions"
	KeyHiddenTools  = "tools.deny"
	toolPrefix      = "tool."
	toolSuffix      = ".description"
)

// KindSQL is the kind of a row c of config_changelog, as an expression over its
// columns.
const KindSQL = "CASE WHEN c.kind <> '" + configlog.KindPlatform + "' THEN c.kind" +
	" WHEN c.key = '" + KeyDescription + "' THEN '" + Description + "'" +
	" WHEN c.key = '" + KeyInstructions + "' THEN '" + Instructions + "'" +
	" WHEN c.key = '" + KeyHiddenTools + "' THEN '" + HiddenTools + "'" +
	" WHEN c.key LIKE '" + toolPrefix + "%" + toolSuffix + "' THEN '" + ToolText + "'" +
	" ELSE '" + Other + "' END"

// Kind is KindSQL for an entry that was read.
func Kind(kind, key string) string {
	switch {
	case kind != configlog.KindPlatform:
		return kind
	case key == KeyDescription:
		return Description
	case key == KeyInstructions:
		return Instructions
	case key == KeyHiddenTools:
		return HiddenTools
	case ToolOf(key) != "":
		return ToolText
	default:
		return Other
	}
}

// HoldsText is whether an entry of a kind holds a text that may be shown.
func HoldsText(kind string) bool {
	return kind == Description || kind == Instructions || kind == ToolText || kind == HiddenTools
}

// HoldsTextSQL is HoldsText as a condition over a row c of config_changelog. No
// other row's text is read: an old release may have kept more here.
const HoldsTextSQL = "(" + KindSQL + " IN ('" + Description + "', '" + Instructions + "', '" + ToolText + "', '" + HiddenTools + "'))"

// ToolOf is the tool whose description a key holds, or nothing.
func ToolOf(key string) string {
	name, ok := strings.CutPrefix(key, toolPrefix)
	if !ok {
		return ""
	}
	name, ok = strings.CutSuffix(name, toolSuffix)
	if !ok {
		return ""
	}
	return name
}

// ToolKey is the key of a tool's description.
func ToolKey(tool string) string { return toolPrefix + tool + toolSuffix }

var kindWords = map[string]string{
	Setting: "Setting", Connection: "Connection", Persona: "Persona", ToolText: "Tool description",
	HiddenTools: "Hidden tools", Instructions: "Agent instructions", Description: wordDescription, Other: "Other text",
}

// KindName is what a person reads for a kind.
func KindName(kind string) string { return kindWords[kind] }

// section is a part of Settings: its name and the end of its address.
type section struct{ name, path string }

const settingsPage = "/admin/settings/"

var sections = map[string]section{
	"smtp":                  {"Email", settingsPage + "email"},
	"general_feedback":      {"General feedback", settingsPage + "general-feedback"},
	"platform_feedback":     {"Platform feedback", settingsPage + "platform-feedback"},
	"api_changes":           {"API changes", settingsPage + "api-changes"},
	"appdb_health":          {"Application databases", settingsPage + "application-databases"},
	"approval_queue_alert":  {"Approvals", settingsPage + "approvals-queue"},
	"connection_auth_alert": {"Connection sign-in", settingsPage + "connection-revocations"},
	"review_queue_alert":    {"Knowledge review", settingsPage + "knowledge-review"},
	"script_run_alert":      {"Failed runs", settingsPage + "run-failures"},
	"storage":               {"Storage", settingsPage + "storage"},
	"webhook_alert":         {"Webhooks", settingsPage + "webhooks"},
	"maps":                  {"Maps", settingsPage + "maps"},
	"sites":                 {"Sites", settingsPage + "sites"},
	"portal_embeds":         {"Embedded content", settingsPage + "embed-hosts"},
	"resources":             {"Resources", settingsPage + "resources"},
	"file_scan":             {"Virus scanner", settingsPage + "file-scanner"},
	keyPersonas:             {"Personas", settingsPage + "personas"},
	"access_requests":       {"Access requests", settingsPage + "access-requests"},
	"draft_limits":          {"Draft limits", settingsPage + "draft-limits"},
	keyCatalog:              {"Catalog scans", "/admin/catalog#settings"},
	// The order of the groups, whose key is no group's.
	"attribute_group/*": {"Attribute groups", settingsPage + "attributes"},
}

// integrationStart begins the key of an integration, whose name is a word of
// this program and not one a person gave.
const integrationStart = "integration/"

// logStart begins the key of a log (#3712), which is kept as a group of
// attributes, so its key begins like one of those.
const (
	groupStart = "attribute_group/"
	logStart   = groupStart + "log/"
)

// parts are the settings a deployment has several of, by the start of the key.
var parts = map[string]section{
	groupStart:       {"Attribute group", settingsPage + "attributes"},
	logStart:         {"Log", settingsPage + "logs"},
	"bot_check/":     {"Bot check", settingsPage + "bot-checks"},
	"channel/":       {"Channel", settingsPage + "channels"},
	integrationStart: {"Integration", settingsPage + "integrations"},
}

// Name is what a person calls the thing an entry is of. tool gives a tool's
// title.
func Name(kind, key string, tool func(string) string) string {
	switch kind {
	case Description, Instructions, HiddenTools:
		return kindWords[kind]
	case ToolText:
		return "Description of " + tool(ToolOf(key))
	case Connection:
		if _, name, ok := strings.Cut(key, "/"); ok {
			return name
		}
	case Setting:
		if s, name, ok := settingOf(key); ok {
			if s == parts[integrationStart] {
				name = plain(name)
			}
			return strings.TrimSpace(s.name + " " + name)
		}
		return plain(key)
	}
	return key
}

// settingOf is the part of Settings a key belongs to, and which one of it.
func settingOf(key string) (s section, name string, ok bool) {
	if s, ok = sections[key]; ok {
		return s, "", true
	}
	start := partOf(key)
	if start == "" {
		return section{}, "", false
	}
	return parts[start], strings.TrimPrefix(key, start), true
}

// partOf is how the key of one of several begins, the longest that fits, and ""
// for a key that is none of them.
func partOf(key string) string {
	out := ""
	for start := range parts {
		if len(start) > len(out) && strings.HasPrefix(key, start) {
			out = start
		}
	}
	return out
}

// Page is the address of the page a thing is set on, empty when it has none.
func Page(kind, key string) string {
	switch kind {
	case Description:
		return "/admin/description"
	case Instructions:
		return "/admin/agent-instructions"
	case HiddenTools:
		return "/admin/tools?f.st=hidden"
	case ToolText:
		return "/admin/tools?selected=" + url.QueryEscape(ToolOf(key))
	case Persona:
		return "/admin/personas?persona=" + url.QueryEscape(key)
	case Connection:
		if of, name, ok := strings.Cut(key, "/"); ok {
			return "/admin/connections?kind=" + url.QueryEscape(of) + "&name=" + url.QueryEscape(name)
		}
	case Setting:
		s, _, _ := settingOf(key)
		return s.path
	}
	return ""
}

// Found is what of the log one word of a search names: whole keys, starts of
// keys, kinds and changed fields.
type Found struct {
	Keys, Starts, Kinds, Fields []string
}

// Find is everything the words above say that has text in it, in any letters.
func Find(text string) Found {
	text = strings.ToLower(text)
	has := func(s string) bool { return strings.Contains(strings.ToLower(s), text) }
	out := Found{
		Keys:   keysOf(sections, func(s section) bool { return has(s.name) }),
		Starts: keysOf(parts, func(s section) bool { return has(s.name) }),
		Kinds:  keysOf(kindWords, has),
		Fields: keysOf(everyField(), func(words []string) bool { return slices.ContainsFunc(words, has) }),
	}
	if has(OtherFields) {
		out.Fields = append(out.Fields, configlog.OtherFields)
		slices.Sort(out.Fields)
	}
	return out
}

// keysOf is the keys whose value fits, in order.
func keysOf[V any](from map[string]V, fits func(V) bool) []string {
	var out []string
	for key, v := range from {
		if fits(v) {
			out = append(out, key)
		}
	}
	slices.Sort(out)
	return out
}
