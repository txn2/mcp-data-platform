package projecttool

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
)

// askedTimeline records what it was asked and answers one entry.
type askedTimeline struct{ q timeline.Query }

func (a *askedTimeline) List(_ context.Context, _ project.Actor, q timeline.Query) (*timeline.Page, error) {
	if q.Project != "prj" {
		return nil, project.ErrNotFound
	}
	a.q = q
	return &timeline.Page{NextCursor: "next", RunsKeptDays: 365, Entries: []timeline.Entry{
		{ID: "sd1", Kind: "site", Action: "promoted", Summary: "acme promoted to prod, release 14", Path: "/portal/sites/acme/releases/14"},
		{ID: "p1", Kind: "project", Action: "unlinked", Summary: "Unlinked a site"},
	}}, nil
}

// TestTimeline (#3159): the command reads each argument in every form its
// schema admits, and answers entries with the address each is opened at.
func TestTimeline(t *testing.T) {
	tool, _ := newTool(t)
	asked := &askedTimeline{}
	tool.Timeline, tool.PortalBase = asked, "https://platform.example.com/"
	priya := client(t, tool, project.Actor{Email: "priya@example.com"})
	for name, kinds := range map[string]any{
		"an array": []any{"site", "asset"}, "the array as a string": `["site", "asset"]`,
	} {
		out, text, failed := call(t, priya, map[string]any{
			"command": "timeline", "project": "prj", "kinds": kinds, "actions": "promoted", "actor": "dana@example.com",
			"from": "2026-12-01", "to": "2026-12-19", "include_sub_projects": true, "limit": 5, "cursor": "here",
		})
		require.False(t, failed, text)
		assert.Equal(t, timeline.Query{
			Project: "prj", Kinds: []string{"site", "asset"}, Actions: []string{"promoted"}, Actor: "dana@example.com",
			From: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC),
			IncludeSubProjects: true, Limit: 5, Cursor: "here",
		}, asked.q, name)
		assert.Equal(t, "next", out["next_cursor"])
		entries, _ := out["entries"].([]any)
		require.Len(t, entries, 2)
		first, _ := entries[0].(map[string]any)
		assert.Equal(t, "https://platform.example.com/portal/sites/acme/releases/14", first["portal_url"])
		assert.NotContains(t, entries[1], "portal_url")
	}
	_, text, failed := call(t, priya, map[string]any{"command": "timeline", "project": "prj", "kinds": ""})
	require.False(t, failed, text)
	assert.Empty(t, asked.q.Kinds)

	for want, args := range map[string]map[string]any{
		"from is a date (2026-12-19) or a time with its zone (2026-12-19T15:04:05Z)": {"project": "prj", "from": "yesterday"},
		`no project "other" that you are on the team of`:                             {"project": "other"},
	} {
		args["command"] = "timeline"
		_, text, failed = call(t, priya, args)
		assert.True(t, failed)
		assert.Equal(t, want, text)
	}
}
