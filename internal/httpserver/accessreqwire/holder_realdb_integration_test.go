//go:build integration

package accessreqwire

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/portal/holder"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// held is the requests for access with the Inbox's list and what makes one
// somebody's (#3710).
type held struct {
	*answers
	svc      *holder.Service
	reminded []string
	handed   []string
}

func (h *held) Handed(_ context.Context, n holder.Notice) bool {
	h.handed = append(h.handed, n.To+": "+n.Title)
	return true
}

func (*held) Unhanded(context.Context, string) {}

func (h *held) Reminder(_ context.Context, n holder.Notice) bool {
	h.reminded = append(h.reminded, n.To+": "+n.Title)
	return true
}

func newHeld(t *testing.T) *held {
	h := &held{answers: newAnswers(t)}
	// The administrators are those of the directory, as the platform reads them.
	h.deps.Others = h.others(user.NewPostgresStore(h.db))
	h.svc = &holder.Service{Store: holding.NewStore(h.db), Tell: h, People: func(context.Context) (map[string]holder.Person, error) {
		return map[string]holder.Person{"root@example.com": {Name: "Root"}, "ann@example.com": {Name: "Ann Reyes"}}, nil
	}}
	pass := func(next http.Handler) http.Handler { return next }
	h.svc.Add(waiting.KindAccessRequest, accessreq.Holding(h.deps))
	h.svc.Register(h.mux, pass)
	list := waiting.New()
	list.Register(h.mux, accessreq.WaitingSource(h.deps))
	return h
}

func (h *held) others(directory people.Lister) func(context.Context) accessreq.Others {
	st := newStores(&fakeShares{})
	st.personas, st.resources, st.isAdmin = personas(h.T), dbFiles{h.db}, isRoot
	st.files = filesOf(h.db, st.personas, isRoot)
	st.assets, st.roles = h.assets(), rolesNow(directory)
	return st.others(func(context.Context) []string { return []string{"Root@example.com"} })
}

// as asks a route as who, whom the portal let in with these permissions.
func (h *held) as(who string, a persona.PortalAccess, method, path, body string) (int, map[string]any) {
	h.Helper()
	ctx := access.ContextWithUser(context.Background(), &access.User{UserID: who, Email: who + "@example.com", Roles: h.rolesOf(who)})
	w := httptest.NewRecorder()
	h.mux.ServeHTTP(w, httptest.NewRequestWithContext(portalperm.WithAccess(ctx, a), method, "/api/v1/portal/"+path, strings.NewReader(body)))
	var out map[string]any
	require.NoError(h, json.Unmarshal(w.Body.Bytes(), &out), w.Body.String())
	return w.Code, out
}

func (h *held) inside(who, method, path, body string) (int, map[string]any) {
	h.Helper()
	return h.as(who, persona.PortalAccess{}, method, path, body)
}

// waits is how many requests wait on who by name, and of each queue who has
// them, "" for nobody.
func (h *held) waits(who string) (total int, queues map[string][]string) {
	h.Helper()
	code, out := h.inside(who, http.MethodGet, "waiting", "")
	require.Equal(h, http.StatusOK, code)
	require.Empty(h, out["unavailable"])
	queues = map[string][]string{}
	for _, q := range out["queues"].([]any) {
		of := q.(map[string]any)
		for _, e := range of["data"].([]any) {
			by := ""
			if people := e.(map[string]any)["waits_on"].(map[string]any)["people"].([]any); len(people) > 0 {
				by = people[0].(string)
			}
			queues[of["name"].(string)] = append(queues[of["name"].(string)], by)
		}
	}
	return int(out["total"].(float64)), queues
}

// TestTakeAnAccessRequest_RealDB: an administrator takes a request that waits
// on an owner, hands it back, and who may not answer it finds neither.
func TestTakeAnAccessRequest_RealDB(t *testing.T) {
	h := newHeld(t)
	id := h.ask("assets/a1")[len("/api/v1/portal/access-requests/"):]
	route := "waiting/access_request/" + id + "/holder"
	total, queues := h.waits("ann")
	assert.Equal(t, 1, total)
	assert.Empty(t, queues)
	total, queues = h.waits("root")
	assert.Zero(t, total, "it waits on its owner")
	assert.Empty(t, queues)

	for _, who := range []string{"mo", "kim"} { // who may not answer it, and who asked
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
			code, out := h.inside(who, method, route, "")
			assert.Equal(t, http.StatusNotFound, code, who)
			_, none := h.inside(who, method, "waiting/access_request/none/holder", "")
			assert.Equal(t, none, out, who)
		}
	}
	code, _ := h.as("root", persona.PortalAccess{External: true}, http.MethodGet, route, "")
	assert.Equal(t, http.StatusNotFound, code, "a person of an external persona answers no request")

	code, out := h.inside("ann", http.MethodGet, route+"/people", "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []any{map[string]any{"email": "ann@example.com", "name": "Ann Reyes"}, map[string]any{"email": "root@example.com", "name": "Root"}}, out["people"])

	code, out = h.inside("root", http.MethodPost, route, `{}`)
	require.Equal(t, http.StatusOK, code, out)
	total, queues = h.waits("root")
	assert.Equal(t, 1, total)
	assert.Empty(t, queues)
	total, queues = h.waits("ann")
	assert.Zero(t, total)
	assert.Equal(t, map[string][]string{"approvers": {"root@example.com"}}, queues, "she still sees it, with who has it")

	code, out = h.inside("root", http.MethodPost, route, `{"person": "ann@example.com", "note": "It is yours.", "held_by": "root@example.com"}`)
	require.Equal(t, http.StatusOK, code, out)
	assert.Equal(t, []string{"ann@example.com: kim@example.com requests access to Totals"}, h.handed)
	_, queues = h.waits("root")
	assert.Equal(t, map[string][]string{"administrators": {"ann@example.com"}}, queues)
	code, _ = h.inside("ann", http.MethodDelete, route, "")
	require.Equal(t, http.StatusOK, code)
	total, queues = h.waits("ann")
	assert.Zero(t, total, "put back, it is nobody's")
	assert.Equal(t, map[string][]string{"approvers": {""}}, queues)
	_, queues = h.waits("root")
	assert.Equal(t, map[string][]string{"administrators": {""}}, queues)

	code, _ = h.inside("ann", http.MethodPost, "access-requests/"+id+"/decline", "")
	require.Equal(t, http.StatusOK, code)
	code, out = h.inside("root", http.MethodPost, route, `{}`)
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, out["detail"], "ann@example.com declined it")
}

// TestHandedToWhoMayGiveIt_RealDB: a file in a persona's folder is handed to
// another person who changes the files there, who finds it in their Inbox, and
// it is the group's as soon as they hold that role no more.
func TestHandedToWhoMayGiveIt_RealDB(t *testing.T) {
	h := newHeld(t)
	h.holds("ann", "finance")
	h.holds("mo", "finance")
	id := h.ask("resources/f3")[len("/api/v1/portal/access-requests/"):]
	route := "waiting/access_request/" + id + "/holder"
	total, queues := h.waits("mo")
	assert.Zero(t, total)
	assert.Empty(t, queues, "she may answer it and is not asked")

	code, out := h.inside("ann", http.MethodPost, route, `{"person": "bob@example.com"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, code, "bob does not open the file")
	assert.Contains(t, out["detail"], "bob@example.com cannot decide this request")
	code, out = h.inside("ann", http.MethodPost, route, `{"person": "mo@example.com"}`)
	require.Equal(t, http.StatusOK, code, out)
	total, _ = h.waits("mo")
	assert.Equal(t, 1, total)
	_, queues = h.waits("ann")
	assert.Equal(t, map[string][]string{"approvers": {"mo@example.com"}}, queues)

	h.holds("mo", "")
	total, queues = h.waits("mo")
	assert.Zero(t, total)
	assert.Empty(t, queues)
	_, queues = h.waits("ann")
	assert.Equal(t, map[string][]string{"approvers": {""}}, queues)
	_, queues = h.waits("root")
	assert.Equal(t, map[string][]string{"administrators": {""}}, queues)
}

// TestHandedByARoleGivenInThePlatform_RealDB: what a person may do counts the
// roles given to them in the platform, which no sign-in recorded, and nothing
// of somebody set to No access.
func TestHandedByARoleGivenInThePlatform_RealDB(t *testing.T) {
	h := newHeld(t)
	h.holds("ann", "finance")
	h.holds("mo", "")
	h.holds("lee", "finance")
	now := people.NewResolver(nil)
	now.Set(people.Snapshot{Roles: map[string][]string{"mo@example.com": {"finance"}}, NoAccess: map[string]bool{"lee@example.com": true}})
	h.deps.Others = h.others(people.SignedIn(user.NewPostgresStore(h.db), now))
	h.svc.Add(waiting.KindAccessRequest, accessreq.Holding(h.deps))

	route := "waiting/access_request/" + h.ask("resources/f3")[len("/api/v1/portal/access-requests/"):] + "/holder"
	code, out := h.inside("ann", http.MethodPost, route, `{"person": "lee@example.com"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, code, out)
	code, out = h.inside("ann", http.MethodPost, route, `{"person": "mo@example.com"}`)
	require.Equal(t, http.StatusOK, code, out)
	code, out = h.inside("ann", http.MethodGet, route, "")
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []any{"mo@example.com"}, out["waits_on"].(map[string]any)["people"])
}

// TestRemindOfAccessRequests_RealDB: the owner is reminded once after the
// period and a request administrators answer reminds nobody; after the longer
// one administrators see it too, with whom it waits on.
func TestRemindOfAccessRequests_RealDB(t *testing.T) {
	h := newHeld(t)
	h.ask("assets/a1")
	require.NoError(t, h.svc.RemindDue(context.Background()))
	assert.Empty(t, h.reminded)
	h.exec(`UPDATE access_requests SET created_at = NOW() - INTERVAL '49 hours'`)
	for range 2 {
		require.NoError(t, h.svc.RemindDue(context.Background()))
	}
	assert.Equal(t, []string{"ann@example.com: kim@example.com requests access to Totals"}, h.reminded)
	_, queues := h.waits("root")
	assert.Empty(t, queues)
	h.exec(`UPDATE access_requests SET created_at = NOW() - INTERVAL '5 days 1 hour'`)
	_, queues = h.waits("root")
	assert.Equal(t, map[string][]string{"administrators": {"ann@example.com"}}, queues)
	total, _ := h.waits("ann")
	assert.Equal(t, 1, total, "it still waits on her")
}
