//go:build integration

package apprhttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprlist"
	"github.com/txn2/mcp-data-platform/internal/approval/apprwaits"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/waitson"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

type audited struct{ events []middleware.AuditEvent }

func (a *audited) Log(_ context.Context, ev middleware.AuditEvent) error {
	a.events = append(a.events, ev)
	return nil
}

type pages struct {
	t     *testing.T
	mux   *http.ServeMux
	cfg   Config
	audit *audited
}

func pagesOf(t *testing.T) pages {
	t.Helper()
	db := testdb.New(t)
	p := pages{t: t, mux: http.NewServeMux(), audit: &audited{}}
	svc := &approval.Service{Store: approval.NewPostgresStore(db)}
	svc.Opens = func(ctx context.Context, reference string, _ int) (string, error) {
		if pc := middleware.GetPlatformContext(ctx); pc == nil || pc.UserEmail != "kim@example.com" {
			return "", approval.ErrNotFound
		}
		return reference, nil
	}
	p.cfg = Config{
		Service: svc, Audit: p.audit, Lists: &apprlist.Lists{DB: db, Disconnected: svc.Disconnected, WaitsOn: (apprwaits.People{}).WaitsOn},
		Actor: func(r *http.Request) *approval.Actor {
			who := r.Header.Get("X-User")
			if who == "" {
				return nil
			}
			return &approval.Actor{Email: strings.TrimPrefix(who, "nobody"), Admin: who == "root@example.com"}
		},
		As: func(r *http.Request) context.Context {
			pc := middleware.NewPlatformContext("")
			pc.UserEmail = r.Header.Get("X-User")
			return middleware.WithPlatformContext(r.Context(), pc)
		},
	}
	Register(p.mux, func(h http.Handler) http.Handler { return h }, p.cfg)
	return p
}

func (p pages) call(user, method, path, body string, into any) int {
	p.t.Helper()
	r := httptest.NewRequest(method, Prefix+path, strings.NewReader(body))
	r.Header.Set("X-User", user)
	w := httptest.NewRecorder()
	p.mux.ServeHTTP(w, r)
	if into != nil {
		require.NoError(p.t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

func (p pages) held(approvers ...string) string {
	p.t.Helper()
	r, err := p.cfg.Service.SubmitCall(context.Background(), approval.Actor{Email: "sam@example.com"}, approval.CallRequest{
		Tool: "api_invoke_endpoint", Connection: "mail", Operation: "sendMessage", Calls: 5, Approvers: approvers,
		Arguments: map[string]any{"to": "guest@partner.example"},
	})
	require.NoError(p.t, err)
	return r.ID
}

// TestRealDB_OnePersonDecidesAndTheOtherReadsWhoDid is #3332: a no carries its
// reason, a yes answers the page with the next request, and whoever comes
// second reads who was first.
func TestRealDB_OnePersonDecidesAndTheOtherReadsWhoDid(t *testing.T) {
	p := pagesOf(t)
	first, second := p.held("kim@example.com"), p.held("kim@example.com")
	var problem struct{ Detail string }
	assert.Equal(t, 422, p.call("kim@example.com", "POST", "/"+first+"/decline", `{"reason":"  "}`, &problem))
	assert.Equal(t, "Enter a reason.", problem.Detail)
	assert.Equal(t, 422, p.call("kim@example.com", "POST", "/"+first+"/decline", `{"reason":"`+strings.Repeat("é", 2001)+`"}`, &problem))
	assert.Contains(t, problem.Detail, "2,001 characters is too long: write at most 2,000")
	assert.Equal(t, 422, p.call("kim@example.com", "POST", "/"+first+"/approve", `{"calls":9}`, nil), "more calls than were asked for")
	assert.Equal(t, 400, p.call("kim@example.com", "POST", "/"+first+"/approve", `{`, nil))

	var page apprlist.Page
	require.Equal(t, 200, p.call("kim@example.com", "POST", "/"+first+"/decline", `{"reason":"`+strings.Repeat("é", 2000)+`"}`, &page))
	assert.Equal(t, "denied", page.Status)
	assert.Equal(t, "The call was not made.", page.Words.Outcome)
	assert.Equal(t, second, page.Queue.Next, "the next request that waits")
	assert.False(t, page.CanDecide)

	var late Decided
	var yes apprlist.Page
	require.Equal(t, 409, p.call("root@example.com", "POST", "/"+first+"/approve", `{"note":"fine"}`, &late))
	assert.Equal(t, "denied", late.Status)
	assert.Equal(t, "kim@example.com", late.DecidedBy)
	assert.NotNil(t, late.DecidedAt)
	assert.Equal(t, "This request was already declined.", late.Detail)
	require.Equal(t, 409, p.call("root@example.com", "POST", "/"+first+"/decide", `{"decision":"approve"}`, &late), "the older route says it too")
	assert.Equal(t, "kim@example.com", late.DecidedBy)

	require.Equal(t, 200, p.call("kim@example.com", "POST", "/"+second+"/approve", `{"calls":2}`, &yes))
	assert.Equal(t, 2, yes.Request.CallsApproved)
	assert.Empty(t, yes.Queue.Next)
	last := p.audit.events[len(p.audit.events)-1]
	assert.Equal(t, "manage_approval", last.ToolName)
	assert.Equal(t, "kim@example.com", last.UserEmail)
	assert.True(t, last.Success)
}

// TestRealDB_AStrangerLearnsNothing holds that a request somebody may not read
// answers as one that is not there, on every route, and is recorded as no
// decision.
func TestRealDB_AStrangerLearnsNothing(t *testing.T) {
	p := pagesOf(t)
	id := p.held("kim@example.com")
	for _, to := range []string{id, "apr_none"} {
		var a map[string]any
		assert.Equal(t, 404, p.call("eve@example.com", "GET", "/"+to+"/page", "", &a))
		assert.Equal(t, 404, p.call("eve@example.com", "POST", "/"+to+"/approve", `{}`, nil))
		assert.Equal(t, 404, p.call("eve@example.com", "POST", "/"+to+"/decline", `{"reason":"no"}`, nil))
		assert.Equal(t, 404, p.call("eve@example.com", "POST", "/"+to+"/withdraw", "", nil))
	}
	assert.Empty(t, p.audit.events)
	var list apprlist.List
	require.Equal(t, 200, p.call("eve@example.com", "GET", "/list?part=all&q=guest", "", &list))
	assert.Zero(t, list.All+list.Parts[apprlist.PartAll].All)
	assert.Equal(t, 403, p.call("sam@example.com", "POST", "/"+id+"/approve", `{}`, nil), "not one's own")
	assert.Equal(t, 422, p.call("sam@example.com", "POST", "/"+id+"/withdraw", "", nil), "a held call is not taken back")
	assert.Equal(t, 403, p.call("nobody", "GET", "/list", "", nil), "a caller with no address")
	assert.Equal(t, 401, p.call("", "GET", "/list", "", nil))
	assert.Equal(t, 400, p.call("sam@example.com", "GET", "/list?part=everyones", "", nil))
	assert.Equal(t, 400, p.call("sam@example.com", "GET", "/list?sort=salary", "", nil))
	require.Equal(t, 200, p.call("kim@example.com", "GET", "/list", "", &list))
	require.Len(t, list.Items, 1, "the list opens on what waits for a decision")
	assert.True(t, list.Items[0].CanDecide)
}

func TestRealDB_AFileIsOpenedByWhoMay(t *testing.T) {
	p := pagesOf(t)
	r, err := p.cfg.Service.SubmitFile(context.Background(), approval.SubmitFile{
		Script: "sync", Owner: "sam@example.com", Approvers: []string{"kim@example.com"},
		File: approval.File{Kind: approval.FileResource, ID: "res_1", Reference: "mcp:resource:res_1", Name: "prices.csv", Version: 4},
	})
	require.NoError(t, err)
	_, err = p.cfg.Lists.DB.Exec(`INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		VALUES ('res_1', 'global', NULL, 'data', 'prices.csv', 'prices.csv', '', 'text/csv', 1, 'k', 'mcp://global/data/prices.csv', 'u', 'sam@example.com')`)
	require.NoError(t, err)
	_, err = p.cfg.Lists.DB.Exec(`INSERT INTO resource_versions (resource_id, version, mime_type, size_bytes, s3_key, uploader_sub, uploader_email) VALUES ('res_1', 4, 'text/csv', 1, 'k', 'u', 'sam@example.com')`)
	require.NoError(t, err)
	var page apprlist.Page
	require.Equal(t, 200, p.call("kim@example.com", "GET", "/"+r.ID+"/page", "", &page))
	assert.True(t, page.CanOpen)
	assert.Empty(t, page.Words.Blocked)
	page = apprlist.Page{}
	require.Equal(t, 200, p.call("root@example.com", "GET", "/"+r.ID+"/page", "", &page))
	assert.False(t, page.CanOpen, "an administrator can decide about a file that is not shared with them")
	assert.True(t, page.CanDecide)
	page = apprlist.Page{}
	require.Equal(t, 200, p.call("sam@example.com", "POST", "/"+r.ID+"/withdraw", "", &page))
	assert.Equal(t, "withdrawn", page.Status)
	assert.Empty(t, page.DecidedBy, "nobody decided a request that was taken back")
}

// TestRealDB_WaitingHoldsWhatWaitsOnThePerson is the approval entries of the
// Inbox (#2907, #3306): a request naming the person whatever their areas, and
// what a yes and a no do.
func TestRealDB_WaitingHoldsWhatWaitsOnThePerson(t *testing.T) {
	p := pagesOf(t)
	id := p.held("kim@example.com")
	p.held("dana@example.com")
	off := false
	areas := persona.FullPortalAccess()
	areas.Automations = &off
	queued := map[string][]string{}
	found := func(who string, most int) []string {
		r := httptest.NewRequestWithContext(portalperm.WithAccess(context.Background(), areas), http.MethodGet, "/", http.NoBody)
		r.Header.Set("X-User", who)
		got, err := WaitingSource(p.cfg).Waiting(r, &access.User{Email: who}, most)
		require.NoError(t, err)
		out := []string{}
		for _, e := range got.Entries {
			out = append(out, e.ID)
			assert.Equal(t, "Allow 5 more “sendMessage” calls on mail", e.Title)
			assert.Equal(t, "/portal/approvals/"+e.ID, e.Link)
			record, ok := e.Record.(WaitingRecord)
			require.True(t, ok)
			assert.NotEmpty(t, record.Words.Approve)
			raw, err := json.Marshal(record)
			require.NoError(t, err)
			assert.Contains(t, string(raw), `"asks":"Allow 5 more`)
			assert.Contains(t, string(raw), `"requester_email":"sam@example.com"`, "the record its own route answers")
		}
		assert.Equal(t, len(out), got.Total)
		for _, q := range got.Queues {
			queued[who+" "+q.Name] = []string{}
			for _, e := range q.Entries {
				queued[who+" "+q.Name] = append(queued[who+" "+q.Name], e.ID)
				assert.Equal(t, waitson.InQueue(), *e.WaitsOn)
			}
		}
		return out
	}
	assert.Equal(t, []string{id}, found("kim@example.com", 50))
	assert.Empty(t, found("sam@example.com", 50))
	assert.Empty(t, found("root@example.com", 50), "a request that names somebody else does not wait on an administrator (#3600)")
	assert.Empty(t, queued)
	unnamed := p.held()
	assert.Empty(t, found("root@example.com", 50))
	assert.Equal(t, []string{id}, found("kim@example.com", 50))
	assert.Equal(t, map[string][]string{"root@example.com administrators": {unnamed}}, queued, "and one that names nobody is in the administrators' queue")

	// The page and the list say who each waits on.
	var page apprlist.Page
	require.Equal(t, 200, p.call("root@example.com", "GET", "/"+id+"/page", "", &page))
	assert.Equal(t, waitson.ByName(waitson.Named, "", "kim@example.com"), *page.WaitsOn)
	assert.True(t, page.CanDecide, "who is asked changes, and not who may")
}
