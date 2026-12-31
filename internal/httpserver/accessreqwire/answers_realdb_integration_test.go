//go:build integration

package accessreqwire

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/resourceshare"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// answers are the routes over a database, with a file ann put into each kind
// of library, an asset, a prompt and a site.
type answers struct {
	*testing.T
	db   *sql.DB
	mux  *http.ServeMux
	deps accessreq.Deps
	// history is what the site's history was told.
	history []site.Change
	// roles are the ones a person holds beside "staff", now.
	roles map[string]string
	// told is who was asked by the last request.
	told []string
}

func newAnswers(t *testing.T) *answers {
	a := &answers{T: t, db: testdb.New(t), mux: http.NewServeMux(), roles: map[string]string{"root": "root"}}
	a.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('a1', 'ann', 'ann@example.com', 'Totals', 'text/html', 'b', 'k')`)
	a.exec(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		VALUES ('f1', 'project', 'prj_1', 'references', 'plan.csv', 'plan.csv', '', 'text/csv', 1, 'k', 'mcp://project/prj_1/references/plan.csv', 'ann', 'ann@example.com'),
		       ('f2', 'user', 'ann', 'references', 'own.csv', 'own.csv', '', 'text/csv', 1, 'k', 'mcp://user/ann/references/own.csv', 'ann', 'ann@example.com'),
		       ('f3', 'persona', 'finance', 'close', 'close.csv', 'close.csv', '', 'text/csv', 1, 'k', 'mcp://persona/finance/close/close.csv', 'ann', 'ann@example.com'),
		       ('f4', 'user', 'bob', 'private', 'lease.csv', 'lease.csv', '', 'text/csv', 1, 'k', 'mcp://user/bob/private/lease.csv', 'ann', 'ann@example.com')`)
	a.exec(`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('site_1', 'news', 'ann@example.com', 'ann@example.com')`)
	a.exec(`INSERT INTO site_environments (site_id, name) VALUES ('site_1', 'dev'), ('site_1', 'prod') ON CONFLICT DO NOTHING`)
	for _, who := range []string{"ann", "bob", "mo", "lena", "root"} {
		a.exec(`INSERT INTO users (email, first_name, confirmed) VALUES ('` + who + `@example.com', '` + who + `', TRUE)`)
		a.exec(`INSERT INTO identity_subjects (address, subject, from_person) VALUES ('` + who + `@example.com', '` + who + `', TRUE)`)
		a.holds(who, a.roles[who])
	}
	projectTeam(t)
	sites := &siteAccess{isAdmin: isRoot, address: func(*site.Site, string) string { return "" }, sites: &sitesvc.Service{
		Store: sitestore.New(a.db), Changes: func(_ context.Context, c site.Change) { a.history = append(a.history, c) },
	}}
	st := newStores(&fakeShares{})
	st.personas, st.resources, st.resourceShares = personas(t), dbFiles{a.db}, resourceshare.NewStore(a.db)
	st.assets = a.assets()
	a.deps, _ = assemble(source{db: a.db, stores: st, sites: sites}, Deps{IsAdmin: isRoot, Steps: undo.New(a.db)})
	a.deps.NotifyOwner = func(_ context.Context, _ *accessreq.Request, _ string, to []string) { a.told = to }
	pass := func(h http.Handler) http.Handler { return h }
	accessreq.Register(a.mux, pass, pass, a.deps)
	a.deps.Steps.Mount(a.mux, undo.Portal{SignedIn: pass, Gate: undotest.Open, Who: func(r *http.Request) string { return access.GetUser(r.Context()).Email }})
	return a
}

// assets is the store that has the asset.
func (*answers) assets() fakeAssets {
	return fakeAssets{byID: map[string]*portaldomain.Asset{"a1": {ID: "a1", Name: "Totals", OwnerID: "ann", OwnerEmail: "ann@example.com"}}}
}

// holds makes a person hold a role beside "staff", "" for none, in what they
// present and in the directory.
func (a *answers) holds(who, role string) {
	a.Helper()
	a.roles[who] = role
	raw, err := json.Marshal(a.rolesOf(who))
	require.NoError(a, err)
	a.exec(`UPDATE users SET roles = '` + string(raw) + `' WHERE email = '` + who + `@example.com'`)
}

func (a *answers) rolesOf(who string) []string {
	if a.roles[who] == "" {
		return []string{"staff"}
	}
	return []string{"staff", a.roles[who]}
}

// names is what a person is asked for, from their list, as its total counts.
func (a *answers) names(who, query string) []string {
	a.Helper()
	_, out := a.do(who, http.MethodGet, "/api/v1/portal/access-requests"+query, "")
	got := []string{}
	for _, r := range out["requests"].([]any) {
		got = append(got, r.(map[string]any)["target_name"].(string))
	}
	assert.EqualValues(a, len(got), out["total"], who)
	return got
}

// dbFiles reads what a request needs of a file.
type dbFiles struct{ db *sql.DB }

func (f dbFiles) Get(ctx context.Context, id string) (*resource.Resource, error) {
	var r resource.Resource
	err := f.db.QueryRowContext(ctx, `SELECT id, scope, scope_id, path, display_name, uploader_sub, uploader_email FROM resources WHERE id = $1 AND deleted_at IS NULL`, id).
		Scan(&r.ID, &r.Scope, &r.ScopeID, &r.Path, &r.DisplayName, &r.UploaderSub, &r.UploaderEmail)
	return &r, err
}

func (a *answers) exec(q string) {
	a.Helper()
	_, err := a.db.Exec(q)
	require.NoError(a, err, q)
}

func (a *answers) count(q string) (n int) {
	a.Helper()
	require.NoError(a, a.db.QueryRow(q).Scan(&n))
	return n
}

func (a *answers) do(user, method, path, body string) (code int, out map[string]any) {
	return a.on(context.Background(), user, method, path, body)
}

// byAgent is do as the user's agent, whose tool call reaches the routes.
func (a *answers) byAgent(user, method, path, body string) (code int, out map[string]any) {
	return a.on(selfcall.MarkTool(context.Background()), user, method, path, body)
}

func (a *answers) on(ctx context.Context, user, method, path, body string) (code int, out map[string]any) {
	r := httptest.NewRequestWithContext(access.ContextWithUser(ctx, &access.User{UserID: user, Email: user + "@example.com", Roles: a.rolesOf(user)}), method, path, strings.NewReader(body))
	w := httptest.NewRecorder()
	a.mux.ServeHTTP(w, r)
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// ask asks for an item as kim and answers the request's route.
func (a *answers) ask(path string) string {
	a.Helper()
	return a.askAs("kim", path)
}

func (a *answers) askAs(who, path string) string {
	a.Helper()
	code, out := a.do(who, http.MethodPost, "/api/v1/portal/"+path+"/access-requests", "")
	require.Equal(a, http.StatusCreated, code, out)
	return "/api/v1/portal/access-requests/" + out["id"].(string)
}

const (
	asViewer = `{"permission":"viewer"}`
	shares   = `SELECT count(*) FROM portal_shares WHERE NOT revoked AND origin = 'access_request' AND access_mode = 'restricted' AND shared_with_email = 'kim@example.com'`
)

// TestProjectFileRequest_RealDB: a request for a file in a project's folder is
// listed and answered for by whoever shares the file now, and its answer is
// taken back by them.
func TestProjectFileRequest_RealDB(t *testing.T) {
	a := newAnswers(t)
	route := a.ask("resources/f1")
	own := a.ask("resources/f2")
	assert.Equal(t, []string{"own.csv"}, a.names("ann", ""), "not on the team, she answers for her own file alone")
	assert.Equal(t, []string{"plan.csv"}, a.names("lena", ""))
	assert.Empty(t, a.names("mo", ""), "a Member who put nothing there is not asked")
	assert.Empty(t, a.names("kim", ""))
	assert.ElementsMatch(t, []string{"own.csv", "plan.csv"}, a.names("root", ""))

	const ofPlan = "?target_type=resource&target_id=f1"
	assert.Equal(t, []string{"plan.csv"}, a.names("mo", ofPlan), "she changes the project's files, so she may share this one")
	assert.Empty(t, a.names("ann", ofPlan))
	for _, who := range []string{"ann", "kim"} {
		code, _ := a.do(who, http.MethodPost, route+"/approve", asViewer)
		assert.Equal(t, http.StatusNotFound, code, who)
	}
	code, out := a.do("lena", http.MethodPost, route+"/approve", asViewer)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, 1, a.count(shares+` AND resource_id = 'f1' AND permission = 'viewer' AND created_by = 'lena@example.com'`))

	step := "/api/v1/portal/undo/" + out["undo"].(map[string]any)["id"].(string)
	a.exec(`UPDATE resources SET scope_id = 'prj_2' WHERE id = 'f1'`)
	code, _ = a.do("lena", http.MethodPost, step, "")
	assert.Equal(t, http.StatusForbidden, code, "the file is in a project she does not lead now")
	assert.Equal(t, 1, a.count(shares))
	a.exec(`UPDATE resources SET scope_id = 'prj_1' WHERE id = 'f1'`)
	code, _ = a.do("lena", http.MethodPost, step, "")
	assert.Equal(t, http.StatusOK, code)
	assert.Zero(t, a.count(shares))

	code, _ = a.do("ann", http.MethodPost, own+"/approve", asViewer)
	assert.Equal(t, http.StatusOK, code, "her own file is hers to share")
	a.exec(`UPDATE resources SET uploader_email = 'mo@example.com' WHERE id = 'f1'`)
	assert.Equal(t, []string{"plan.csv"}, a.names("mo", ""), "whoever put it there answers while they change files there")
}

// TestWhereAFileIsNow_RealDB: whoever uploaded a file into a persona's folder
// or another person's library answers for it while they could still open and
// change it there without a share, and takes their answer back only then. After
// that the person whose library it is or an administrator is asked, and nobody
// ever answers their own request.
func TestWhereAFileIsNow_RealDB(t *testing.T) {
	for _, tc := range []struct{ file, name, role, now, asked string }{
		{"f3", "close.csv", "finance", "finn", ""},
		{"f4", "lease.csv", "root", "bob", "bob@example.com"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := newAnswers(t)
			a.roles["finn"] = "finance"
			a.holds("ann", tc.role)
			theirs := a.ask("resources/" + tc.file)
			assert.Equal(t, []string{"ann@example.com"}, a.told)
			assert.Equal(t, []string{tc.name}, a.names("ann", ""))
			code, out := a.do("ann", http.MethodPost, theirs+"/approve", asViewer)
			require.Equal(t, http.StatusOK, code, out)
			step := "/api/v1/portal/undo/" + out["undo"].(map[string]any)["id"].(string)

			a.holds("ann", "")
			code, _ = a.do("ann", http.MethodPost, step, "")
			assert.Equal(t, http.StatusForbidden, code)
			assert.Equal(t, 1, a.count(shares))
			a.exec(`UPDATE portal_shares SET revoked = TRUE`)

			own := a.askAs("ann", "resources/"+tc.file)
			theirs = a.ask("resources/" + tc.file)
			if tc.asked == "" {
				assert.Empty(t, a.told, "administrators are asked")
			} else {
				assert.Equal(t, []string{tc.asked}, a.told)
			}
			assert.Empty(t, a.names("ann", ""))
			assert.Empty(t, a.names("ann", "?target_type=resource&target_id="+tc.file))
			for _, route := range []string{own, theirs} {
				for _, how := range []string{"/approve", "/decline"} {
					code, _ = a.do("ann", http.MethodPost, route+how, map[string]string{"/approve": asViewer}[how])
					assert.Equal(t, http.StatusNotFound, code, how)
				}
			}
			assert.Zero(t, a.count(`SELECT count(*) FROM portal_shares WHERE NOT revoked`))

			// A share of it does not make her one who gives access to it.
			code, out = a.do("root", http.MethodPost, own+"/approve", asViewer)
			require.Equal(t, http.StatusOK, code, out)
			code, _ = a.do("ann", http.MethodPost, theirs+"/approve", asViewer)
			assert.Equal(t, http.StatusNotFound, code)

			assert.Equal(t, []string{tc.name}, a.names(tc.now, "?target_type=resource&target_id="+tc.file))
			code, out = a.do(tc.now, http.MethodPost, theirs+"/approve", asViewer)
			assert.Equal(t, http.StatusOK, code, out)
		})
	}
}

// TestAnAgentAnswersNothing_RealDB: an agent of the owner gives nobody access
// and takes no answer back, and the owner still can afterwards. It takes back
// its own person's request, and that again.
func TestAnAgentAnswersNothing_RealDB(t *testing.T) {
	a := newAnswers(t)
	route := a.ask("assets/a1")
	refused := func(path, body string) {
		t.Helper()
		code, out := a.byAgent("ann", http.MethodPost, path, body)
		assert.Equal(t, http.StatusConflict, code, path)
		assert.Contains(t, out["detail"], "APPROVAL_REQUIRED: a person answers a request for access", path)
	}
	refused(route+"/approve", asViewer)
	refused(route+"/decline", "")
	assert.Zero(t, a.count(shares))
	assert.Equal(t, 1, a.count(`SELECT count(*) FROM access_requests WHERE status = 'pending' AND COALESCE(decided_by, '') = ''`))

	code, out := a.do("ann", http.MethodPost, route+"/approve", asViewer)
	require.Equal(t, http.StatusOK, code, out)
	step := "/api/v1/portal/undo/" + out["undo"].(map[string]any)["id"].(string)
	refused(step, "")
	assert.Equal(t, 1, a.count(shares))
	code, out = a.do("ann", http.MethodPost, step, "")
	assert.Equal(t, http.StatusOK, code, out)
	assert.Zero(t, a.count(shares))

	code, out = a.byAgent("kim", http.MethodDelete, route, "")
	require.Equal(t, http.StatusOK, code, out)
	code, out = a.byAgent("kim", http.MethodPost, "/api/v1/portal/undo/"+out["undo"].(map[string]any)["id"].(string), "")
	assert.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, 1, a.count(`SELECT count(*) FROM access_requests WHERE status = 'pending'`))
}

// TestOwnRequest_RealDB: an administrator neither finds nor answers a request
// of their own.
func TestOwnRequest_RealDB(t *testing.T) {
	a := newAnswers(t)
	route := a.ask("assets/a1")
	a.roles["kim"] = "root"
	assert.Empty(t, a.names("kim", ""))
	code, _ := a.do("kim", http.MethodPost, route+"/approve", asViewer)
	assert.Equal(t, http.StatusNotFound, code)
	assert.Equal(t, []string{"Totals"}, a.names("root", ""))
}

// TestWhoManagesASiteAnswers_RealDB: a request for a site is answered by
// whoever manages it now, and the answer is taken back only by them.
func TestWhoManagesASiteAnswers_RealDB(t *testing.T) {
	a := newAnswers(t)
	require.NoError(t, a.deps.AskSite(context.Background(), &access.User{UserID: "kim", Email: "kim@example.com"}, "site_1", "prod", ""))
	var id string
	require.NoError(t, a.db.QueryRow(`SELECT id FROM access_requests`).Scan(&id))
	route := "/api/v1/portal/access-requests/" + id
	const ofSite = "?target_type=site&target_id=site_1"
	assert.Empty(t, a.names("lee", ofSite))
	code, _ := a.do("lee", http.MethodPost, route+"/approve", asViewer)
	assert.Equal(t, http.StatusNotFound, code)

	a.exec(`INSERT INTO site_grants (site_id, email, level, environments, granted_by) VALUES ('site_1', 'lee@example.com', 'manage', '{}', 'ann@example.com')`)
	assert.Equal(t, []string{"news"}, a.names("lee", ofSite))
	code, out := a.do("lee", http.MethodPost, route+"/approve", asViewer)
	require.Equal(t, http.StatusOK, code, out)
	step := "/api/v1/portal/undo/" + out["undo"].(map[string]any)["id"].(string)
	a.exec(`DELETE FROM site_grants WHERE email = 'lee@example.com'`)
	code, _ = a.do("lee", http.MethodPost, step, "")
	assert.Equal(t, http.StatusForbidden, code)
	assert.Equal(t, 1, a.count(`SELECT count(*) FROM site_grants WHERE email = 'kim@example.com'`))
}

// TestAnswerAndShareAreOne_RealDB: what an approval gives is there when the
// answer is, and not without it.
func TestAnswerAndShareAreOne_RealDB(t *testing.T) {
	a := newAnswers(t)
	require.NoError(t, a.deps.AskSite(context.Background(), &access.User{UserID: "kim", Email: "kim@example.com"}, "site_1", "prod", ""))
	var id string
	require.NoError(t, a.db.QueryRow(`SELECT id FROM access_requests WHERE target_type = 'site'`).Scan(&id))
	routes := []string{a.ask("assets/a1"), a.ask("resources/f2"), "/api/v1/portal/access-requests/" + id}
	const grants = `SELECT count(*) FROM site_grants WHERE email = 'kim@example.com' AND environments = '{prod}'`

	a.exec(`ALTER TABLE undo_steps RENAME TO undo_steps_away`)
	for _, route := range routes {
		code, _ := a.do("ann", http.MethodPost, route+"/approve", asViewer)
		assert.Equal(t, http.StatusInternalServerError, code)
	}
	assert.Zero(t, a.count(shares))
	assert.Zero(t, a.count(grants))
	assert.Empty(t, a.history)
	assert.Equal(t, 3, a.count(`SELECT count(*) FROM access_requests WHERE status = 'pending'`))

	a.exec(`ALTER TABLE undo_steps_away RENAME TO undo_steps`)
	for _, route := range routes {
		code, out := a.do("ann", http.MethodPost, route+"/approve", asViewer)
		assert.Equal(t, http.StatusOK, code, out)
	}
	assert.Equal(t, 2, a.count(shares))
	assert.Equal(t, 1, a.count(grants))
	require.Len(t, a.history, 1)
	assert.Equal(t, "ann@example.com", a.history[0].Actor)
}

// TestTwoAnswersAtOnce_RealDB: of two people who approve at the same time one
// answers, and the other is told so; there is one share.
func TestTwoAnswersAtOnce_RealDB(t *testing.T) {
	a := newAnswers(t)
	for _, item := range []string{"assets/a1", "resources/f2"} {
		route := a.ask(item)
		codes := make([]int, 2)
		var wg sync.WaitGroup
		for i, who := range []string{"ann", "root"} {
			wg.Go(func() { codes[i], _ = a.do(who, http.MethodPost, route+"/approve", asViewer) })
		}
		wg.Wait()
		assert.ElementsMatch(t, []int{http.StatusOK, http.StatusConflict}, codes, item)
	}
	assert.Equal(t, 2, a.count(shares))
}
