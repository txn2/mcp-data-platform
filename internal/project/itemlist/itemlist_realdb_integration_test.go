//go:build integration

package itemlist

import (
	"cmp"
	"context"
	"database/sql"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
)

var (
	priya = project.Actor{Email: "priya@example.com", Subject: "sub-priya"}
	sam   = project.Actor{Email: "sam@example.com", Subject: "sub-sam"}
)

// shelf opens every item for everybody but the plans, which are Priya's.
type shelf struct{}

func (shelf) Resolve(_ context.Context, who project.Actor, kind string, ids []string) (map[string]project.Item, error) {
	out := map[string]project.Item{}
	for i, id := range ids {
		if id == "ast_plans" && who.Email != priya.Email {
			continue
		}
		out[id] = project.Item{Kind: kind, ID: id, Name: "Name of " + id, Facts: map[string]any{"owner": "zoe@example.com", "updated_at": time.Date(2026, 12, 1+i, 0, 0, 0, 0, time.UTC)}}
	}
	return out, nil
}

type world struct {
	t    *testing.T
	db   *sql.DB
	svc  *project.Service
	list *Service
}

func (w *world) exec(query string, args ...any) {
	w.t.Helper()
	_, err := w.db.ExecContext(context.Background(), query, args...)
	require.NoError(w.t, err)
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, ctx := testdb.New(t), context.Background()
	store := projectstore.New(db)
	w := &world{t: t, db: db, svc: &project.Service{Repo: store, Items: shelf{}}}
	w.list = &Service{DB: db, Projects: w.svc, Reader: func(a project.Actor) string { return cmp.Or(a.Subject, a.Email) }}
	for _, p := range []project.Project{{ID: "prj_h", Name: "Harbor Street"}, {ID: "prj_t", Name: "Tills", ParentID: "prj_h"}, {ID: "prj_p", Name: "Payroll"}} {
		p.Status = project.StatusActive
		require.NoError(t, store.Insert(ctx, &p, project.Member{Email: priya.Email, Role: project.RoleLead, AddedBy: priya.Email}))
	}
	_, err := w.svc.SetMember(ctx, priya, "prj_h", project.MemberInput{Email: sam.Email, Role: project.RoleMember}, nil)
	require.NoError(t, err)
	return w
}

func (w *world) link(who project.Actor, id, kind, item string) {
	w.t.Helper()
	require.NoError(w.t, w.svc.Link(context.Background(), who, id, kind, item))
}

func (w *world) of(who project.Actor, query string) *ProjectPage {
	w.t.Helper()
	p, err := w.list.Of(context.Background(), who, "prj_h", httptest.NewRequest("GET", "/list?"+query, nil))
	require.NoError(w.t, err)
	return p
}

func ids(p *ProjectPage) []string {
	out := []string{}
	for _, r := range p.Items {
		out = append(out, r.ID)
	}
	return out
}

// TestWhatBelongsToAProjectIsListedRealDB (#3317): the kinds in their order, a
// few of each, the sub-projects' items marked, and the rest of the facts.
func TestWhatBelongsToAProjectIsListedRealDB(t *testing.T) {
	w := newWorld(t)
	var auto string
	require.NoError(t, w.db.QueryRow(`INSERT INTO scripts (name, owner_email) VALUES ('stock-alerts', 'sam@example.com') RETURNING id::text`).Scan(&auto))
	w.exec(`INSERT INTO script_versions (script_id, version) SELECT id, 1 FROM scripts`)
	w.exec(`INSERT INTO script_schedules (script_id, cron_spec, enabled) SELECT id, spec, spec <> '@hourly' FROM scripts, unnest(ARRAY['@hourly', '0 2 * * *']) spec`)
	w.exec(`INSERT INTO script_runs (id, script_id, script_version_id, version, status, trigger_kind) SELECT 'dpx_1', script_id, id, 1, 'failed', 'tool' FROM script_versions`)
	w.exec(`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('st_1', 'harbor-street', 'priya@example.com', 'priya@example.com')`)
	w.exec(`INSERT INTO site_environments (site_id, name) VALUES ('st_1', 'live'), ('st_1', 'staging')`)
	w.exec(`INSERT INTO site_project_grants (site_id, project_id, level, environments, granted_by) VALUES ('st_1', 'prj_h', 'view', '{staging}', 'priya@example.com')`)
	w.exec(`INSERT INTO resources (id, scope, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub)
		VALUES ('r1', 'global', 'drawings', 'a.pdf', 'a', '', 'application/pdf', 10, 'k', 'u1', 's'), ('r2', 'global', 'drawings/first', 'b.pdf', 'b', '', 'application/pdf', 5, 'k', 'u2', 's'),
		       ('r3', 'global', 'drawings-old', 'c.pdf', 'c', '', 'application/pdf', 7, 'k', 'u3', 's')`)
	w.link(priya, "prj_h", project.KindSite, "harbor-street")
	w.link(priya, "prj_h", project.KindAutomation, auto)
	w.link(priya, "prj_h", project.KindResourceFolder, "global/drawings")
	for _, a := range []string{"ast_1", "ast_2", "ast_plans"} {
		w.link(priya, "prj_h", project.KindAsset, a)
	}
	w.link(priya, "prj_t", project.KindAsset, "ast_signs")
	w.link(priya, "prj_t", project.KindAsset, "ast_1")

	p := w.of(priya, "each=1")
	assert.Equal(t, []string{"harbor-street", auto, "ast_plans", "global/drawings"}, ids(p))
	assert.Equal(t, []int{7, 7, 1, 0}, []int{p.Total, p.All, p.Below, p.Hidden})
	assert.Equal(t, map[string]any{"level": "view", "environments": []any{"staging"}}, p.Items[0].Facts["team_access"])
	assert.Equal(t, []any{"0 2 * * *", "UTC", true}, []any{p.Items[1].Facts["cron_spec"], p.Items[1].Facts["timezone"], p.Items[1].Facts["failing"]})
	assert.Equal(t, []any{2.0, 15.0}, []any{p.Items[3].Facts["files"], p.Items[3].Facts["size_bytes"]})
	assert.NotZero(t, p.Items[3].Facts["updated_at"])

	p = w.of(sam, "sub_projects=false&f.kind=asset&sort=name")
	assert.Equal(t, []string{"ast_1", "ast_2"}, ids(p))
	assert.Equal(t, []int{5, 1, 1}, []int{p.All, p.Below, p.Hidden}, "the plans are counted as one Sam cannot open, and not named")
	assert.Equal(t, map[string]int{project.KindAsset: 1}, p.HiddenKinds)
	assert.Empty(t, w.of(priya, "").HiddenKinds)
	p = w.of(sam, "q=tills")
	assert.Equal(t, []string{"ast_signs"}, ids(p), "the name of the sub-project is searched")
	assert.Equal(t, "Tills", p.Items[0].ProjectName)
	assert.Len(t, w.of(sam, "q=asset").Items, 3, "the kind is searched")
	_, err := w.list.Of(context.Background(), sam, "prj_p", httptest.NewRequest("GET", "/list", nil))
	require.ErrorIs(t, err, project.ErrNotFound)
}

// TestTheListSaysWhatOneMayTakeOutRealDB (#3317, #3323, #3326): by the rule that
// takes it out, and never an item of a sub-project.
func TestTheListSaysWhatOneMayTakeOutRealDB(t *testing.T) {
	w := newWorld(t)
	admin, vera := project.Actor{Email: "alex@example.com", Admin: true}, project.Actor{Email: "vera@example.com"}
	_, err := w.svc.SetMember(context.Background(), priya, "prj_h", project.MemberInput{Email: vera.Email, Role: project.RoleViewer}, nil)
	require.NoError(t, err)
	w.link(admin, "prj_h", project.KindWebhookSource, "orders")
	w.link(admin, "prj_h", project.KindSecret, "till-key")
	w.link(priya, "prj_h", project.KindKnowledgePage, "kp_1")
	w.link(priya, "prj_h", project.KindAsset, "ast_1")
	w.link(priya, "prj_t", project.KindAsset, "ast_signs")
	may := func(who project.Actor) []string {
		out := []string{}
		p := w.of(who, "sort=name")
		assert.Empty(t, p.HiddenKinds, "a secret has an answer of its own")
		for _, r := range p.Items {
			if r.CanTakeOut {
				out = append(out, r.Kind)
			}
		}
		return out
	}
	assert.Equal(t, []string{project.KindAsset, project.KindKnowledgePage, project.KindWebhookSource}, may(admin))
	assert.Equal(t, []string{project.KindAsset, project.KindKnowledgePage}, may(priya))
	assert.Equal(t, []string{project.KindAsset}, may(sam))
	assert.Empty(t, may(vera))
}

// TestWhatAFolderAndASourceKeepRealDB (#3326): how many files, their size, the
// newest and who saved it; nothing for a source whose library the reader does
// not open, which says no folder.
func TestWhatAFolderAndASourceKeepRealDB(t *testing.T) {
	w := newWorld(t)
	w.exec(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email, updated_at, deleted_at)
		VALUES ('o1', 'persona', 'stores', 'webhooks/orders/2026-12-01', 'a', 'a', '', 'x/y', 10, 'k', 'o1', 's', 'sam@example.com', '2026-12-01T09:00:00Z', NULL),
		       ('o2', 'persona', 'stores', 'webhooks/orders/2026-12-02', 'a', 'a', '', 'x/y', 20, 'k', 'o2', 's', 'sam@example.com', '2026-12-02T09:00:00Z', NULL),
		       ('o3', 'persona', 'stores', 'webhooks/orders/2026-12-03', 'a', 'a', '', 'x/y', 40, 'k', 'o3', 's', 'sam@example.com', '2026-12-03T09:00:00Z', NOW())`)
	w.exec(`INSERT INTO resource_versions (resource_id, version, mime_type, size_bytes, s3_key, uploader_sub, uploader_email) VALUES ('o2', 1, 'x/y', 1, 'k', 's', 'sam@example.com'), ('o2', 2, 'x/y', 1, 'k', 's', 'priya@example.com')`)
	row := func(kind, id string, facts map[string]any) Row {
		return Row{Item: project.Item{Kind: kind, ID: id, Facts: facts}}
	}
	rows := []Row{
		row(project.KindWebhookSource, "orders", map[string]any{"files_folder": "persona/stores/webhooks/orders"}),
		row(project.KindWebhookSource, "door", map[string]any{}),
		row(project.KindResourceFolder, "persona/stores/webhooks", map[string]any{}),
		row(project.KindResource, "o1", map[string]any{}),
		row(project.KindResource, "o2", map[string]any{}),
	}
	require.NoError(t, Facts(context.Background(), w.db, []string{}, rows))
	kept := map[string]any{"files": 2.0, "size_bytes": 30.0, "updated_at": time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC), "changed_by": "priya@example.com"}
	got, _ := rows[0].Facts["kept"].(map[string]any)
	at, _ := got["updated_at"].(time.Time)
	got["updated_at"] = at.UTC()
	assert.Equal(t, kept, got)
	assert.Empty(t, rows[1].Facts)
	assert.Equal(t, 2.0, rows[2].Facts["files"])
	assert.Equal(t, []any{"sam@example.com", "priya@example.com"}, []any{rows[3].Facts["changed_by"], rows[4].Facts["changed_by"]})
}

// TestAddingBeginsWithWhatWasUsedLastRealDB (#3317).
func TestAddingBeginsWithWhatWasUsedLastRealDB(t *testing.T) {
	w := newWorld(t)
	w.link(priya, "prj_p", project.KindSite, "payroll")
	w.link(priya, "prj_h", project.KindAsset, "ast_1")
	w.exec(`INSERT INTO portal_opens (user_id, target_type, target_id, last_opened_at) VALUES
		('sub-priya', 'asset', 'ast_9', NOW() + INTERVAL '1 hour'), ('sub-priya', 'asset', 'ast_1', NOW()), ('sub-priya', 'view', 'v1', NOW()),
		('sub-sam', 'asset', 'ast_plans', NOW()), ('sub-sam', 'collection', 'col_1', NOW())`)
	add, err := w.list.ToAdd(context.Background(), priya, "prj_h")
	require.NoError(t, err)
	assert.Equal(t, []string{"ast_9", "payroll"}, []string{add.Recent[0].ID, add.Recent[1].ID})
	assert.Equal(t, []Here{{project.KindAsset, "ast_1"}}, add.Here)
	add, err = w.list.ToAdd(context.Background(), sam, "prj_h")
	require.NoError(t, err)
	require.Len(t, add.Recent, 1, "nothing Priya used, and not the plans he can no longer open")
	assert.Equal(t, "col_1", add.Recent[0].ID)
	_, err = w.list.ToAdd(context.Background(), sam, "prj_p")
	require.ErrorIs(t, err, project.ErrNotFound)
}

// TestFoldersAreFoundInTheLibrariesOneOpensRealDB (#3317).
func TestFoldersAreFoundInTheLibrariesOneOpensRealDB(t *testing.T) {
	w := newWorld(t)
	w.exec(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub)
		VALUES ('r1', 'global', NULL, 'stores/Drawings/first', 'a.pdf', 'a', '', 'application/pdf', 10, 'k', 'u1', 's'),
		       ('r2', 'persona', 'finance', 'drawings of pay', 'b.pdf', 'b', '', 'application/pdf', 5, 'k', 'u2', 's')`)
	w.exec(`INSERT INTO resource_folders (scope, scope_id, path, created_by) VALUES ('user', 'sub-sam', 'my drawings', 'sam@example.com'), ('global', NULL, 'stores', ''),
		('global', NULL, 'stores/Drawings', ''), ('global', NULL, 'stores/Drawings/first', ''), ('persona', 'finance', 'drawings of pay', '')`)
	found := func(who project.Actor, q string) (out []string) {
		t.Helper()
		f, err := w.list.Folders(context.Background(), who, q)
		require.NoError(t, err)
		assert.Equal(t, len(f.Items), f.Total)
		for _, it := range f.Items {
			out = append(out, it.ID)
		}
		return out
	}
	assert.Equal(t, []string{"user/sub-sam/my drawings", "global/stores/Drawings", "global/stores/Drawings/first"}, found(sam, "drawings"))
	assert.Equal(t, []string{"global/stores/Drawings", "global/stores/Drawings/first"}, found(priya, "DRAWINGS stores"))
	assert.Empty(t, found(priya, "pay"))
	assert.Empty(t, found(priya, "100%"))
	assert.Equal(t, []string{"persona/finance/drawings of pay"}, found(project.Actor{Email: "alex@example.com", Admin: true}, "pay"))
	assert.Empty(t, found(project.Actor{Email: "out@example.com", External: true}, "drawings"))
}

// TestOwnersAreSortedByNameRealDB (#3330): by the name a page shows, and
// someone the directory has no name for by their address.
func TestOwnersAreSortedByNameRealDB(t *testing.T) {
	w := newWorld(t)
	w.exec(`INSERT INTO users (email, first_name, last_name, source) VALUES ('zoe@example.com', 'Ada', 'Zimmer', 'test'), ('adam@example.com', 'Yusuf', 'Khan', 'test')`)
	rows := []Row{}
	for _, owner := range []string{"adam@example.com", "", "zoe@example.com", "nora@example.com"} {
		rows = append(rows, Row{Item: project.Item{Kind: project.KindAsset, ID: "a" + owner, Name: owner, Facts: map[string]any{"owner": owner}}})
	}
	page, err := List(httptest.NewRequest("GET", "/?sort=owner", nil), w.db, rows, project.Kinds, func(Row) []string { return nil })
	require.NoError(t, err)
	got := []string{}
	for _, r := range page.Items {
		got = append(got, r.Name)
	}
	assert.Equal(t, []string{"zoe@example.com", "nora@example.com", "adam@example.com", ""}, got)
}
