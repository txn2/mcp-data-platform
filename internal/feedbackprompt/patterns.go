package feedbackprompt

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
)

// The patterns a session's calls are read for, each named in its audit label.
const (
	patternSimilarCalls   = "similar_calls"
	patternTruncated      = "truncated_results"
	patternDraftCycles    = "draft_cycles"
	patternWorkaround     = "workaround"
	patternQueryCorrected = "query_corrected"
)

// Thresholds are when a pattern is worth a line.
type Thresholds struct {
	// Window is how far back similar calls and draft cycles are counted.
	Window time.Duration
	// SimilarCalls is how many calls to one tool that differ only in the item
	// they act on make a pattern.
	SimilarCalls int
	// Truncated is how many results cut short in a session make a pattern.
	Truncated int
	// DraftCycles is how many drafts and patches of one script make a pattern.
	DraftCycles int
	// After is how many calls after a refusal a different tool's success
	// counts as a workaround, and the same query tool's as a correction.
	After int
}

// DefaultThresholds are the thresholds the platform runs with.
var DefaultThresholds = Thresholds{Window: 10 * time.Minute, SimilarCalls: 6, Truncated: 3, DraftCycles: 6, After: 3}

// maxRefs bounds how many calls a line names.
const maxRefs = 5

// identifierKeys are arguments that name the item a call acts on rather than
// what it does to it: two calls differing only in these do the same thing to
// different items. The session handle and purpose say nothing about either.
var identifierKeys = map[string]bool{
	"id": true, "asset_id": true, "collection_id": true, "resource_id": true, "page_id": true, "script_id": true,
	"name": true, "slug": true, "uri": true, "url": true, "ref": true, "path": true, "key": true, "table": true,
	"session_id": true, "purpose": true,
}

// queryTools are the tools whose failed-then-corrected statement can teach a
// convention about the data.
var queryTools = map[string]bool{"trino_query": true, "trino_execute": true, "trino_export": true, "graphql_query": true}

// neutralTools are looked up between real attempts; using one after a refusal
// is not a workaround.
var neutralTools = map[string]bool{
	"search": true, "fetch": true, "platform_info": true, "list_connections": true,
	"manage_feedback": true, "memory_capture": true, "memory_manage": true, "trino_describe_table": true, "trino_browse": true,
}

// draftCommands are manage_script commands one cycle of drafting a script is
// made of.
var draftCommands = map[string]bool{"run_draft": true, "patch": true, "update": true, "validate": true}

// fingerprint is what a session keeps of a call's arguments: a hash of what it
// does (every argument but the identifiers), and a hash of the script a
// manage_script draft command acts on. Neither holds a value.
func fingerprint(tool string, args json.RawMessage) (shape, subject string) {
	var m map[string]json.RawMessage
	if json.Unmarshal(args, &m) != nil {
		return digest(tool), ""
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var b strings.Builder
	_, _ = b.WriteString(tool)
	for _, k := range keys {
		if identifierKeys[k] {
			_, _ = b.WriteString("\x00" + k)
			continue
		}
		_, _ = b.WriteString("\x00" + k + "=" + string(m[k]))
	}
	if tool == "manage_script" && draftCommands[unquote(m["command"])] {
		subject = digest(unquote(m["name"]) + "\x00" + unquote(m["id"]) + "\x00" + unquote(m["script_id"]))
	}
	return digest(b.String()), subject
}

// unquote is a JSON string's value, "" for anything else.
func unquote(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// digest is a short hash.
func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// finding is a pattern found in a session: its name, the line that says so,
// and whether it is about the platform (else about the data).
type finding struct {
	name     string
	desc     string
	refs     []string
	platform bool
}

// detect is the first pattern the session's newest call completes that the
// session has not been told about. It changes nothing: the caller records the
// prompt with the store's give, which says whether another replica gave it first.
func (st *session) detect(th Thresholds) (finding, bool) {
	if len(st.calls) == 0 {
		return finding{}, false
	}
	last := st.calls[len(st.calls)-1]
	if last.refused {
		return finding{}, false
	}
	for _, f := range []func(call, Thresholds) (finding, bool){st.afterRefusal, st.similar, st.truncatedResults, st.draftCycles} {
		if got, ok := f(last, th); ok && !st.fired[got.name] {
			return got, true
		}
	}
	return finding{}, false
}

// afterRefusal is a refusal followed within After calls by a success: of the
// same query tool (the query was corrected), or of a different tool (a
// workaround).
func (st *session) afterRefusal(last call, th Thresholds) (finding, bool) {
	start := max(0, len(st.calls)-1-th.After)
	for i := len(st.calls) - 2; i >= start; i-- {
		prev := st.calls[i]
		if !prev.refused {
			continue
		}
		refs := []string{prev.ref, last.ref}
		if prev.tool == last.tool && queryTools[last.tool] {
			return finding{
				name: patternQueryCorrected, refs: refs,
				desc: fmt.Sprintf("this %s call worked after the one before it failed", last.tool),
			}, true
		}
		if prev.tool != last.tool && !neutralTools[prev.tool] && !neutralTools[last.tool] {
			return finding{
				name: patternWorkaround, refs: refs, platform: true,
				desc: fmt.Sprintf("%s was refused and you then used %s to get it done", prev.tool, last.tool),
			}, true
		}
		return finding{}, false
	}
	return finding{}, false
}

// similar is SimilarCalls calls to one tool within Window that differ only in
// the item they act on.
func (st *session) similar(last call, th Thresholds) (finding, bool) {
	refs := st.matching(last.at.Add(-th.Window), func(c call) bool { return c.tool == last.tool && c.shape == last.shape })
	if len(refs) < th.SimilarCalls {
		return finding{}, false
	}
	return finding{
		name: patternSimilarCalls, refs: refs, platform: true,
		desc: fmt.Sprintf("you made %d calls to %s that differ only in which item they act on", len(refs), last.tool),
	}, true
}

// truncatedResults is Truncated results cut short in the session.
func (st *session) truncatedResults(_ call, th Thresholds) (finding, bool) {
	refs := st.matching(time.Time{}, func(c call) bool { return c.truncated })
	if len(refs) < th.Truncated {
		return finding{}, false
	}
	return finding{
		name: patternTruncated, refs: refs, platform: true,
		desc: fmt.Sprintf("%d results in this session were cut short", len(refs)),
	}, true
}

// draftCycles is DraftCycles draft commands on one script within Window.
func (st *session) draftCycles(last call, th Thresholds) (finding, bool) {
	if last.subject == "" {
		return finding{}, false
	}
	refs := st.matching(last.at.Add(-th.Window), func(c call) bool { return c.subject == last.subject })
	if len(refs) < th.DraftCycles {
		return finding{}, false
	}
	return finding{
		name: patternDraftCycles, refs: refs, platform: true,
		desc: fmt.Sprintf("you have drafted and patched the same script %d times", len(refs)),
	}, true
}

// matching is the references of the successful calls since a moment that
// match.
func (st *session) matching(since time.Time, match func(call) bool) []string {
	var refs []string
	for _, c := range st.calls {
		if !c.refused && !c.at.Before(since) && match(c) {
			refs = append(refs, c.ref)
		}
	}
	return refs
}

// line is what a finding says to the agent, naming at most maxRefs of its
// calls; withPlatform adds where a platform lesson goes.
func (f finding) line(withPlatform bool) string {
	refs := f.cited()
	if f.platform {
		return "Platform note: " + f.desc + refs + ". If a tool, parameter, action or page would have saved you these steps, " +
			"post an improvement: manage_feedback action=create target_type=standalone topic=platform kind=improvement " +
			"with observed, proposal, benefit and these calls. A lesson about the data goes to memory_capture instead."
	}
	out := "Knowledge note: " + f.desc + refs + ". If the fix taught you something about the data (a convention, unit, " +
		"name or join), capture it with memory_capture, citing these calls."
	if withPlatform {
		out += " If the error should have told you, that is platform feedback: " + post + "."
	}
	return out
}

// cited is the finding's calls as references, newest last.
func (f finding) cited() string {
	refs := make([]string, 0, maxRefs)
	for _, r := range f.refs {
		if r != "" {
			refs = append(refs, refscheme.Call+r)
		}
	}
	if len(refs) > maxRefs {
		refs = refs[len(refs)-maxRefs:]
	}
	if len(refs) == 0 {
		return ""
	}
	return " (" + strings.Join(refs, ", ") + ")"
}
