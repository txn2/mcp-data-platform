package vendortemplates

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

var errDown = errors.New("db down")

const tmplSource = `def main():
    """Embeds rows."""
    rows = platform.query("SELECT body FROM support.tickets", purpose = "Read tickets")
    platform.call("api_invoke_endpoint", {"connection": run.params["connection"], "operation_id": "embed"}, purpose = "Embed")
    platform.call("api_invoke_endpoint", {"connection": "billing", "operation_id": "charge"}, purpose = "Charge")
    return len(rows)
`

var connParam = script.Param{Name: "connection", Type: "string", Required: true, UI: map[string]any{"connection": "catalog"}}

type fakeKnowledge struct {
	autos []apiknowledge.VendorAutomation
	fail  error
}

func (f *fakeKnowledge) CurrentAutomations(context.Context, []string) ([]apiknowledge.VendorAutomation, error) {
	return f.autos, f.fail
}

func (f *fakeKnowledge) Automation(_ context.Context, catalog, name string, _ int) (*apiknowledge.VendorAutomation, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	for _, a := range f.autos {
		if a.Catalog == catalog && a.Name == name {
			return &a, nil
		}
	}
	return nil, apiknowledge.ErrNotFound
}

func (*fakeKnowledge) LatestVersion(context.Context, string, string) (int, error) { return 3, nil }

type env struct {
	mux     *http.ServeMux
	know    *fakeKnowledge
	adopted []Adoption
	refuse  string
	signed  bool
	roles   []string
	// loads is what the script's saved version loads; loadsErr fails reading it.
	loads    []string
	loadsErr error
}

func newEnv() *env {
	e := &env{mux: http.NewServeMux(), signed: true, roles: []string{"dp_eng"}, loads: []string{"vectorline/batching@1", "plain@2"}, know: &fakeKnowledge{autos: []apiknowledge.VendorAutomation{
		{Catalog: "vectorline", Name: "embed_table", Kind: apiknowledge.KindTemplate, Version: 2, Description: "Embeds.", Source: tmplSource, Params: []script.Param{connParam}},
		{Catalog: "vectorline", Name: "batching", Kind: apiknowledge.KindLibrary, Version: 1},
	}}}
	Register(e.mux, func(h http.Handler) http.Handler { return h }, Config{
		Caller: func(*http.Request) (Caller, bool) {
			return Caller{Email: "dana@example.com", Roles: e.roles}, e.signed
		},
		Visible: func(_ context.Context, roles []string) []string {
			if len(roles) == 0 {
				return nil
			}
			return []string{"vectorline"}
		},
		Vendor:    func(_ context.Context, c string) string { return map[string]string{"vectorline": "Vectorline"}[c] },
		Reach:     func(context.Context, []string, string) []string { return []string{"vl-prod"} },
		Knowledge: e.know,
		Adopt: func(_ context.Context, a Adoption) (*script.Script, string, error) {
			e.adopted = append(e.adopted, a)
			if e.refuse != "" {
				return nil, e.refuse, nil
			}
			return &script.Script{ID: "s1", Name: a.Name, Version: 1}, "", nil
		},
		CodeName: func(_ context.Context, _, display string) (string, string, error) {
			if display == "Taken" {
				return "", "An automation with this name exists. Choose another name.", nil
			}
			return strings.ReplaceAll(strings.ToLower(display), " ", "-"), "", nil
		},
		Loads: func(context.Context, string) ([]string, error) {
			return e.loads, e.loadsErr
		},
		Trusted: func(context.Context, string) bool { return false },
	})
	return e
}

func (e *env) do(method, path, body string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body)))
	return rec
}

func TestList(t *testing.T) {
	e := newEnv()
	rec := e.do(http.MethodGet, "/api/v1/portal/vendor-templates", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var l List
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &l))
	assert.Equal(t, []Summary{{Catalog: "vectorline", Vendor: "Vectorline", Name: "embed_table", Description: "Embeds.", Version: 2}}, l.Templates,
		"libraries are not templates")

	e.know.fail = errDown
	assert.Equal(t, http.StatusInternalServerError, e.do(http.MethodGet, "/api/v1/portal/vendor-templates", "").Code)
	e.signed = false
	assert.Equal(t, http.StatusUnauthorized, e.do(http.MethodGet, "/api/v1/portal/vendor-templates", "").Code)
}

func TestGet(t *testing.T) {
	e := newEnv()
	rec := e.do(http.MethodGet, "/api/v1/portal/vendor-templates/vectorline/embed_table", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var d Detail
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &d))
	assert.Equal(t, tmplSource, d.Source)
	assert.Equal(t, []string{"vl-prod"}, d.Connections)
	assert.True(t, d.Flow.OK)
	assert.Len(t, d.Outside, 2, "the statement and the call on another connection reach outside the catalog")

	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/portal/vendor-templates/other/embed_table", "").Code, "a catalog the caller does not see")
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/portal/vendor-templates/vectorline/batching", "").Code, "a library is not a template")
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/portal/vendor-templates/vectorline/none", "").Code)
	e.know.fail = errDown
	assert.Equal(t, http.StatusInternalServerError, e.do(http.MethodGet, "/api/v1/portal/vendor-templates/vectorline/embed_table", "").Code)
}

func TestOutside(t *testing.T) {
	flow := scriptflow.Graph{Nodes: []scriptflow.Node{
		{ID: "a", API: &scriptflow.APICall{Connection: "vl-prod"}},
		{ID: "b", API: &scriptflow.APICall{Connection: ""}},
		{ID: "c", API: &scriptflow.APICall{Connection: "billing"}},
		{ID: "d", Data: &scriptflow.DataRef{}},
		{ID: "e"},
		{ID: "f", Kind: scriptflow.KindQuery},
		{ID: "g", Kind: scriptflow.KindWrite},
		{ID: "h", Kind: scriptflow.KindTool},
		{ID: "i", Kind: scriptflow.KindNotify},
	}}
	assert.Equal(t, []string{"c", "d", "f", "g", "i"}, Outside(flow, []string{"vl-prod"}))

	// A trino_query through platform.call is a statement outside the catalog.
	derived := scriptflow.Derive("def main():\n    \"\"\"Reads.\"\"\"\n    platform.call(\"trino_query\", {\"sql\": \"SELECT 1\", \"purpose\": \"p\"})\n")
	assert.Len(t, Outside(derived, []string{"vl-prod"}), 1)
}

func TestUse(t *testing.T) {
	e := newEnv()
	path := "/api/v1/portal/vendor-templates/vectorline/embed_table/use"
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPost, path, `{"name":"x y"}`).Code)
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPost, path, `{"name":"vectorline/embed"}`).Code, "a vendor's name is not a person's")
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPost, path, `{"name":"embed","connection":"billing"}`).Code,
		"only the catalog's connections the caller reaches")
	assert.Equal(t, http.StatusBadRequest, e.do(http.MethodPost, path, `{bad`).Code)
	assert.Empty(t, e.adopted)

	rec := e.do(http.MethodPost, path, `{"name":" embed_tickets ","connection":"vl-prod"}`)
	require.Equal(t, http.StatusCreated, rec.Code)
	var u Used
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &u))
	assert.Equal(t, Used{ID: "s1", Name: "embed_tickets", Version: 1}, u)
	require.Len(t, e.adopted, 1)
	assert.Equal(t, "dana@example.com", e.adopted[0].Caller.Email, "the copy is the person's")
	assert.Equal(t, []string{"vl-prod"}, e.adopted[0].Connections)

	e.refuse = "the tests failed"
	rec = e.do(http.MethodPost, path, `{"name":"embed2","connection":"vl-prod"}`)
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "the tests failed")
}

func TestNarrowed(t *testing.T) {
	plain := script.Param{Name: "limit", Type: "int"}
	out := Narrowed([]script.Param{plain, connParam}, "vl-prod", []string{"vl-prod", "vl-test"})
	assert.Equal(t, plain, out[0])
	assert.Equal(t, script.ParamTypeEnum, out[1].Type)
	assert.Equal(t, "vl-prod", out[1].Default)
	assert.Equal(t, []string{"vl-prod", "vl-test"}, out[1].Values)
	assert.True(t, NeedsConnection([]script.Param{connParam}))
	assert.False(t, NeedsConnection([]script.Param{plain}))
}

func TestLibraries(t *testing.T) {
	e := newEnv()
	rec := e.do(http.MethodGet, "/api/v1/portal/scripts/s1/vendor-libraries", "")
	require.Equal(t, http.StatusOK, rec.Code)
	var l Libraries
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &l))
	assert.Equal(t, []Library{{Name: "vectorline/batching", Vendor: "Vectorline", Version: 1, Latest: 3, Trusted: false}}, l.Libraries,
		"a deployment library is not a vendor's")

	// A caller who does not see the catalog reads the load as written and
	// its trust, not the vendor's name or newest version.
	e.roles = nil
	rec = e.do(http.MethodGet, "/api/v1/portal/scripts/s1/vendor-libraries", "")
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &l))
	assert.Equal(t, []Library{{Name: "vectorline/batching", Vendor: "vectorline", Version: 1}}, l.Libraries)

	// A load whose version is not a number is not a vendor library.
	e.loads = []string{"vectorline/batching@latest"}
	rec = e.do(http.MethodGet, "/api/v1/portal/scripts/s1/vendor-libraries", "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"libraries":[]}`, rec.Body.String(), "an empty list is [], never null")

	e.loadsErr = apiknowledge.ErrNotFound
	assert.Equal(t, http.StatusNotFound, e.do(http.MethodGet, "/api/v1/portal/scripts/nope/vendor-libraries", "").Code)
	e.loadsErr = errDown
	assert.Equal(t, http.StatusInternalServerError, e.do(http.MethodGet, "/api/v1/portal/scripts/s1/vendor-libraries", "").Code)
	e.signed = false
	assert.Equal(t, http.StatusUnauthorized, e.do(http.MethodGet, "/api/v1/portal/scripts/s1/vendor-libraries", "").Code)
}

func TestUnwired(t *testing.T) {
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/vendor-templates", http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code)
}
