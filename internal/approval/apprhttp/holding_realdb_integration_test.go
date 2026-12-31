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
	"github.com/txn2/mcp-data-platform/internal/portal/holder"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// office is the approvals with people who take them (#3710): two
// administrators, and what their notices say.
type office struct {
	pages
	admins []string
	svc    *holder.Service
	told   []string
}

func (o *office) Handed(_ context.Context, n holder.Notice) bool {
	o.told = append(o.told, "handed "+n.To)
	return true
}

func (*office) Unhanded(context.Context, string) {}

func (o *office) Reminder(_ context.Context, n holder.Notice) bool {
	o.told = append(o.told, "reminded "+n.To)
	return true
}

func officeOf(t *testing.T) *office {
	t.Helper()
	o := &office{pages: pagesOf(t), admins: []string{"ann@example.com", "bea@example.com"}}
	store := holding.NewStore(o.cfg.Lists.DB)
	people := apprwaits.People{Approvers: func(context.Context) []string { return o.admins }, Holdings: store}
	o.cfg.Lists.WaitsOn = people.WaitsOn
	o.cfg.Actor = func(r *http.Request) *approval.Actor {
		who := access.GetUser(r.Context())
		return &approval.Actor{Email: who.Email, Admin: strings.HasPrefix(who.Email, "a") || strings.HasPrefix(who.Email, "b")}
	}
	o.svc = &holder.Service{Store: store, Tell: o, People: func(context.Context) (map[string]holder.Person, error) { return map[string]holder.Person{}, nil }}
	o.svc.Add(waiting.KindApproval, Holding(o.cfg, people))
	mux := http.NewServeMux()
	wrap := func(h http.Handler) http.Handler { return h }
	Register(mux, wrap, o.cfg)
	o.svc.Register(mux, wrap)
	list := waiting.New()
	list.Register(mux, WaitingSource(o.cfg))
	o.mux = mux
	return o
}

func (o *office) as(who, method, path, body string, into any) int {
	o.t.Helper()
	ctx := access.ContextWithUser(context.Background(), &access.User{Email: who})
	w := httptest.NewRecorder()
	o.mux.ServeHTTP(w, httptest.NewRequestWithContext(portalperm.WithAccess(ctx, persona.FullPortalAccess()), method, "/api/v1/portal/"+path, strings.NewReader(body)))
	if into != nil {
		require.NoError(o.t, json.Unmarshal(w.Body.Bytes(), into), w.Body.String())
	}
	return w.Code
}

// badge is how many requests wait on who, and queue who has the first of each
// queue.
func (o *office) badge(who string) (n int, queues map[string]string) {
	o.t.Helper()
	var out waiting.Result
	require.Equal(o.t, 200, o.as(who, "GET", "waiting", "", &out))
	require.Empty(o.t, out.Unavailable)
	queues = map[string]string{}
	for _, q := range out.Queues {
		queues[q.Name] = strings.Join(q.Entries[0].WaitsOn.People, ",")
	}
	return out.Total, queues
}

// TestRealDB_TakenHandedAndLeft: a request taken by one administrator is theirs
// and in the group of the other, handed over it is the other's, left too long
// it is in the group as well, and a holder who is no administrator any more has
// it no more.
func TestRealDB_TakenHandedAndLeft(t *testing.T) {
	o := officeOf(t)
	const ann, bea = "ann@example.com", "bea@example.com"
	id := o.held() // a call that administrators decide
	route := "waiting/approval/" + id + "/holder"
	require.Equal(t, 200, o.as(bea, "POST", route, `{}`, nil))
	n, queues := o.badge(bea)
	assert.Equal(t, 1, n)
	assert.Empty(t, queues)
	n, queues = o.badge(ann)
	assert.Zero(t, n)
	assert.Equal(t, map[string]string{"administrators": bea}, queues)
	var page apprlist.Page
	require.Equal(t, 200, o.as(ann, "GET", "approvals/"+id+"/page", "", &page))
	require.NotNil(t, page.WaitsOn)
	assert.Equal(t, "taken", page.WaitsOn.Why)
	assert.True(t, page.CanDecide, "taking it decides nothing and takes nothing from anybody")

	require.Equal(t, 409, o.as(ann, "POST", route, `{}`, nil))
	require.Equal(t, 200, o.as(bea, "POST", route, `{"person": "ann@example.com", "held_by": "bea@example.com"}`, nil))
	n, queues = o.badge(ann)
	assert.Equal(t, 1, n)
	assert.Empty(t, queues)
	assert.Equal(t, []string{"handed ann@example.com"}, o.told)

	db := o.cfg.Lists.DB
	_, err := db.Exec(`UPDATE waiting_holder_changes SET changed_at = NOW() - INTERVAL '49 hours'`)
	require.NoError(t, err)
	for range 2 {
		require.NoError(t, o.svc.RemindDue(context.Background()))
	}
	assert.Equal(t, []string{"handed ann@example.com", "reminded ann@example.com"}, o.told)
	assert.Equal(t, 429, o.as(bea, "POST", route+"/remind", "", nil))
	_, err = db.Exec(`UPDATE waiting_holder_changes SET changed_at = NOW() - INTERVAL '6 days'`)
	require.NoError(t, err)
	page = apprlist.Page{}
	require.Equal(t, 200, o.as(bea, "GET", "approvals/"+id+"/page", "", &page))
	assert.Equal(t, 6, page.WaitsOn.Days)
	assert.NotNil(t, page.WaitsOn.RemindedAt)

	o.admins = []string{bea}
	n, queues = o.badge(bea)
	assert.Zero(t, n)
	assert.Equal(t, map[string]string{"administrators": ""}, queues, "nobody has it")
	assert.Equal(t, 422, o.as(bea, "POST", route, `{"person": "ann@example.com"}`, nil), "ann decides nothing now")

	require.Equal(t, 200, o.as(bea, "POST", route, `{}`, nil))
	require.Equal(t, 200, o.as(bea, "POST", "approvals/"+id+"/decline", `{"reason": "Not now."}`, nil))
	assert.Equal(t, 409, o.as(bea, "DELETE", route, "", nil), "a decided request has no holder to change")
}

// TestRealDB_WhoReadsWhoHasIt: a requester reads who has their request and not
// what was written about it, and changes nothing. Anybody else is told what
// they would be of none.
func TestRealDB_WhoReadsWhoHasIt(t *testing.T) {
	o := officeOf(t)
	id := o.held("bea@example.com")
	route := "waiting/approval/" + id + "/holder"
	require.Equal(t, 200, o.as("bea@example.com", "POST", route, `{"person": "ann@example.com", "note": "Sam asks too much."}`, nil))
	var got holder.Holder
	require.Equal(t, 200, o.as("sam@example.com", "GET", route, "", &got))
	assert.Equal(t, []string{"ann@example.com"}, got.WaitsOn.People)
	assert.Empty(t, got.Changes)
	require.Equal(t, 200, o.as("bea@example.com", "GET", route, "", &got))
	require.Len(t, got.Changes, 1)
	assert.Equal(t, "Sam asks too much.", got.Changes[0].Note)
	assert.Equal(t, 403, o.as("sam@example.com", "POST", route, "", nil))
	assert.Equal(t, 403, o.as("sam@example.com", "GET", route+"/people", "", nil))
	var none, theirs map[string]any
	assert.Equal(t, 404, o.as("eve@example.com", "GET", "waiting/approval/apr_none/holder", "", &none))
	assert.Equal(t, 404, o.as("eve@example.com", "GET", route, "", &theirs))
	assert.Equal(t, none, theirs)
}
