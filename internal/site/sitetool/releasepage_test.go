package sitetool

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
)

// threeHundred gives the fixture's site 300 releases, newest first, with dev
// serving 300 and prod 290.
func threeHundred(t *testing.T, f *fixture) {
	t.Helper()
	st := stored(f)
	f.store.mu.Lock()
	defer f.store.mu.Unlock()
	rels := make([]site.Release, 0, 300)
	for n := 300; n >= 1; n-- {
		rels = append(rels, site.Release{ID: "rel_" + string(rune('a'+n%26)), SiteID: st.ID, Number: n})
	}
	f.store.releases[st.ID] = rels
	st.Environment(site.EnvDev).Release = 300
	st.Environment("prod").Release = 290
}

func numbers(t *testing.T, out map[string]any) []int {
	t.Helper()
	list, ok := out["releases"].([]any)
	require.True(t, ok, "%v", out)
	got := make([]int, 0, len(list))
	for _, r := range list {
		got = append(got, releaseNumber(t, r))
	}
	return got
}

// releaseNumber is the number of one entry of a releases answer.
func releaseNumber(t *testing.T, r any) int {
	t.Helper()
	m, ok := r.(map[string]any)
	require.True(t, ok, "%v", r)
	n, ok := m["number"].(float64)
	require.True(t, ok, "%v", m)
	return int(n)
}

// releases answers 20 at a time, newest first, with the total; offset and
// limit page it (#3091).
func TestReleases_PagesNewestFirstWithTheTotal(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	threeHundred(t, f)

	first := call(t, f, admin(), Input{Command: CmdReleases, Site: siteName})
	got := numbers(t, first)
	require.Len(t, got, 20)
	assert.Equal(t, 300, got[0])
	assert.Equal(t, 281, got[19])
	assert.EqualValues(t, 300, first["total"])
	assert.EqualValues(t, 20, first["limit"])

	paged := call(t, f, admin(), Input{Command: CmdReleases, Site: siteName, Offset: 20, Limit: 5})
	assert.Equal(t, []int{280, 279, 278, 277, 276}, numbers(t, paged))
	assert.EqualValues(t, 300, paged["total"])

	past := call(t, f, admin(), Input{Command: CmdReleases, Site: siteName, Offset: 400})
	assert.Equal(t, []any{}, past["releases"], "a page past the end is [], never null")
}

// Each release names the environments serving it now, and the next read
// follows a move.
func TestReleases_ServedBy(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	threeHundred(t, f)
	served := func(out map[string]any, n int) any {
		list, ok := out["releases"].([]any)
		require.True(t, ok, "%v", out)
		for _, r := range list {
			if releaseNumber(t, r) == n {
				m, _ := r.(map[string]any)
				return m["served_by"]
			}
		}
		t.Fatalf("release %d is not on the page", n)
		return nil
	}
	out := call(t, f, admin(), Input{Command: CmdReleases, Site: siteName})
	assert.Equal(t, []any{"dev"}, served(out, 300))
	assert.Equal(t, []any{"prod"}, served(out, 290))
	assert.Equal(t, []any{}, served(out, 299))

	f.store.mu.Lock()
	stored(f).Environment("prod").Release = 300
	f.store.mu.Unlock()
	out = call(t, f, admin(), Input{Command: CmdReleases, Site: siteName})
	assert.Equal(t, []any{"dev", "prod"}, served(out, 300))
	assert.Equal(t, []any{}, served(out, 290))
}

// A limit over 200 or below zero, or a negative offset, is refused naming the
// range, before the site is read.
func TestReleases_OutOfRangeIsRefused(t *testing.T) {
	f := newFixture()
	createSite(t, f)
	for _, in := range []Input{{Limit: 201}, {Limit: -1}, {Offset: -1}} {
		in.Command, in.Site = CmdReleases, siteName
		assert.Contains(t, refusal(t, f, admin(), in), "limit is 0 to 200 (0 or none is 20) and offset is 0 or more")
	}
	assert.Len(t, numbers(t, call(t, f, admin(), Input{Command: CmdReleases, Site: siteName, Limit: 200})), 0)
}
