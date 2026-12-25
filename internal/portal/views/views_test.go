package views

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

var errBoom = errors.New("boom")

func person() *portaldomain.Reach {
	return portaldomain.NewReach("u2", "Bob@Example.com", "finance", portaldomain.ScopeAll)
}

func guest() *portaldomain.Reach {
	r := portaldomain.NewReach("", "guest@client.example", "client-a", portaldomain.ScopeAll)
	r.External = true
	return r
}

func TestValidateFillsDefaultsAndNormalizes(t *testing.T) {
	v := View{Name: "  Finance  ", Filters: Filters{
		Tags: []string{" q4 ", "q4", ""}, Authors: []string{"Jane@Example.com"}, Status: " Deprecated ",
		AssetNarrow: portaldomain.AssetNarrow{ContentTypes: []string{"text/csv", " text/csv "}, SourceTarget: " sales.orders "},
	}}
	require.NoError(t, v.Validate())
	assert.Equal(t, "Finance", v.Name)
	assert.Equal(t, LayoutGrid, v.Layout)
	assert.Equal(t, "updated_at:desc", v.Sort)
	assert.Equal(t, portaldomain.ScopeAll, v.Filters.Scope)
	assert.Equal(t, []string{"q4"}, v.Filters.Tags)
	assert.Equal(t, []string{"jane@example.com"}, v.Filters.Authors)
	assert.Equal(t, "deprecated", v.Filters.Status)
	assert.Equal(t, []string{"text/csv"}, v.Filters.ContentTypes)
	assert.Equal(t, "sales.orders", v.Filters.SourceTarget)
}

func TestValidateRefusesWhatIsWrong(t *testing.T) {
	early, late := time.Unix(100, 0), time.Unix(50, 0)
	long := strings.Repeat("x", MaxValueLen+1)
	many := make([]string, MaxListLen+1)
	for i := range many {
		many[i] = strings.Repeat("t", i+1)
	}
	for name, v := range map[string]View{
		"no name":          {Name: " "},
		"long name":        {Name: strings.Repeat("n", MaxNameLen+1)},
		"long description": {Name: "n", Description: strings.Repeat("d", MaxDescriptionLen+1)},
		"layout":           {Name: "n", Layout: "kanban"},
		"sort column":      {Name: "n", Sort: "owner_email"},
		"sort direction":   {Name: "n", Sort: "name:sideways"},
		"query":            {Name: "n", Filters: Filters{Query: strings.Repeat("q", MaxQueryLen+1)}},
		"status":           {Name: "n", Filters: Filters{Status: "archived"}},
		"tags":             {Name: "n", Filters: Filters{Tags: many}},
		"tag value":        {Name: "n", Filters: Filters{Tags: []string{long}}},
		"target":           {Name: "n", Filters: Filters{AssetNarrow: portaldomain.AssetNarrow{SourceTarget: long}}},
		"created range":    {Name: "n", Filters: Filters{AssetNarrow: portaldomain.AssetNarrow{CreatedFrom: &early, CreatedTo: &late}}},
		"updated range":    {Name: "n", Filters: Filters{AssetNarrow: portaldomain.AssetNarrow{UpdatedFrom: &early, UpdatedTo: &late}}},
	} {
		err := v.Validate()
		var invalid *InvalidError
		if assert.True(t, errors.As(err, &invalid), "%s: %v", name, err) {
			assert.NotEmpty(t, invalid.Error(), name)
		}
	}
}

func TestSortAndFilter(t *testing.T) {
	sort, err := NormalizeSort("Name")
	require.NoError(t, err)
	assert.Equal(t, "name:desc", sort)
	sort, err = NormalizeSort("created_at:asc")
	require.NoError(t, err)
	by, dir := SortParts(sort)
	assert.Equal(t, "created_at", by)
	assert.Equal(t, portaldomain.SortAsc, dir)

	v := View{Name: "n", Sort: "name:asc", Filters: Filters{
		Scope: portaldomain.ScopeShared, Tags: []string{"q4"}, Authors: []string{"jane@example.com"},
		Status: "published", Verified: true, AssetNarrow: portaldomain.AssetNarrow{SourceTarget: "orders"},
	}}
	require.NoError(t, v.Validate())
	r := person()
	f := v.Filter(r)
	assert.Equal(t, portaldomain.ScopeShared, f.Reach.Scope, "the view's scope applies to the opener's reach")
	assert.Equal(t, portaldomain.ScopeAll, r.Scope, "the caller's reach is not changed")
	assert.Equal(t, r.Owner, f.Reach.Owner, "the view runs with the opener's reach, never its owner's")
	assert.Equal(t, []string{"q4"}, f.Tags)
	assert.Equal(t, []string{"jane@example.com"}, f.Owners)
	assert.Equal(t, "published", f.Status)
	assert.True(t, f.Verified)
	assert.Equal(t, "orders", f.Narrow.SourceTarget)
	assert.Equal(t, "name", f.SortBy)
	assert.Equal(t, portaldomain.SortAsc, f.SortDir)
	assert.True(t, LayoutBoardTag.IsBoard())
	assert.False(t, LayoutTable.IsBoard())
	assert.True(t, PermissionEditor.CanEdit())
	assert.False(t, PermissionViewer.CanEdit())
}

// The audience predicate is the one place "shared with" is decided: everyone
// signed in reaches a person whose persona is not external, and never a guest,
// who is reached only through their persona or address.
func TestAudienceExcludesExternalFromEveryone(t *testing.T) {
	q, args, err := BuildList(person())
	require.NoError(t, err)
	assert.Contains(t, q, "s.everyone")
	assert.Contains(t, q, "s.shared_with_persona = ANY(string_to_array(")
	assert.Contains(t, q, "LOWER(s.shared_with_email) = LOWER(")
	assert.Contains(t, args, "u2")
	assert.Contains(t, args, "finance")

	q, args, err = BuildList(guest())
	require.NoError(t, err)
	assert.NotContains(t, q, "s.everyone", "a guest is never reached by everyone signed in")
	assert.Contains(t, q, "s.shared_with_persona = ANY(string_to_array(", "a guest is reached through their persona")
	assert.Contains(t, q, "LOWER(s.shared_with_email) = LOWER(", "and through their address")
	assert.Contains(t, args, "client-a")
	assert.Contains(t, args, "guest@client.example")

	// A reach naming nobody matches nothing.
	assert.Equal(t, matchNothing, sqlOf(t, VisiblePredicate(&portaldomain.Reach{})))
	assert.Equal(t, matchNothing, sqlOf(t, shareAudience(nil)))
}

func sqlOf(t *testing.T, s interface{ ToSql() (string, []any, error) }) string {
	t.Helper()
	q, _, err := s.ToSql()
	require.NoError(t, err)
	return q
}

func TestPermission(t *testing.T) {
	assert.Equal(t, PermissionOwner, permission(person(), true, true))
	assert.Equal(t, PermissionEditor, permission(person(), false, true))
	assert.Equal(t, PermissionViewer, permission(guest(), false, true), "a guest is held to viewer")
	assert.Equal(t, PermissionViewer, permission(person(), false, false))
}

func TestCheckShare(t *testing.T) {
	sh := &Share{SharedWithEmail: " Bob@Example.com "}
	require.NoError(t, CheckShare(sh))
	assert.Equal(t, "bob@example.com", sh.SharedWithEmail)
	assert.Equal(t, PermissionViewer, sh.Permission)
	require.NoError(t, CheckShare(&Share{Everyone: true, Permission: PermissionEditor}))
	require.NoError(t, CheckShare(&Share{SharedWithPersona: "finance"}))
	assert.ErrorIs(t, CheckShare(&Share{}), ErrShareAudience)
	assert.ErrorIs(t, CheckShare(&Share{Everyone: true, SharedWithPersona: "finance"}), ErrShareAudience)
	assert.ErrorIs(t, CheckShare(&Share{SharedWithUserID: "u3", Everyone: true}), ErrShareAudience)
	assert.ErrorIs(t, CheckShare(&Share{Everyone: true, Permission: PermissionOwner}), ErrSharePermission)
}

func newMock(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	s := New(db)
	s.now = func() time.Time { return time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC) }
	return s, mock
}

var readColumns = []string{
	"id", "owner_id", "owner_email", "name", "description", "filters", "sort", "layout",
	"created_at", "updated_at", "shares", "owned", "editor",
}

func viewRow(id string, owned, editor bool) []driver.Value {
	at := time.Unix(0, 0)
	return []driver.Value{
		id, "u1", "jane@example.com", "Finance", "", []byte(`{"tags":["q4"],"status":"deprecated"}`),
		"updated_at:desc", "board_status", at, at,
		[]byte(`[{"id":"vsh_1","view_id":"` + id + `","shared_with_persona":"finance","permission":"viewer","created_at":"2026-12-01T09:00:00.5+00:00"}]`),
		owned, editor,
	}
}

func TestStoreListAndGet(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	mock.ExpectQuery("SELECT portal_views.id").WillReturnRows(sqlmock.NewRows(readColumns).
		AddRow(viewRow("view_1", true, false)...).AddRow(viewRow("view_2", false, true)...).AddRow(viewRow("view_3", false, false)...))
	list, err := s.List(ctx, person())
	require.NoError(t, err)
	require.Len(t, list, 3)
	assert.Equal(t, PermissionOwner, list[0].Permission)
	assert.Equal(t, PermissionEditor, list[1].Permission)
	assert.Equal(t, PermissionViewer, list[2].Permission)
	assert.Equal(t, LayoutBoardStatus, list[0].Layout)
	assert.Equal(t, []string{"q4"}, list[0].Filters.Tags)
	require.Len(t, list[0].Shares, 1, "the owner is told who the view reaches")
	assert.Equal(t, "finance", list[0].Shares[0].SharedWithPersona)
	assert.Equal(t, PermissionViewer, list[0].Shares[0].Permission)
	assert.Nil(t, list[1].Shares, "an editor is not told who else it reaches")
	assert.Nil(t, list[2].Shares, "nor is a viewer")

	none, err := s.List(ctx, &portaldomain.Reach{})
	require.NoError(t, err)
	assert.Empty(t, none)

	mock.ExpectQuery("SELECT portal_views.id").WillReturnRows(sqlmock.NewRows(readColumns))
	_, err = s.Get(ctx, person(), "view_9")
	assert.ErrorIs(t, err, ErrNotFound)
	_, err = s.Get(ctx, person(), "")
	assert.ErrorIs(t, err, ErrNotFound)

	mock.ExpectQuery("SELECT portal_views.id").WillReturnRows(sqlmock.NewRows(readColumns).AddRow(viewRow("view_2", false, true)...))
	v, err := s.Get(ctx, guest(), "view_2")
	require.NoError(t, err)
	assert.Equal(t, PermissionViewer, v.Permission, "an editor share is viewer for a guest")

	mock.ExpectQuery("SELECT portal_views.id").WillReturnError(errBoom)
	_, err = s.List(ctx, person())
	assert.ErrorIs(t, err, errBoom)

	bad := viewRow("view_4", true, false)
	bad[5] = []byte("{")
	mock.ExpectQuery("SELECT portal_views.id").WillReturnRows(sqlmock.NewRows(readColumns).AddRow(bad...))
	_, err = s.List(ctx, person())
	assert.Error(t, err)
	badShares := viewRow("view_4", true, false)
	badShares[10] = []byte("[")
	mock.ExpectQuery("SELECT portal_views.id").WillReturnRows(sqlmock.NewRows(readColumns).AddRow(badShares...))
	_, err = s.List(ctx, person())
	assert.Error(t, err)

	mock.ExpectQuery("FROM portal_views WHERE id = \\$1").WithArgs("view_5").
		WillReturnRows(sqlmock.NewRows(readColumns).AddRow(viewRow("view_5", false, false)...))
	v, err = s.GetAny(ctx, "view_5")
	require.NoError(t, err)
	assert.Equal(t, PermissionOwner, v.Permission)
	assert.Len(t, v.Shares, 1, "an administrator's read carries the shares")
	mock.ExpectQuery("FROM portal_views WHERE id = \\$1").WillReturnRows(sqlmock.NewRows(readColumns))
	_, err = s.GetAny(ctx, "view_6")
	assert.ErrorIs(t, err, ErrNotFound)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStoreWrites(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	v := &View{OwnerID: "u1", OwnerEmail: "Jane@Example.com", Name: "Finance", Filters: Filters{Tags: []string{"q4"}}}
	mock.ExpectExec("INSERT INTO portal_views").
		WithArgs(sqlmock.AnyArg(), "u1", "jane@example.com", "Finance", "", sqlmock.AnyArg(), "updated_at:desc", "grid", sqlmock.AnyArg()).
		WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Create(ctx, v))
	assert.True(t, strings.HasPrefix(v.ID, "view_"))
	assert.Equal(t, PermissionOwner, v.Permission)
	assert.Error(t, s.Create(ctx, &View{Name: "orphan"}), "a view needs an owner")
	assert.ErrorIs(t, s.Create(ctx, &View{OwnerID: "u1"}), ErrNameRequired)
	mock.ExpectExec("INSERT INTO portal_views").WillReturnError(errBoom)
	assert.ErrorIs(t, s.Create(ctx, &View{OwnerID: "u1", Name: "n"}), errBoom)

	mock.ExpectExec("UPDATE portal_views SET name").WillReturnResult(sqlmock.NewResult(0, 1))
	v.Name = "Finance Q4"
	require.NoError(t, s.Update(ctx, v))
	mock.ExpectExec("UPDATE portal_views SET name").WillReturnResult(sqlmock.NewResult(0, 0))
	assert.ErrorIs(t, s.Update(ctx, v), ErrNotFound)
	assert.ErrorIs(t, s.Update(ctx, &View{ID: "x"}), ErrNameRequired)

	mock.ExpectExec("UPDATE portal_views SET deleted_at").WithArgs(v.ID, "").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.Delete(ctx, v.ID))
	mock.ExpectExec("UPDATE portal_views SET deleted_at").WillReturnError(errBoom)
	assert.ErrorIs(t, s.Delete(ctx, v.ID), errBoom)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStoreShares(t *testing.T) {
	s, mock := newMock(t)
	ctx := context.Background()
	sh := &Share{ViewID: "view_1", SharedWithPersona: "finance", Permission: PermissionEditor, CreatedBy: "jane@example.com"}
	mock.ExpectBegin()
	mock.ExpectExec("UPDATE portal_view_shares SET revoked_at").WithArgs("view_1", "", "", "finance", false).
		WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO portal_view_shares").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.AddShare(ctx, sh))
	assert.True(t, strings.HasPrefix(sh.ID, "vsh_"))

	mock.ExpectBegin()
	mock.ExpectExec("UPDATE portal_view_shares SET revoked_at").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO portal_view_shares").WillReturnError(errBoom)
	mock.ExpectRollback()
	assert.ErrorIs(t, s.AddShare(ctx, &Share{ViewID: "view_1", Everyone: true}), errBoom)
	assert.ErrorIs(t, s.AddShare(ctx, &Share{ViewID: "view_1"}), ErrShareAudience)

	at := time.Unix(0, 0)
	mock.ExpectQuery("FROM portal_view_shares").WithArgs("view_1").WillReturnRows(sqlmock.NewRows(
		[]string{"id", "view_id", "u", "e", "p", "everyone", "permission", "created_by", "created_at"}).
		AddRow("vsh_1", "view_1", "", "", "finance", false, "editor", "jane@example.com", at))
	shares, err := s.Shares(ctx, "view_1")
	require.NoError(t, err)
	require.Len(t, shares, 1)
	assert.Equal(t, PermissionEditor, shares[0].Permission)
	mock.ExpectQuery("FROM portal_view_shares").WillReturnError(errBoom)
	_, err = s.Shares(ctx, "view_1")
	assert.ErrorIs(t, err, errBoom)

	mock.ExpectExec("UPDATE portal_view_shares SET revoked_at = NOW\\(\\) WHERE id").WithArgs("vsh_1", "view_1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.RevokeShare(ctx, "view_1", "vsh_1"))
	mock.ExpectExec("UPDATE portal_view_shares SET revoked_at = NOW\\(\\) WHERE id").WillReturnResult(sqlmock.NewResult(0, 0))
	assert.ErrorIs(t, s.RevokeShare(ctx, "view_1", "vsh_1"), ErrNotFound)
	mock.ExpectExec("UPDATE portal_view_shares SET revoked_at = NOW\\(\\) WHERE id").WillReturnError(errBoom)
	assert.ErrorIs(t, s.RevokeShare(ctx, "view_1", "vsh_1"), errBoom)
	require.NoError(t, mock.ExpectationsWereMet())
}

// The filters survive their JSON round trip, the view's own fields and the
// narrowing ones flattened together.
func TestFiltersJSON(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	in := Filters{Tags: []string{"q4"}, SourceConnection: "warehouse", CreatedFrom: &at}
	raw, err := json.Marshal(in)
	require.NoError(t, err)
	assert.Contains(t, string(raw), `"source_connection":"warehouse"`)
	var out Filters
	require.NoError(t, json.Unmarshal(raw, &out))
	assert.Equal(t, in.Tags, out.Tags)
	assert.Equal(t, "warehouse", out.SourceConnection)
	assert.True(t, at.Equal(*out.CreatedFrom))
}
