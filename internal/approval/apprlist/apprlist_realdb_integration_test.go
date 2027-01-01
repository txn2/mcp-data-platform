//go:build integration

package apprlist

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprwaits"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitestatus"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

var (
	sam   = approval.Actor{Email: "sam@example.com"}
	dana  = approval.Actor{Email: "Dana@example.com", Persona: "engineer+finance"}
	kim   = approval.Actor{Email: "kim@example.com"}
	admin = approval.Actor{Email: "root@example.com", Admin: true}
	all   = listquery.Request{Page: 1, PerPage: 200}
)

type queue struct {
	Lists
	svc *approval.Service
	id  map[string]string
	t   *testing.T
}

func (q queue) exec(statement string, args ...any) {
	q.t.Helper()
	_, err := q.DB.ExecContext(context.Background(), statement, args...)
	require.NoError(q.t, err)
}

// seeded is one request of each purpose, all sam's, on a site, an application
// and a script that exist.
func seeded(t *testing.T) queue {
	t.Helper()
	db := testdb.New(t)
	ctx := context.Background()
	scripts := scriptstore.New(db)
	q := queue{Lists: Lists{DB: db}, id: map[string]string{}, t: t}
	q.svc = &approval.Service{Store: approval.NewPostgresStore(db), Scripts: scripts}
	asked := apprwaits.People{
		Approvers: func(context.Context) []string { return []string{"root@example.com", "boss@example.com"} },
		Members: func(_ context.Context, persona string) []string {
			if persona == "finance" {
				return []string{"dana@example.com"}
			}
			return nil
		},
	}
	q.Disconnected, q.WaitsOn = q.svc.Disconnected, asked.WaitsOn
	q.exec(`INSERT INTO users (email, first_name, last_name) VALUES ('sam@example.com', 'Zoe', 'Ortiz'), ('kim@example.com', 'Ada', 'Park')`)
	sc := &script.Script{Name: "guard", Source: "def check(call):\n    return None\n", OwnerEmail: sam.Email, Enabled: true}
	require.NoError(t, scripts.Create(ctx, sc, script.Author{Email: sam.Email}))
	q.exec(`INSERT INTO sites (id, name, owner_email, created_by) VALUES ('site_1', 'store-finder', 'sam@example.com', 'sam@example.com')`)
	q.exec(`INSERT INTO site_releases (id, site_id, number, file_count, total_bytes, manifest_sha256, created_by) VALUES
		('rel_14', 'site_1', 14, 1, 1, 'd14', 'sam@example.com'), ('rel_15', 'site_1', 15, 1, 1, 'd15', 'sam@example.com')`)
	q.exec(`INSERT INTO site_environments (site_id, name, release_number) VALUES ('site_1', 'prod', 14)`)
	q.exec(`INSERT INTO site_domains (hostname, site_id, environment, created_by) VALUES ('www.example.com', 'site_1', 'prod', 'sam@example.com')`)
	q.exec(`INSERT INTO applications (id, name, owner_email, created_by) VALUES ('app_1', 'shift-planner', 'sam@example.com', 'sam@example.com')`)
	q.exec(`INSERT INTO application_environments (application_id, name, position, release) VALUES ('app_1', 'prod', 0, 8)`)

	agent := sam
	agent.Agent = true
	add := func(key string) func(*approval.Request, error) {
		return func(r *approval.Request, err error) {
			t.Helper()
			require.NoError(t, err, key)
			q.id[key] = r.ID
		}
	}
	add("call")(q.svc.SubmitCall(ctx, sam, approval.CallRequest{
		Tool: "api_invoke_endpoint", Connection: "mail", Operation: "sendMessage", Calls: 1200, Reason: "The guests asked",
		Handlers: []approval.HandlerAsk{{Script: "guard"}}, Approvers: []string{"dana@example.com"},
	}))
	add("plan")(q.svc.SubmitPlan(ctx, approval.SubmitPlan{
		ID: "apr_plan", ScriptID: sc.ID, Script: sc.Name, Version: 1, RunID: "sr_1", SHA256: "x", Connection: "mail",
		Plan: approval.Plan{Mode: approval.PlanExact, Calls: 1, Items: 1, Groups: []approval.PlanGroup{}}, Approvers: []string{"finance"}, RequesterEmail: sam.Email,
	}))
	add("file")(q.svc.SubmitFile(ctx, approval.SubmitFile{
		Script: sc.Name, Owner: sam.Email, File: approval.File{Kind: approval.FileResource, ID: "res_1", Name: "prices.csv", Version: 4}, Approvers: []string{"kim@example.com"},
	}))
	add("handler")(q.svc.Submit(ctx, sam, approval.Submit{Script: "guard", Version: 1, Purpose: approval.PurposeCallHandler}))
	add("form")(q.svc.Submit(ctx, sam, approval.Submit{Script: "guard", Version: 1}))
	add("release")(q.svc.SubmitRelease(ctx, agent, approval.SubmitRelease{ReleaseID: "rel_15", Site: "store-finder", Number: 15, Target: "prod", Digest: "d15"}))
	env := func(purpose, target, stamp, rendering string) (*approval.Request, error) {
		in := approval.SubmitEnvironment{SiteID: "site_1", Site: "store-finder", Target: target, Stamp: stamp, Purpose: purpose, Rendering: rendering}
		if purpose == approval.PurposeSiteApplication {
			in.ApplicationID = "app_1"
		}
		return q.svc.SubmitEnvironment(ctx, sam, in)
	}
	add("public")(env(approval.PurposeSitePublic, "www.example.com", "public:1", ""))
	add("redirect")(env(approval.PurposeSiteRedirect, "prod", sitestatus.Stamp(site.EnvironmentStatus{RedirectTo: "https://shop.example.com/a", KeepPath: true}), ""))
	add("folder")(env(approval.PurposeSiteFolder, "prod", "f", "/photos from global:photos-2026 to persona/finance:photos to 2027"))
	add("open")(env(approval.PurposeSiteApplication, "prod", "o", "https://id.example.com as client c"))
	move := appsvc.Move{App: "shift-planner", Action: appsvc.MovePromote, Environment: "prod", From: "staging", Release: 9, Running: 8}
	app := func(purpose, stamp, rendering string) (*approval.Request, error) {
		return q.svc.SubmitApplicationIdentity(ctx, agent, approval.SubmitApplicationIdentity{
			Purpose: purpose, ApplicationID: "app_1", Application: "shift-planner", Environment: "prod", Rendering: rendering, Stamp: stamp,
		})
	}
	add("identity")(app("", "i", "https://id.example.com/realm as client c"))
	add("move")(app(approval.PurposeApplicationRelease, "m", move.Question()))
	rename := func(purpose, id, from, to string) (*approval.Request, error) {
		return q.svc.SubmitRename(ctx, agent, approval.SubmitRename{Purpose: purpose, SubjectID: id, From: from, To: to, Stamp: "r"})
	}
	add("rename")(rename(approval.PurposeApplicationRename, "app_1", "shift-planner", "rota-planner"))
	add("rename script")(rename(approval.PurposeScriptRename, sc.ID, "guard", "watcher"))
	return q
}

func (q queue) list(actor approval.Actor, part string, req listquery.Request) *List {
	q.t.Helper()
	if req.Page == 0 {
		req.Page, req.PerPage = 1, 200
	}
	got, err := q.List(context.Background(), actor, part, req)
	require.NoError(q.t, err)
	return got
}

func (q queue) waits(actor approval.Actor, most int) Waiting {
	q.t.Helper()
	got, err := q.Waits(context.Background(), actor, most, func(ctx context.Context, ids []string) ([]approval.Request, error) {
		return q.svc.List(ctx, actor, approval.Filter{IDs: ids, Limit: len(ids)})
	})
	require.NoError(q.t, err)
	return got
}

// TestRealDB_ARequestWaitsOnItsOwner is #3600: what an administrator owns waits
// on them, whoever asked, and is in no queue of the others; what they asked for
// waits on them; and a request nobody owns, or whose owner may not decide, is
// the administrators'.
func TestRealDB_ARequestWaitsOnItsOwner(t *testing.T) {
	q := seeded(t)
	boss := approval.Actor{Email: "Boss@example.com", Admin: true}
	assert.Zero(t, q.waits(boss, 50).Total, "a member owns all of it")
	q.exec(`UPDATE sites SET owner_email = 'boss@example.com'`)
	q.exec(`UPDATE applications SET owner_email = 'boss@example.com'`)
	owned := q.waits(boss, 50)
	assert.Equal(t, 8, owned.Total)
	for _, p := range owned.Pages {
		noun := "application"
		if strings.HasPrefix(p.Request.SubjectKind, "site") {
			noun = "site"
		}
		assert.Equal(t, waitson.ByName(waitson.Owner, noun, "boss@example.com"), *p.WaitsOn, p.Asks)
	}
	others := q.waits(admin, 50)
	assert.Zero(t, others.Total)
	assert.Equal(t, 3, others.Queues[0].Total, "the script's own requests are nobody's")
	assert.Len(t, q.list(admin, PartDecide, all).Items, len(asked), "and every administrator may still decide them all")

	q.exec(`UPDATE scripts SET owner_email = 'boss@example.com'`)
	assert.Equal(t, 12, q.waits(boss, 50).Total, "the plan among them: its owner may decide it, before its persona is asked")
	q.exec(`UPDATE approval_requests SET requester_email = 'root@example.com' WHERE id = $1`, q.id["release"])
	assert.Equal(t, 11, q.waits(boss, 50).Total)
	mine := q.waits(admin, 50)
	assert.Equal(t, 1, mine.Total)
	assert.Equal(t, waitson.ByName(waitson.Asked, "", "root@example.com"), *mine.Pages[0].WaitsOn)

	// A file is its owner's by the row it is.
	q.exec(`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('as_1', 'boss', 'boss@example.com', 'prices.csv', 'text/csv', 'b', 'k')`)
	q.exec(`UPDATE approval_requests SET approvers = '{}', file = jsonb_set(jsonb_set(file, '{kind}', '"asset"'), '{id}', '"as_1"') WHERE id = $1`, q.id["file"])
	q.exec(`UPDATE scripts SET owner_email = 'sam@example.com'`)
	assert.Equal(t, waitson.ByName(waitson.Owner, "file", "boss@example.com"), *q.page(boss, "file").WaitsOn)
}

func (q queue) page(actor approval.Actor, key string) *Page {
	q.t.Helper()
	r, err := q.svc.Get(context.Background(), actor, q.id[key])
	require.NoError(q.t, err)
	p, err := q.Page(context.Background(), actor, r)
	require.NoError(q.t, err)
	return p
}

// keys names the requests of a list in its order.
func (q queue) keys(l *List) []string {
	out := []string{}
	for _, i := range l.Items {
		for k, id := range q.id {
			if id == i.ID {
				out = append(out, k)
			}
		}
	}
	return out
}

var asked = map[string][2]string{
	"call":          {TypeCall, "Allow 1,200 more “sendMessage” calls on mail"},
	"plan":          {TypePlan, "Let “guard” make 1 call"},
	"file":          {TypeFile, "Use version 4 of prices.csv"},
	"handler":       {TypeHandler, "Let version 1 of “guard” check calls"},
	"form":          {TypeForm, "Open version 1 of “guard” to everyone"},
	"release":       {TypeRelease, "Put release 15 of “store-finder” on production"},
	"public":        {TypePublic, "Make “store-finder” public"},
	"redirect":      {TypeRedirect, "Send visitors of “store-finder” to shop.example.com"},
	"folder":        {TypeFolder, "Show another folder on “store-finder”"},
	"open":          {TypeApplication, "Open “store-finder” to everyone who uses “shift-planner”"},
	"identity":      {TypeIdentity, "Sign people in to “shift-planner” through id.example.com"},
	"move":          {TypeMove, "Release version 9 of “shift-planner” to production"},
	"rename":        {TypeRename, "Rename “shift-planner” to “rota-planner”"},
	"rename script": {TypeRename, "Rename “guard” to “watcher”"},
}

// TestRealDB_EveryRequestSaysWhatItAsks holds the sentence and the words of
// every purpose, and that the version of an application is read out of the
// question its request carries, however the move is worded.
func TestRealDB_EveryRequestSaysWhatItAsks(t *testing.T) {
	q := seeded(t)
	got := q.list(admin, PartAll, all)
	require.Len(t, got.Items, len(asked))
	assert.Equal(t, len(asked), got.Total)
	for _, i := range got.Items {
		key := q.keys(&List{Items: []Item{i}})[0]
		assert.Equal(t, asked[key], [2]string{i.Type, i.Asks}, key)
		assert.Equal(t, approval.StatusPending, i.Status)
		assert.True(t, i.CanDecide)
		p := q.page(admin, key)
		assert.Equal(t, i.Asks, p.Asks)
		assert.NotEmpty(t, p.Words.Approve, key)
		assert.NotEmpty(t, p.Words.Decline, key)
		assert.Empty(t, p.Words.Outcome, key)
		for _, w := range append(p.Words.Approve, p.Words.Decline) {
			assert.NotContains(t, w, "%!", key)
		}
	}
	for question, want := range map[string]string{
		(appsvc.Move{App: "shift-planner", Action: appsvc.MoveRollback, Environment: "prod", Release: 7, Running: 8}).Question(): "Go back to version 7 of “shift-planner” on production",
		// As releases before v1.200 stored it: without the number of the release it goes to.
		"An agent asks to roll environment staging of application shift-planner back from release 8 to the release before it.":                                                               "Go back to the previous version of “shift-planner” on production",
		(appsvc.Move{App: "shift-planner", Environment: "prod", Release: 9, Running: 8, Detail: "guard at version 3"}).Question():                                                            "Release version 9 of “shift-planner” to production",
		(appsvc.Move{App: "shift-planner", Action: appsvc.MovePromote, Environment: "prod", From: "dev", Release: 5, Running: 4, Asked: true, Detail: "site a to its release 2"}).Question(): "Release version 5 of “shift-planner” to production",
	} {
		q.exec(`UPDATE approval_requests SET call_rendering = $2 WHERE id = $1`, q.id["move"], question)
		assert.Equal(t, want, q.page(admin, "move").Asks)
	}
}

// TestRealDB_APromotionIsMadeByItsOwnRelease: what an administrator approved is
// carried out when that release goes there, not when another one does (#3753).
func TestRealDB_APromotionIsMadeByItsOwnRelease(t *testing.T) {
	q := seeded(t)
	q.exec(`UPDATE approval_requests SET status = 'approved', decided_at = now() - interval '1 hour', version = 5 WHERE id = $1`, q.id["move"])
	moved := func(release int) {
		q.exec(`INSERT INTO application_moves (application_id, environment, action, to_release) VALUES ('app_1', 'prod', 'promote', $1)`, release)
	}
	moved(6)
	assert.False(t, q.page(admin, "move").Facts.Done)
	moved(5)
	assert.True(t, q.page(admin, "move").Facts.Done)
}

// TestRealDB_ThePartsHoldWhatEachReaderMaySee compares the list with the rules
// that answer and decide one request, for readers of every kind.
func TestRealDB_ThePartsHoldWhatEachReaderMaySee(t *testing.T) {
	q := seeded(t)
	ctx := context.Background()
	for name, actor := range map[string]approval.Actor{"requester": sam, "named by persona": dana, "named": kim, "administrator": admin, "stranger": {Email: "eve@example.com", Persona: "sales"}} {
		read, decide := []string{}, []string{}
		for key, id := range q.id {
			r, err := q.svc.Get(ctx, actor, id)
			if err != nil {
				require.ErrorIs(t, err, approval.ErrNotFound)
				continue
			}
			read = append(read, key)
			if approval.MayDecide(actor, r) {
				decide = append(decide, key)
			}
		}
		every, todo := q.list(actor, PartAll, all), q.list(actor, PartDecide, all)
		assert.ElementsMatch(t, read, q.keys(every), name)
		assert.ElementsMatch(t, decide, q.keys(todo), name)
		assert.Equal(t, Part{All: len(read), Total: len(read)}, every.Parts[PartAll], name)
		assert.Equal(t, Part{All: len(decide), Total: len(decide)}, every.Parts[PartDecide], name)
		assert.Equal(t, len(read), every.All, name)
		wait := map[string]map[string]int{
			"named by persona": {"": 1, "finance": 1}, // the call names her, and the plan her persona
			"named":            {"": 1},
			"administrator":    {waitson.Administrators: len(asked) - 3, "finance": 1},
		}[name]
		waits := q.waits(actor, 2)
		assert.Equal(t, wait[""], waits.Total, name)
		assert.Len(t, waits.Pages, min(2, wait[""]), name)
		shown := waits.Pages
		for _, group := range waits.Queues {
			assert.Equal(t, wait[group.Name], group.Total, name+" "+group.Name)
			assert.Len(t, group.Pages, min(2, group.Total))
			shown = append(shown, group.Pages...)
		}
		for _, w := range shown {
			assert.Equal(t, w.WaitsOn, q.page(actor, q.keys(&List{Items: []Item{w.Item}})[0]).WaitsOn)
			assert.Equal(t, asked[q.keys(&List{Items: []Item{w.Item}})[0]][1], w.Asks)
			assert.NotEmpty(t, w.Words.Approve)
		}
	}
	mine := q.list(sam, PartAsked, all)
	assert.Len(t, mine.Items, len(asked))
	for _, i := range mine.Items {
		assert.False(t, i.CanDecide)
		assert.Equal(t, i.Type == TypePlan || i.Type == TypeFile, i.CanWithdraw, i.Type)
	}
	assert.Empty(t, q.list(kim, PartAsked, all).Items)
	stranger := q.list(approval.Actor{Email: "eve@example.com"}, PartAll, listquery.Request{Query: "store-finder"})
	assert.Zero(t, stranger.All+stranger.Total)
	assert.Empty(t, stranger.Filters["type"], "no number tells of a request that is not shown")
	assert.Empty(t, stranger.Filters["by"])
}

// TestRealDB_AFileWaitedForByOthersIsNotTakenBack holds the rule of
// withdrawing on the list.
func TestRealDB_AFileWaitedForByOthersIsNotTakenBack(t *testing.T) {
	q := seeded(t)
	require.NoError(t, scriptstore.New(q.DB).Create(context.Background(), &script.Script{Name: "other", Source: "x = 1\n", OwnerEmail: kim.Email}, script.Author{Email: kim.Email}))
	q.exec(`INSERT INTO script_runs (id, script_id, script_version_id, status, request_id)
		SELECT 'run_o', s.id, v.id, 'waiting', $1 FROM scripts s JOIN script_versions v ON v.script_id = s.id WHERE s.name = 'other'`, q.id["file"])
	mine := q.list(sam, PartAsked, listquery.Request{Filters: map[string][]string{"type": {TypeFile}}})
	require.Len(t, mine.Items, 1)
	assert.False(t, mine.Items[0].CanWithdraw)
	_, err := q.svc.Decide(context.Background(), sam, q.id["file"], approval.DecisionWithdraw, "")
	require.ErrorIs(t, err, approval.ErrNotAllowed)
	assert.NotContains(t, q.keys(q.list(kim, PartDecide, all)), "file", "whose own run needs it does not decide it")
	assert.Contains(t, q.keys(q.list(kim, PartAll, all)), "file")
	p := q.page(admin, "file")
	assert.Contains(t, p.Words.Decline, "1 waiting run will stop.")
}

func TestRealDB_FiltersOrdersAndSearch(t *testing.T) {
	q := seeded(t)
	ctx := context.Background()
	_, err := q.svc.Decide(ctx, admin, q.id["form"], approval.DecisionDeny, "Not before Monday")
	require.NoError(t, err)
	_, err = q.svc.Decide(ctx, sam, q.id["file"], approval.DecisionWithdraw, "")
	require.NoError(t, err)
	q.exec(`UPDATE approval_requests SET expires_at = now() - interval '1 minute' WHERE id = $1`, q.id["plan"])
	q.exec(`UPDATE approval_requests SET requester_email = 'kim@example.com', created_at = now() - interval '9 days' WHERE id = $1`, q.id["release"])

	got := q.list(admin, PartAll, all)
	status := map[string]int{}
	for _, v := range got.Filters["status"] {
		status[v.Value] = v.Count
	}
	assert.Equal(t, map[string]int{"pending": 11, "denied": 1, "withdrawn": 1, "expired": 1}, status, "a request whose time is up waits no longer")
	assert.Equal(t, Part{All: 11, Total: 11}, got.Parts[PartDecide])

	by := func(filters map[string][]string) []string {
		return q.keys(q.list(admin, PartAll, listquery.Request{Filters: filters}))
	}
	assert.ElementsMatch(t, []string{"plan", "file"}, by(map[string][]string{"decided_by": {"nobody"}}))
	assert.Equal(t, []string{"form"}, by(map[string][]string{"decided_by": {"root@example.com"}}))
	assert.Equal(t, []string{"release"}, by(map[string][]string{"by": {"kim@example.com"}}))
	assert.ElementsMatch(t, []string{"release", "identity", "move", "rename", "rename script"}, by(map[string][]string{"agent": {"yes"}}))
	assert.ElementsMatch(t, []string{"form", "file"}, by(map[string][]string{"closed": {"7d"}}))
	assert.Len(t, by(map[string][]string{"at": {"7d"}}), 13)
	for text, want := range map[string][]string{
		"shift-planner VERSION": {"move"}, "guests": {"call"}, "ada park": {"release"}, "1,200": {"call"}, "nothing-like-it": {},
	} {
		assert.Equal(t, want, q.keys(q.list(admin, PartAll, listquery.Request{Query: text})), text)
	}
	assert.Equal(t, "release", q.keys(q.list(admin, PartAll, listquery.Request{Sort: "by"}))[0], "by the name shown: Ada Park before Zoe Ortiz")
	assert.Equal(t, "expired", q.list(admin, PartAll, listquery.Request{Sort: "status", Desc: true}).Items[0].Status)
	named := q.list(admin, PartAll, listquery.Request{Sort: "name"}).Items
	assert.Equal(t, []string{"Allow", "Let"}, []string{strings.Fields(named[0].Asks)[0], strings.Fields(named[1].Asks)[0]}, "by what is asked")
	assert.Contains(t, named[13].Asks, "Use version 4")
	for _, sort := range Fields().Sorts {
		assert.Len(t, q.list(admin, PartAll, listquery.Request{Sort: sort}).Items, 14, sort)
	}
	// The other parts count without the filters that mean nothing in them.
	narrowed := q.list(admin, PartAll, listquery.Request{Query: "store-finder", Filters: map[string][]string{"status": {"denied"}}})
	assert.Zero(t, narrowed.Total)
	assert.Equal(t, Part{All: 11, Total: 5}, narrowed.Parts[PartDecide])
	first := narrowed.Filters["type"]
	assert.Empty(t, first)
	assert.Equal(t, "Site releases", labelOf(TypeRelease))
	for _, v := range got.Filters["type"] {
		assert.NotEmpty(t, v.Label, v.Value)
	}
}

// TestRealDB_TheQueueIsWalkedInItsOrder holds the place of a request among
// those that wait, and the one to open after a decision.
func TestRealDB_TheQueueIsWalkedInItsOrder(t *testing.T) {
	q := seeded(t)
	order := q.list(admin, PartDecide, all).Items
	assert.Equal(t, []string{TypePlan, TypeFile}, []string{order[0].Type, order[1].Type}, "what ends comes before what waits")
	assert.Equal(t, listquery.Place{Next: order[1].ID, Position: 1, Total: 14}, q.page(admin, "plan").Queue)
	_, err := q.svc.Decide(context.Background(), admin, q.id["plan"], approval.DecisionDeny, "no")
	require.NoError(t, err)
	assert.Equal(t, listquery.Place{Next: q.id["file"], Total: 13}, q.page(admin, "plan").Queue)
	assert.Equal(t, listquery.Place{}, q.page(sam, "plan").Queue, "nothing waits for the person who asked")
}

// TestRealDB_ApprovedIsNotDone is #3332: a yes to a site or an application
// allows the change, and the page says so until somebody makes it.
func TestRealDB_ApprovedIsNotDone(t *testing.T) {
	q := seeded(t)
	ctx := context.Background()
	made := map[string]string{
		"release":       `INSERT INTO site_deployments (site_id, environment, action, to_release, actor) VALUES ('site_1', 'prod', 'promote', 15, 'sam@example.com')`,
		"public":        `UPDATE site_domains SET public = TRUE, access_changed_at = now()`,
		"redirect":      `INSERT INTO site_deployments (site_id, environment, action, to_release, actor) VALUES ('site_1', 'prod', 'redirect', 15, 'sam@example.com')`,
		"folder":        `UPDATE site_environments SET folders_changed_at = now() WHERE name = 'prod'`,
		"open":          `UPDATE site_environments SET access = 'application' WHERE name = 'prod'`,
		"identity":      `INSERT INTO application_identity_providers (application_id, environment, issuer, client_id, client_secret_ref) VALUES ('app_1', 'prod', 'https://id.example.com/realm', 'c', 's')`,
		"move":          `INSERT INTO application_moves (application_id, environment, action, to_release) VALUES ('app_1', 'prod', 'promote', 9)`,
		"rename":        `UPDATE applications SET name = 'rota-planner'`,
		"rename script": `UPDATE scripts SET name = 'watcher'`,
	}
	before := q.page(admin, "release")
	assert.Equal(t, 14, before.Facts.Now.Version)
	assert.Equal(t, []string{"www.example.com"}, before.Facts.Now.Hosts)
	assert.Equal(t, "This allows Zoe Ortiz’s assistant to publish this release without another approval. It is not done automatically.", before.Words.Approve[0])
	assert.Equal(t, "Release 15 will be shown to visitors of www.example.com instead of release 14. You can roll back to release 14.", before.Words.Approve[1])
	assert.Equal(t, Facts{To: "https://shop.example.com/a", KeepsPath: true, Now: Now{Version: 14, Hosts: []string{"www.example.com"}}}, q.page(admin, "redirect").Facts)
	assert.Equal(t, []Folder{{Path: "/photos", Now: "global:photos-2026", To: "persona/finance:photos to 2027"}}, q.page(admin, "folder").Facts.Folders)

	for _, key := range []string{"release", "public", "redirect", "folder", "open", "identity", "move", "rename", "rename script"} {
		_, err := q.svc.Decide(ctx, admin, q.id[key], approval.DecisionApprove, "")
		require.NoError(t, err, key)
		p := q.page(admin, key)
		assert.False(t, p.Facts.Done, key)
		assert.Equal(t, "Not completed yet. Zoe Ortiz can do this now.", p.Words.Outcome, key)
		assert.Contains(t, q.page(sam, key).Words.Outcome, "Not completed yet.", key)
		q.exec(made[key])
		p = q.page(admin, key)
		assert.True(t, p.Facts.Done, key)
		assert.NotContains(t, p.Words.Outcome, "Not completed", key)
	}
	// Everything else takes effect with the approval.
	_, err := q.svc.DecideAllowance(ctx, admin, q.id["call"], approval.Ruling{Decision: approval.DecisionApprove, Allowance: approval.Allowance{Calls: 3}})
	require.NoError(t, err)
	assert.Equal(t, "3 calls allowed. None used yet. Repeat the call to use the approval.", q.page(sam, "call").Words.Outcome)
	_, err = q.svc.Decide(ctx, admin, q.id["handler"], approval.DecisionApprove, "")
	require.NoError(t, err)
	assert.Equal(t, "Version 1 now checks calls with your permissions.", q.page(admin, "handler").Words.Outcome)
	assert.Equal(t, "Version 1 now checks calls with the permissions of root@example.com.", q.page(sam, "handler").Words.Outcome)
	assert.Equal(t, 1, q.page(sam, "handler").Facts.Now.Version)
}

func TestRealDB_ARunIsNamedAndADeletedVersionBlocks(t *testing.T) {
	q := seeded(t)
	q.exec(`INSERT INTO script_runs (id, script_id, script_version_id, status, created_at)
		SELECT 'sr_1', s.id, v.id, 'waiting', '2026-12-20T17:39:00Z' FROM scripts s JOIN script_versions v ON v.script_id = s.id WHERE s.name = 'guard' LIMIT 1`)
	p := q.page(dana, "plan")
	require.NotNil(t, p.Facts.Run)
	assert.Equal(t, "waiting", p.Facts.Run.Status)
	assert.True(t, p.Facts.Run.At.Equal(time.Date(2026, 12, 20, 17, 39, 0, 0, time.UTC)))
	assert.Contains(t, p.Words.Approve[0], "for Zoe Ortiz")
	assert.Contains(t, q.page(admin, "file").Words.Blocked, "can no longer be approved")
	_, err := q.svc.Get(context.Background(), kim, q.id["plan"])
	require.ErrorIs(t, err, approval.ErrNotFound)
	_, err = q.one(context.Background(), kim, q.id["plan"])
	require.ErrorIs(t, err, approval.ErrNotFound)
	assert.False(t, slices.Contains(q.keys(q.list(kim, PartAll, all)), "plan"))
}

// TestRealDB_ADeletedConnectionBlocks is #3332: calls on a connection that is
// gone can only be declined, on the page and in the Inbox.
func TestRealDB_ADeletedConnectionBlocks(t *testing.T) {
	q := seeded(t)
	ctx := context.Background()
	q.exec(`UPDATE approval_requests SET plan = jsonb_set(plan, '{groups}', '[{"kind":"call","operation":"addMembers","connection":"mail"}]') WHERE id = $1`, q.id["plan"])
	have := map[string]bool{"mail": true}
	q.svc.Connections = func(context.Context) map[string]bool { return have }
	assert.Empty(t, q.page(admin, "call").Words.Blocked)
	have = map[string]bool{"other": true}
	for _, key := range []string{"call", "plan"} {
		p := q.page(admin, key)
		assert.Equal(t, "The connection has been deleted.", p.Words.Blocked, key)
		assert.True(t, p.CanDecide, "it can be declined")
	}
	assert.Empty(t, q.page(admin, "release").Words.Blocked)
	waits, err := q.Waits(ctx, admin, 50, func(ctx context.Context, ids []string) (out []approval.Request, _ error) {
		for _, id := range ids {
			r, err := q.svc.Get(ctx, admin, id)
			require.NoError(t, err)
			out = append(out, *r)
		}
		return out, nil
	})
	require.NoError(t, err)
	blocked := 0
	shown := waits.Pages
	for _, group := range waits.Queues {
		shown = append(shown, group.Pages...)
	}
	for _, p := range shown {
		if p.Words.Blocked == "The connection has been deleted." {
			blocked++
		}
	}
	assert.Equal(t, 1, blocked, "the plan, in the queue: the call waits on the person it names")
	_, err = q.svc.Decide(ctx, admin, q.id["call"], approval.DecisionApprove, "")
	require.ErrorContains(t, err, "the connection has been deleted, so the request can only be declined")
	_, err = q.svc.Decide(ctx, admin, q.id["call"], approval.DecisionDeny, "It is gone")
	require.NoError(t, err)
	assert.Empty(t, q.page(admin, "call").Words.Blocked, "nothing waits any more")
	_, err = q.svc.Get(ctx, kim, q.id["call"])
	require.ErrorIs(t, err, approval.ErrNotFound, "another member learns nothing of it")
}
