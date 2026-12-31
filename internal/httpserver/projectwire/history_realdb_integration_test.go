//go:build integration

package projectwire

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalstore"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	promptpg "github.com/txn2/mcp-data-platform/pkg/prompt/postgres"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// counted is a Postgres connector that counts the statements it runs.
type counted struct {
	driver.Connector
	n *atomic.Int64
}

func (c counted) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	return countedConn{conn, c.n}, err
}

type countedConn struct {
	driver.Conn
	n *atomic.Int64
}

func (c countedConn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	c.n.Add(1)
	return c.Conn.(driver.QueryerContext).QueryContext(ctx, q, args)
}

func (c countedConn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	c.n.Add(1)
	return c.Conn.(driver.ExecerContext).ExecContext(ctx, q, args)
}

func (c countedConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	return c.Conn.(driver.ConnBeginTx).BeginTx(ctx, opts)
}

func (c countedConn) CheckNamedValue(v *driver.NamedValue) error {
	if checker, ok := c.Conn.(driver.NamedValueChecker); ok {
		return checker.CheckNamedValue(v)
	}
	return driver.ErrSkip
}

// realItems are the linked items over the real stores, as newItems assembles
// them, over db.
func realItems(db *sql.DB, reg *persona.Registry) *items {
	assets, scripts := portalstore.NewPostgresAssetStore(db, nil), scriptstore.New(db)
	sites, resources := sitestore.New(db), resource.NewPostgresStore(db)
	prompts := promptpg.New(db)
	return &items{
		assets: assets, prompts: prompts, pages: knowledgepage.NewPostgresStore(db), resources: resources,
		apps: appstore.New(db), scripts: scripts, scriptList: scripts, sites: sites, siteRule: &sitesvc.Service{Store: sites},
		batch: batchReads{assets: assets, resources: resources},
		checker: access.New(access.Config{
			Assets: assets, Shares: portalstore.NewPostgresShareStore(db), Prompts: prompts, PortalPermissions: portalPermissions(reg),
			Collections: portalstore.NewPostgresCollectionStore(db, nil),
		}),
	}
}

// TestHistoryRealDB (#3159): the timeline over the real stores shows each
// person what each kind's own history shows them, and a page of a project with
// 200 links reads a number of statements its links bound and its history does
// not.
func TestHistoryRealDB(t *testing.T) {
	plain, dsn := testdb.NewWithDSN(t)
	connector, err := pq.NewConnector(dsn)
	require.NoError(t, err)
	var n atomic.Int64
	db := sql.OpenDB(counted{connector, &n})
	t.Cleanup(func() { _ = db.Close() })
	ctx := context.Background()
	run := func(q string, args ...any) {
		_, err := plain.Exec(q, args...)
		require.NoError(t, err, q)
	}
	repo := projectstore.New(db)
	require.NoError(t, repo.Insert(ctx, &project.Project{ID: "prj_a", Name: "Acme website", Status: project.StatusActive, CreatedBy: omar},
		project.Member{ProjectID: "prj_a", Email: omar, Role: project.RoleLead, AddedBy: omar}))
	_, err = repo.SetMembers(ctx, []project.Member{{ProjectID: "prj_a", Email: priya, Role: project.RoleViewer, AddedBy: omar}})
	require.NoError(t, err)

	const each = 40
	run(`INSERT INTO sites (id, name, owner_email, created_by) SELECT 's' || n, 'site-' || n, $1, $1 FROM generate_series(1, $2::int) n`, omar, each)
	run(`INSERT INTO site_environments (site_id, name) SELECT 's' || n, e FROM generate_series(1, $1::int) n, unnest('{dev,prod}'::text[]) e ON CONFLICT DO NOTHING`, each)
	run(`INSERT INTO site_deployments (site_id, environment, action, to_release, actor) SELECT 's' || n, e, 'publish', 1, $1 FROM generate_series(1, $2::int) n, unnest('{dev,prod}'::text[]) e`, omar, each)
	run(`INSERT INTO applications (id, name, owner_email, created_by) SELECT 'a' || n, 'app-' || n, $1, $1 FROM generate_series(1, $2::int) n`, omar, each)
	run(`INSERT INTO application_releases (application_id, number, action, created_by) SELECT 'a' || n, 1, 'release', $1 FROM generate_series(1, $2::int) n`, omar, each)
	run(`INSERT INTO scripts (name, owner_email) SELECT 'script-' || n, $1 FROM generate_series(1, $2::int) n`, omar, each)
	run(`INSERT INTO script_versions (script_id, version, author) SELECT id, 1, $1 FROM scripts`, omar)
	run(`INSERT INTO script_runs (id, script_id, script_version_id, status, created_at)
		SELECT v.script_id || '-' || n, v.script_id, v.id, 'succeeded', now() - n * INTERVAL '1 hour' FROM script_versions v, generate_series(1, 200) n`)
	run(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key, current_version) SELECT 'asset' || n, $1, $1, 'asset-' || n, 'text/html', 'b', 'k', 2 FROM generate_series(1, $2::int) n`, omar, each)
	run(`INSERT INTO portal_asset_versions (id, asset_id, version, s3_key, s3_bucket, content_type, size_bytes, created_by) SELECT 'v' || n || '-' || v, 'asset' || n, v, 'k', 'b', 'text/html', 1, $1 FROM generate_series(1, $2::int) n, generate_series(1, 2) v`, omar, each)
	run(`INSERT INTO portal_knowledge_pages (id, title) SELECT 'page' || n, 'page-' || n FROM generate_series(1, $1::int) n`, each)
	run(`INSERT INTO portal_knowledge_page_versions (id, page_id, version, title, created_by) SELECT 'kv' || n, 'page' || n, 1, 't', $1 FROM generate_series(1, $2::int) n`, omar, each)
	run(`INSERT INTO project_links (project_id, kind, item_id, linked_by)
		SELECT 'prj_a', 'site', name, $1 FROM sites UNION ALL SELECT 'prj_a', 'application', name, $1 FROM applications
		UNION ALL SELECT 'prj_a', 'automation', id::text, $1 FROM scripts UNION ALL SELECT 'prj_a', 'asset', id, $1 FROM portal_assets
		UNION ALL SELECT 'prj_a', 'knowledge_page', id, $1 FROM portal_knowledge_pages WHERE project_id IS NULL AND id LIKE 'page%'`, omar)
	// Priya opens the dev environment of one site and one asset.
	run(`INSERT INTO site_grants (site_id, email, level, environments, granted_by) VALUES ('s1', $1, 'view', '{dev}', $2)`, priya, omar)
	run(`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission) VALUES ('sh1', 'asset1', 'tok1', $2, $1, 'viewer')`, priya, omar)

	reg := persona.NewRegistry()
	it := realItems(db, reg)
	svc := &timeline.Service{Projects: &project.Service{Repo: repo, Items: it}, Histories: it, DB: db}
	summaries := func(who string) map[string]int {
		out, cursor := map[string]int{}, ""
		for {
			page, err := svc.List(ctx, project.Actor{Email: who, Personas: []string{}}, timeline.Query{Project: "prj_a", Limit: timeline.MaxLimit, Cursor: cursor})
			require.NoError(t, err)
			for _, e := range page.Entries {
				out[e.Summary]++
			}
			if cursor = page.NextCursor; cursor == "" {
				return out
			}
		}
	}
	lead, viewer := summaries(omar), summaries(priya)
	for _, s := range []string{"site-1 published to prod, release 1", "site-40 published to dev, release 1", "asset-2 saved, version 2", "app-3 released, release 1", "page-4 saved, version 1"} {
		assert.Equal(t, 1, lead[s], s)
	}
	assert.Equal(t, 1, viewer["site-1 published to dev, release 1"])
	assert.Zero(t, viewer["asset-1 saved, version 1"], "her persona does not read earlier versions")
	for s := range viewer {
		for _, never := range []string{"site-1 published to prod", "site-2 ", "asset-2 "} {
			assert.NotContains(t, s+" ", never)
		}
	}

	for _, who := range []string{omar, priya} {
		n.Store(0)
		_, err = svc.Projects.Get(ctx, project.Actor{Email: who, Personas: []string{}}, "prj_a")
		require.NoError(t, err)
		overview := n.Load()
		n.Store(0)
		began := time.Now()
		_, err = svc.List(ctx, project.Actor{Email: who, Personas: []string{}}, timeline.Query{Project: "prj_a"})
		require.NoError(t, err)
		t.Log(fmt.Sprintf("a page of 200 links as %s: %d statements in %s", who, n.Load(), time.Since(began).Round(time.Millisecond)))
		// 8 of the timeline's own, and what each link's own rule reads of it:
		// never more for a longer history.
		assert.LessOrEqual(t, n.Load(), int64(8+200*4))
		assert.LessOrEqual(t, n.Load(), overview+20, "a page costs little more than the project's overview does")
	}
}
