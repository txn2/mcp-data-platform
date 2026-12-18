package project

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var errDB = errors.New("db down")

func mockStore(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	return NewStore(db), mock
}

var projectCols = []string{"id", "name", "description", "status", "parent_id", "brief_page_id", "created_by", "created_at", "updated_at", "page_order", "pinned_page_id"}

func projectRow() *sqlmock.Rows {
	return sqlmock.NewRows(projectCols).AddRow("prj_1", "Acme", "d", StatusActive, "", "kp_1", "priya@example.com", time.Now(), time.Now(), "{kp_9}", "kp_9")
}

func TestStore_ProjectRecord(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)

	mock.ExpectBegin()
	mock.ExpectQuery("INSERT INTO projects").WillReturnRows(sqlmock.NewRows([]string{"created_at", "updated_at"}).AddRow(time.Now(), time.Now()))
	mock.ExpectExec("INSERT INTO project_members").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.Insert(ctx, &Project{ID: "prj_1", Name: "Acme", Status: StatusActive}, Member{Email: "priya@example.com", Role: RoleLead}))

	mock.ExpectQuery("FROM projects WHERE id").WillReturnRows(projectRow())
	p, err := s.Get(ctx, "prj_1")
	require.NoError(t, err)
	assert.Equal(t, "Acme", p.Name)
	assert.Equal(t, []string{"kp_9"}, p.PageOrder)
	assert.Equal(t, "kp_9", p.PinnedPage)
	mock.ExpectQuery("FROM projects WHERE id").WillReturnRows(sqlmock.NewRows(projectCols))
	_, err = s.Get(ctx, "prj_x")
	require.ErrorIs(t, err, ErrNotFound)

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

	mock.ExpectQuery("UPDATE projects SET name").WillReturnRows(sqlmock.NewRows([]string{"updated_at"}).AddRow(time.Now()))
	require.NoError(t, s.Update(ctx, p))
	mock.ExpectQuery("UPDATE projects SET name").WillReturnRows(sqlmock.NewRows([]string{"updated_at"}))
	require.ErrorIs(t, s.Update(ctx, p), ErrNotFound)
	mock.ExpectExec("UPDATE projects SET brief_page_id").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.SetBrief(ctx, "prj_1", "kp_1"))
	mock.ExpectExec("UPDATE projects SET page_order").WithArgs("prj_1", pq.Array([]string{"kp_2"}), "kp_2").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.SetPageArrangement(ctx, "prj_1", []string{"kp_2"}, "kp_2"))
	mock.ExpectExec("UPDATE projects SET page_order").WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, s.SetPageArrangement(ctx, "prj_x", nil, ""), ErrNotFound)
	mock.ExpectExec("UPDATE projects SET page_order").WillReturnError(errors.New("down"))
	require.ErrorContains(t, s.SetPageArrangement(ctx, "prj_1", nil, ""), "record page order")

	mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows([]string{"e"}).AddRow(false))
	kids, err := s.HasChildren(ctx, "prj_1")
	require.NoError(t, err)
	assert.False(t, kids)

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE portal_knowledge_pages SET deleted_at").WillReturnResult(sqlmock.NewResult(0, 2))
	mock.ExpectExec("DELETE FROM projects").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.Delete(ctx, "prj_1"))
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE portal_knowledge_pages SET deleted_at").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("DELETE FROM projects").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectRollback()
	require.ErrorIs(t, s.Delete(ctx, "prj_x"), ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStore_TeamFieldsLinks(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)

	mock.ExpectQuery("FROM project_members").WillReturnRows(sqlmock.NewRows([]string{"project_id", "email", "persona", "role", "added_by", "added_at"}).
		AddRow("prj_1", "priya@example.com", "", RoleLead, "priya@example.com", time.Now()))
	m, err := s.Members(ctx, []string{"prj_1"})
	require.NoError(t, err)
	assert.Len(t, m["prj_1"], 1)
	addedAt := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery("INSERT INTO project_members").WillReturnRows(sqlmock.NewRows([]string{"added_at"}).AddRow(addedAt))
	added, err := s.SetMember(ctx, Member{ProjectID: "prj_1", Email: "Sam@Example.com", Role: RoleMember})
	require.NoError(t, err)
	assert.Equal(t, addedAt, added, "the stored added_at is answered (#2973)")
	mock.ExpectExec("DELETE FROM project_members").WillReturnResult(sqlmock.NewResult(0, 1))
	ok, err := s.RemoveMember(ctx, "prj_1", "sam@example.com", "")
	require.NoError(t, err)
	assert.True(t, ok)

	mock.ExpectQuery("FROM project_fields").WillReturnRows(sqlmock.NewRows([]string{"id", "label", "type", "required", "visibility", "help", "options", "position", "show_in_lists", "created_at", "updated_at"}).
		AddRow("fld_1", "Stage", FieldChoice, true, VisibleTeam, "", []byte(`["Build"]`), 0, true, time.Now(), time.Now()))
	fields, err := s.Fields(ctx)
	require.NoError(t, err)
	assert.Equal(t, []string{"Build"}, fields[0].Options)
	assert.True(t, fields[0].ShowInLists)
	mock.ExpectQuery("INSERT INTO project_fields").WillReturnRows(sqlmock.NewRows([]string{"created_at", "updated_at"}).AddRow(time.Now(), time.Now()))
	require.NoError(t, s.SaveField(ctx, &Field{ID: "fld_1", Label: "Stage", Type: FieldChoice, Options: []string{"Build"}}, "admin@example.com"))
	mock.ExpectExec("DELETE FROM project_fields").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.DeleteField(ctx, "fld_1"))
	mock.ExpectQuery("SELECT COUNT").WillReturnRows(sqlmock.NewRows([]string{"n"}).AddRow(3))
	n, err := s.FieldUses(ctx, "fld_1", "Build")
	require.NoError(t, err)
	assert.Equal(t, 3, n)

	mock.ExpectQuery("FROM project_field_values").WillReturnRows(sqlmock.NewRows([]string{"field_id", "value"}).AddRow("fld_1", "Build"))
	vals, err := s.Values(ctx, "prj_1")
	require.NoError(t, err)
	assert.Equal(t, "Build", vals["fld_1"])
	mock.ExpectBegin()
	mock.ExpectExec("INSERT INTO project_field_values").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE projects SET updated_at").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.SetValues(ctx, "prj_1", map[string]string{"fld_1": "Build"}, "priya@example.com"))
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM project_field_values").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("UPDATE projects SET updated_at").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.SetValues(ctx, "prj_1", map[string]string{"fld_1": ""}, "priya@example.com"))

	mock.ExpectQuery("FROM project_links").WillReturnRows(sqlmock.NewRows([]string{"project_id", "kind", "item_id", "linked_by", "linked_at"}).
		AddRow("prj_1", KindSite, "acme-web", "priya@example.com", time.Now()))
	links, err := s.Links(ctx, []string{"prj_1"})
	require.NoError(t, err)
	assert.Len(t, links, 1)
	mock.ExpectQuery("SELECT project_id FROM project_links").WillReturnRows(sqlmock.NewRows([]string{"project_id"}).AddRow("prj_1"))
	of, err := s.ProjectsOf(ctx, KindSite, "acme-web")
	require.NoError(t, err)
	assert.Equal(t, []string{"prj_1"}, of)
	mock.ExpectQuery("SELECT item_id, project_id FROM project_links").WillReturnRows(sqlmock.NewRows([]string{"item_id", "project_id"}).
		AddRow("acme-web", "prj_1").AddRow("acme-web", "prj_2").AddRow("docs", "prj_1"))
	many, err := s.ProjectsOfItems(ctx, KindSite, []string{"acme-web", "docs", "none"})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"acme-web": {"prj_1", "prj_2"}, "docs": {"prj_1"}}, many)
	mock.ExpectQuery("SELECT item_id, project_id FROM project_links").WillReturnRows(sqlmock.NewRows([]string{"item_id"}).AddRow("x"))
	_, err = s.ProjectsOfItems(ctx, KindSite, []string{"x"})
	require.Error(t, err, "a row that does not scan")
	mock.ExpectExec("INSERT INTO project_links").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.AddLink(ctx, Link{ProjectID: "prj_1", Kind: KindSite, ItemID: "acme-web"}))
	mock.ExpectExec("DELETE FROM project_links").WillReturnResult(sqlmock.NewResult(0, 1))
	ok, err = s.RemoveLink(ctx, "prj_1", KindSite, "acme-web")
	require.NoError(t, err)
	assert.True(t, ok)

	mock.ExpectQuery("FROM project_relations").WillReturnRows(sqlmock.NewRows([]string{"a", "b", "label", "by"}).AddRow("prj_0", "prj_1", "same client", "priya@example.com"))
	rels, err := s.Relations(ctx, "prj_1")
	require.NoError(t, err)
	assert.Len(t, rels, 1)
	mock.ExpectExec("INSERT INTO project_relations").WithArgs("prj_0", "prj_1", "x", "").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Relate(ctx, Relation{A: "prj_1", B: "prj_0", Label: "x"}))
	mock.ExpectExec("DELETE FROM project_relations").WithArgs("prj_0", "prj_1").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Unrelate(ctx, "prj_1", "prj_0"))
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
	mock.ExpectBegin().WillReturnError(errDB)
	_, err := s.Get(ctx, "x")
	require.Error(t, err)
	_, err = s.Chain(ctx, "x")
	require.Error(t, err)
	_, err = s.Height(ctx, "x")
	require.Error(t, err)
	_, err = s.All(ctx)
	require.Error(t, err)
	require.Error(t, s.Update(ctx, &Project{}))
	require.Error(t, s.SetBrief(ctx, "x", "y"))
	_, err = s.HasChildren(ctx, "x")
	require.Error(t, err)
	_, err = s.Members(ctx, nil)
	require.Error(t, err)
	_, err = s.SetMember(ctx, Member{})
	require.Error(t, err)
	_, err = s.RemoveMember(ctx, "x", "", "")
	require.Error(t, err)
	_, err = s.Fields(ctx)
	require.Error(t, err)
	require.Error(t, s.DeleteField(ctx, "x"))
	_, err = s.FieldUses(ctx, "x", "")
	require.Error(t, err)
	_, err = s.Values(ctx, "x")
	require.Error(t, err)
	_, err = s.Links(ctx, nil)
	require.Error(t, err)
	_, err = s.ProjectsOf(ctx, "site", "x")
	require.Error(t, err)
	_, err = s.ProjectsOfItems(ctx, "site", []string{"x"})
	require.Error(t, err)
	require.Error(t, s.AddLink(ctx, Link{}))
	_, err = s.RemoveLink(ctx, "x", "site", "y")
	require.Error(t, err)
	_, err = s.Relations(ctx, "x")
	require.Error(t, err)
	require.Error(t, s.Relate(ctx, Relation{A: "a", B: "b"}))
	require.Error(t, s.Unrelate(ctx, "a", "b"))
	require.Error(t, s.Insert(ctx, &Project{}, Member{}))
}

// TestStore_FieldUseCounts (#3097) reads every field's count in one grouped
// query.
func TestStore_FieldUseCounts(t *testing.T) {
	ctx := context.Background()
	s, mock := mockStore(t)
	mock.ExpectQuery("GROUP BY field_id").WillReturnRows(sqlmock.NewRows([]string{"field_id", "n"}).AddRow("fld_region", 12).AddRow("fld_budget", 31))
	got, err := s.FieldUseCounts(ctx)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"fld_region": 12, "fld_budget": 31}, got)

	mock.ExpectQuery("GROUP BY field_id").WillReturnError(errDB)
	_, err = s.FieldUseCounts(ctx)
	require.ErrorIs(t, err, errDB)
	mock.ExpectQuery("GROUP BY field_id").WillReturnRows(sqlmock.NewRows([]string{"field_id", "n"}).AddRow("fld_region", "many"))
	_, err = s.FieldUseCounts(ctx)
	require.Error(t, err)
	require.NoError(t, mock.ExpectationsWereMet())
}
