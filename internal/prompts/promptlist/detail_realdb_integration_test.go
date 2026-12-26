//go:build integration

package promptlist

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// The prompts of seed.
const (
	weekly   = "00000000-0000-0000-0000-000000000001"
	stock    = "00000000-0000-0000-0000-000000000002"
	monthly  = "00000000-0000-0000-0000-000000000003"
	opening  = "00000000-0000-0000-0000-000000000004"
	theirs   = "00000000-0000-0000-0000-000000000005"
	secretOf = "00000000-0000-0000-0000-000000000006"
)

var (
	priya  = Viewer{Email: "priya@example.com", Persona: "analyst"}
	jordan = Viewer{Email: "jordan@example.com", Persona: "store"}
	alex   = Viewer{Email: "alex@example.com", Everything: true, OpensAutomations: true}
)

func run(t *testing.T, db *sql.DB, queries ...string) {
	t.Helper()
	for _, q := range queries {
		_, err := db.ExecContext(context.Background(), q)
		require.NoError(t, err, q)
	}
}

func opened(t *testing.T, s *Store, v Viewer, id string) *Detail {
	t.Helper()
	d, err := s.Detail(context.Background(), v, id)
	require.NoError(t, err)
	return d
}

func TestWhatAPersonMayDoWithAPrompt_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	s := &Store{DB: db}
	for name, tc := range map[string]struct {
		who  Viewer
		id   string
		want Can
	}{
		"their own":                 {priya, weekly, Can{Edit: true, Share: true, Offer: true, History: true}},
		"their own, offered":        {jordan, stock, Can{Edit: true, Share: true, TakeBack: true, History: true}},
		"shared with them":          {priya, stock, Can{}},
		"their own, in the library": {jordan, opening, Can{Share: true, History: true}},
		"of the library":            {priya, monthly, Can{History: true}},
		"of the portal":             {priya, theirs, Can{}},
		"an administrator, offered": {alex, stock, Can{Edit: true, Decide: true, History: true}},
	} {
		d := opened(t, s, tc.who, tc.id)
		require.NotNil(t, d, name)
		assert.Equal(t, tc.want, d.Can, name)
	}
	for _, id := range []string{secretOf, "", "not-an-id"} {
		assert.Nil(t, opened(t, s, priya, id), id)
		got, err := s.Versions(context.Background(), priya, id, 0)
		require.NoError(t, err)
		assert.Nil(t, got, id)
	}
}

func TestThePageTellsEachWhatIsTheirs_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	run(t, db,
		`UPDATE prompt_versions SET arguments = '[{"name":"store","description":"Which"}]' WHERE status = 'draft'`,
		`UPDATE prompts SET refusal = 'Name the table', refused_by = 'alex@example.com', refused_at = NOW() WHERE name = 'stock'`,
		`UPDATE prompts SET superseded_by_id = '`+secretOf+`', superseded_by = 'secret' WHERE name = 'monthly'`,
		`UPDATE prompts SET superseded_by_id = '`+monthly+`', superseded_by = 'monthly' WHERE name = 'weekly'`)
	s := &Store{DB: db}

	page := opened(t, s, priya, monthly)
	assert.Equal(t, "x", page.Content)
	require.NotNil(t, page.Waiting)
	assert.Equal(t, 2, page.Waiting.Version)
	assert.Empty(t, page.Waiting.Content+page.Waiting.Note, "a text that waits is not everybody's")
	assert.Empty(t, page.Waiting.Arguments)
	assert.Nil(t, page.Replacement)
	assert.Empty(t, page.ReplacedBy, "nor is the name of a prompt they cannot open")
	page = opened(t, s, alex, monthly)
	assert.Equal(t, "y", page.Waiting.Content)
	assert.Equal(t, "Names five", page.Waiting.Note)
	assert.Equal(t, "store", page.Waiting.Arguments[0].Name)
	assert.Equal(t, &Link{ID: secretOf, Name: "secret", DisplayName: "Secret of Jordan"}, page.Replacement)
	assert.Equal(t, monthly, opened(t, s, priya, weekly).Replacement.ID)

	assert.Nil(t, opened(t, s, priya, stock).Refusal, "a refusal is the owner's to read")
	for _, who := range []Viewer{jordan, alex} {
		got := opened(t, s, who, stock).Refusal
		require.NotNil(t, got)
		assert.Equal(t, "Name the table", got.Reason)
		assert.Equal(t, "alex@example.com", got.By)
	}
}

func TestThePageNamesItsAutomations_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	run(t, db,
		`INSERT INTO scripts (id, name, display_name) VALUES ('30000000-0000-0000-0000-000000000001', 'nightly', 'Nightly report'), ('30000000-0000-0000-0000-000000000002', 'off', '')`,
		`UPDATE scripts SET status = 'active', enabled = name = 'nightly'`,
		`INSERT INTO script_schedules (script_id, cron_spec, timezone, next_run_at) SELECT id, '0 2 * * *', 'UTC', NOW() FROM scripts`,
		`INSERT INTO prompt_script_attachments (prompt_id, script_ref, position)
			SELECT '`+weekly+`', 'mcp:script:30000000-0000-0000-0000-00000000000' || n, n FROM generate_series(1, 3) n`)
	s := &Store{DB: db}
	who := priya
	who.OpensAutomations = true
	page := opened(t, s, who, weekly)
	require.Len(t, page.Automations, 3)
	assert.Zero(t, page.HiddenAutomations)
	assert.Equal(t, "Nightly report", page.Automations[0].Name)
	require.Len(t, page.Automations[0].Schedules, 1)
	assert.Contains(t, page.Automations[0].Schedules[0].Text, "Every day at 2:00 AM")
	assert.Equal(t, "off", page.Automations[1].Name)
	assert.Empty(t, page.Automations[1].Schedules, "one that is off does not start by itself")
	assert.True(t, page.Automations[2].Missing)

	page = opened(t, s, priya, weekly)
	assert.Equal(t, 2, page.HiddenAutomations, "without that section they are a number")
	require.Len(t, page.Automations, 1)
	assert.True(t, page.Automations[0].Missing)
}

func TestWhoReadsWhichVersion_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	run(t, db, `DELETE FROM prompt_versions`,
		`UPDATE prompts SET version = 2 WHERE name IN ('monthly', 'opening', 'weekly')`,
		`INSERT INTO prompt_versions (prompt_id, version, content, author, status, note, refused_by, refused_at, refusal)
			SELECT p.id, v.n, 'text ' || v.n, 'sam@example.com', v.status, 'note', CASE v.status WHEN 'rejected' THEN 'alex@example.com' ELSE '' END, NOW(), ''
			  FROM prompts p, (VALUES (1, 'applied'), (2, 'applied'), (3, 'rejected'), (4, 'superseded'), (5, 'draft')) v(n, status)
			 WHERE p.name IN ('monthly', 'opening', 'weekly')`)
	s := &Store{DB: db}
	states := func(who Viewer, id string) map[int]string {
		found, err := s.Versions(context.Background(), who, id, 0)
		require.NoError(t, err)
		out, last := map[int]string{}, 99
		for _, v := range found {
			assert.Less(t, v.Version, last, "the newest first")
			assert.Empty(t, v.Content, "a list has no texts")
			assert.Equal(t, v.Readable, v.Note != "", v.Version)
			if out[v.Version] = v.State; !v.Readable {
				out[v.Version] += ", closed"
			}
			last = v.Version
		}
		return out
	}
	every := map[int]string{1: "earlier", 2: "in_use", 3: "refused", 4: "not_used", 5: "waiting"}
	assert.Equal(t, every, states(alex, monthly))
	assert.Equal(t, every, states(priya, weekly))
	assert.Equal(t, map[int]string{1: "earlier", 2: "in_use", 5: "waiting, closed"}, states(priya, monthly), "what nobody was given is not told")
	mine := map[int]string{1: "earlier", 2: "in_use", 3: "refused", 4: "not_used", 5: "waiting, closed"}
	assert.Equal(t, mine, states(jordan, opening), "in the library a waiting text is an administrator's to read")

	one := func(who Viewer, id string, n int) VersionText {
		found, err := s.Versions(context.Background(), who, id, n)
		require.NoError(t, err)
		require.Len(t, found, 1)
		return found[0]
	}
	assert.Equal(t, "text 1", one(priya, monthly, 1).Content)
	assert.Equal(t, "text 5", one(alex, monthly, 5).Content)
	assert.Empty(t, one(priya, monthly, 5).Content)
	found, err := s.Versions(context.Background(), priya, monthly, 3)
	require.NoError(t, err)
	assert.Empty(t, found)
	_, err = s.Versions(context.Background(), priya, stock, 0)
	assert.ErrorIs(t, err, ErrNoHistory, "who was given a prompt gets what is in use")
}

func TestTheOrdersOfTheList_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	run(t, db, `UPDATE prompts SET updated_at = NOW() - (right(id::text, 1) || ' days')::interval, enabled = name <> 'stock'`,
		`UPDATE prompts SET requested_at = NOW() - INTERVAL '3 days' WHERE name = 'stock'`)
	s := &Store{DB: db, Runs: true}
	first := func(v Viewer, admin bool, query string) string {
		got := names(ask(t, s, v, admin, query))
		require.NotEmpty(t, got, query)
		return got[0]
	}
	for query, want := range map[string]string{
		"sort=changed": "secret", "sort=-changed": "weekly", "sort=-last_run": "weekly", "sort=-runs&f.use=recent": "weekly",
		"sort=owner": "portal-help", "sort=-tags": "monthly", "sort=status": "portal-help", "sort=collection": "secret",
		"sort=-asked": "monthly", "f.status=off": "stock", "sort=for&f.for=store": "opening",
	} {
		assert.Equal(t, want, first(alex, true, query), query)
	}
	run(t, db, `UPDATE prompts SET enabled = TRUE`)
	assert.Equal(t, []string{"weekly", "stock", "monthly", "portal-help"}, names(ask(t, s, priya, false, "group=collection&sort=-name")),
		"within a collection the order that was chosen holds")
	assert.Equal(t, []string{"stock"}, names(ask(t, s, jordan, false, "f.status=waiting")))
	assert.Equal(t, []string{"monthly"}, names(ask(t, s, priya, false, "f.use=old")))
	assert.Equal(t, "Not in a collection", ask(t, s, alex, true, "").Filters["collection"][0].Label)
}

func TestTheListIsNarrowedByProjectsAndAttributes_RealDB(t *testing.T) {
	db := testdb.New(t)
	seed(t, db)
	s := &Store{DB: db}
	t.Cleanup(func() { linkfilter.InstallTrees(nil); linkfilter.InstallRows(nil); linkfilter.InstallAttributes(nil) })
	stores := project.Ref{ID: "p1", Name: "Stores"}
	linkfilter.InstallTrees(func(context.Context) ([][]project.Ref, error) { return [][]project.Ref{{stores}}, nil })
	linkfilter.InstallRows(func(_ context.Context, _ string, ids []string) (map[string]linkfilter.Row, error) {
		assert.NotContains(t, ids, secretOf, "a prompt they cannot open is not asked for")
		return map[string]linkfilter.Row{weekly: {Projects: []project.Ref{stores}, Attributes: []linkfilter.RowAttribute{{Label: "Region"}}}}, nil
	})
	page := ask(t, s, priya, false, "f.project=p1")
	require.Equal(t, []string{"weekly"}, names(page))
	assert.Equal(t, []project.Ref{stores}, page.Items[0].Projects)
	assert.Len(t, page.Items[0].Attributes, 1)
	page = ask(t, s, priya, false, "f.project=closed")
	assert.Equal(t, []string{linkfilter.ProjectFilter}, page.Removed)
	assert.Len(t, page.Items, 4, "a project they cannot open narrows nothing")
	assert.Equal(t, []project.Ref{stores}, opened(t, s, priya, weekly).Projects)

	_, err := ReadAsked(httptest.NewRequest(http.MethodGet, "/x?attr=area.region%3DNorth", nil), false, false)
	require.Error(t, err, "a deployment without attributes says so")
	linkfilter.InstallAttributes(func(context.Context, string, json.RawMessage) ([]string, error) {
		return []string{monthly, secretOf}, nil
	})
	assert.Equal(t, []string{"monthly"}, names(ask(t, s, priya, false, "attr=area.region%3DNorth")))
}
