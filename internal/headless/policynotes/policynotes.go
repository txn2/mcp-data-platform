// Package policynotes lists what a page's own Content-Security-Policy stopped
// (#3743), from what the browser reports over the DevTools protocol.
package policynotes

import (
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/txn2/mcp-data-platform/internal/headless/axe"
)

const (
	// maxBlocked bounds the different things listed, and maxInlineBlocked the
	// pieces of inline code whose hash is read: a page that violates its
	// policy in a loop fills no more than that.
	maxBlocked       = 1000
	maxInlineBlocked = 1000

	// What was stopped, where it is no address.
	blockedInline = "inline"
	blockedEval   = "eval"
	blockedWasm   = "wasm-eval"
	blockedType   = "trusted-types"
)

// Blocked is one thing the page's own Content-Security-Policy stopped
// (#3743).
type Blocked struct {
	// Directive is the policy's directive that stopped it, by the name the
	// policy writes it with where the browser says so: "default-src" for a
	// script stopped by a policy with no script-src.
	Directive string `json:"directive" example:"script-src"`
	// Address is the address that was stopped, without its query, or inline, eval, wasm-eval or trusted-types.
	Address string `json:"address" example:"inline"`
	// Count is how often it was stopped.
	Count int `json:"count" example:"1"`
	// Hash is, for an inline script or style, the hash that allows it: added
	// to the directive in single quotes. The browser gives none for an event
	// handler.
	Hash string `json:"hash,omitempty" example:"sha256-GfV6DSHIwBscRt0+xsa90g7kijNGkZeCo6CplpvNfis="`
	// Attribute is true for inline code in an attribute, an event handler or a
	// style attribute, which a hash allows only beside 'unsafe-hashes'.
	Attribute bool `json:"attribute,omitempty"`
}

// Notes is what the browser said of the page's own policy, in the order it said
// it. A nil one notes nothing.
//
// The browser reports a violation twice, both from one place and so in one
// order: as an issue (Audits.issueAdded), which has the directive and the
// address as fields, and as a line in the log (Log.entryAdded), the only place
// it writes the hash of inline code. The nth issue about inline code is
// therefore the nth line about it.
type Notes struct {
	// listed is a web address as the list shows it.
	listed func(string) string

	mu     sync.Mutex
	closed bool
	// inline is the directive of each issue about inline code, and lines what
	// the log said of each.
	inline []string
	lines  []inlineLine
	// found is every other thing stopped, once each, and at its place there.
	found []Blocked
	at    map[Blocked]int
	// named is each directive a log line names: the policy's own word.
	named map[string]bool
}

// inlineLine is what a log line says of inline code: its hash, and the
// directive that stopped it.
type inlineLine struct{ hash, directive string }

// New is an empty Notes, listed giving a web address as the list shows it.
func New(listed func(string) string) *Notes {
	return &Notes{listed: listed, at: map[Blocked]int{}, named: map[string]bool{}}
}

// policyIssue is the part of an Audits.issueAdded event that says what a
// policy stopped.
type policyIssue struct {
	Issue struct {
		Details struct {
			Policy *struct {
				BlockedURL string `json:"blockedURL"`
				Directive  string `json:"violatedDirective"`
				ReportOnly bool   `json:"isReportOnly"`
				Type       string `json:"contentSecurityPolicyViolationType"`
			} `json:"contentSecurityPolicyIssueDetails"`
		} `json:"details"`
	} `json:"issue"`
}

// Issue notes an Audits.issueAdded event.
func (n *Notes) Issue(params json.RawMessage) {
	var p policyIssue
	if n == nil || json.Unmarshal(params, &p) != nil || p.Issue.Details.Policy == nil {
		return
	}
	v := p.Issue.Details.Policy
	if v.ReportOnly || v.Directive == "" {
		return
	}
	directive := axe.Plain(v.Directive, maxDirective)
	inline, address := v.Type == "kInlineViolation", n.stopped(v.Type, v.BlockedURL)
	n.mu.Lock()
	defer n.mu.Unlock()
	switch {
	case n.closed:
	case !inline:
		n.found = countBlocked(n.found, n.at, Blocked{Directive: directive, Address: address, Count: 1})
	case len(n.inline) < maxInlineBlocked:
		n.inline = append(n.inline, directive)
	}
}

// stopped is what a violation of a kind is of, as the list shows it: a web
// address, or what the page's code tried.
func (n *Notes) stopped(kind, blockedURL string) string {
	switch kind {
	case "kEvalViolation":
		return blockedEval
	case "kWasmEvalViolation":
		return blockedWasm
	case "kURLViolation":
		return n.address(blockedURL)
	}
	return blockedType
}

// scriptSrc is the directive for scripts.
const scriptSrc = "script-src"

// maxDirective bounds a directive's name.
const maxDirective = 40

var (
	// policyLine is a log line about a policy, with the directive it names,
	// and hashIn the hash it gives for inline code, which is not one of those
	// the directive already has.
	policyLine = regexp.MustCompile(`Content Security Policy directive:? ["']([a-z-]{1,40})`)
	hashIn     = regexp.MustCompile(`a hash \('(sha(?:256|384|512)-[A-Za-z0-9+/_-]{40,90}={0,2})'\)`)
)

// inlineWords is in every log line about inline code and in no other: what
// would have allowed it.
const inlineWords = "'unsafe-inline'"

// Line notes a Log.entryAdded event.
func (n *Notes) Line(params json.RawMessage) {
	var p struct {
		Entry struct {
			Source string `json:"source"`
			Text   string `json:"text"`
		} `json:"entry"`
	}
	if n == nil || json.Unmarshal(params, &p) != nil || p.Entry.Source != "security" {
		return
	}
	m := policyLine.FindStringSubmatch(p.Entry.Text)
	if m == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if !n.closed {
		n.keep(p.Entry.Text, m[1])
	}
}

// keep notes the directive a log line names, and what the line says of inline
// code.
func (n *Notes) keep(text, directive string) {
	if n.named[directive] || len(n.named) < maxDirectives {
		n.named[directive] = true
	}
	if !strings.Contains(text, inlineWords) || len(n.lines) >= maxInlineBlocked {
		return
	}
	said := inlineLine{directive: directive}
	if h := hashIn.FindStringSubmatch(text); h != nil {
		said.hash = h[1]
	}
	n.lines = append(n.lines, said)
}

// maxDirectives bounds the directives noted: more than there are.
const maxDirectives = 50

// Close ends the noting: what is stopped after it is not the page's.
func (n *Notes) Close() {
	if n == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.closed = true
}

// Report is each thing the policy stopped, once, inline code first; nil for a
// page whose policy stopped nothing.
func (n *Notes) Report() []Blocked {
	if n == nil {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []Blocked
	at := map[Blocked]int{}
	for i, effective := range n.inline {
		b := Blocked{Directive: n.written(effective), Address: blockedInline, Count: 1, Attribute: strings.HasSuffix(effective, "-attr")}
		if i < len(n.lines) {
			b.Hash, b.Directive = n.lines[i].hash, n.lines[i].directive
		}
		out = countBlocked(out, at, b)
	}
	for _, b := range n.found {
		b.Directive = n.written(b.Directive)
		out = countBlocked(out, at, b)
	}
	return out
}

// countBlocked adds b to found, at being where each is: once, with how often.
func countBlocked(found []Blocked, at map[Blocked]int, b Blocked) []Blocked {
	key := b
	key.Count = 0
	if i, ok := at[key]; ok {
		found[i].Count += b.Count
		return found
	}
	if len(found) >= maxBlocked {
		return found
	}
	at[key] = len(found)
	return append(found, b)
}

// standIns are the directives that stand in for one a policy does not have, in
// their order. Each directive that ends in -src has default-src after them.
var standIns = map[string][]string{
	"script-src-elem": {scriptSrc}, "script-src-attr": {scriptSrc},
	"style-src-elem": {"style-src"}, "style-src-attr": {"style-src"},
	"worker-src": {"child-src", scriptSrc}, "frame-src": {"child-src"},
}

// written is the directive a violation of effective was stopped by, as the
// policy writes it: the first of it and what stands in for it that a log line
// named, and effective itself when none did.
func (n *Notes) written(effective string) string {
	for _, d := range slices.Concat([]string{effective}, standIns[effective], []string{"default-src"}) {
		if n.named[d] && (d == effective || strings.Contains(effective, "-src")) {
			return d
		}
	}
	return effective
}

// address is an address a policy stopped, as it is listed: without the query
// and the fragment, which can hold a token, and one that is no web address by
// its scheme alone.
func (n *Notes) address(raw string) string {
	raw, _, _ = strings.Cut(raw, "#")
	raw, _, _ = strings.Cut(raw, "?")
	u, err := url.Parse(raw)
	if err != nil {
		return "an address that cannot be read"
	}
	switch u.Scheme {
	case "http", "https", "ws", "wss":
		u.User = nil
		return n.listed(u.String())
	case "":
		// The browser names an address with no host by its scheme.
		return axe.Plain(strings.TrimSuffix(raw, ":"), maxDirective) + ":"
	}
	return axe.Plain(u.Scheme, maxDirective) + ":"
}
