package renamehttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrename"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// store holds scripts by id.
type store struct {
	scripts  map[string]*script.Script
	loaders  []scriptrename.Loader
	released string
}

func (s *store) GetByID(_ context.Context, id string) (*script.Script, error) {
	sc, ok := s.scripts[id]
	if !ok {
		return nil, nil //nolint:nilnil // not found
	}
	c := *sc
	return &c, nil
}

func (s *store) NameHeld(_ context.Context, name, except string) (bool, error) {
	for id, sc := range s.scripts {
		if id != except && sc.Name == name {
			return true, nil
		}
	}
	return false, nil
}

func (s *store) Loaders(context.Context, string, string) ([]scriptrename.Loader, error) {
	return s.loaders, nil
}
func (*store) Outputs(context.Context, string, string) (int, error) { return 2, nil }
func (s *store) ReleasedIn(context.Context, string) (string, error) { return s.released, nil }
func (*store) Running(context.Context, string) (bool, error)        { return false, nil }
func (s *store) Rename(_ context.Context, sc *script.Script, to string) error {
	s.scripts[sc.ID].Name = to
	return nil
}

type toKey struct{}

func (*store) WithSave(ctx context.Context, to string) context.Context {
	return context.WithValue(ctx, toKey{}, to)
}

func serve(t *testing.T, st *store, who *scripthttp.PortalIdentity) func(r *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	mux := http.NewServeMux()
	ForPortal(&scriptrename.Renamer{Store: st, Now: func() time.Time { return time.Unix(0, 0) }}, scripthttp.New(scripthttp.Deps{}), func(*http.Request) *scripthttp.PortalIdentity { return who }).
		Register(mux, func(h http.Handler) http.Handler { return h })
	return func(r *http.Request) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
}

func fixture() *store {
	return &store{scripts: map[string]*script.Script{
		"sc-1":  {ID: "sc-1", Name: "sync-dev", OwnerEmail: "sam@example.com"},
		"sc-2":  {ID: "sc-2", Name: "sync", OwnerEmail: "lee@example.com"},
		"lib-1": {ID: "lib-1", Name: "fmt", OwnerEmail: "sam@example.com", Library: true},
	}}
}

func get(path string) *http.Request {
	return httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, http.NoBody)
}

func put(ctx context.Context, path, body string) *http.Request {
	return httptest.NewRequestWithContext(ctx, http.MethodPut, path, strings.NewReader(body))
}

// TestRoutes is #2875's portal rename of an automation: the owner previews
// and renames, a taken name is a problem and a 422, a library a runnable
// version loads is refused with its loaders, someone else is answered as if
// the script did not exist, and an agent's rename of a released part waits.
func TestRoutes(t *testing.T) {
	st := fixture()
	do := serve(t, st, &scripthttp.PortalIdentity{Email: "sam@example.com"})

	w := do(get("/api/v1/portal/scripts/sc-1/rename?to=invoices"))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var p scriptrename.Preview
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &p))
	assert.Equal(t, 2, p.Outputs)
	assert.Empty(t, p.Problem)

	w = do(get("/api/v1/portal/scripts/sc-1/rename?to=sync"))
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "Another automation is named sync")

	w = do(put(context.Background(), "/api/v1/portal/scripts/sc-1/name", `{"name":"sync"}`))
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Equal(t, "application/problem+json", w.Header().Get("Content-Type"))
	assert.Contains(t, w.Body.String(), `"loaders":[]`)

	w = do(put(context.Background(), "/api/v1/portal/scripts/sc-1/name", `{"name":"invoices"}`))
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, "invoices", st.scripts["sc-1"].Name)
	assert.Contains(t, w.Body.String(), `"renamed_from":"sync-dev"`)

	st.loaders = []scriptrename.Loader{{ScriptID: "sc-2", Script: "sync", Owner: "lee@example.com", Version: 3, Why: scriptrename.WhyLatest}}
	w = do(put(context.Background(), "/api/v1/portal/scripts/lib-1/name", `{"name":"fmt2"}`))
	assert.Equal(t, http.StatusUnprocessableEntity, w.Code)
	assert.Contains(t, w.Body.String(), `"script":"sync"`)

	assert.Equal(t, http.StatusBadRequest, do(put(context.Background(), "/api/v1/portal/scripts/sc-1/name", `{`)).Code)
	assert.Equal(t, http.StatusNotFound, do(get("/api/v1/portal/scripts/sc-2/rename?to=x")).Code, "someone else's script is not found")
	assert.Equal(t, http.StatusNotFound, do(put(context.Background(), "/api/v1/portal/scripts/missing/name", `{"name":"x"}`)).Code)

	st.released = "orders"
	w = do(put(selfcall.MarkTool(context.Background()), "/api/v1/portal/scripts/sc-1/name", `{"name":"invoices-sync"}`))
	assert.Equal(t, http.StatusConflict, w.Code, "an agent's rename of a released application's part waits")
	assert.Contains(t, w.Body.String(), "APPROVAL_REQUIRED")
}

func TestRoutes_SignedOutAndUnmounted(t *testing.T) {
	do := serve(t, fixture(), nil)
	assert.Equal(t, http.StatusUnauthorized, do(get("/api/v1/portal/scripts/sc-1/rename?to=x")).Code)
	assert.Equal(t, http.StatusUnauthorized, do(put(context.Background(), "/api/v1/portal/scripts/sc-1/name", `{"name":"x"}`)).Code)

	mux := http.NewServeMux()
	New(Deps{}).Register(mux, func(h http.Handler) http.Handler { return h })
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, get("/api/v1/portal/scripts/sc-1/rename?to=x"))
	assert.Equal(t, http.StatusNotFound, w.Code, "nothing is mounted without a renamer")
}

func TestForPortal_ReadsTheCallerByAddressOrID(t *testing.T) {
	h := ForPortal(&scriptrename.Renamer{}, scripthttp.New(scripthttp.Deps{}), func(*http.Request) *scripthttp.PortalIdentity {
		return &scripthttp.PortalIdentity{UserID: "u-1", IsAdmin: true, Persona: "admin"}
	})
	a := h.deps.Caller(get("/"))
	require.NotNil(t, a)
	assert.Equal(t, "u-1", a.Email)
	assert.True(t, a.Admin)
	assert.Equal(t, "admin", a.Persona)
}
