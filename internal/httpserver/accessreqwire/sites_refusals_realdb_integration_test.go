//go:build integration

package accessreqwire

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// TestWhatASiteAnswerDoesNotGive_RealDB: an approval gives nothing to somebody
// who opens the site by now, nothing on an environment that is gone, and
// nothing by a person who does not manage the site.
func TestWhatASiteAnswerDoesNotGive_RealDB(t *testing.T) {
	ctx, db := t.Context(), testdb.New(t)
	for _, q := range []string{
		`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('site_1', 'news', 'owner@example.com', 'owner@example.com')`,
		`INSERT INTO site_environments (site_id, name) VALUES ('site_1', 'dev'), ('site_1', 'prod') ON CONFLICT DO NOTHING`,
		`INSERT INTO site_grants (site_id, email, level, environments, granted_by) VALUES
			('site_1', 'max@example.com', 'manage', '{}', 'owner@example.com'), ('site_1', 'eve@example.com', 'view', '{prod}', 'owner@example.com')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err, q)
	}
	s := &siteAccess{
		sites: &sitesvc.Service{Store: sitestore.New(db)}, isAdmin: func([]string) bool { return false },
		address: func(st *site.Site, env string) string { return st.Name + "--" + env },
	}
	person := func(name string) *access.User { return &access.User{UserID: name, Email: name + "@example.com"} }
	share := func(by, to, env string) (string, error) {
		id, _, err := s.share(ctx, db, person(by), &accessreq.Request{TargetID: "site_1", Environment: env, RequesterEmail: to + "@example.com"})
		return id, err
	}
	for _, to := range []string{"owner", "max", "eve"} {
		id, err := share("owner", to, "prod")
		require.NoError(t, err)
		assert.Empty(t, id, "%s opens it already, so there is nothing to take back", to)
	}
	_, err := share("owner", "sam", "staging")
	require.ErrorIs(t, err, accessreq.ErrNoEnvironment)
	_, err = share("eve", "sam", "prod")
	require.Error(t, err, "who only views the site gives nobody access")
	var grants int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM site_grants`).Scan(&grants))
	assert.Equal(t, 2, grants)

	assert.True(t, s.managedBy(ctx, "site_1")(person("max")))
	assert.False(t, s.managedBy(ctx, "site_1")(person("eve")))
	assert.False(t, s.managedBy(ctx, "gone")(person("max")))
	assert.Nil(t, s.target(ctx, "gone"))
	assert.Empty(t, s.link(ctx, "gone", "prod"))
	var none *siteAccess // a deployment without sites
	assert.Nil(t, none.target(ctx, "site_1"))
	assert.False(t, none.managedBy(ctx, "site_1")(person("owner")))
	assert.Empty(t, none.link(ctx, "site_1", "prod"))

	_, err = unshareSite(ctx, db, siteGrantPrefix+"{")
	require.EqualError(t, err, "what was given cannot be read")
}
