package accessreq

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// memRequests keeps the Requests contract: one pending request per requester
// and item, MaxPerDay a day, an answer recorded once.
type memRequests struct {
	mu   sync.Mutex
	rows []*Request
}

func (m *memRequests) Open(_ context.Context, r Request) (*Request, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, x := range m.rows {
		if x.TargetType == r.TargetType && x.TargetID == r.TargetID && x.RequesterID == r.RequesterID {
			if x.Status == StatusPending {
				return x, false, nil
			}
			n++
		}
	}
	if n >= MaxPerDay {
		return nil, false, ErrTooMany
	}
	r.Status, r.CreatedAt = StatusPending, time.Now()
	m.rows = append(m.rows, &r)
	return &r, true, nil
}

func (m *memRequests) Pending(_ context.Context, tt, id, who string) (*Request, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.rows {
		if x.TargetType == tt && x.TargetID == id && x.RequesterID == who && x.Status == StatusPending {
			return x, nil
		}
	}
	return nil, ErrNotFound
}

func (m *memRequests) Get(_ context.Context, id string) (*Request, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.rows {
		if x.ID == id {
			c := *x
			return &c, nil
		}
	}
	return nil, ErrNotFound
}

func (m *memRequests) Before(ctx context.Context, tt, id, who string) (History, error) {
	out := History{}
	out.Pending, _ = m.Pending(ctx, tt, id, who)
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.rows {
		if x.TargetType == tt && x.TargetID == id && x.RequesterID == who {
			out.Today++
			if x.Status != StatusPending {
				out.Last = x
			}
		}
	}
	return out, nil
}

func (m *memRequests) ListForOwner(_ context.Context, f ListFilter) ([]Request, int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []Request{}
	for _, x := range m.rows {
		if x.RequesterID == f.OwnerID && f.OwnerID != "" {
			continue
		}
		if x.Status == StatusPending && (f.All || strings.EqualFold(x.OwnerEmail, f.Owner) || slices.Contains(f.IDs, x.ID)) && (f.TargetType == "" || (x.TargetType == f.TargetType && x.TargetID == f.TargetID)) {
			out = append(out, *x)
		}
	}
	return out, len(out), nil
}

func (m *memRequests) Change(ctx context.Context, id string, change func(context.Context, undo.Execer, *Request) error) (*Request, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, x := range m.rows {
		if x.ID == id {
			c := *x
			if err := change(ctx, noExec{}, &c); err != nil {
				return nil, err
			}
			m.rows[i] = &c
			return &c, nil
		}
	}
	return nil, ErrNotFound
}

// noExec takes what a change writes with it.
type noExec struct{}

func (noExec) ExecContext(context.Context, string, ...any) (sql.Result, error) {
	return driver.RowsAffected(1), nil
}

type fixture struct {
	mux       *http.ServeMux
	store     *memRequests
	owner     int
	requester []string
	shared    []string
	reveal    bool
	noSharing bool
	left      bool
	// asked is who was told of the last request.
	asked []string
	// file is the file "pf" names, and givers who may give access to it now.
	file   Target
	givers []string
}

func newFixture() *fixture {
	f := &fixture{store: &memRequests{}}
	f.mux = http.NewServeMux()
	pass := func(h http.Handler) http.Handler { return h }
	Register(f.mux, pass, pass, Deps{
		Store: f.store,
		Steps: undo.New(nil),
		Resolve: func(_ context.Context, tt, id string) (Target, error) {
			if id == "missing" {
				return Target{}, errors.New("no")
			}
			if id == "pf" {
				return f.file, nil
			}
			return Target{Name: "Quarterly " + tt, OwnerEmail: "owner@example.com"}, nil
		},
		CanOpen: func(_ context.Context, u *access.User, _, id string) bool {
			return u.UserID == "owner" || id == "open"
		},
		CanEdit: func(_ context.Context, u *access.User, _, _ string) bool { return u.UserID == "owner" },
		Portal: func(u *access.User) (persona.PortalAccess, bool) {
			on, off := true, false
			return persona.PortalAccess{Automations: &off, Sites: &on, External: u.UserID == "guest"}, u.UserID != "new"
		},
		Left: func(string) bool { return f.left },
		MayGive: func(_ context.Context, u *access.User, tt, id string) bool {
			if id == "pf" && tt == TargetResource {
				return slices.Contains(f.givers, u.UserID)
			}
			return u.UserID == "owner"
		},
		IsAdmin:  func(u *access.User) bool { return u.UserID == "admin" },
		CanShare: func(*access.User) bool { return !f.noSharing },
		Share: func(_ context.Context, _ undo.Execer, _ *access.User, r *Request) (string, error) {
			f.shared = append(f.shared, r.TargetType+":"+r.TargetID+":"+r.RequesterEmail+":"+r.Permission)
			return "share-1", nil
		},
		NotifyOwner:     func(_ context.Context, _ *Request, _ string, to []string) { f.owner++; f.asked = to },
		NotifyRequester: func(_ context.Context, r *Request, _ string) { f.requester = append(f.requester, r.Status) },
		Settings:        func(context.Context) Settings { return Settings{RevealNames: f.reveal, ExpireDays: 14} },
	})
	return f
}

func (f *fixture) do(user, method, path, body string) (w *httptest.ResponseRecorder, out map[string]any) {
	return f.ask(context.Background(), user, method, path, body)
}

// ask is do for a request made on ctx.
func (f *fixture) ask(ctx context.Context, user, method, path, body string) (w *httptest.ResponseRecorder, out map[string]any) {
	r := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
	if user != "" {
		r = r.WithContext(access.ContextWithUser(r.Context(), &access.User{UserID: user, Email: user + "@example.com"}))
	}
	w = httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

// A person who cannot open an item asks once, the owner is told once, and
// approving creates the share and tells the requester (#2090).
func TestRequestApproveFlow(t *testing.T) {
	f := newFixture()
	w, page := f.do("reader", http.MethodGet, "/api/v1/portal/assets/a1/access-request", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, false, page["has_access"])
	assert.Equal(t, "owner@example.com", page["owner_email"])
	assert.Nil(t, page["name"], "names are hidden unless the deployment reveals them")

	w, req := f.do("reader", http.MethodPost, "/api/v1/portal/assets/a1/access-requests", `{"message":"for the review"}`)
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	w, again := f.do("reader", http.MethodPost, "/api/v1/portal/assets/a1/access-requests", `{}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, req["id"], again["id"])
	assert.Equal(t, 1, f.owner, "a second request while one is pending notifies nobody")

	_, page = f.do("reader", http.MethodGet, "/api/v1/portal/assets/a1/access-request", "")
	assert.NotNil(t, page["pending"])

	w, list := f.do("owner", http.MethodGet, "/api/v1/portal/access-requests", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Len(t, list["requests"], 1)

	id, _ := req["id"].(string)
	w, _ = f.do("reader", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/approve", `{"permission":"viewer"}`)
	assert.Equal(t, http.StatusNotFound, w.Code, "only the owner or an administrator answers")
	w, _ = f.do("owner", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/approve", `{"permission":"owner"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w, decided := f.do("owner", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/approve", `{"permission":"editor"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, StatusApproved, decided["status"])
	assert.Equal(t, []string{"asset:a1:reader@example.com:editor"}, f.shared)
	assert.Equal(t, []string{StatusApproved}, f.requester)
	w, _ = f.do("owner", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/decline", "")
	assert.Equal(t, http.StatusConflict, w.Code, "answered once")
}

func TestRequestDeclineAndRefusals(t *testing.T) {
	f := newFixture()
	f.reveal = true
	_, page := f.do("reader", http.MethodGet, "/api/v1/portal/prompts/p1/access-request", "")
	assert.Equal(t, "Quarterly prompt", page["name"], "a deployment that reveals names shows it")

	w, req := f.do("reader", http.MethodPost, "/api/v1/portal/collections/c1/access-requests", "")
	require.Equal(t, http.StatusCreated, w.Code)
	declineID, _ := req["id"].(string)
	w, _ = f.do("admin", http.MethodPost, "/api/v1/portal/access-requests/"+declineID+"/decline", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, []string{StatusDeclined}, f.requester)

	assert.Equal(t, http.StatusConflict, func() int {
		w, _ := f.do("reader", http.MethodPost, "/api/v1/portal/assets/open/access-requests", "")
		return w.Code
	}())
	assert.Equal(t, http.StatusNotFound, func() int {
		w, _ := f.do("reader", http.MethodPost, "/api/v1/portal/assets/missing/access-requests", "")
		return w.Code
	}())
	assert.Equal(t, http.StatusUnauthorized, func() int { w, _ := f.do("", http.MethodGet, "/api/v1/portal/access-requests", ""); return w.Code }())
	assert.Equal(t, http.StatusBadRequest, func() int {
		w, _ := f.do("reader", http.MethodPost, "/api/v1/portal/assets/a2/access-requests", `{"message":"`+strings.Repeat("x", 1001)+`"}`)
		return w.Code
	}())
	for range MaxPerDay {
		w, r := f.do("reader", http.MethodPost, "/api/v1/portal/assets/a3/access-requests", "")
		require.Equal(t, http.StatusCreated, w.Code)
		rid, _ := r["id"].(string)
		w, _ = f.do("owner", http.MethodPost, "/api/v1/portal/access-requests/"+rid+"/decline", "")
		require.Equal(t, http.StatusOK, w.Code)
	}
	w, _ = f.do("reader", http.MethodPost, "/api/v1/portal/assets/a3/access-requests", "")
	assert.Equal(t, http.StatusTooManyRequests, w.Code)
}

func TestSettingsValidateAndExpiry(t *testing.T) {
	require.NoError(t, Defaults().Validate())
	assert.Error(t, Settings{ExpireDays: 0}.Validate())
	r := Request{Status: StatusPending, ExpiresAt: time.Now().Add(-time.Minute)}
	r.reported(time.Now())
	assert.Equal(t, StatusExpired, r.Status)
}

// An approval writes a share, so an owner whose persona withholds sharing is
// refused and nothing is written (#2257); an administrator approves whatever
// their persona says.
func TestRequestApproveNeedsSharing(t *testing.T) {
	f := newFixture()
	f.noSharing = true
	w, req := f.do("reader", http.MethodPost, "/api/v1/portal/assets/a1/access-requests", `{}`)
	require.Equal(t, http.StatusCreated, w.Code)
	id, _ := req["id"].(string)
	w, _ = f.do("owner", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/approve", `{"permission":"viewer"}`)
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.Contains(t, w.Body.String(), access.ErrSharingNotAllowed)
	assert.Empty(t, f.shared)
	w, _ = f.do("admin", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/approve", `{"permission":"viewer"}`)
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Len(t, f.shared, 1)
}

// A request says whether it is to look or to change, a person who can only
// look can ask to change, and a declined one comes back with its reason
// (#3306).
func TestRequestSaysWhatIsWantedAndWhyItWasDeclined(t *testing.T) {
	f := newFixture()
	w, _ := f.do("reader", http.MethodPost, "/api/v1/portal/assets/a1/access-requests", `{"wanted":"owner"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w, req := f.do("reader", http.MethodPost, "/api/v1/portal/assets/open/access-requests", `{"wanted":"editor","message":"`+strings.Repeat("ü", 1000)+`"}`)
	require.Equal(t, http.StatusCreated, w.Code, "1,000 letters fit, whatever their bytes")
	assert.Equal(t, WantEdit, req["wanted"])
	id, _ := req["id"].(string)

	w, _ = f.do("owner", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/decline", `{"reason":"`+strings.Repeat("ü", 501)+`"}`)
	assert.Equal(t, http.StatusBadRequest, w.Code)
	w, out := f.do("owner", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/decline", `{"reason":" Only for the finance team. "}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "Only for the finance team.", out["reason"])
	assert.NotNil(t, out["undo"])

	_, page := f.do("reader", http.MethodGet, "/api/v1/portal/assets/open/access-request", "")
	last, _ := page["last"].(map[string]any)
	assert.Equal(t, "Only for the finance team.", last["reason"])
	assert.Equal(t, true, page["has_access"])
	assert.Equal(t, false, page["can_edit"])
	assert.Equal(t, true, page["can_ask"])

	w, late := f.do("admin", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/approve", `{"permission":"viewer"}`)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Equal(t, StatusDeclined, late["outcome"])
	assert.Equal(t, "owner@example.com", late["decided_by"], "the refusal says who was first")
	assert.NotNil(t, late["decided_at"])
	assert.Empty(t, f.shared)
}

// TestAnAgentAnswersNoRequest: an agent of somebody who may answer a request
// neither approves nor declines it, and changes nothing. It takes back its own
// person's request, which is no decision, and learns of nobody else's.
func TestAnAgentAnswersNoRequest(t *testing.T) {
	f := newFixture()
	agent := selfcall.MarkTool(context.Background())
	_, req := f.do("reader", http.MethodPost, "/api/v1/portal/assets/a1/access-requests", "")
	id, _ := req["id"].(string)
	route := "/api/v1/portal/access-requests/" + id
	for _, who := range []string{"owner", "admin"} {
		for below, body := range map[string]string{"/approve": `{"permission":"editor"}`, "/decline": `{"reason":"No."}`} {
			w, out := f.ask(agent, who, http.MethodPost, route+below, body)
			assert.Equal(t, http.StatusConflict, w.Code, who+below)
			assert.Equal(t, "APPROVAL_REQUIRED: a person answers a request for access, signed in, in the portal. Give them the link to the request.", out["detail"], who+below)
		}
	}
	w, none := f.ask(agent, "someone", http.MethodPost, route+"/approve", `{"permission":"editor"}`)
	assert.Equal(t, http.StatusNotFound, w.Code)
	assert.NotContains(t, none["detail"], "APPROVAL_REQUIRED", "whoever may not answer is not told that there is a request")
	assert.Empty(t, f.shared)
	assert.Empty(t, f.requester)
	now, err := f.store.Get(context.Background(), id)
	require.NoError(t, err)
	assert.Equal(t, StatusPending, now.Status)
	assert.Empty(t, now.DecidedBy)

	w, out := f.ask(agent, "reader", http.MethodDelete, route, "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, StatusWithdrawn, out["status"])
}

// The person who asked takes a request back while it waits, nobody else does.
func TestRequestIsTakenBack(t *testing.T) {
	f := newFixture()
	_, req := f.do("reader", http.MethodPost, "/api/v1/portal/assets/a1/access-requests", "")
	id, _ := req["id"].(string)
	for _, other := range []string{"owner", "admin", "someone"} {
		w, _ := f.do(other, http.MethodDelete, "/api/v1/portal/access-requests/"+id, "")
		assert.Equal(t, http.StatusNotFound, w.Code, other)
	}
	w, out := f.do("reader", http.MethodDelete, "/api/v1/portal/access-requests/"+id, "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, StatusWithdrawn, out["status"])
	w, late := f.do("owner", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/approve", `{"permission":"viewer"}`)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Equal(t, "this request was withdrawn", late["detail"])
	assert.Empty(t, f.shared, "a request taken back shares nothing")
	w, _ = f.do("reader", http.MethodDelete, "/api/v1/portal/access-requests/"+id, "")
	assert.Equal(t, http.StatusConflict, w.Code)
	_, page := f.do("reader", http.MethodGet, "/api/v1/portal/assets/a1/access-request", "")
	assert.Nil(t, page["last"], "one they took back themselves is not news")
	assert.InDelta(t, 1, page["asked_today"], 0)
}

// An account nobody gave a persona asks for the portal and learns nothing
// else; a section is asked for by somebody who lacks it, and administrators
// alone answer (#3434).
func TestRequestForThePortal(t *testing.T) {
	const path = "/api/v1/portal/access-requests/portal"
	f := newFixture()
	_, page := f.do("new", http.MethodGet, path, "")
	assert.Equal(t, false, page["has_access"])
	w, req := f.do("new", http.MethodPost, path, "")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	for body, want := range map[string]int{`{"section":"automations"}`: http.StatusForbidden, `{"section":"payroll"}`: http.StatusNotFound} {
		w, _ = f.do("new", http.MethodPost, path, body)
		assert.Equal(t, want, w.Code, body)
	}

	for body, want := range map[string]int{
		``: http.StatusBadRequest, `{"message":"The sales numbers"}`: http.StatusCreated,
		`{"section":"sites"}`: http.StatusConflict, `{"section":"automations"}`: http.StatusCreated,
	} {
		w, _ = f.do("reader", http.MethodPost, path, body)
		assert.Equal(t, want, w.Code, body)
	}
	w, _ = f.do("guest", http.MethodPost, path, `{"section":"automations"}`)
	assert.Equal(t, http.StatusForbidden, w.Code)

	id, _ := req["id"].(string)
	w, _ = f.do("owner", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/approve", "")
	assert.Equal(t, http.StatusNotFound, w.Code)
	w, _ = f.do("admin", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/approve", "")
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Empty(t, f.shared)
}

// An item deleted since its request is not shared; its owner declines.
func TestRequestForADeletedItemIsOnlyDeclined(t *testing.T) {
	f := newFixture()
	f.store.rows = []*Request{{ID: "r1", TargetType: TargetAsset, TargetID: "missing", RequesterID: "reader", OwnerEmail: "owner@example.com", Status: StatusPending}}
	w, _ := f.do("owner", http.MethodPost, "/api/v1/portal/access-requests/r1/approve", `{"permission":"viewer"}`)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Empty(t, f.shared)
	w, _ = f.do("owner", http.MethodPost, "/api/v1/portal/access-requests/r1/decline", "")
	assert.Equal(t, http.StatusOK, w.Code)
}

// The page says when an administrator answers for an owner who left.
// A person from outside asks for a file without being told whose it is or who
// answered; the owner of an asset is on what was shared with them.
func TestWhatAnExternalPersonIsToldOfARequest(t *testing.T) {
	f := newFixture()
	f.file, f.givers = Target{Name: "Prices", OwnerEmail: "owner@example.com"}, []string{"admin"}
	const at = "/api/v1/portal/resources/pf/access-request"
	w, _ := f.do("guest", http.MethodGet, at, "")
	assert.NotContains(t, w.Body.String(), "owner@example.com")
	w, asked := f.do("guest", http.MethodPost, at+"s", "")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), "owner@example.com")
	assert.Equal(t, []string{"owner@example.com"}, f.asked, "the owner is told all the same")
	w, _ = f.do("guest", http.MethodGet, at, "")
	assert.Contains(t, w.Body.String(), `"pending"`)
	assert.NotContains(t, w.Body.String(), "owner@example.com")
	id, _ := asked["id"].(string)
	w, _ = f.do("admin", http.MethodPost, "/api/v1/portal/access-requests/"+id+"/decline", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	w, _ = f.do("guest", http.MethodGet, at, "")
	assert.Contains(t, w.Body.String(), `"last"`)
	assert.NotContains(t, w.Body.String(), "admin@example.com")
	w, _ = f.do("guest", http.MethodDelete, "/api/v1/portal/access-requests/"+id, "")
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.NotContains(t, w.Body.String(), "admin@example.com")

	w, asked = f.do("guest", http.MethodPost, at+"s", "")
	require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
	id, _ = asked["id"].(string)
	w, _ = f.do("guest", http.MethodDelete, "/api/v1/portal/access-requests/"+id, "")
	assert.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.NotContains(t, w.Body.String(), "owner@example.com")

	_, page := f.do("guest", http.MethodGet, "/api/v1/portal/assets/a1/access-request", "")
	assert.Equal(t, "owner@example.com", page["owner_email"])
	_, page = f.do("reader", http.MethodGet, at, "")
	assert.Equal(t, "owner@example.com", page["owner_email"], "a person who works here is told")
}

func TestRequestPageSaysTheOwnerLeft(t *testing.T) {
	f := newFixture()
	_, page := f.do("reader", http.MethodGet, "/api/v1/portal/assets/a1/access-request", "")
	assert.Nil(t, page["owner_left"])
	f.left = true
	_, page = f.do("reader", http.MethodGet, "/api/v1/portal/assets/a1/access-request", "")
	assert.Equal(t, true, page["owner_left"])
}
