//go:build integration

package sitestore

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// Of two people who save what they both opened, the second is told what the
// first one did, also when both save at the same moment.
func TestRealDB_TwoSavesAtTheSameMoment(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	s := New(db)
	st := realSite(ctx, t, s, "shop")
	st, err := s.Get(ctx, st.ID)
	require.NoError(t, err)
	exec := func(stmt string, args ...any) func(tx *sql.Tx) error {
		return func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, stmt, args...)
			return err
		}
	}
	stale := func(err error) {
		t.Helper()
		_, is := errors.AsType[*basedon.StaleError](err)
		assert.True(t, is, "%v", err)
	}

	of := site.Comparing(basedon.With(ctx, st.Version()), site.OfSite)
	require.NoError(t, s.Update(of, st), "nobody changed it")
	stale(testdb.Meanwhile(t, db, exec(`UPDATE sites SET description = 'theirs' WHERE id = $1`, st.ID), func() error {
		st.Description = "mine"
		return s.Update(of, st)
	}))
	assert.Equal(t, "theirs", get(ctx, t, s, st.ID).Description)
	require.NoError(t, s.Update(ctx, st), "somebody who sends no version")

	yes := true
	dev := site.Comparing(basedon.With(ctx, st.Environment(realProd).Version()), site.OfEnvironment)
	message := `UPDATE site_environments SET status_message = $2 WHERE site_id = $1 AND name = 'prod'`
	for i, save := range map[string]func() error{
		"settings": func() error {
			return s.SetEnvironment(dev, st.ID, realProd, site.EnvironmentSettings{InternalView: &yes}, realOwner)
		},
		"status": func() error {
			return s.SetStatus(dev, st.ID, realProd, site.EnvironmentStatus{Status: site.StatusOffline}, realOwner)
		},
		"folders": func() error {
			return s.SetEnvironmentMedia(dev, site.EnvironmentRef{SiteID: st.ID, Name: realProd}, nil, nil, realOwner)
		},
	} {
		stale(testdb.Meanwhile(t, db, exec(message, st.ID, i), save))
	}
	assert.False(t, get(ctx, t, s, st.ID).Environment(realProd).InternalView)
	dev = site.Comparing(basedon.With(ctx, get(ctx, t, s, st.ID).Environment(realProd).Version()), site.OfEnvironment)
	require.NoError(t, s.SetEnvironment(dev, st.ID, realProd, site.EnvironmentSettings{InternalView: &yes}, realOwner))
	require.NoError(t, s.SetEnvironment(dev, st.ID, "new", site.EnvironmentSettings{}, realOwner), "one that was not there")

	news := []site.Mount{{Prefix: "/news/", Scope: "global", Folder: "news"}}
	insert := exec(`WITH held AS (SELECT id FROM sites WHERE id = $1 FOR UPDATE)
		INSERT INTO site_media (site_id, prefix, scope, scope_id, folder, created_by) SELECT id, '/photos/', 'global', '', 'photos', 'mo@example.com' FROM held`, st.ID)
	require.ErrorIs(t, testdb.Meanwhile(t, db, insert, func() error { return s.SetMedia(ctx, st.ID, nil, news, realOwner) }), site.ErrFoldersMoved)
	assert.Len(t, get(ctx, t, s, st.ID).Media, 1)
}

func get(ctx context.Context, t *testing.T, s *Store, id string) *site.Site {
	t.Helper()
	st, err := s.Get(ctx, id)
	require.NoError(t, err)
	return st
}

// A redirect to a domain that goes serves the pages itself.
func TestRealDB_RemovingTheMainDomain(t *testing.T) {
	ctx := t.Context()
	s := New(testdb.New(t))
	st := realSite(ctx, t, s, "shop")
	for _, host := range []string{"example.org", "www.example.org", "stage.example.org"} {
		env := realProd
		if host == "stage.example.org" {
			env = site.EnvDev
		}
		require.NoError(t, s.AddDomain(ctx, &site.Domain{Hostname: host, SiteID: st.ID, Environment: env, Mode: site.DomainServe, CreatedBy: realOwner}))
	}
	require.NoError(t, s.SetDomainRole(ctx, "example.org", true, site.DomainServe))
	require.NoError(t, s.SetDomainRole(ctx, "www.example.org", false, site.DomainRedirect))
	require.NoError(t, s.SetDomainRole(ctx, "stage.example.org", false, site.DomainRedirect))
	mode := func(host string) string {
		d, err := s.Domain(ctx, host)
		require.NoError(t, err)
		return d.Mode
	}
	require.NoError(t, s.RemoveDomain(ctx, "example.org"))
	assert.Equal(t, site.DomainServe, mode("www.example.org"))
	assert.Equal(t, site.DomainRedirect, mode("stage.example.org"), "of another environment")
	require.ErrorIs(t, s.RemoveDomain(ctx, "example.org"), site.ErrNoDomain)
}

// asks reads a team from the database, as the server does.
type asks struct{ db *sql.DB }

func (a asks) Standing(ctx context.Context, _, _, _ string) (teamgrant.Standing, error) {
	var on bool
	err := a.db.QueryRowContext(ctx, `SELECT TRUE`).Scan(&on)
	return teamgrant.Standing{ByEmail: on}, err
}

// The teams are asked about once the sites are read: with one connection, both
// at once would wait for each other.
func TestRealDB_ReachesOnOneConnection(t *testing.T) {
	db := testdb.New(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	s := New(db)
	st := realSite(ctx, t, s, "shop")
	_, err := db.ExecContext(ctx, `INSERT INTO projects (id, name, created_by) VALUES ('prj_sale', 'Spring sale', $1)`, realOwner)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO site_project_grants (site_id, project_id, level, granted_by) VALUES ($1, 'prj_sale', 'manage', $2)`, st.ID, realOwner)
	require.NoError(t, err)
	teamgrant.Install(asks{db})
	t.Cleanup(func() { teamgrant.Install(nil) })
	db.SetMaxOpenConns(1)
	got, err := s.Reaches(ctx, "mo@example.com", "analyst")
	require.NoError(t, err)
	assert.True(t, got[st.ID].Access[realProd].ByEmail)
}
