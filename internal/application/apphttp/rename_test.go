package apphttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/apprename"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
)

// renames renames in the test store, which holds applications by name.
type renames struct{ s *store }

func (r renames) Rename(_ context.Context, id, from, to string) error {
	a := r.s.apps[from]
	if a == nil || a.ID != id {
		return &appsvc.RefusedError{Msg: "renamed meanwhile"}
	}
	if r.s.apps[to] != nil {
		return application.ErrNameTaken
	}
	delete(r.s.apps, from)
	a.Name = to
	r.s.apps[to] = a
	return nil
}

func (r renames) Holder(_ context.Context, name string) (string, error) {
	if r.s.apps[name] != nil {
		return "application", nil
	}
	return "", nil
}

func renameServer() (*server, *store) {
	sv := &server{mux: http.NewServeMux(), audit: &auditor{}, b: &bundles{}}
	st := &store{apps: map[string]*application.Application{}}
	svc := &appsvc.Service{Store: st, Scripts: scripts{}}
	Register(sv.mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: svc, Bundles: sv.b, Actor: func(*http.Request) *application.Actor { return sv.who }, Audit: sv.audit,
		Renamer: &apprename.Renamer{
			Apps: svc, Store: renames{s: st}, Audit: sv.audit,
			PageOrigin: func(n string) string { return "https://" + n + ".pages.example.net" },
		},
	})
	return sv, st
}

// TestRenameRoutes is #2875's portal surface: the preview says what moves for
// the owner, a refused name is a problem in the preview, PATCH rename_to
// renames keeping the id and the description, and someone else is refused.
func TestRenameRoutes(t *testing.T) {
	sv, st := renameServer()
	sv.who = &application.Actor{Email: "jane@example.com"}
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, `{"name":"shop-dev","description":"the shop"}`).Code)
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, `{"name":"intake"}`).Code)

	w := sv.do(t, "GET", Prefix+"/shop-dev/rename?to=shop", "")
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var p apprename.Preview
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &p))
	assert.Equal(t, "https://shop.pages.example.net", p.AddressAfter)
	assert.NotEmpty(t, p.Changes)
	assert.Empty(t, p.Problem)

	w = sv.do(t, "GET", Prefix+"/shop-dev/rename?to=intake", "")
	require.Equal(t, http.StatusOK, w.Code)
	assert.Contains(t, w.Body.String(), "an application named intake exists")

	w = sv.do(t, "PATCH", Prefix+"/shop-dev", `{"rename_to":"intake"}`)
	assert.Equal(t, http.StatusConflict, w.Code, w.Body.String())

	w = sv.do(t, "PATCH", Prefix+"/shop-dev", `{"rename_to":"shop"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var a application.Application
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &a))
	assert.Equal(t, "app_shop-dev", a.ID, "the id stays")
	assert.Equal(t, "shop", a.Name)
	assert.Equal(t, "the shop", a.Description, "a rename leaves the description")
	require.NotNil(t, st.apps["shop"])

	sv.who = &application.Actor{Email: "lee@example.com"}
	assert.Equal(t, http.StatusForbidden, sv.do(t, "GET", Prefix+"/shop/rename?to=x", "").Code)
	assert.Equal(t, http.StatusForbidden, sv.do(t, "PATCH", Prefix+"/shop", `{"rename_to":"x"}`).Code)

	var renamed bool
	for _, ev := range sv.audit.events {
		if ev.Parameters["renamed_from"] == "shop-dev" && ev.Parameters["rename_to"] == "shop" {
			renamed = true
		}
	}
	assert.True(t, renamed, "the rename is audited with the old name and the new")
}

func TestRename_AnAgentsRenameThroughTheAPIWaits(t *testing.T) {
	sv, st := renameServer()
	sv.who = &application.Actor{Email: "jane@example.com"}
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, `{"name":"shop-dev","environments":["dev","prod"]}`).Code)
	st.apps["shop-dev"].Environments[1].WhoMayRelease = releasepolicy.People
	r := httptest.NewRequestWithContext(selfcall.MarkTool(context.Background()), "PATCH", Prefix+"/shop-dev", strings.NewReader(`{"rename_to":"shop"}`))
	w := httptest.NewRecorder()
	sv.mux.ServeHTTP(w, r)
	assert.Equal(t, http.StatusConflict, w.Code, w.Body.String())
	assert.Contains(t, w.Body.String(), "APPROVAL_REQUIRED")
	assert.NotNil(t, st.apps["shop-dev"], "nothing renamed")
}

func TestRename_WithNoRenamer(t *testing.T) {
	sv := newServer()
	sv.who = &application.Actor{Email: "jane@example.com"}
	require.Equal(t, http.StatusOK, sv.do(t, "POST", Prefix, `{"name":"shop"}`).Code)
	assert.Equal(t, http.StatusUnprocessableEntity, sv.do(t, "PATCH", Prefix+"/shop", `{"rename_to":"store"}`).Code)
	assert.Equal(t, http.StatusNotFound, sv.do(t, "GET", Prefix+"/shop/rename?to=store", "").Code, "the preview is not mounted")
}
