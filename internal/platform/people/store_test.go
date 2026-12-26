package people

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mockStore(t *testing.T) (*Store, sqlmock.Sqlmock) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() {
		assert.NoError(t, mock.ExpectationsWereMet())
		_ = db.Close()
	})
	return NewStore(db), mock
}

func TestStoreLoad(t *testing.T) {
	s, mock := mockStore(t)
	mock.ExpectQuery("SELECT 'alias'").WillReturnRows(sqlmock.NewRows([]string{"kind", "key", "value"}).
		AddRow("alias", "dr@example.com", "dana@example.com").
		AddRow("primary", "dana@example.com", "dr@example.com").
		AddRow("assigned", "dana@example.com", "sales").
		AddRow("assigned", "dana@example.com", "finance").
		AddRow("role", "dana@example.com", "finance-reports").
		AddRow("no_access", "lee@example.com", "").
		AddRow("subject", "dana@example.com", "sub-dana").
		AddRow("combine", "", "all").
		AddRow("person", "lee@example.com", "").
		AddRow("unknown", "x", "y"))
	snap, err := s.Load(context.Background())
	require.NoError(t, err)
	assert.Equal(t, "dana@example.com", snap.Aliases["dr@example.com"])
	assert.Equal(t, "dr@example.com", snap.Primary["dana@example.com"])
	assert.Equal(t, []string{"sales", "finance"}, snap.Assigned["dana@example.com"])
	assert.Equal(t, []string{"finance-reports"}, snap.Roles["dana@example.com"])
	assert.True(t, snap.NoAccess["lee@example.com"])
	assert.Equal(t, "sub-dana", snap.Subjects["dana@example.com"])
	assert.Equal(t, "all", snap.Combine)
	assert.Equal(t, map[string]bool{"lee@example.com": true}, snap.People)

	mock.ExpectQuery("SELECT 'alias'").WillReturnError(errDown)
	_, err = s.Load(context.Background())
	assert.ErrorIs(t, err, errDown)
}

func TestStorePeopleAndExists(t *testing.T) {
	s, mock := mockStore(t)
	mock.ExpectQuery("SELECT email, COALESCE").WillReturnRows(sqlmock.NewRows([]string{"email", "roles", "no_access", "unverified", "not_yet"}).
		AddRow("ana@example.com", []byte(`["admin"]`), false, false, false).
		AddRow("lee@example.com", []byte(`[]`), true, true, true))
	got, err := s.People(context.Background())
	require.NoError(t, err)
	assert.Equal(t, []Person{{Email: "ana@example.com", Roles: []string{"admin"}}, {Email: "lee@example.com", Roles: []string{}, NoAccess: true, Unverified: true, NotYet: true}}, got)

	mock.ExpectQuery("SELECT email, COALESCE").WillReturnRows(sqlmock.NewRows([]string{"email", "roles", "no_access", "unverified", "not_yet"}).
		AddRow("ana@example.com", []byte(`{`), false, false, false))
	_, err = s.People(context.Background())
	assert.Error(t, err)

	mock.ExpectQuery("SELECT EXISTS").WithArgs("ana@example.com").WillReturnRows(sqlmock.NewRows([]string{"e"}).AddRow(true))
	found, err := s.Exists(context.Background(), "ana@example.com")
	require.NoError(t, err)
	assert.True(t, found)
	mock.ExpectQuery("SELECT EXISTS").WillReturnError(errDown)
	_, err = s.Exists(context.Background(), "ana@example.com")
	assert.ErrorIs(t, err, errDown)
}

func TestStorePersonas(t *testing.T) {
	s, mock := mockStore(t)
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM user_personas").WithArgs("dana@example.com", sqlmock.AnyArg()).WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO user_personas").WithArgs("dana@example.com", "finance", "ana@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO user_personas").WithArgs("dana@example.com", "sales", "ana@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	require.NoError(t, s.SetPersonas(context.Background(), "dana@example.com", []string{"finance", "sales"}, "ana@example.com"))

	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM user_personas").WillReturnError(errDown)
	mock.ExpectRollback()
	assert.ErrorIs(t, s.SetPersonas(context.Background(), "dana@example.com", []string{"sales"}, ""), errDown)

	mock.ExpectExec("DELETE FROM user_personas").WithArgs("dana@example.com").WillReturnResult(sqlmock.NewResult(0, 2))
	require.NoError(t, s.ClearPersonas(context.Background(), "dana@example.com"))
	mock.ExpectExec("DELETE FROM user_personas").WillReturnError(errDown)
	assert.ErrorIs(t, s.ClearPersonas(context.Background(), "dana@example.com"), errDown)
}

func TestStoreNoAccess(t *testing.T) {
	s, mock := mockStore(t)
	mock.ExpectExec("UPDATE users SET no_access").WithArgs("dana@example.com", true, "ana@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	found, err := s.SetNoAccess(context.Background(), "dana@example.com", true, "ana@example.com")
	require.NoError(t, err)
	assert.True(t, found)
	mock.ExpectExec("UPDATE users SET no_access").WillReturnResult(sqlmock.NewResult(0, 0))
	found, err = s.SetNoAccess(context.Background(), "who@example.com", false, "")
	require.NoError(t, err)
	assert.False(t, found)
	mock.ExpectExec("UPDATE users SET no_access").WillReturnError(errDown)
	_, err = s.SetNoAccess(context.Background(), "who@example.com", false, "")
	assert.ErrorIs(t, err, errDown)
}

var seenCols = []string{"person", "last_seen", "signed_in", "alias", "primary", "keys", "shares"}

var aliasRefusalCols = []string{"last_seen", "signed_in", "held_by"}

var moveCols = []string{"shares", "view_shares", "site_grants", "addresses", "directory_entry"}

func TestStoreAddAlias(t *testing.T) {
	s, mock := mockStore(t)
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT \\(SELECT last_seen_at").WithArgs("dr@example.com").
		WillReturnRows(sqlmock.NewRows(aliasRefusalCols).AddRow(nil, false, ""))
	mock.ExpectExec("INSERT INTO user_aliases").WithArgs("dr@example.com", "dana@example.com", "ana@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("FROM people_move_address").WithArgs("dr@example.com", "dana@example.com").
		WillReturnRows(sqlmock.NewRows(moveCols).AddRow(2, 1, 1, 0, true))
	mock.ExpectCommit()
	c, err := s.AddAlias(context.Background(), "dr@example.com", "dana@example.com", "ana@example.com")
	require.NoError(t, err)
	assert.False(t, c.Refused())
	assert.Equal(t, AliasMoves{Shares: 2, ViewShares: 1, SiteGrants: 1, DirectoryEntry: true}, c.Moves)

	// A check makes the same moves and rolls them back.
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT \\(SELECT last_seen_at").WillReturnRows(sqlmock.NewRows(aliasRefusalCols).AddRow(nil, false, ""))
	mock.ExpectExec("INSERT INTO user_aliases").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectQuery("FROM people_move_address").WillReturnRows(sqlmock.NewRows(moveCols).AddRow(3, 0, 0, 0, false))
	mock.ExpectRollback()
	c, err = s.CheckAlias(context.Background(), "dr@example.com", "dana@example.com")
	require.NoError(t, err)
	assert.Equal(t, 3, c.Moves.Shares)

	at := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT \\(SELECT last_seen_at").WillReturnRows(sqlmock.NewRows(aliasRefusalCols).AddRow(at, false, ""))
	mock.ExpectCommit()
	c, err = s.AddAlias(context.Background(), "kim@example.com", "dana@example.com", "")
	require.NoError(t, err)
	assert.Equal(t, AliasCheck{SignedIn: true, LastSeenAt: &at}, c, "an address signed in with is refused and nothing moves")

	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT \\(SELECT last_seen_at").WillReturnRows(sqlmock.NewRows(aliasRefusalCols).AddRow(nil, false, "lee@example.com"))
	mock.ExpectCommit()
	c, err = s.AddAlias(context.Background(), "lee.k@example.com", "dana@example.com", "")
	require.NoError(t, err)
	assert.Equal(t, "lee@example.com", c.HeldBy)

	for _, step := range []func(){
		func() { mock.ExpectExec("pg_advisory_xact_lock").WillReturnError(errDown) },
		func() {
			mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectQuery("SELECT \\(SELECT last_seen_at").WillReturnError(errDown)
		},
		func() {
			mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectQuery("SELECT \\(SELECT last_seen_at").WillReturnRows(sqlmock.NewRows(aliasRefusalCols).AddRow(nil, false, ""))
			mock.ExpectExec("INSERT INTO user_aliases").WillReturnError(errDown)
		},
		func() {
			mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
			mock.ExpectQuery("SELECT \\(SELECT last_seen_at").WillReturnRows(sqlmock.NewRows(aliasRefusalCols).AddRow(nil, false, ""))
			mock.ExpectExec("INSERT INTO user_aliases").WillReturnResult(sqlmock.NewResult(0, 1))
			mock.ExpectQuery("FROM people_move_address").WillReturnError(errDown)
		},
	} {
		mock.ExpectBegin()
		step()
		mock.ExpectRollback()
		_, err = s.AddAlias(context.Background(), "x@example.com", "dana@example.com", "")
		assert.ErrorIs(t, err, errDown, "a failed add moves nothing")
	}

	mock.ExpectBegin().WillReturnError(errDown)
	_, err = s.AddAlias(context.Background(), "x@example.com", "dana@example.com", "")
	assert.ErrorIs(t, err, errDown)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestStoreRemoveAliasAndPrimary(t *testing.T) {
	s, mock := mockStore(t)
	mock.ExpectExec("DELETE FROM user_aliases").WithArgs("dr@example.com", "dana@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	found, err := s.RemoveAlias(context.Background(), "dr@example.com", "dana@example.com")
	require.NoError(t, err)
	assert.True(t, found)
	mock.ExpectExec("DELETE FROM user_aliases").WillReturnError(errDown)
	_, err = s.RemoveAlias(context.Background(), "dr@example.com", "dana@example.com")
	assert.ErrorIs(t, err, errDown)

	mock.ExpectExec("UPDATE users SET primary_email").WithArgs("dana@example.com", "dr@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.SetPrimary(context.Background(), "dana@example.com", "dr@example.com"))
	mock.ExpectExec("UPDATE users SET primary_email").WithArgs("dana@example.com", nil).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.SetPrimary(context.Background(), "dana@example.com", ""))
	mock.ExpectExec("UPDATE users SET primary_email").WillReturnError(errDown)
	assert.ErrorIs(t, s.SetPrimary(context.Background(), "dana@example.com", ""), errDown)
}

var dirCols = []string{"email", "first", "last", "roles", "confirmed", "seen", "primary", "no_access", "by", "at", "notify", "verified"}

func TestStoreDirectoryAndAddresses(t *testing.T) {
	s, mock := mockStore(t)
	at := time.Date(2026, 12, 1, 9, 15, 0, 0, time.UTC)
	mock.ExpectQuery("SELECT u.email").WillReturnRows(sqlmock.NewRows(dirCols).
		AddRow("dana@example.com", "Dana", "Reyes", []byte(`["dp_sales"]`), true, at, "dr@example.com", false, "", nil, "dr@example.com", true).
		AddRow("lee@example.com", "Lee", "Park", []byte(`[]`), false, nil, "", true, "ana@example.com", at, "", false))
	got, err := s.Directory(context.Background(), "")
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, Entry{
		Email: "dana@example.com", FirstName: "Dana", LastName: "Reyes", Roles: []string{"dp_sales"},
		Confirmed: true, LastSeenAt: &at, Primary: "dr@example.com", NotifyTo: "dr@example.com",
		EmailVerified: new(true),
	}, got[0])
	assert.False(t, got[0].Person().Unverified)
	assert.False(t, Entry{}.Person().Unverified, "nothing recorded is not a refusal to apply what is assigned")
	assert.True(t, got[1].NoAccess)
	assert.Equal(t, &at, got[1].NoAccessAt)
	assert.Equal(t, Person{Email: "lee@example.com", Roles: []string{}, NoAccess: true, Unverified: true, NotYet: true}, got[1].Person())

	mock.ExpectQuery("WHERE u.email = \\$1").WithArgs("dana@example.com").WillReturnRows(sqlmock.NewRows(dirCols))
	got, err = s.Directory(context.Background(), "dana@example.com")
	require.NoError(t, err)
	assert.Empty(t, got)
	mock.ExpectQuery("SELECT u.email").WillReturnError(errDown)
	_, err = s.Directory(context.Background(), "")
	assert.ErrorIs(t, err, errDown)

	mock.ExpectQuery("FROM user_aliases a").WithArgs("dana@example.com").WillReturnRows(
		sqlmock.NewRows([]string{"alias", "by", "at", "seen"}).AddRow("dr@example.com", "ana@example.com", at, nil))
	addrs, err := s.Addresses(context.Background(), "dana@example.com")
	require.NoError(t, err)
	assert.Equal(t, []Address{{Address: "dr@example.com", AddedBy: "ana@example.com", AddedAt: &at}}, addrs)
	mock.ExpectQuery("FROM user_aliases a").WillReturnError(errDown)
	_, err = s.Addresses(context.Background(), "dana@example.com")
	assert.ErrorIs(t, err, errDown)
}

func TestStoreAddPersonAndNotifyTo(t *testing.T) {
	s, mock := mockStore(t)
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT EXISTS").WithArgs("nia@example.com").
		WillReturnRows(sqlmock.NewRows(seenCols).AddRow(false, nil, false, false, false, 0, 0))
	mock.ExpectExec("INSERT INTO users").WithArgs("nia@example.com", "Nia", "Obi", "ana@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("INSERT INTO user_personas").WithArgs("nia@example.com", pq.Array([]string{"sales"}), "ana@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectCommit()
	seen, err := s.AddPerson(context.Background(), NewPerson{Email: "nia@example.com", FirstName: "Nia", LastName: "Obi", Personas: []string{"sales"}, By: "ana@example.com"})
	require.NoError(t, err)
	assert.False(t, seen.Any())

	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows(seenCols).AddRow(false, nil, false, true, false, 0, 0))
	mock.ExpectCommit()
	seen, err = s.AddPerson(context.Background(), NewPerson{Email: "dr@example.com"})
	require.NoError(t, err)
	assert.True(t, seen.Alias, "an alias is refused before any row is written")

	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectQuery("SELECT EXISTS").WillReturnRows(sqlmock.NewRows(seenCols).AddRow(false, nil, false, false, false, 0, 0))
	mock.ExpectExec("INSERT INTO users").WillReturnError(errDown)
	mock.ExpectRollback()
	_, err = s.AddPerson(context.Background(), NewPerson{Email: "z@example.com"})
	assert.ErrorIs(t, err, errDown)

	mock.ExpectExec("INSERT INTO user_notification_prefs").WithArgs("dana@example.com", "dr@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.SetNotifyTo(context.Background(), "dana@example.com", "dr@example.com"))
	mock.ExpectExec("INSERT INTO user_notification_prefs").WithArgs("dana@example.com", nil).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.SetNotifyTo(context.Background(), "dana@example.com", ""))
	mock.ExpectExec("INSERT INTO user_notification_prefs").WillReturnError(errDown)
	assert.ErrorIs(t, s.SetNotifyTo(context.Background(), "dana@example.com", ""), errDown)
}

func TestTimePtr(t *testing.T) {
	assert.Nil(t, timePtr(sql.NullTime{}))
}

func TestStoreAssignedPersonas(t *testing.T) {
	s, mock := mockStore(t)
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery("FROM user_personas WHERE email").WithArgs("kim@example.com").
		WillReturnRows(sqlmock.NewRows([]string{"persona", "assigned_by", "assigned_at"}).AddRow("sales", "ana@example.com", at))
	got, err := s.AssignedPersonas(context.Background(), "kim@example.com")
	require.NoError(t, err)
	assert.Equal(t, []AssignedPersona{{Persona: "sales", By: "ana@example.com", At: &at}}, got)
	mock.ExpectQuery("FROM user_personas").WillReturnError(errDown)
	_, err = s.AssignedPersonas(context.Background(), "kim@example.com")
	assert.ErrorIs(t, err, errDown)
}

func TestStoreRoles(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	mock.ExpectQuery("FROM user_roles WHERE email").WithArgs("kim@example.com").
		WillReturnRows(sqlmock.NewRows([]string{"role", "assigned_by", "assigned_at"}).AddRow("finance-reports", "ana@example.com", at))
	roles, err := s.AssignedRoles(ctx, "kim@example.com")
	require.NoError(t, err)
	assert.Equal(t, []AssignedRole{{Role: "finance-reports", By: "ana@example.com", At: &at}}, roles)

	mock.ExpectQuery("FROM user_roles").WillReturnRows(sqlmock.NewRows([]string{"role", "assigned_by", "assigned_at"}))
	roles, err = s.AssignedRoles(ctx, "lee@example.com")
	require.NoError(t, err)
	assert.Equal(t, []AssignedRole{}, roles, "none is [] never null")

	mock.ExpectExec("INSERT INTO user_roles").WithArgs("kim@example.com", "quarter-close", "ana@example.com").WillReturnResult(sqlmock.NewResult(0, 1))
	added, err := s.AddRole(ctx, "kim@example.com", "quarter-close", "ana@example.com")
	require.NoError(t, err)
	assert.True(t, added)
	mock.ExpectExec("INSERT INTO user_roles").WillReturnResult(sqlmock.NewResult(0, 0))
	added, err = s.AddRole(ctx, "kim@example.com", "quarter-close", "ana@example.com")
	require.NoError(t, err)
	assert.False(t, added)

	mock.ExpectExec("DELETE FROM user_roles").WithArgs("kim@example.com", "quarter-close").WillReturnResult(sqlmock.NewResult(0, 1))
	removed, err := s.RemoveRole(ctx, "kim@example.com", "quarter-close")
	require.NoError(t, err)
	assert.True(t, removed)
}

func TestStoreRolesFailures(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	mock.ExpectQuery("FROM user_roles").WillReturnError(sql.ErrConnDone)
	_, err := s.AssignedRoles(ctx, "kim@example.com")
	require.Error(t, err)
	mock.ExpectQuery("FROM user_roles").WillReturnRows(sqlmock.NewRows([]string{"role"}).AddRow("x"))
	_, err = s.AssignedRoles(ctx, "kim@example.com")
	require.Error(t, err)
	mock.ExpectQuery("FROM user_roles").WillReturnRows(sqlmock.NewRows([]string{"role", "assigned_by", "assigned_at"}).
		AddRow("x", "a", nil).RowError(0, sql.ErrConnDone))
	_, err = s.AssignedRoles(ctx, "kim@example.com")
	require.Error(t, err)

	mock.ExpectExec("INSERT INTO user_roles").WillReturnError(sql.ErrConnDone)
	_, err = s.AddRole(ctx, "kim@example.com", "x", "a")
	require.Error(t, err)
	mock.ExpectExec("INSERT INTO user_roles").WillReturnResult(sqlmock.NewErrorResult(sql.ErrConnDone))
	_, err = s.AddRole(ctx, "kim@example.com", "x", "a")
	require.Error(t, err)
	mock.ExpectExec("DELETE FROM user_roles").WillReturnError(sql.ErrConnDone)
	_, err = s.RemoveRole(ctx, "kim@example.com", "x")
	require.Error(t, err)
	mock.ExpectExec("DELETE FROM user_roles").WillReturnResult(sqlmock.NewErrorResult(sql.ErrConnDone))
	_, err = s.RemoveRole(ctx, "kim@example.com", "x")
	require.Error(t, err)
}
