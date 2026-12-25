package renamehttp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrename"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Both names change together, and a refused one leaves both as they are.
func TestNames(t *testing.T) {
	st := fixture()
	stale := false
	mux := http.NewServeMux()
	New(Deps{
		Renamer: &scriptrename.Renamer{Store: st},
		Caller:  func(*http.Request) *scriptrename.Actor { return &scriptrename.Actor{Email: "sam@example.com"} },
		Edit: func(w http.ResponseWriter, r *http.Request, mutate func(*script.Script)) (*script.Script, bool) {
			if stale {
				httpjson.WriteError(w, http.StatusConflict, "changed")
				return nil, false
			}
			sc := st.scripts[r.PathValue("id")]
			mutate(sc)
			if to, ok := r.Context().Value(toKey{}).(string); ok {
				sc.Name = to
			}
			sc.Version++
			c := *sc
			return &c, true
		},
	}).Register(mux, func(h http.Handler) http.Handler { return h })
	send := func(ctx context.Context, id, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, put(ctx, "/api/v1/portal/scripts/"+id+"/names", body))
		return w
	}

	w := send(t.Context(), "sc-1", `{"display_name":" Sales by region ","name":"sales-by-region"}`)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	var got namesResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &got))
	assert.Equal(t, namesResponse{DisplayName: "Sales by region", Name: "sales-by-region", Version: 1, Outputs: 2}, got)
	assert.Equal(t, "sales-by-region", st.scripts["sc-1"].Name)

	assert.Equal(t, http.StatusUnprocessableEntity, send(t.Context(), "sc-1", `{"display_name":"Other","name":"sync"}`).Code)
	assert.Equal(t, "Sales by region", st.scripts["sc-1"].DisplayName, "a taken name leaves the other one too")

	stale = true
	assert.Equal(t, http.StatusConflict, send(t.Context(), "sc-1", `{"name":"later"}`).Code)
	assert.Equal(t, "sales-by-region", st.scripts["sc-1"].Name)
	stale = false

	assert.Equal(t, http.StatusNotFound, send(t.Context(), "sc-2", `{"display_name":"Mine"}`).Code, "somebody else's")
	for _, body := range []string{`{}`, `{"display_name":"  "}`, `{"display_name":"` + strings.Repeat("é", script.MaxDisplayNameLen+1) + `"}`} {
		assert.Equal(t, http.StatusBadRequest, send(t.Context(), "sc-1", body).Code, body)
	}
	st.released = "store"
	assert.Equal(t, http.StatusConflict, send(selfcall.MarkTool(t.Context()), "sc-1", `{"name":"later"}`).Code)
}
