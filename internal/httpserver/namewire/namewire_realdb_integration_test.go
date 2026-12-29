//go:build integration

package namewire

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// TestSearchReadsEachListRealDB (#3588): a search finds each kind by its names,
// with its page and what fetch answers of it, and a person of an external persona
// finds the collections they open and nothing of the lists they do not. Who opens what within a list is held in
// projectwire, with the people the server has.
func TestSearchReadsEachListRealDB(t *testing.T) {
	_, dsn := testdb.NewWithDSN(t)
	on, off := true, false
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn}, Portal: platform.PortalConfig{Enabled: &on, PublicBaseURL: "https://p.example/"},
	}))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	const jane = "jane@example.com"
	for _, q := range []string{
		`INSERT INTO projects (id, name, description, created_by) VALUES ('p1', 'Harbor Street', 'Open the shop.', 'jane@example.com')`,
		`INSERT INTO sites (id, name, description, owner_email, created_by) VALUES ('st1', 'harbor-shop', 'The public shop.', 'jane@example.com', 'jane@example.com')`,
		`INSERT INTO applications (id, name, description, owner_email, created_by) VALUES ('app1', 'harbor-orders', 'Takes orders.', 'jane@example.com', 'jane@example.com')`,
		`INSERT INTO application_parts (application_id, kind, part_id, added_by) VALUES ('app1', 'source', 'till-events', 'jane@example.com')`,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('a1', 'jane@example.com', 'jane@example.com', 'Plan', 'text/csv', '', '')`,
		`INSERT INTO portal_collections (id, owner_id, owner_email, name) VALUES ('c1', 'jane@example.com', 'jane@example.com', 'Harbor plans')`,
		`INSERT INTO portal_collection_sections (id, collection_id, title, position) VALUES ('cs1', 'c1', '', 0)`,
		`INSERT INTO portal_collection_items (id, section_id, asset_id, position) VALUES ('i1', 'cs1', 'a1', 0)`,
	} {
		_, err := p.DB().ExecContext(t.Context(), q)
		require.NoError(t, err, q)
	}
	svc := &project.Service{Repo: projectstore.New(p.DB())}
	Add(p, Deps{
		Projects: svc, Work: &workitem.Service{DB: p.DB(), Projects: svc},
		Portal: func(roles []string) persona.PortalAccess {
			if len(roles) == 0 {
				return persona.PortalAccess{External: true, Sites: &off, Automations: &off}
			}
			return persona.PortalAccess{Sites: &on, Automations: &on}
		},
		External: func(context.Context, string) bool { return false },
		Actor:    func(c knowledge.Caller) project.Actor { return project.Actor{Email: c.Email, Admin: true} },
		SiteActor: func(_ context.Context, a project.Actor) sitesvc.Actor {
			return sitesvc.Actor{Email: a.Email, Admin: a.Admin}
		},
	})
	find := func(c knowledge.Caller, words string) map[string]string {
		res, err := p.KnowledgeRouter().Search(t.Context(), knowledge.Query{Intent: words, ByWords: true, Person: true, Limit: 20, Caller: c})
		require.NoError(t, err)
		pages := map[string]string{}
		for _, g := range res.Groups {
			for _, h := range g.Hits {
				pages[h.Reference] = h.PortalURL
			}
		}
		return pages
	}
	caller := knowledge.Caller{UserID: jane, Email: jane, Roles: []string{"web"}}
	assert.Equal(t, map[string]string{
		"mcp:project:p1": "https://p.example/portal/projects/p1", "mcp:site:harbor-shop": "https://p.example/portal/sites/harbor-shop",
		"mcp:application:harbor-orders": "https://p.example/portal/applications/harbor-orders", "mcp:collection:c1": "https://p.example/portal/collections/c1",
	}, find(caller, "Harbor"))
	assert.Contains(t, find(caller, "till-events"), "mcp:application:harbor-orders", "an application by a webhook source of it")
	assert.Equal(t, map[string]string{"mcp:collection:c1": "https://p.example/portal/collections/c1"}, find(knowledge.Caller{UserID: jane, Email: jane}, "Harbor"))

	doc, err := p.KnowledgeRouter().Fetch(t.Context(), "mcp:collection:c1", caller)
	require.NoError(t, err)
	assert.Equal(t, []knowledge.DocumentRef{{Reference: "mcp:asset:a1", Type: "asset"}}, doc.References)
}
