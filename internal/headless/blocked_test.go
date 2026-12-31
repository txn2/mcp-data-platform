package headless

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless/policynotes"
)

// TestShot_ListsWhatThePolicyStopped: only a page that asks has the browser
// report on its policy, and what it reports is in the Shot.
func TestShot_ListsWhatThePolicyStopped(t *testing.T) {
	const hash = "sha256-GfV6DSHIwBscRt0+xsa90g7kijNGkZeCo6CplpvNfis="
	issued := func(directive string) json.RawMessage {
		return json.RawMessage(`{"issue":{"details":{"contentSecurityPolicyIssueDetails":{"violatedDirective":"` + directive + `","contentSecurityPolicyViolationType":"kInlineViolation"}}}}`)
	}
	logged := json.RawMessage(`{"entry":{"source":"security","text":"Executing inline script violates the following Content Security Policy directive 'script-src 'self''. Either the 'unsafe-inline' keyword, a hash ('` + hash + `'), or a nonce ('nonce-...') is required to enable inline execution."}}`)

	_, calls, err := shotOf(t, looking(100, 100, nil, nil), Page{Address: "/", Ready: "x", Width: 100, Height: 100})
	require.NoError(t, err)
	assert.False(t, has(calls, "Audits.enable"))

	base := looking(100, 100, nil, nil)
	var fb *fakeBrowser
	fb = newFakeBrowser(t, func(c call) answer {
		if c.Method == "Page.navigate" {
			go func() {
				fb.emit("page1", "Audits.issueAdded", issued("script-src-elem"))
				fb.emit("page1", "Log.entryAdded", logged)
				fb.emit("someone-else", "Audits.issueAdded", issued("img-src"))
			}()
		}
		if c.Method == "Page.captureScreenshot" {
			fb.waitFor(func([]call) bool { return true })
		}
		return base(c)
	})
	got, err := New(fb.endpoint(), nil).Shot(t.Context(), Page{Address: "/", Ready: "x", Width: 100, Height: 100, ListBlocked: true, Quiet: 50e6, QuietMax: 200e6})
	require.NoError(t, err)
	assert.Equal(t, []policynotes.Blocked{{Directive: "script-src", Address: "inline", Count: 1, Hash: hash}}, got.Blocked)
}
