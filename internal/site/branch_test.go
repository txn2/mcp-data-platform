package site

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBranch_ReadOnly pins #2893: a site that is no branch and an open branch
// take releases; an ended one says how it ended, when, and what to do instead.
func TestBranch_ReadOnly(t *testing.T) {
	var none *Branch
	require.NoError(t, none.ReadOnly())
	assert.False(t, none.Open())
	open := &Branch{Original: "marketing", Status: BranchOpen}
	require.NoError(t, open.ReadOnly())
	assert.True(t, open.Open())

	on := time.Date(2026, time.December, 18, 10, 0, 0, 0, time.UTC)
	released := &Branch{Original: "marketing", Status: BranchReleased, EndedAt: &on}
	assert.False(t, released.Open())
	require.EqualError(t, released.ReadOnly(),
		"this branch was released into marketing on December 18, 2026, so it is read-only: make the change in marketing, or start another branch of it")
	closed := &Branch{Original: "marketing", Status: BranchClosed}
	require.EqualError(t, closed.ReadOnly(), "this branch of marketing was closed, so it is read-only: start another branch of marketing")
}

func TestTotalSize(t *testing.T) {
	assert.Zero(t, TotalSize(nil))
	assert.Equal(t, int64(7), TotalSize([]File{{Size: 3}, {Size: 4}}))
}

func TestResolvePath(t *testing.T) {
	files := map[string]int{"index.html": 1, "about/index.html": 2, "team.html": 3}
	for _, tc := range []struct {
		path string
		dir  bool
		want int
		ok   bool
	}{
		{"/", true, 1, true},
		{"/about", true, 2, true},
		{"/about", false, 0, false},
		{"/team", false, 3, true},
		{"/team.html", false, 3, true},
		{"/nope", true, 0, false},
	} {
		got, ok := ResolvePath(files, tc.path, tc.dir)
		assert.Equal(t, tc.ok, ok, "%s dir=%v", tc.path, tc.dir)
		assert.Equal(t, tc.want, got, "%s dir=%v", tc.path, tc.dir)
	}
}

func TestMatchRedirect(t *testing.T) {
	rules := []Redirect{
		{From: "/old/", To: "/new/", Status: http.StatusMovedPermanently},
		{From: "/blog/*", To: "/news/:splat", Status: http.StatusFound},
	}
	for _, tc := range []struct {
		path, to string
		status   int
		ok       bool
	}{
		{"/old", "/new/", http.StatusMovedPermanently, true},
		{"/blog", "/news/", http.StatusFound, true},
		{"/blog/a/b", "/news/a/b", http.StatusFound, true},
		{"/blog/\\evil.example", "", 0, false},
		{"/blogs", "", 0, false},
	} {
		to, status, ok := MatchRedirect(rules, tc.path)
		assert.Equal(t, tc.ok, ok, tc.path)
		assert.Equal(t, tc.to, to, tc.path)
		assert.Equal(t, tc.status, status, tc.path)
	}
}
