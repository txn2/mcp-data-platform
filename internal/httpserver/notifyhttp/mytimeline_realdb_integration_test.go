//go:build integration

package notifyhttp

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

const (
	minePath = "/api/v1/portal/my-timeline/"
	eve      = "eve@example.com"
)

// told puts notifications of eve's at times counted back from the 20th of
// December 2026, and one of somebody else's beside each.
func (f *listFixture) told(t *testing.T, category, payload string, ago time.Duration) {
	t.Helper()
	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC).Add(-ago)
	for who, body := range map[string]string{eve: payload, "ben@example.com": `{"kind":"asset","actor":"sam@example.com","item_title":"Salaries"}`} {
		_, err := f.db.Exec(`INSERT INTO notifications (recipient, category, payload, visible_at, status) VALUES ($1, $2, $3::jsonb, $4, 'inbox')`, who, category, body, at)
		require.NoError(t, err)
	}
}

func (f *listFixture) mineOf(t *testing.T, who, query string, header ...string) (l timeline.Lines, tab timeline.Table, o timeline.Offered) {
	t.Helper()
	for part, into := range map[string]any{"lines": &l, "table": &tab, "offered": &o} {
		require.Equal(t, http.StatusOK, f.send(t, http.MethodGet, who, minePath+part+query, nil, into, header...), part+query)
	}
	drawn := 0
	for _, r := range tab.Rows {
		for _, c := range r.Cells {
			drawn += c.Changes
		}
	}
	assert.Equal(t, []int{l.Total, l.Total, l.Total}, []int{l.Sum.Changes, tab.Sum.Changes, drawn}, "the drawing counts what the list has: %s", query)
	return l, tab, o
}

// december is eve's: five notifications of December, one of them on the budget of
// an item that is gone, and one of November.
func december(t *testing.T) *listFixture {
	t.Helper()
	f := newListFixture(t)
	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess {
		return knowledgepage.ProjectAccess{Projects: []string{"p1"}}
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	day := 24 * time.Hour
	f.told(t, "share", `{"kind":"asset","actor":"sam@example.com","item_id":"a/1","item_title":"Returns by region","link":"https://portal.example.com/portal/view/abc"}`, 0)
	f.told(t, "mention", `{"kind":"mention","actor":"sam@example.com","item_title":"Totals","message":"is a gift_card a sale?","event_id":"ev-1"}`, time.Hour)
	f.told(t, "budget", `{"kind":"budget","about":{"kind":"work_item","id":"gone"},"budget":{"percent":80,"of":"hours","used":"32h","budget":"40h","reference":"STO-12"}}`, 2*time.Hour)
	f.told(t, "script_run", `{"kind":"script_run","item_title":"Daily sales report","link":"/portal/automations/scr_1/runs/run_1"}`, 3*day)
	f.told(t, "comment", `{"kind":"comment","actor":"Lee@Example.com","item_title":"100% of stores","message":"done","link":"/portal/projects/p1/work/STO-3#comment-e1"}`, 6*day)
	f.told(t, "share", `{"kind":"prompt","actor":"sam@example.com","item_title":"Write a summary","link":"/portal/prompts/x"}`, 25*day)
	return f
}

func kindsOf(l timeline.Lines) []string {
	out := []string{}
	for _, line := range l.Lines {
		out = append(out, line.Kind)
	}
	return out
}

// TestMyTimeline_RealDB (#3598): each notification is one line, at its time and
// in the row of its kind, and opens what it is about.
func TestMyTimeline_RealDB(t *testing.T) {
	f := december(t)
	f.planned = "2027-01-15"
	l, tab, o := f.mineOf(t, eve, "?from=2026-12-14&to=2026-12-20&columns=7")
	assert.Equal(t, []string{"share", "mention", "script_run", "comment"}, kindsOf(l), "a budget on what is gone is nobody's to read")
	at := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	assert.WithinDuration(t, at, l.Lines[0].At, 0)
	assert.Equal(t, []timeline.Part{{Person: "sam@example.com"}, {Text: " "}, {Name: `shared “Returns by region” with you`, Path: "/portal/assets/a%2F1"}}, l.Lines[0].Said)
	assert.True(t, l.Lines[0].Whole)
	assert.Equal(t, "is a gift_card a sale?", l.Lines[1].Note)
	assert.Equal(t, "/portal/feedback?thread=th-1", l.Lines[1].Said[2].Path, "a conversation without an address of its own")
	assert.Equal(t, []timeline.Part{{Name: "Failed: Daily sales report", Path: "/portal/automations/scr_1/runs/run_1"}}, l.Lines[2].Said)
	assert.Equal(t, "/portal/projects/p1/work/STO-3#comment-e1", l.Lines[3].Said[len(l.Lines[3].Said)-1].Path)

	assert.Equal(t, "1d", tab.Step)
	assert.Len(t, tab.Cuts, 8)
	assert.Equal(t, []timeline.TableRow{
		{Kind: "share", Cells: []timeline.Cell{{Column: 6, Sum: timeline.Sum{Changes: 1}}}},
		{Kind: "comment", Cells: []timeline.Cell{{Column: 0, Sum: timeline.Sum{Changes: 1}}}},
		{Kind: "mention", Cells: []timeline.Cell{{Column: 6, Sum: timeline.Sum{Changes: 1}}}},
		{Kind: "script_run", Cells: []timeline.Cell{{Column: 3, Sum: timeline.Sum{Changes: 1}}}},
	}, tab.Rows)

	assert.Equal(t, []timeline.Count{{Value: "share", Count: 1}, {Value: "comment", Count: 1}, {Value: "mention", Count: 1}, {Value: "script_run", Count: 1}}, o.Kinds)
	assert.Equal(t, []timeline.Count{{Value: "-", Count: 1}, {Value: "lee@example.com", Count: 1}, {Value: "sam@example.com", Count: 2}}, o.People)
	assert.Equal(t, 5, o.All)
	assert.Equal(t, "2027-01-15", o.PlannedTo)
	assert.WithinDuration(t, at.AddDate(0, 0, -25), *o.First, 0)
	assert.WithinDuration(t, at.AddDate(0, 0, -25), *o.Before, 0)

	for query, want := range map[string][]string{
		"?kind=share&kind=comment":                 {"share", "comment", "share"},
		"?who=SAM@example.com":                     {"share", "mention", "share"},
		"?who=-":                                   {"script_run"},
		"?q=samuel":                                {"share", "mention", "share"},
		"?q=gift_card":                             {"mention"},
		"?q=giftxcard":                             {},
		"?q=100%25":                                {"comment"},
		"?q=salaries":                              {},
		"?q=sam+totals&kind=mention":               {"mention"},
		"?wrong=true":                              {},
		"?what=work:close":                         {},
		"?kind=share&from=2026-12-01":              {"share"},
		"?to=2026-12-20T12:00:00Z&kind=share":      {"share"},
		"?from=2026-12-20T12:00:00Z&tz=Asia/Tokyo": {"share"},
	} {
		l, _, o := f.mineOf(t, eve, query)
		assert.Equal(t, want, kindsOf(l), query)
		assert.Equal(t, len(want), l.Total, query)
		assert.NotEmpty(t, o.Kinds, "what there is to choose from stays: %s", query)
	}

	l, tab, _ = f.mineOf(t, eve, "?tz=America/New_York")
	assert.Equal(t, "2026-11-25T05:00:00Z", l.From.Format(time.RFC3339), "since the day of the first, where the reader is")
	assert.True(t, tab.Cuts[0].Equal(l.From))

	all, cursor := []string{}, ""
	for range 5 {
		var p timeline.Lines
		require.Equal(t, http.StatusOK, f.send(t, http.MethodGet, eve, minePath+"lines?limit=2&cursor="+cursor, nil, &p))
		for _, line := range p.Lines {
			all = append(all, line.ID)
		}
		if cursor = p.NextCursor; cursor == "" {
			break
		}
	}
	whole, _, _ := f.mineOf(t, eve, "")
	ids := []string{}
	for _, line := range whole.Lines {
		ids = append(ids, line.ID)
	}
	assert.Equal(t, ids, all, "page after page has each once")

	for _, query := range []string{"?from=2026-12-10&to=2026-12-01", "?from=soon", "?tz=Mars/Base", "?cursor=x", "?cursor=1.x"} {
		assert.Equal(t, http.StatusBadRequest, f.send(t, http.MethodGet, eve, minePath+"lines"+query, nil, nil), query)
	}
	assert.Equal(t, http.StatusUnauthorized, f.send(t, http.MethodGet, "", minePath+"lines", nil, nil))
}

// TestMyTimelineOfNobodyElse_RealDB: nothing of another person's, nothing that
// has not arrived, nothing of a conversation without the Feedback area, and
// nothing of a project the reader has left is listed, counted or offered.
func TestMyTimelineOfNobodyElse_RealDB(t *testing.T) {
	f := newListFixture(t)
	l, tab, o := f.mineOf(t, "nobody@example.com", "?q=")
	assert.Equal(t, timeline.Lines{Lines: []timeline.Line{}, Period: l.Period}, l)
	assert.Empty(t, tab.Rows)
	assert.Equal(t, timeline.Offered{Period: o.Period, Kinds: []timeline.Count{}, What: []timeline.Count{}, People: []timeline.Count{}}, o)

	ann := func(want []string, all int, why string, header ...string) {
		t.Helper()
		l, _, o := f.mineOf(t, "ann@example.com", "", header...)
		assert.Equal(t, want, kindsOf(l), why)
		assert.Equal(t, all, o.All, why)
		assert.Len(t, o.Kinds, all, why)
	}
	ann([]string{"share", "mention", "channel"}, 3, "one of the next half hour and Ben's are not hers yet")
	ann([]string{"share", "channel"}, 2, "without the Feedback area", "X-Less")

	projects := []string{"p1"}
	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess {
		return knowledgepage.ProjectAccess{Projects: projects}
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	for _, q := range []string{
		`INSERT INTO projects (id, name, created_by) VALUES ('p1', 'Stores', 'x')`,
		`INSERT INTO portal_knowledge_pages (id, slug, title, body, project_id) VALUES ('kp1', 'kp1', 'Order the tills', '', 'p1')`,
		`INSERT INTO portal_threads (id, kind, target_type, knowledge_page_id, author_id, author_email) VALUES ('th-2', 'comment', 'knowledge_page', 'kp1', 'sam', 'sam@example.com')`,
		`INSERT INTO notifications (recipient, category, payload, visible_at, status) VALUES
			('ann@example.com', 'comment', '{"kind":"comment","item_id":"th-2","item_title":"Order the tills","message":"the price is agreed"}', NOW(), 'inbox')`,
	} {
		_, err := f.db.Exec(q)
		require.NoError(t, err)
	}
	ann([]string{"comment", "share", "mention", "channel"}, 4, "on the team")
	projects = []string{}
	ann([]string{"share", "mention", "channel"}, 3, "taken off the team")
}

// TestMyTimelineOfAQuarter_RealDB (#3598): 5,000 notifications of 90 days, among
// 50,000 of others, are drawn, listed, offered and searched in under a second.
func TestMyTimelineOfAQuarter_RealDB(t *testing.T) {
	f := newListFixture(t)
	knowledgepage.SetProjectScope(func(context.Context) knowledgepage.ProjectAccess {
		return knowledgepage.ProjectAccess{Projects: []string{"p1"}}
	})
	t.Cleanup(func() { knowledgepage.SetProjectScope(nil) })
	for who, n := range map[string]int{"'" + eve + "'": 5000, "'p' || i % 100 || '@example.com'": 50000} {
		_, err := f.db.Exec(`INSERT INTO notifications (recipient, category, payload, visible_at, status)
			SELECT `+who+`, (ARRAY['share','comment','mention','script_run','approval'])[i % 5 + 1],
			       jsonb_build_object('kind', (ARRAY['asset','comment','mention','script_run','approval_request'])[i % 5 + 1], 'actor', 'p' || i % 40 || '@example.com', 'item_title', 'Report ' || i, 'message', repeat('What it says. ', 20), 'item_id', 'x' || i),
			       NOW() - i * (INTERVAL '90 days' / $1), 'inbox' FROM generate_series(1, $1) i`, n)
		require.NoError(t, err)
	}
	quarter := "?from=" + time.Now().AddDate(0, 0, -91).UTC().Format(time.DateOnly)
	for _, analyzed := range []bool{false, true} {
		if analyzed {
			_, err := f.db.Exec("ANALYZE")
			require.NoError(t, err)
		}
		for part, into := range map[string]any{"table": &timeline.Table{}, "lines": &timeline.Lines{}, "offered": &timeline.Offered{}, "lines ": &timeline.Lines{}} {
			path := minePath + part + quarter
			if part == "lines " {
				path = minePath + "lines" + quarter + "&q=report+4999"
			}
			began := time.Now()
			require.Equal(t, http.StatusOK, f.send(t, http.MethodGet, eve, path, nil, into))
			took := time.Since(began)
			t.Logf("%s, analyzed %t: %v", path, analyzed, took)
			assert.Less(t, took, time.Second, "%s, analyzed %t", path, analyzed)
			if page, ok := into.(*timeline.Lines); ok {
				assert.Equal(t, map[bool]int{false: 5000, true: 1}[part == "lines "], page.Total, path)
			}
		}
	}
}
