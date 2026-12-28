//go:build integration

package linkfilter

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	sq "github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

func TestAListIsNarrowedToProjects_RealDB(t *testing.T) {
	db, ctx := testdb.New(t), context.Background()
	for _, id := range []string{"p1", "p2", "hidden"} {
		_, err := db.Exec(`INSERT INTO projects (id, name, created_by) VALUES ($1, $1, 'x@example.com')`, id)
		require.NoError(t, err)
	}
	for _, id := range []string{"a", "b", "c", "d"} {
		_, err := db.Exec(`INSERT INTO portal_assets (id, owner_id, name, content_type, s3_bucket, s3_key) VALUES ($1, 'u', $1, 'text/csv', '', '')`, id)
		require.NoError(t, err)
	}
	for item, in := range map[string]string{"a": "p1", "b": "p2", "c": "hidden"} {
		_, err := db.Exec(`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ($1, 'asset', $2, 'x')`, in, item)
		require.NoError(t, err)
	}
	t.Cleanup(func() { InstallTrees(nil) })
	InstallTrees(func(context.Context) ([][]project.Ref, error) {
		return [][]project.Ref{{{ID: "p1", Name: "Stores"}, {ID: "p2", Name: "North"}}, {{ID: "p2", Name: "North"}}}, nil
	})
	p, err := ProjectsOf(ctx, KindAsset, "portal_assets.id")
	require.NoError(t, err)
	list := listquery.SQL{
		From: "portal_assets", Reach: sq.Expr("TRUE"), Tie: "portal_assets.id",
		Filters: map[string]listquery.Filter{ProjectFilter: p.Filter()},
	}
	show := func(values ...string) []string {
		req := listquery.Request{Filters: map[string][]string{ProjectFilter: values}, Page: 1, PerPage: 50}
		q, err := list.Rows(req, "portal_assets.id")
		require.NoError(t, err)
		rows, err := q.RunWith(db).Query()
		require.NoError(t, err)
		defer rows.Close()
		out := []string{}
		for rows.Next() {
			var id string
			require.NoError(t, rows.Scan(&id))
			out = append(out, id)
		}
		return out
	}
	assert.Equal(t, []string{"a", "b"}, show("p1"), "with its sub-projects")
	assert.Equal(t, []string{"a"}, show("only:p1"))
	assert.Equal(t, []string{"b"}, show("p2"))
	assert.Equal(t, []string{"c", "d"}, show(InNone), "an item in a project the caller cannot open says nothing of it")
	assert.Equal(t, []string{"b", "c", "d"}, show("p2", InNone))

	req := listquery.Request{Filters: map[string][]string{ProjectFilter: {"hidden", "p2"}}, Page: 1, PerPage: 50}
	assert.True(t, p.Keep(&req), "a project the caller cannot open is dropped and reported")
	assert.Equal(t, []string{"p2"}, req.Filters[ProjectFilter])
	assert.False(t, p.Keep(&req))
	values, err := p.Count(ctx, db, list, req)
	require.NoError(t, err)
	assert.Equal(t, []listquery.Value{
		{Value: "p1", Label: "Stores", Count: 2},
		{Value: "only:p1", Label: "Only Stores itself", Count: 1},
		{Value: "p2", Label: "North", Count: 1},
		{Value: InNone, Label: "Not in a project", Count: 2},
	}, values)
}

func TestAttributesNarrowAList_RealDB(t *testing.T) {
	t.Cleanup(func() { InstallAttributes(nil) })
	var asked string
	answer := error(nil)
	InstallAttributes(func(_ context.Context, _ string, filter json.RawMessage) ([]string, error) {
		asked = string(filter)
		return []string{"a"}, answer
	})
	ask := func(query string) (string, []any, error) {
		c, err := Attributed(context.Background(), httptest.NewRequest("GET", "/x?"+query, nil), KindAsset, "id")
		if err != nil {
			return "", nil, err
		}
		return c.ToSql()
	}
	q, _, err := ask("q=x")
	require.NoError(t, err)
	assert.Equal(t, "TRUE", q)
	q, args, err := ask("attr=place.region:is:North")
	require.NoError(t, err)
	assert.Equal(t, "id = ANY(?::text[])", q)
	assert.Len(t, args, 1)
	assert.Equal(t, `["place.region:is:North"]`, asked)
	answer = &attribute.RefusedError{Msg: "no such attribute"}
	_, _, err = ask("attr=x.y:is:1")
	var refused *listquery.RefusedError
	require.ErrorAs(t, err, &refused)
	answer = errors.New("the database is away")
	_, _, err = ask("attr=x.y:is:1")
	require.Error(t, err)
	assert.NotErrorAs(t, err, &refused, "a failure is not the caller's mistake")
}

// A page counts to the project it was written in and to those it was added to,
// beside the other filters of its list.
func TestAnItemWrittenInAProject_RealDB(t *testing.T) {
	db := testdb.New(t)
	for _, q := range []string{
		`INSERT INTO projects (id, name, created_by) VALUES ('p1', 'Stores', 'x'), ('p2', 'Web', 'x')`,
		`INSERT INTO portal_knowledge_pages (id, slug, title, summary, body, tags, created_by, updated_by, project_id) VALUES
			('own', 'own', 'Own', '', '', '[]', 'ann', 'ann', 'p1'), ('added', 'added', 'Added', '', '', '[]', 'ben', 'ben', NULL), ('free', 'free', 'Free', '', '', '[]', 'ann', 'ann', NULL)`,
		`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ('p1', 'knowledge_page', 'added', 'x'), ('p2', 'knowledge_page', 'own', 'x')`,
	} {
		_, err := db.ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}
	t.Cleanup(func() { InstallTrees(nil) })
	InstallTrees(func(context.Context) ([][]project.Ref, error) {
		return [][]project.Ref{{{ID: "p1", Name: "Stores"}}, {{ID: "p2", Name: "Web"}}}, nil
	})
	p, err := ProjectsOf(t.Context(), project.KindKnowledgePage, "p.id")
	require.NoError(t, err)
	p.WithOwn("p.project_id", "(SELECT own.id FROM portal_knowledge_pages own WHERE own.project_id = ANY(?::text[]))")
	list := listquery.SQL{
		From: "portal_knowledge_pages p", Reach: sq.Expr("p.id IN ('own', 'added', 'free')"), Tie: "p.id",
		Filters: map[string]listquery.Filter{ProjectFilter: p.Filter(), "by": {Column: "p.created_by"}},
	}
	counts := func(filters map[string][]string) map[string]int {
		values, err := p.Count(t.Context(), db, list, listquery.Request{Filters: filters, Page: 1, PerPage: 50})
		require.NoError(t, err)
		out := map[string]int{}
		for _, v := range values {
			out[v.Value] = v.Count
		}
		return out
	}
	assert.Equal(t, map[string]int{"p1": 2, "p2": 1, InNone: 1}, counts(nil))
	assert.Equal(t, map[string]int{"p1": 1, "p2": 1, InNone: 1}, counts(map[string][]string{"by": {"ann"}, ProjectFilter: {"p2"}}), "the other filters narrow the numbers, its own does not")

	require.NoError(t, db.Close())
	_, err = p.Count(t.Context(), db, list, listquery.Request{Page: 1, PerPage: 50})
	require.Error(t, err, "a failure is not a list without projects")
}
