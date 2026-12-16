package exporthttp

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

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/httpserver/sitehttp/teamhttp"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetool"
)

type fakeExporter struct {
	got sitetool.ExportRequest
	who sitesvc.Actor
	err error
}

func (f *fakeExporter) Export(_ context.Context, actor sitesvc.Actor, req sitetool.ExportRequest) (*sitetool.Exported, error) {
	f.got, f.who = req, actor
	if f.err != nil {
		return nil, f.err
	}
	return &sitetool.Exported{Site: req.Site, Release: req.Release, Reference: "mcp:resource:res_zip"}, nil
}

type recorded struct {
	command string
	params  map[string]any
	err     error
}

func serve(t *testing.T, exp Exporter, body, number string) (*httptest.ResponseRecorder, []recorded) {
	t.Helper()
	var audit []recorded
	mux := http.NewServeMux()
	Register(mux, Deps{
		Exports: func() Exporter { return exp },
		Who: func(_ http.ResponseWriter, r *http.Request) (teamhttp.Caller, *http.Request, bool) {
			return teamhttp.Caller{Actor: sitesvc.Actor{Email: "jane@example.com"}, Record: func(_ context.Context, command string, params map[string]any, err error) {
				audit = append(audit, recorded{command, params, err})
			}}, r, true
		},
		Fail: func(w http.ResponseWriter, _ *http.Request, err error) {
			httpjson.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		},
	})
	req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/portal/sites/acme-docs/releases/"+number+"/export", strings.NewReader(body))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec, audit
}

// Download release exports the release as the caller, the served pages unless
// they ask for the source, and audits it as manage_site export.
func TestExport(t *testing.T) {
	exp := &fakeExporter{}
	rec, audit := serve(t, exp, `{}`, "12")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var out sitetool.Exported
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
	assert.Equal(t, "mcp:resource:res_zip", out.Reference)
	assert.Equal(t, sitetool.ExportRequest{Site: "acme-docs", Release: 12, Rendered: true}, exp.got)
	assert.Equal(t, "jane@example.com", exp.who.Email)
	require.Len(t, audit, 1)
	assert.Equal(t, sitetool.CmdExport, audit[0].command)
	assert.Equal(t, map[string]any{"site": "acme-docs", "release": 12, "rendered": true}, audit[0].params)

	_, _ = serve(t, exp, `{"rendered":false,"path":"handover","filename":"docs.zip"}`, "3")
	assert.Equal(t, sitetool.ExportRequest{Site: "acme-docs", Release: 3, Path: "handover", Filename: "docs.zip"}, exp.got)
}

func TestExport_Refusals(t *testing.T) {
	refused := &fakeExporter{err: errors.New("site \"acme-docs\" is changed by its owner: not allowed")}
	rec, audit := serve(t, refused, `{}`, "1")
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "not allowed")
	require.Len(t, audit, 1)
	assert.Error(t, audit[0].err, "a refusal is audited as one")

	rec, _ = serve(t, &fakeExporter{}, `{}`, "zero")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec, _ = serve(t, &fakeExporter{}, `{}`, "0")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec, _ = serve(t, &fakeExporter{}, `{`, "1")
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	rec, audit = serve(t, nil, `{}`, "1")
	assert.Equal(t, http.StatusUnprocessableEntity, rec.Code)
	assert.Contains(t, rec.Body.String(), "no resource library")
	assert.Empty(t, audit, "nothing was tried")
}

func TestOf(t *testing.T) {
	assert.Nil(t, Of(nil), "no exporter is a nil interface, not a nil pointer in one")
	assert.NotNil(t, Of(&sitetool.Exports{}))
}

// Someone the route cannot name is answered by Who and nothing is exported.
func TestExport_NoCaller(t *testing.T) {
	exp := &fakeExporter{}
	mux := http.NewServeMux()
	Register(mux, Deps{Exports: func() Exporter { return exp }, Who: func(w http.ResponseWriter, r *http.Request) (teamhttp.Caller, *http.Request, bool) {
		w.WriteHeader(http.StatusUnauthorized)
		return teamhttp.Caller{}, r, false
	}})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/api/v1/portal/sites/a/releases/1/export", strings.NewReader(`{}`)))
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	assert.Empty(t, exp.got.Site)
}
