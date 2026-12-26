//go:build integration

package projectwire

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

func as(t *testing.T, who string, roles ...string) context.Context {
	t.Helper()
	return access.ContextWithUser(t.Context(), &access.User{UserID: who, Email: who, Roles: roles})
}

func (m mounted) exec(q string, args ...any) {
	m.t.Helper()
	_, err := m.p.DB().ExecContext(m.t.Context(), q, args...)
	require.NoError(m.t, err, q)
}

// TestListsReadTheProjectsOfTheirReaderRealDB: every list of the portal asks
// the same hooks which projects its rows are in, and somebody who is not on a
// team learns nothing of the project from any of them.
func TestListsReadTheProjectsOfTheirReaderRealDB(t *testing.T) {
	m := mount(t)
	parent, _ := m.ask(priya, http.StatusCreated, http.MethodPost, "/projects", `{"name":"Stores"}`)["id"].(string)
	m.ask(priya, http.StatusOK, http.MethodPost, "/projects/"+parent+"/members", `{"members":[{"persona":"web-team","role":"member"}]}`)
	m.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) SELECT 'a' || n, $1, $1, 'File ' || n, 'text/csv', '', '' FROM generate_series(1, 501) n`, sam)
	m.exec(`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ($1, 'asset', 'a1', $2), ($1, 'asset', 'a501', $2)`, parent, priya)
	ids := make([]string, 501)
	for i := range ids {
		ids[i] = fmt.Sprintf("a%d", i+1)
	}

	rows, err := linkfilter.Rows(as(t, sam, "web"), project.KindAsset, ids)
	require.NoError(t, err)
	in := []project.Ref{{ID: parent, Name: "Stores", Status: project.StatusActive}}
	assert.Equal(t, in, rows["a1"].Projects)
	assert.Empty(t, rows["a2"].Projects)
	assert.Equal(t, in, rows["a501"].Projects, "the last of a long list has its projects too")
	rows, err = linkfilter.Rows(as(t, olga), project.KindAsset, []string{"a1"})
	require.NoError(t, err)
	assert.Empty(t, rows["a1"].Projects)

	names := func(ctx context.Context) string {
		p, err := linkfilter.ProjectsOf(ctx, project.KindAsset, "id")
		require.NoError(t, err)
		return fmt.Sprint(p.IDs())
	}
	assert.Equal(t, "["+parent+"]", names(as(t, sam, "web")))
	assert.Equal(t, "[]", names(as(t, olga)))

	open, err := linkfilter.Items(as(t, sam, "web"), project.KindAsset, []string{"a1", "gone"})
	require.NoError(t, err)
	require.Len(t, open, 1)
	assert.Equal(t, "File 1", open["a1"].Name)
	open, err = linkfilter.Items(as(t, olga), project.KindAsset, []string{"a1"})
	require.NoError(t, err)
	assert.Empty(t, open)

	// Nobody signed in: a list has no projects, and does not fail.
	assert.Equal(t, "[]", names(t.Context()))
	rows, err = linkfilter.Rows(t.Context(), project.KindAsset, []string{"a1"})
	require.NoError(t, err)
	assert.Empty(t, rows)
	open, err = linkfilter.Items(t.Context(), project.KindAsset, []string{"a1"})
	require.NoError(t, err)
	assert.Empty(t, open)

	require.NoError(t, m.p.DB().Close())
	_, err = linkfilter.Rows(as(t, sam, "web"), project.KindAsset, []string{"a1"})
	require.Error(t, err, "a failure is not a file in no project")
	_, err = linkfilter.ProjectsOf(as(t, sam, "web"), project.KindAsset, "id")
	require.Error(t, err)
}

// TestASiteIsTakenOutAndPutBackRealDB (#3317): the team loses the access the
// project gave it, and has it again when the site is put back; not when the
// site has another owner by then.
func TestASiteIsTakenOutAndPutBackRealDB(t *testing.T) {
	m := mount(t)
	id, _ := m.ask(priya, http.StatusCreated, http.MethodPost, "/projects", `{"name":"Harbor Street"}`)["id"].(string)
	m.exec(`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('st_1', 'harbor-street', $1, $1)`, priya)
	m.exec(`INSERT INTO project_links (project_id, kind, item_id, linked_by) VALUES ($1, 'site', 'harbor-street', $2)`, id, priya)
	sites := sitestore.New(m.p.DB())
	require.NoError(t, sites.SetTeamGrant(t.Context(), "st_1", &teamgrant.Grant{ProjectID: id, Level: "view", Environments: []string{}, GrantedBy: priya}))
	levels := func() []string {
		grants, err := sites.TeamGrants(t.Context(), "st_1")
		require.NoError(t, err)
		out := []string{}
		for _, g := range grants {
			out = append(out, g.ProjectID+" "+g.Level)
		}
		return out
	}
	takeOut := func() string {
		step, _ := m.ask(priya, http.StatusOK, http.MethodPost, "/projects/"+id+"/items/take-out", `{"kind":"site","id":"harbor-street"}`)["undo"].(map[string]any)
		require.Empty(t, levels())
		back, _ := step["id"].(string)
		return back
	}
	m.ask(priya, http.StatusOK, http.MethodPost, "/undo/"+takeOut(), "")
	assert.Equal(t, []string{id + " view"}, levels())

	step := takeOut()
	m.exec(`UPDATE sites SET owner_email = $1`, olga)
	m.ask(priya, http.StatusConflict, http.MethodPost, "/undo/"+step, "")
	assert.Empty(t, levels(), "a new owner gave the team nothing")
}
