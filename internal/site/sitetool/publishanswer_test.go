package sitetool

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rulesFiles is a site of n redirects and one header rule.
func rulesFiles(n int, extra string) []File {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "/old-%d /new-%d 301\n", i, i)
	}
	return []File{
		{Path: indexName, Content: new("<h1>" + extra + "</h1>")},
		{Path: "_redirects", Content: new(b.String() + extra)},
		{Path: "_headers", Content: new("/*\n  X-Frame-Options: DENY\n")},
	}
}

// TestPublish_AnswersWithRuleCounts holds #3172: a publish says how many rules
// the release has and which changed, and lists them all only when asked.
func TestPublish_AnswersWithRuleCounts(t *testing.T) {
	f := newFixture()
	call(t, f, admin(), Input{Command: CmdCreate, Name: siteName})
	first := call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Files: rulesFiles(400, "")})
	assert.EqualValues(t, 400, first["redirects"])
	assert.Len(t, first["redirects_added"], 400)
	assert.Len(t, first["headers_added"], 1)

	page := []File{{Path: indexName, Content: new("<h1>two</h1>")}}
	dry := call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Base: 1, Files: page, DryRun: true})
	out := call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Base: 1, Files: page})
	for name, got := range map[string]map[string]any{"dry run": dry, "publish": out} {
		assert.EqualValues(t, 400, got["redirects"], name)
		assert.EqualValues(t, 1, got["headers"], name)
		for _, list := range []string{"redirects_added", "redirects_removed", "headers_added", "headers_removed"} {
			assert.Equal(t, []any{}, got[list], "%s: %s", name, list)
		}
		rel, ok := got[fieldRelease].(map[string]any)
		require.True(t, ok, name)
		assert.NotContains(t, rel, "redirects", name)
		assert.NotContains(t, rel, "headers", name)
	}

	added := call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Base: 2, Files: []File{
		{Path: "_redirects", Content: rulesFiles(400, "/team /about 302\n")[1].Content},
		{Path: "_headers", Content: new("/*\n  X-Frame-Options: SAMEORIGIN\n")},
	}})
	assert.EqualValues(t, 401, added["redirects"])
	assert.Equal(t, []any{map[string]any{"from": "/team", "to": "/about", "status": float64(302)}}, added["redirects_added"])
	assert.Equal(t, []any{}, added["redirects_removed"])
	assert.Len(t, added["headers_added"], 1)
	assert.Len(t, added["headers_removed"], 1)

	same := call(t, f, admin(), Input{Command: CmdPublish, Site: siteName, Base: 3, Verbose: true, Files: []File{{Path: indexName, Content: new("<h1>two</h1>")}}})
	assert.Equal(t, true, same["unchanged"])
	rel, ok := same[fieldRelease].(map[string]any)
	require.True(t, ok)
	assert.Len(t, rel["redirects"], 401, "verbose lists every rule")
	assert.Len(t, rel["headers"], 1)
	assert.EqualValues(t, 401, same["redirects"])
}
