//go:build integration

package assetwire

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/projectwire"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/libraryapi"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

const (
	promptID     = "11111111-1111-4111-8111-111111111111"
	automationID = "22222222-2222-4222-8222-222222222222"
)

// newLibrary is the library with the sections its items are in, as the server
// puts them together. ann and bob are analysts, kim has none of the sections,
// nora is from outside, and boss administers.
func newLibrary(t *testing.T) *site {
	t.Helper()
	db, dsn := testdb.NewWithDSN(t)
	on, off := true, false
	reg := persona.NewRegistry()
	for _, p := range []*persona.Persona{
		{Name: "analyst", DisplayName: "Analyst", Roles: []string{"ann", "bob"}},
		{Name: "narrow", Roles: []string{"kim"}, Portal: &persona.PortalAccess{Automations: &off, Prompts: &off, Sites: &off, Knowledge: persona.PortalNone}},
		{Name: "supplier", Roles: []string{"nora"}, External: true},
		{Name: "admin", Roles: []string{"boss"}, Priority: 9},
	} {
		require.NoError(t, reg.Register(p))
	}
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server: platform.ServerConfig{Name: "test"}, Semantic: platform.SemanticConfig{Provider: "noop"}, Query: platform.QueryConfig{Provider: "noop"},
		Database: platform.DatabaseConfig{DSN: dsn}, Portal: platform.PortalConfig{Enabled: &on, PublicBaseURL: "https://data.example.com"},
		Resources: platform.ResourcesConfig{Managed: platform.ManagedResourcesCfg{Enabled: &on}},
	}), platform.WithPersonaRegistry(reg))
	require.NoError(t, err)
	t.Cleanup(func() {
		// Projects are read by the whole process: the next test has a database of its own.
		linkfilter.Install(nil)
		linkfilter.InstallAttributes(nil)
		linkfilter.InstallTrees(nil)
		linkfilter.InstallItems(nil)
		linkfilter.InstallRows(nil)
		_ = p.Close()
	})

	s := &site{db: db, mux: http.NewServeMux(), as: person("ann")}
	isAdmin := func(roles []string) bool { return slices.Contains(roles, "boss") }
	signed := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			held, _ := reg.GetForRoles(s.as.Roles)
			var said persona.PortalAccess
			if held.Portal != nil {
				said = *held.Portal
			}
			perms := said.Resolve([]string{persona.ToolManageSite})
			perms.External = held.External
			if isAdmin(s.as.Roles) {
				perms = persona.FullPortalAccess()
			}
			ctx := portaldomain.WithCallerPersona(access.ContextWithUser(r.Context(), s.as), held.Name)
			h.ServeHTTP(w, r.WithContext(portalperm.WithAccess(ctx, perms)))
		})
	}
	steps := undo.New(db)
	projectwire.Mount(s.mux, p, projectwire.Deps{
		Wrap: signed, AdminWrap: signed, IsAdmin: isAdmin, Author: func(*http.Request) string { return "" },
		WritesKnowledge: func([]string) bool { return true }, Steps: steps,
	})
	deps := portal.Deps{
		AssetStore: p.PortalAssetStore(), ShareStore: p.PortalShareStore(), VersionStore: p.PortalVersionStore(), CollectionStore: p.PortalCollectionStore(),
		AdminRoles: []string{"boss"},
		PersonaResolver: func(roles []string) *portal.PersonaInfo {
			held, _ := reg.GetForRoles(roles)
			return &portal.PersonaInfo{Name: held.Name, Portal: persona.PortalAccess{External: held.External}}
		},
	}
	Wire(&deps, p, Shared{Undo: steps, Projects: s.mux, Claims: func(r *http.Request) (*resource.Claims, error) {
		held, _ := reg.GetForRoles(s.as.Roles)
		c := resource.BuildClaims(s.as.UserID, s.as.Email, held.Name, s.as.Roles, isAdmin(s.as.Roles))
		return &c, nil
	}})
	s.mux.Handle("/", portal.NewHandler(deps, signed))
	return s
}

// items reads one of the two lists as who.
func (s *site) items(t *testing.T, who, list string) []library.Item {
	t.Helper()
	s.as = person(who)
	var out libraryapi.ItemsResponse
	s.do(t, http.MethodGet, "/api/v1/portal/"+list, "", &out)
	return out.Items
}

func names(items []library.Item) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, string(it.Kind)+" "+it.Name)
	}
	return out
}

// status is what a request as who answers.
func (s *site) status(who, method, path, body string) (code int, answer string) {
	s.as = person(who)
	w := httptest.NewRecorder()
	s.mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
	return w.Code, w.Body.String()
}

const (
	recents   = "/api/v1/portal/recents"
	favorites = "/api/v1/portal/favorites/"
)

// seedKinds is one item of each kind, ann's, that bob opens too, and returns
// the project.
func seedKinds(t *testing.T, s *site) string {
	t.Helper()
	s.as = person("ann")
	var made struct {
		ID string `json:"id"`
	}
	s.do(t, http.MethodPost, "/api/v1/portal/projects", `{"name":"Harbor Street"}`, &made)
	s.addBob(t, made.ID)
	for _, q := range []string{
		`INSERT INTO portal_knowledge_pages (id, slug, title, body, created_by, updated_by, project_id) VALUES ('kp_lease', 'kp_lease', 'Lease', '', 'ann@example.com', 'ann@example.com', '` + made.ID + `')`,
		`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		 VALUES ('f1', 'project', '` + made.ID + `', 'plans', 'plan.csv', 'Floor plan', '', 'text/csv', 57344, 'k', 'mcp://f1', 'sub-ann', 'ann@example.com')`,
		`INSERT INTO prompts (id, name, display_name, scope, owner_email, source, status) VALUES ('` + promptID + `', 'weekly-sales', 'Weekly sales', 'personal', 'ann@example.com', 'operator', 'approved')`,
		`INSERT INTO portal_shares (id, prompt_id, token, created_by, shared_with_email) VALUES ('sh-prompt', '` + promptID + `', 'tok-prompt', 'ann@example.com', 'bob@example.com')`,
		`INSERT INTO scripts (id, name, display_name, owner_email) VALUES ('` + automationID + `', 'sync-stores', 'Store sync', 'ann@example.com')`,
		`INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app1', 'planner', 'ann@example.com', 'ann@example.com')`,
		`INSERT INTO application_environments (application_id, name, position, release) VALUES ('app1', 'dev', 0, 14), ('app1', 'prod', 1, 12)`,
		`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('st1', 'stores', 'ann@example.com', 'ann@example.com')`,
		`INSERT INTO site_environments (site_id, name, position) VALUES ('st1', 'prod', 0)`,
		`INSERT INTO site_grants (site_id, email, level, granted_by) VALUES ('st1', 'bob@example.com', 'view', 'ann@example.com')`,
	} {
		s.run(t, q)
	}
	s.asset(t, "a1", "ann", `[]`)
	s.share(t, "sh-asset", "asset_id", "a1", "shared_with_email", "bob@example.com")
	return made.ID
}

func (s *site) addBob(t *testing.T, id string) {
	t.Helper()
	s.as = person("ann")
	s.do(t, http.MethodPost, "/api/v1/portal/projects/"+id+"/members", `{"members":[{"email":"bob@example.com","role":"member"}]}`, nil)
}

// TestTheLibraryOfEveryKindRealDB (#3654): what a person opens is first in
// Recently opened and what they star is in Favorites, until their access ends;
// with the access it is back. Nobody else sees either.
func TestTheLibraryOfEveryKindRealDB(t *testing.T) {
	s := newLibrary(t)
	project := seedKinds(t, s)
	kinds := []struct {
		kind, id, name string
		// end takes bob's access away, and back gives it again; none for a
		// section everyone who has it sees all of.
		end, back func()
	}{
		{"project", project, "Harbor Street", func() {
			s.as = person("ann")
			s.do(t, http.MethodDelete, "/api/v1/portal/projects/"+project+"/members?email=bob@example.com", "", nil)
		}, func() { s.addBob(t, project) }},
		{"page", "kp_lease", "Lease", nil, nil},
		{"file", "f1", "Floor plan", nil, nil},
		{
			"prompt", promptID, "Weekly sales",
			func() { s.run(t, `UPDATE portal_shares SET revoked = TRUE WHERE id = 'sh-prompt'`) },
			func() { s.run(t, `UPDATE portal_shares SET revoked = FALSE WHERE id = 'sh-prompt'`) },
		},
		{"automation", automationID, "Store sync", nil, nil},
		{"application", "planner", "planner", nil, nil},
		{
			"site", "stores", "stores",
			func() { s.run(t, `DELETE FROM site_grants WHERE site_id = 'st1'`) },
			func() {
				s.run(t, `INSERT INTO site_grants (site_id, email, level, granted_by) VALUES ('st1', 'bob@example.com', 'view', 'ann@example.com')`)
			},
		},
	}
	// The page and the file are in the project, so its team is their rule too.
	kinds[1].end, kinds[1].back = kinds[0].end, kinds[0].back
	kinds[2].end, kinds[2].back = kinds[0].end, kinds[0].back

	for _, k := range kinds {
		is := k.kind + " " + k.name
		body := `{"kind":"` + k.kind + `","id":"` + k.id + `"}`
		code, answer := s.status("bob", http.MethodPost, recents, body)
		require.Equal(t, http.StatusNoContent, code, "%s: %s", is, answer)
		assert.Equal(t, is, names(s.items(t, "bob", "recents"))[0], "the last opened is the first")

		code, _ = s.status("bob", http.MethodPut, favorites+k.kind+"/"+k.id, "")
		if k.kind == "file" {
			assert.Equal(t, http.StatusBadRequest, code, "a file cannot be starred")
		} else {
			require.Equal(t, http.StatusNoContent, code, is)
			assert.Equal(t, is, names(s.items(t, "bob", "favorites"))[0])
		}
		assert.NotContains(t, names(s.items(t, "ann", "recents")), is, "opens are the person's own")
		assert.NotContains(t, names(s.items(t, "boss", "favorites")), is, "and so are stars, an administrator does not see them")

		if k.end == nil {
			continue
		}
		k.end()
		assert.NotContains(t, names(s.items(t, "bob", "recents")), is)
		assert.NotContains(t, names(s.items(t, "bob", "favorites")), is)
		// Starred or opened, it answers as one that does not exist.
		for _, ask := range [][2]string{{http.MethodPost, recents}, {http.MethodPut, favorites + k.kind + "/" + k.id}} {
			if ask[0] == http.MethodPut && k.kind == "file" {
				continue
			}
			code, answer := s.status("bob", ask[0], ask[1], body)
			gone, nothing := s.status("bob", ask[0], strings.Replace(ask[1], k.id, "nothing", 1), strings.Replace(body, k.id, "nothing", 1))
			assert.Equal(t, []any{http.StatusNotFound, nothing}, []any{code, answer}, is)
			assert.Equal(t, http.StatusNotFound, gone)
		}
		k.back()
		assert.Contains(t, names(s.items(t, "bob", "recents")), is, "with the access it is there again")
	}

	// kim opened the same with a persona that had the sections, and has them no
	// more; nora is from outside.
	for _, who := range []string{"kim", "nora"} {
		s.run(t, `INSERT INTO portal_opens (user_id, target_type, target_id) SELECT $1, target_type, target_id FROM portal_opens WHERE user_id = 'sub-bob'`, "sub-"+who)
		s.run(t, `INSERT INTO portal_favorites (user_id, target_type, target_id) SELECT $1, target_type, target_id FROM portal_favorites WHERE user_id = 'sub-bob'`, "sub-"+who)
		assert.Empty(t, s.items(t, who, "recents"), who)
		assert.Empty(t, s.items(t, who, "favorites"), who)
		for _, k := range kinds {
			code, _ := s.status(who, http.MethodPost, recents, `{"kind":"`+k.kind+`","id":"`+k.id+`"}`)
			assert.Equal(t, http.StatusNotFound, code, "%s and a %s", who, k.kind)
		}
	}
}

// TestWhatARowOfEachKindSaysRealDB (#3658, #3659).
func TestWhatARowOfEachKindSaysRealDB(t *testing.T) {
	s := newLibrary(t)
	project := seedKinds(t, s)
	s.run(t, `INSERT INTO script_versions (id, script_id, version, source_code) SELECT '33333333-3333-4333-8333-333333333333', id, 1, '' FROM scripts WHERE NOT EXISTS (SELECT 1 FROM script_versions)`)
	s.run(t, `INSERT INTO script_runs (id, script_id, script_version_id, status, created_at) SELECT gen_random_uuid(), $1, id, 'failed', NOW() - INTERVAL '1 day' FROM script_versions LIMIT 1`, automationID)
	s.run(t, `INSERT INTO script_runs (id, script_id, script_version_id, status, created_at) SELECT gen_random_uuid(), $1, id, 'succeeded', NOW() - INTERVAL '1 hour' FROM script_versions LIMIT 1`, automationID)
	got := map[library.Kind]library.Item{}
	for kind, id := range map[string]string{"project": project, "page": "kp_lease", "file": "f1", "prompt": promptID, "automation": automationID, "application": "planner", "site": "stores", "asset": "a1"} {
		code, answer := s.status("bob", http.MethodPost, recents, `{"kind":"`+kind+`","id":"`+id+`"}`)
		require.Equal(t, http.StatusNoContent, code, answer)
	}
	for _, it := range s.items(t, "bob", "recents") {
		assert.False(t, it.At.IsZero() || it.UpdatedAt.IsZero(), "%s", it.Kind)
		got[it.Kind] = it
	}
	require.Len(t, got, 8)
	assert.Equal(t, []any{0, 0, "ann@example.com"}, []any{*got["project"].OpenItems, *got["project"].LateItems, got["project"].LeadEmail})
	assert.Equal(t, "ann@example.com", got["page"].ChangedBy)
	assert.Equal(t, []any{"project:" + project, "Harbor Street", "plans", int64(57344)}, []any{got["file"].Library, got["file"].LibraryName, got["file"].Path, *got["file"].SizeBytes})
	assert.Equal(t, "shared", got["prompt"].AvailableTo)
	assert.Equal(t, "succeeded", got["automation"].LastRun, "the last run counts, not the one before")
	assert.Equal(t, []any{"prod", 12}, []any{got["application"].Environment, *got["application"].Release})
	assert.Equal(t, "ann@example.com", got["site"].OwnerEmail)
	assert.Nil(t, got["asset"].OpenItems)
}

// TestTheLibraryIsNarrowedByKindRealDB (#3658): the kinds are chosen before the
// number is counted, and favorites come by name when asked.
func TestTheLibraryIsNarrowedByKindRealDB(t *testing.T) {
	s := newLibrary(t)
	s.run(t, `INSERT INTO projects (id, name, created_by) SELECT 'prj_' || i, 'Project ' || chr(74 - i), 'ann@example.com' FROM generate_series(1, 8) i`)
	s.run(t, `INSERT INTO project_members (project_id, email, role, added_by) SELECT id, 'ann@example.com', 'lead', 'ann@example.com' FROM projects`)
	s.run(t, `INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) SELECT 'as' || i, 'sub-ann', 'ann@example.com', 'Asset ' || i, 'text/csv', 'b', 'k' FROM generate_series(1, 100) i`)
	s.run(t, `INSERT INTO portal_opens (user_id, target_type, target_id, last_opened_at) SELECT 'sub-ann', 'project', id, NOW() - INTERVAL '1 day' FROM projects`)
	s.run(t, `INSERT INTO portal_opens (user_id, target_type, target_id) SELECT 'sub-ann', 'asset', id FROM portal_assets`)
	s.run(t, `INSERT INTO portal_favorites (user_id, target_type, target_id, created_at) SELECT 'sub-ann', 'project', id, NOW() - right(id, 1)::int * INTERVAL '1 hour' FROM projects`)

	assert.Len(t, s.items(t, "ann", "recents?limit=8&kind=project"), 8, "eight projects, though 100 assets were opened after them")
	for _, it := range s.items(t, "ann", "recents?limit=8") {
		assert.Equal(t, library.KindAsset, it.Kind)
	}
	assert.Equal(t, []string{"project Project I", "project Project H"}, names(s.items(t, "ann", "favorites?limit=2&sort=added&kind=asset&kind=project")))
	assert.Equal(t, []string{"project Project B", "project Project C"}, names(s.items(t, "ann", "favorites?limit=2&sort=name")))
	for _, bad := range []string{"recents?kind=connection", "favorites?sort=size"} {
		code, _ := s.status("ann", http.MethodGet, "/api/v1/portal/"+bad, "")
		assert.Equal(t, http.StatusBadRequest, code, bad)
	}
}

// TestOpensAndStarsGoWithTheItemRealDB (#3654): no matter what deletes it, and
// a renamed application keeps them.
func TestOpensAndStarsGoWithTheItemRealDB(t *testing.T) {
	s := newLibrary(t)
	project := seedKinds(t, s)
	for kind, id := range map[string]string{"page": "kp_lease", "prompt": promptID, "automation": automationID, "application": "planner", "site": "stores", "project": project} {
		for _, ask := range [][2]string{{http.MethodPost, recents}, {http.MethodPut, favorites + kind + "/" + id}} {
			code, answer := s.status("ann", ask[0], ask[1], `{"kind":"`+kind+`","id":"`+id+`"}`)
			require.Equal(t, http.StatusNoContent, code, answer)
		}
	}
	s.run(t, `UPDATE applications SET name = 'store-planner' WHERE id = 'app1'`)
	assert.Contains(t, names(s.items(t, "ann", "recents")), "application store-planner")
	assert.Contains(t, names(s.items(t, "ann", "favorites")), "application store-planner")
	for _, table := range []string{"portal_knowledge_pages", "prompts", "script_versions", "scripts", "applications", "site_environments", "sites", "projects"} {
		s.run(t, "DELETE FROM "+table)
	}
	var left int
	require.NoError(t, s.db.QueryRowContext(t.Context(), `SELECT (SELECT COUNT(*) FROM portal_opens WHERE user_id <> '*') + (SELECT COUNT(*) FROM portal_favorites)`).Scan(&left))
	assert.Zero(t, left)
}

// TestTheLibraryIsFastRealDB (#3654): with 5,000 opens and as many stars.
func TestTheLibraryIsFastRealDB(t *testing.T) {
	s := newLibrary(t)
	project := seedKinds(t, s)
	for _, q := range []string{
		`INSERT INTO projects (id, name, created_by) SELECT 'prj_' || i, 'Project ' || i, 'ann@example.com' FROM generate_series(1, 300) i`,
		`INSERT INTO project_members (project_id, email, role, added_by) SELECT id, 'ann@example.com', 'lead', 'ann@example.com' FROM projects ON CONFLICT DO NOTHING`,
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) SELECT 'as' || i, 'sub-ann', 'ann@example.com', 'Asset ' || i, 'text/csv', 'b', 'k' FROM generate_series(1, 1500) i`,
		`INSERT INTO portal_knowledge_pages (id, slug, title, body, created_by, updated_by, project_id) SELECT 'kp' || i, 'kp' || i, 'Page ' || i, repeat('text ', 500), 'ann@example.com', 'ann@example.com', '` + project + `' FROM generate_series(1, 1400) i`,
		`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		 SELECT 'file' || i, 'user', 'sub-ann', 'plans', i || '.csv', 'File ' || i, '', 'text/csv', i, 'k' || i, 'mcp://file' || i, 'sub-ann', 'ann@example.com' FROM generate_series(1, 1200) i`,
		`INSERT INTO prompts (name, display_name, scope, owner_email, source, status) SELECT 'p' || i, 'Prompt ' || i, 'global', 'ann@example.com', 'operator', 'approved' FROM generate_series(1, 300) i`,
		`INSERT INTO scripts (name, display_name, owner_email) SELECT 's' || i, 'Automation ' || i, 'ann@example.com' FROM generate_series(1, 200) i`,
		`INSERT INTO applications (id, name, owner_email, created_by) SELECT 'ap' || i, 'application-' || i, 'ann@example.com', 'ann@example.com' FROM generate_series(1, 50) i`,
		`INSERT INTO sites (id, name, owner_email, created_by) SELECT 'site' || i, 'site-' || i, 'ann@example.com', 'ann@example.com' FROM generate_series(1, 50) i`,
		`INSERT INTO audit_logs (id, timestamp, tool_name, success, event_kind, parameters) SELECT 'r' || i || p.name, NOW() - i * INTERVAL '1 minute', 'prompt', TRUE, 'prompt_serve', jsonb_build_object('prompt_id', p.id::text) FROM generate_series(1, 300) i, prompts p`,
		`INSERT INTO portal_opens (user_id, target_type, target_id, last_opened_at)
		 SELECT 'sub-ann', k, id, NOW() - (random() * 1000000) * INTERVAL '1 second' FROM (
			SELECT 'project' k, id FROM projects UNION ALL SELECT 'asset', id FROM portal_assets UNION ALL SELECT 'knowledge_page', id FROM portal_knowledge_pages WHERE id LIKE 'kp%'
			UNION ALL SELECT 'resource', id FROM resources UNION ALL SELECT 'prompt', id::text FROM prompts UNION ALL SELECT 'automation', id::text FROM scripts
			UNION ALL SELECT 'application', name FROM applications UNION ALL SELECT 'site', name FROM sites) x ON CONFLICT DO NOTHING`,
		`INSERT INTO portal_favorites (user_id, target_type, target_id, created_at) SELECT user_id, target_type, target_id, last_opened_at FROM portal_opens WHERE user_id = 'sub-ann' AND target_type <> 'resource'`,
		`VACUUM (ANALYZE, PARALLEL 0)`,
	} {
		s.run(t, q)
	}
	var opened int
	require.NoError(t, s.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM portal_opens WHERE user_id = 'sub-ann'`).Scan(&opened))
	require.GreaterOrEqual(t, opened, 5000)
	for _, list := range []string{"recents?limit=8", "recents?limit=20", "favorites?limit=8", "favorites?limit=20&sort=name", "recents?limit=20&kind=page", "recents?limit=20&kind=prompt"} {
		testdb.Within(t, 200*time.Millisecond, list, func() error {
			require.NotEmpty(t, s.items(t, "ann", list))
			return nil
		})
	}
}
