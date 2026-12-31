package policynotes

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listed shows an address of the page's own host by its path.
func listed(raw string) string { return strings.TrimPrefix(raw, "https://shop.example.com") }

// issued is an Audits.issueAdded event about a policy, and logged a
// Log.entryAdded one, as the pinned renderer writes them.
func issued(kind, directive, address string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"issue": map[string]any{"code": "ContentSecurityPolicyIssue", "details": map[string]any{"contentSecurityPolicyIssueDetails": map[string]any{
		"blockedURL": address, "violatedDirective": directive, "isReportOnly": false, "contentSecurityPolicyViolationType": kind,
	}}}})
	return raw
}

func logged(text string) json.RawMessage {
	raw, _ := json.Marshal(map[string]any{"entry": map[string]any{"source": "security", "level": "error", "text": text}})
	return raw
}

func inlineLogged(directive, hash string) json.RawMessage {
	const others = "'self' 'sha256-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA='"
	return logged("Executing inline script violates the following Content Security Policy directive '" + directive + " " + others + "'. Either the 'unsafe-inline' keyword, a hash ('" + hash + "'), or a nonce ('nonce-...') is required to enable inline execution. The action has been blocked.")
}

const (
	hashA = "sha256-GfV6DSHIwBscRt0+xsa90g7kijNGkZeCo6CplpvNfis="
	hashB = "sha256-FcQqt3aNlV7AZnGV4zkQRVeCeJOxbMPnQSx258L803E="
)

// TestNotes_EachThingIsListedOnce holds #3743: each thing is listed
// once, with the directive as the policy writes it, how often it was stopped,
// and for inline code the hash the browser gives.
func TestNotes_EachThingIsListedOnce(t *testing.T) {
	n := New(listed)
	n.Issue(issued("kInlineViolation", "script-src-elem", ""))
	n.Line(inlineLogged("script-src", hashA))
	n.Issue(issued("kURLViolation", "img-src", "https://pics.example.com/a.png?token=secret#x"))
	n.Line(logged(`Loading the image 'https://pics.example.com/a.png?token=secret' violates the following Content Security Policy directive: "default-src 'self'". The action has been blocked.`))
	n.Issue(issued("kURLViolation", "img-src", "https://pics.example.com/a.png?token=other"))
	n.Issue(issued("kInlineViolation", "style-src-attr", ""))
	n.Line(inlineLogged("default-src", hashB))
	n.Issue(issued("kInlineViolation", "script-src-elem", ""))
	n.Line(inlineLogged("script-src", hashA))
	n.Issue(issued("kInlineViolation", "script-src-attr", ""))
	n.Line(inlineLogged("script-src", "sha256-..."))
	n.Issue(issued("kEvalViolation", "script-src", ""))
	n.Issue(issued("kURLViolation", "connect-src", "https://shop.example.com/data.json?key=1"))
	n.Issue(issued("kURLViolation", "img-src", "data"))
	n.Issue(issued("kURLViolation", "form-action", "https://user:pw@forms.example.com/x"))

	assert.Equal(t, []Blocked{
		{Directive: "script-src", Address: "inline", Count: 2, Hash: hashA},
		{Directive: "default-src", Address: "inline", Count: 1, Hash: hashB, Attribute: true},
		{Directive: "script-src", Address: "inline", Count: 1, Attribute: true},
		{Directive: "default-src", Address: "https://pics.example.com/a.png", Count: 2},
		{Directive: "script-src", Address: "eval", Count: 1},
		{Directive: "default-src", Address: "/data.json", Count: 1},
		{Directive: "default-src", Address: "data:", Count: 1},
		{Directive: "form-action", Address: "https://forms.example.com/x", Count: 1},
	}, n.Report())
}

// TestNotes_WhatIsNotThePagesIsLeftOut: a policy that only reports, an
// issue or a log line about something else, what cannot be read, and whatever
// comes after the picture.
func TestNotes_WhatIsNotThePagesIsLeftOut(t *testing.T) {
	n := New(listed)
	n.Issue(json.RawMessage(strings.Replace(string(issued("kURLViolation", "img-src", "https://a.example.com/x")), `"isReportOnly":false`, `"isReportOnly":true`, 1)))
	n.Issue(json.RawMessage(`{"issue":{"code":"QuirksModeIssue","details":{}}}`))
	n.Issue(json.RawMessage(`{`))
	n.Line(json.RawMessage(`{`))
	n.Line(logged("Mixed Content: the page was loaded over HTTPS"))
	n.Line(json.RawMessage(`{"entry":{"source":"javascript","text":"Content Security Policy directive 'img-src'"}}`))
	n.Close()
	n.Issue(issued("kInlineViolation", "script-src-elem", ""))
	n.Line(inlineLogged("script-src", hashA))
	n.Issue(issued("kEvalViolation", "script-src", ""))
	assert.Nil(t, n.Report())
	assert.Empty(t, n.named)

	var none *Notes
	none.Issue(issued("kEvalViolation", "script-src", ""))
	none.Line(inlineLogged("script-src", hashA))
	none.Close()
	assert.Nil(t, none.Report())
}

// TestNotes_WithoutTheLog: a browser that logs nothing still has each
// thing listed, by the directive the issue names and with no hash.
func TestNotes_WithoutTheLog(t *testing.T) {
	n := New(listed)
	n.Issue(issued("kInlineViolation", "script-src-elem", ""))
	n.Issue(issued("kWasmEvalViolation", "script-src", ""))
	n.Issue(issued("kTrustedTypesSinkViolation", "require-trusted-types-for", ""))
	assert.Equal(t, []Blocked{
		{Directive: "script-src-elem", Address: "inline", Count: 1},
		{Directive: "script-src", Address: "wasm-eval", Count: 1},
		{Directive: "require-trusted-types-for", Address: "trusted-types", Count: 1},
	}, n.Report())
}

// TestNotes_AreBounded: a page that violates its policy without end fills no
// more than the bounds.
func TestNotes_AreBounded(t *testing.T) {
	n := New(listed)
	for i := range maxBlocked + 10 {
		n.Issue(issued("kURLViolation", "img-src", fmt.Sprintf("https://pics.example.com/%d", i)))
		n.Issue(issued("kInlineViolation", "script-src-elem", ""))
		n.Line(inlineLogged("script-src", hashA))
	}
	got := n.Report()
	require.Len(t, got, maxBlocked)
	assert.Equal(t, maxInlineBlocked, got[0].Count)
}
