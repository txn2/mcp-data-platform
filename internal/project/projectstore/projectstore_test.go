package projectstore

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
)

var errDB = errors.New("db down")

func mockStore(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return New(db), mock
}

var projectCols = []string{"id", "name", "description", "status", "parent_id", "brief_page_id", "created_by", "created_at", "updated_at", "page_order", "pinned_page_id"}

func projectRow() *sqlmock.Rows {
	return sqlmock.NewRows(projectCols).AddRow("prj_1", "Acme", "d", project.StatusActive, "", "kp_1", "priya@example.com", time.Now(), time.Now(), "{kp_9}", "kp_9")
}

func TestStore_ProjectRecord(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)

	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO projects").WillReturnRows(sqlmock.NewRows([]string{"created_at", "updated_at"}).AddRow(time.Now(), time.Now()))
	mock.ExpectExec("INSERT INTO project_members").WillReturnResult(sqlmock.NewResult(0, 1))
	recorded(mock, "prj_1", "created")
	mock.ExpectCommit()
	require.NoError(t, s.Insert(ctx, &project.Project{ID: "prj_1", Name: "Acme", Status: project.StatusActive}, project.Member{Email: "priya@example.com", Role: project.RoleLead}))

	mock.ExpectQuery("FROM projects WHERE id").WillReturnRows(projectRow())
	p, err := s.Get(ctx, "prj_1")
	require.NoError(t, err)
	assert.Equal(t, "Acme", p.Name)
	assert.Equal(t, []string{"kp_9"}, p.PageOrder)
	assert.Equal(t, "kp_9", p.PinnedPage)
	mock.ExpectQuery("FROM projects WHERE id").WillReturnRows(sqlmock.NewRows(projectCols))
	_, err = s.Get(ctx, "prj_x")
	require.ErrorIs(t, err, project.ErrNotFound)

	mock.ExpectQuery("WITH RECURSIVE up").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("prj_1").AddRow("prj_0"))
	chain, err := s.Chain(ctx, "prj_1")
	require.NoError(t, err)
	assert.Equal(t, []string{"prj_1", "prj_0"}, chain)

	mock.ExpectQuery("WITH RECURSIVE down").WillReturnRows(sqlmock.NewRows([]string{"h"}).AddRow(2))
	h, err := s.Height(ctx, "prj_1")
	require.NoError(t, err)
	assert.Equal(t, 2, h)

	mock.ExpectQuery("WITH RECURSIVE seen").WillReturnRows(projectRow())
	vis, err := s.Visible(ctx, "priya@example.com", []string{"strategist"})
	require.NoError(t, err)
	assert.Len(t, vis, 1)
	mock.ExpectQuery("FROM projects ORDER BY").WillReturnRows(projectRow())
	all, err := s.All(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)
	mock.ExpectQuery(`FROM projects WHERE parent_id = ANY\(\$1\)`).WithArgs(pq.Array([]string{"prj_0", "prj_9"})).WillReturnRows(projectRow())
	children, err := s.Children(ctx, []string{"prj_0", "prj_9"})
	require.NoError(t, err)
	require.Len(t, children, 1)
	assert.Equal(t, "prj_1", children[0].ID)

	mock.ExpectBegin()
	mock.ExpectQuery("FROM projects WHERE id = .* FOR UPDATE").WillReturnRows(projectRow())
	mock.ExpectQuery("UPDATE projects SET name").WillReturnRows(sqlmock.NewRows([]string{"updated_at"}).AddRow(time.Now()))
	recorded(mock, "prj_1", "renamed")
	mock.ExpectCommit()
	is, err := s.Update(ctx, "prj_1", project.Patch{Name: new("Acme web")}, "priya@example.com")
	require.NoError(t, err)
	assert.Equal(t, "Acme web", is.Name)
	mock.ExpectBegin()
	mock.ExpectQuery("FROM projects WHERE id = .* FOR UPDATE").WillReturnRows(sqlmock.NewRows(projectCols))
	mock.ExpectRollback()
	_, err = s.Update(ctx, "prj_1", project.Patch{Name: new("Acme web")}, "priya@example.com")
	require.ErrorIs(t, err, project.ErrNotFound)
	mock.ExpectExec("UPDATE projects SET brief_page_id").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.SetBrief(ctx, "prj_1", "kp_1"))
	mock.ExpectExec("UPDATE projects SET page_order").WithArgs("prj_1", pq.Array([]string{"kp_2"}), "kp_2").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.SetPageArrangement(ctx, "prj_1", []string{"kp_2"}, "kp_2"))
	mock.ExpectExec("UPDATE projects SET page_order").WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, s.SetPageArrangement(ctx, "prj_x", nil, ""), project.ErrNotFound)
	mock.ExpectExec("UPDATE projects SET page_order").WillReturnError(errors.New("down"))
	require.ErrorContains(t, s.SetPageArrangement(ctx, "prj_1", nil, ""), "record page order")

	mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"e"}).AddRow(false))
	kids, err := s.HasChildren(ctx, "prj_1")
	require.NoError(t, err)
	assert.False(t, kids)

	mock.ExpectBegin()
	heldWhole(mock)
	mock.ExpectExec("UPDATE portal_knowledge_pages SET deleted_at").WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("INSERT INTO deleted_projects").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM projects").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.Delete(ctx, "prj_1", "priya@example.com"))
	mock.ExpectBegin()
	heldWhole(mock)
	mock.ExpectExec("UPDATE portal_knowledge_pages SET deleted_at").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO deleted_projects").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("DELETE FROM projects").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	require.ErrorIs(t, s.Delete(ctx, "prj_x", "priya@example.com"), project.ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

// heldWhole expects the locks of a delete, in their order.
func heldWhole(mock sqlmock.Sqlmock) {
	for _, q := range []string{"pg_advisory_xact_lock", "FROM project_work WHERE project_id = .* FOR UPDATE", "FROM projects WHERE id = .* FOR UPDATE"} {
		mock.ExpectExec(q).WillReturnResult(sqlmock.NewResult(0, 1))
	}
}

// heldTeam expects the lock of a change of a team and the Lead it had.
func heldTeam(mock sqlmock.Sqlmock, lead string) {
	mock.ExpectQuery("SELECT name FROM projects WHERE id = .* FOR NO KEY UPDATE").WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("Acme website"))
	hasLead(mock, lead)
}

func hasLead(mock sqlmock.Sqlmock, lead string) {
	mock.ExpectQuery("FROM project_members WHERE project_id = .* AND role = 'lead'").WillReturnRows(sqlmock.NewRows([]string{"email"}).AddRow(lead))
}

// recorded expects one history row for a change, in the change's transaction.
func recorded(mock sqlmock.Sqlmock, projectID, action string) {
	recordedAll(mock, action, projectID)
}

// recordedAll expects one history row on each project for a change.
func recordedAll(mock sqlmock.Sqlmock, action string, projectIDs ...string) {
	some := sqlmock.AnyArg()
	actions := slices.Repeat([]string{action}, len(projectIDs))
	mock.ExpectExec("INSERT INTO project_events").WithArgs(`{"`+strings.Join(projectIDs, `","`)+`"}`, `{"`+strings.Join(actions, `","`)+`"}`, some, some, some, some, some, some, some, some, some, some, some, some).
		WillReturnResult(sqlmock.NewResult(0, 1))
}

func TestStore_TeamLinks(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)

	mock.ExpectQuery("FROM project_members").WillReturnRows(sqlmock.NewRows([]string{"project_id", "email", "persona", "role", "added_by", "added_at"}).
		AddRow("prj_1", "priya@example.com", "", project.RoleLead, "priya@example.com", time.Now()))
	m, err := s.Members(ctx, []string{"prj_1"})
	require.NoError(t, err)
	assert.Len(t, m["prj_1"], 1)
	addedAt := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	heldTeam(mock, "priya@example.com")
	mock.ExpectQuery("INSERT INTO project_members").WillReturnRows(sqlmock.NewRows([]string{"added_at", "role"}).AddRow(addedAt, nil))
	hasLead(mock, "priya@example.com")
	recorded(mock, "prj_1", "member_added")
	mock.ExpectCommit()
	added, err := s.SetMembers(ctx, []project.Member{{ProjectID: "prj_1", Email: "Sam@Example.com", Role: project.RoleMember}})
	require.NoError(t, err)
	assert.Equal(t, []time.Time{addedAt}, added, "the stored added_at is answered (#2973)")
	mock.ExpectBegin()
	heldTeam(mock, "priya@example.com")
	mock.ExpectQuery("DELETE FROM project_members").WillReturnRows(sqlmock.NewRows([]string{"role"}).AddRow(project.RoleMember))
	hasLead(mock, "priya@example.com")
	recorded(mock, "prj_1", "member_removed")
	mock.ExpectCommit()
	ok, err := s.RemoveMember(ctx, "prj_1", "sam@example.com", "", "priya@example.com")
	require.NoError(t, err)
	assert.True(t, ok)

	mock.ExpectQuery("FROM project_links").WillReturnRows(sqlmock.NewRows([]string{"project_id", "kind", "item_id", "linked_by", "linked_at"}).
		AddRow("prj_1", project.KindSite, "acme-web", "priya@example.com", time.Now()))
	links, err := s.Links(ctx, []string{"prj_1"})
	require.NoError(t, err)
	assert.Len(t, links, 1)
	mock.ExpectQuery("SELECT project_id FROM project_links").WillReturnRows(sqlmock.NewRows([]string{"project_id"}).AddRow("prj_1"))
	of, err := s.ProjectsOf(ctx, project.KindSite, "acme-web")
	require.NoError(t, err)
	assert.Equal(t, []string{"prj_1"}, of)
	mock.ExpectQuery("SELECT item_id, project_id FROM project_links").WillReturnRows(sqlmock.NewRows([]string{"item_id", "project_id"}).
		AddRow("acme-web", "prj_1").AddRow("acme-web", "prj_2").AddRow("docs", "prj_1"))
	many, err := s.ProjectsOfItems(ctx, project.KindSite, []string{"acme-web", "docs", "none"})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"acme-web": {"prj_1", "prj_2"}, "docs": {"prj_1"}}, many)
	mock.ExpectQuery("SELECT item_id, project_id FROM project_links").WillReturnRows(sqlmock.NewRows([]string{"item_id"}).AddRow("x"))
	_, err = s.ProjectsOfItems(ctx, project.KindSite, []string{"x"})
	require.Error(t, err, "a row that does not scan")
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO project_links").WillReturnResult(sqlmock.NewResult(0, 1))
	recorded(mock, "prj_1", "linked")
	mock.ExpectCommit()
	require.NoError(t, s.AddLink(ctx, project.Link{ProjectID: "prj_1", Kind: project.KindSite, ItemID: "acme-web"}))
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM project_links").WillReturnResult(sqlmock.NewResult(0, 1))
	recorded(mock, "prj_1", "unlinked")
	mock.ExpectCommit()
	ok, err = s.RemoveLink(ctx, project.Link{ProjectID: "prj_1", Kind: project.KindSite, ItemID: "acme-web"}, "priya@example.com")
	require.NoError(t, err)
	assert.True(t, ok)

	mock.ExpectQuery("FROM project_relations").WillReturnRows(sqlmock.NewRows([]string{"a", "b", "label", "label_other", "by"}).AddRow("prj_0", "prj_1", "same client", "", "priya@example.com"))
	rels, err := s.Relations(ctx, "prj_1")
	require.NoError(t, err)
	assert.Len(t, rels, 1)
	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO project_relations").WithArgs("prj_0", "prj_1", "x", "", "").WillReturnRows(sqlmock.NewRows([]string{"added"}).AddRow(true))
	recordedAll(mock, "related", "prj_1", "prj_0")
	mock.ExpectCommit()
	require.NoError(t, s.Relate(ctx, project.Relation{A: "prj_1", B: "prj_0", Label: "x"}))
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM project_relations").WithArgs("prj_0", "prj_1").WillReturnResult(sqlmock.NewResult(0, 1))
	recordedAll(mock, "unrelated", "prj_1", "prj_0")
	mock.ExpectCommit()
	require.NoError(t, s.Unrelate(ctx, "prj_1", "prj_0", "priya@example.com"))
	require.NoError(t, mock.ExpectationsWereMet())
}

// TestStore_Errors: every read and write says what failed.
func TestStore_Errors(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)
	mock.MatchExpectationsInOrder(false)
	for range 30 {
		mock.ExpectQuery(".*").WillReturnError(errDB)
		mock.ExpectExec(".*").WillReturnError(errDB)
	}
	for range 10 {
		mock.ExpectBegin()
		mock.ExpectRollback()
	}
	_, err := s.Get(ctx, "x")
	require.Error(t, err)
	_, err = s.Chain(ctx, "x")
	require.Error(t, err)
	_, err = s.Height(ctx, "x")
	require.Error(t, err)
	_, err = s.All(ctx)
	require.Error(t, err)
	_, err = s.Update(ctx, "", project.Patch{}, "")
	require.Error(t, err)
	require.Error(t, s.SetBrief(ctx, "x", "y"))
	_, err = s.HasChildren(ctx, "x")
	require.Error(t, err)
	_, err = s.Members(ctx, nil)
	require.Error(t, err)
	_, err = s.SetMembers(ctx, []project.Member{{}})
	require.Error(t, err)
	_, err = s.RemoveMember(ctx, "x", "", "", "")
	require.Error(t, err)
	_, err = s.Links(ctx, nil)
	require.Error(t, err)
	_, err = s.ProjectsOf(ctx, "site", "x")
	require.Error(t, err)
	_, err = s.ProjectsOfItems(ctx, "site", []string{"x"})
	require.Error(t, err)
	require.Error(t, s.AddLink(ctx, project.Link{}))
	_, err = s.RemoveLink(ctx, project.Link{ProjectID: "x", Kind: "site", ItemID: "y"}, "")
	require.Error(t, err)
	_, err = s.Relations(ctx, "x")
	require.Error(t, err)
	require.Error(t, s.Relate(ctx, project.Relation{A: "a", B: "b"}))
	require.Error(t, s.Unrelate(ctx, "a", "b", ""))
	require.Error(t, s.Insert(ctx, &project.Project{}, project.Member{}))
}

// A change whose history cannot be written is not made (#3159).
func TestStore_NoChangeWithoutItsHistory(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO project_links").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO project_events").WillReturnError(errDB)
	mock.ExpectRollback()
	require.ErrorIs(t, s.AddLink(ctx, project.Link{ProjectID: "prj_1", Kind: project.KindSite, ItemID: "acme-web"}), errDB)

	mock.ExpectBegin().WillReturnError(errDB)
	require.ErrorIs(t, s.AddLink(ctx, project.Link{}), errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}
