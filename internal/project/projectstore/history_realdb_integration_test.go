//go:build integration

package projectstore

import (
	"context"
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

// TestHistoryRealDB (#3159): each thing a change changed is one row of the
// project's history, a change that changed nothing is none, and a tool call's
// is the agent's.
func TestHistoryRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	agent := mcpcontext.WithSource(ctx, mcpcontext.SourceMCP)
	s := New(db)
	lead := "priya@example.com"
	for _, id := range []string{"prj_a", "prj_b"} {
		require.NoError(t, s.Insert(ctx, &project.Project{ID: id, Name: id, Status: project.StatusActive, CreatedBy: lead},
			project.Member{Email: lead, Role: project.RoleLead, AddedBy: lead}))
	}
	assert.Equal(t, []string{"created priya@example.com"}, history(t, db, "prj_a"))

	change := project.Patch{Name: new("Acme website"), Description: new("New site"), Status: new(project.StatusArchived), Parent: new("prj_b")}
	_, err := s.Update(agent, "prj_a", change, "dana@example.com")
	require.NoError(t, err)
	_, err = s.Update(ctx, "prj_a", change, lead)
	require.NoError(t, err, "the same again")
	_, err = s.Update(ctx, "prj_a", project.Patch{Status: new(project.StatusActive)}, lead)
	require.NoError(t, err)
	sam := project.Member{ProjectID: "prj_a", Email: "Sam@example.com", Role: project.RoleMember, AddedBy: lead}
	for _, role := range []string{project.RoleMember, project.RoleMember, project.RoleViewer} {
		sam.Role = role
		_, err = s.SetMembers(ctx, []project.Member{sam})
		require.NoError(t, err)
	}
	for _, want := range []bool{true, false} {
		ok, err := s.RemoveMember(ctx, "prj_a", "sam@example.com", "", lead)
		require.NoError(t, err)
		assert.Equal(t, want, ok)
	}
	link := project.Link{ProjectID: "prj_a", Kind: project.KindApplication, ItemID: "booking", LinkedBy: lead}
	require.NoError(t, s.AddLink(ctx, link))
	require.NoError(t, s.AddLink(ctx, link), "linked already")
	for _, want := range []bool{true, false} {
		ok, err := s.RemoveLink(ctx, link, lead)
		require.NoError(t, err)
		assert.Equal(t, want, ok)
	}
	rel := project.Relation{A: "prj_b", B: "prj_a", Label: "same client", CreatedBy: lead}
	require.NoError(t, s.Relate(ctx, rel))
	require.NoError(t, s.Relate(ctx, rel), "related already")
	require.NoError(t, s.Unrelate(ctx, "prj_a", "prj_b", lead))
	require.NoError(t, s.Unrelate(ctx, "prj_a", "prj_b", lead), "not related")

	assert.Equal(t, []string{
		"created priya@example.com",
		"renamed agent for dana@example.com prj_a>Acme website",
		"described agent for dana@example.com",
		"archived agent for dana@example.com active>archived",
		"moved agent for dana@example.com project/prj_b >prj_b",
		"reopened priya@example.com archived>active",
		"member_added priya@example.com person/sam@example.com >member",
		"role_changed priya@example.com person/sam@example.com member>viewer",
		"member_removed priya@example.com person/sam@example.com viewer>",
		"linked priya@example.com application/booking",
		"unlinked priya@example.com application/booking",
		"related priya@example.com project/prj_b",
		"unrelated priya@example.com project/prj_b",
	}, history(t, db, "prj_a"))
	assert.Equal(t, []string{"created priya@example.com", "related priya@example.com project/prj_a", "unrelated priya@example.com project/prj_a"},
		history(t, db, "prj_b"))
	_, err = s.Update(ctx, "prj_none", project.Patch{}, lead)
	require.ErrorIs(t, err, project.ErrNotFound)
}

// TestHistoryFollowsRenamesRealDB: an event names an application by its name,
// and still names it after a rename, linked or not.
func TestHistoryFollowsRenamesRealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := New(db)
	require.NoError(t, s.Insert(ctx, &project.Project{ID: "prj_r", Name: "R", Status: project.StatusActive}, project.Member{Email: "p@example.com", Role: project.RoleLead}))
	for _, name := range []string{"kept", "gone"} {
		_, err := db.Exec(`INSERT INTO applications (id, name, owner_email, created_by) VALUES ($1, $2, 'p@example.com', 'p@example.com')`, "app_"+name, name)
		require.NoError(t, err)
		require.NoError(t, s.AddLink(ctx, project.Link{ProjectID: "prj_r", Kind: project.KindApplication, ItemID: name}))
	}
	_, err := s.RemoveLink(ctx, project.Link{ProjectID: "prj_r", Kind: project.KindApplication, ItemID: "gone"}, "")
	require.NoError(t, err)
	require.NoError(t, s.AddLink(ctx, project.Link{ProjectID: "prj_r", Kind: project.KindResourceFolder, ItemID: "global/briefs"}))
	_, err = db.Exec(`UPDATE applications SET name = name || '-2'`)
	require.NoError(t, err)
	_, err = db.Exec(`SELECT resource_folder_moved('global/briefs', 'global/plans')`)
	require.NoError(t, err)
	assert.Equal(t, []string{
		"created ", "linked  application/kept-2", "linked  application/gone-2", "unlinked  application/gone-2", "linked  resource_folder/global/plans",
	}, history(t, db, "prj_r"))
}

// history is a project's events as "action [agent for ]actor[ kind/id][ from>to]".
func history(t *testing.T, db *sql.DB, id string) []string {
	t.Helper()
	rows, err := db.Query(`
		SELECT action || ' ' || CASE WHEN by_agent THEN 'agent for ' ELSE '' END || actor
		    || CASE WHEN subject_id = '' THEN '' ELSE ' ' || subject_kind || '/' || subject_id END
		    || CASE WHEN from_value || to_value = '' THEN '' ELSE ' ' || from_value || '>' || to_value END
		  FROM project_events WHERE project_id = $1 ORDER BY id`, id)
	require.NoError(t, err)
	defer rows.Close() //nolint:errcheck // read-only
	out := []string{}
	for rows.Next() {
		var e string
		require.NoError(t, rows.Scan(&e))
		out = append(out, e)
	}
	require.NoError(t, rows.Err())
	return out
}
