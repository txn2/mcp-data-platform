package sitecapture

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless/policynotes"
)

// TestCapture_SaysWhatThePagesPolicyStopped holds #3743: what the page's own
// policy stopped is in the answer with its directive and its hash, and in
// words in the notes; a page whose policy stopped nothing has neither.
func TestCapture_SaysWhatThePagesPolicyStopped(t *testing.T) {
	f, s := newFakes()
	got, err := s.Capture(as("x"), pat, Request{Site: "news"})
	require.NoError(t, err)
	assert.True(t, f.drawn[0].ListBlocked)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), "blocked")

	f.shot.Blocked = []policynotes.Blocked{
		{Directive: "script-src", Address: "inline", Count: 2, Hash: "sha256-abc="},
		{Directive: "img-src", Address: "https://pics.example.com/a.png", Count: 1},
		{Directive: "script-src", Address: "inline", Count: 1, Attribute: true},
		{Directive: "script-src", Address: "eval", Count: 1},
	}
	got, err = s.Capture(as("x"), pat, Request{Site: "news"})
	require.NoError(t, err)
	assert.Equal(t, f.shot.Blocked, got.Blocked)
	assert.Zero(t, got.BlockedMore)
	assert.Contains(t, got.Notes, "The page's own Content-Security-Policy stopped 4 different things, listed in blocked: "+
		"script-src stopped inline code 2 times, img-src stopped https://pics.example.com/a.png, script-src stopped inline code in an attribute, and 1 more.")
	assert.Contains(t, got.Notes, "To allow an inline script or style, add its hash, in single quotes, to that directive in the site's _headers file, or move the code to a file of the site.")
	assert.Len(t, got.Notes, 3)

	f.shot.Blocked = f.shot.Blocked[1:2]
	got, err = s.Capture(as("x"), pat, Request{Site: "news"})
	require.NoError(t, err)
	assert.Equal(t, []string{"The page's own Content-Security-Policy stopped one thing, listed in blocked: img-src stopped https://pics.example.com/a.png."}, got.Notes)
}

// TestCapture_ListsEachThingStoppedOnce: with several sizes a thing stopped at
// each is listed once, as often as at the size where it was stopped most, and
// the list ends at 50 with how many more there were.
func TestCapture_ListsEachThingStoppedOnce(t *testing.T) {
	f, s := newFakes()
	for i := range 200 {
		f.shot.Blocked = append(f.shot.Blocked, policynotes.Blocked{Directive: "img-src", Address: fmt.Sprintf("https://pics.example.com/%d.png", i), Count: 1})
	}
	got, err := s.Capture(as("x"), pat, Request{Site: "news", Sizes: []string{SizePhone, SizeDesktop}})
	require.NoError(t, err)
	assert.Len(t, got.Blocked, 50)
	assert.Equal(t, 150, got.BlockedMore)
	assert.Contains(t, got.Notes, "blocked lists the first 50; 150 more were stopped.")

	one := policynotes.Blocked{Directive: "img-src", Address: "/a.png"}
	at := func(n int) []policynotes.Blocked { b := one; b.Count = n; return []policynotes.Blocked{b} }
	assert.Equal(t, at(3), mergeBlocked(mergeBlocked(nil, at(1)), at(3)))
	assert.Equal(t, at(3), mergeBlocked(at(3), at(2)))
}
