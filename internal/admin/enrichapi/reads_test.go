package enrichapi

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

	"github.com/txn2/mcp-data-platform/internal/httpserver/sources"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

const rulesPath = "/api/v1/admin/gateway/connections/crm/enrichment-rules"

// warehouse is the shipped Trino source over a query function that knows one
// store.
func warehouse(ran *[]string) *enrichment.SourceRegistry {
	reg := enrichment.NewSourceRegistry()
	reg.Register(sources.NewTrinoSource(func(_ context.Context, connection, sql string) ([]map[string]any, error) {
		*ran = append(*ran, sql)
		if connection != "warehouse" {
			return nil, errors.New("warehouse did not answer in time")
		}
		return []map[string]any{{"name": "Harbor Street"}}, nil
	}))
	return reg
}

func send(t *testing.T, h http.Handler, method, path, body string) (code int, answer map[string]any) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body)))
	out := map[string]any{}
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func ruleJSON(connection, sql string) string {
	return `{"tool_name":"crm__get","name":"Store","enabled":true,
		"when_predicate":{"kind":"response_contains","paths":["$.store_id"]},
		"enrich_action":{"source":"trino","operation":"query","parameters":{"connection":"` + connection + `","sql_template":"` + sql + `","store_id":"$.response.store_id"}},
		"merge_strategy":{"kind":"path","path":"store"}}`
}

func TestARuleThatDoesMoreThanReadIsNotStored(t *testing.T) {
	var ran []string
	store := newStubStore()
	h := routes(store, warehouse(&ran))
	for _, sql := range []string{"DELETE FROM stores WHERE id = :store_id", "SELECT 1; DROP TABLE stores"} {
		code, out := send(t, h, http.MethodPost, rulesPath, ruleJSON("warehouse", sql))
		assert.Equal(t, http.StatusBadRequest, code)
		assert.Contains(t, out["detail"], "only a single read-only statement is allowed, such as SELECT")
		code, _ = send(t, h, http.MethodPost, rulesPath+"/test", `{"rule":`+ruleJSON("warehouse", sql)+`,"response":{"store_id":"118"}}`)
		assert.Equal(t, http.StatusBadRequest, code)
	}
	assert.Empty(t, store.items)
	assert.Empty(t, ran)
}

// A rule the upgrade turned off can be renamed and stays off; it is turned on
// again only with a query that reads.
func TestARuleThatWasTurnedOff(t *testing.T) {
	var ran []string
	store := newStubStore()
	store.items["r1"] = enrichment.Rule{
		ID: "r1", ConnectionName: "crm", ToolName: "crm__gone", OffReason: "only a single read-only statement is allowed",
		EnrichAction: enrichment.Action{Source: "trino", Operation: "query", Parameters: map[string]any{
			"connection": "warehouse", "sql_template": "DELETE FROM stores", "store_id": "$.response.store_id",
		}},
	}
	h := routes(store, warehouse(&ran))
	_, out := send(t, h, http.MethodGet, rulesPath+"/r1", "")
	assert.Equal(t, true, out["tool_missing"])
	assert.NotEmpty(t, out["off_reason"])

	off := strings.Replace(ruleJSON("warehouse", "DELETE FROM stores"), `"enabled":true`, `"enabled":false`, 1)
	code, out := send(t, h, http.MethodPut, rulesPath+"/r1", off)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "Store", out["name"])
	assert.NotEmpty(t, out["off_reason"], "the reason stays while the query does")
	assert.Equal(t, "dana@example.com", out["updated_by"])

	code, _ = send(t, h, http.MethodPut, rulesPath+"/r1", ruleJSON("warehouse", "DELETE FROM stores"))
	assert.Equal(t, http.StatusBadRequest, code)
	code, out = send(t, h, http.MethodPut, rulesPath+"/r1", ruleJSON("warehouse", "SELECT name FROM stores WHERE id = :store_id"))
	require.Equal(t, http.StatusOK, code)
	assert.Nil(t, out["off_reason"])
}

func TestTryingARuleBeforeItIsSaved(t *testing.T) {
	var ran []string
	store := newStubStore()
	h := routes(store, warehouse(&ran))
	const sql = "SELECT name FROM stores WHERE id = :store_id"
	try := func(rule, response string) map[string]any {
		t.Helper()
		code, out := send(t, h, http.MethodPost, rulesPath+"/test", `{"rule":`+rule+`,"response":`+response+`}`)
		require.Equal(t, http.StatusOK, code, out)
		return out
	}

	out := try(ruleJSON("warehouse", sql), `{"store_id":"118","store":"old"}`)
	assert.Equal(t, []string{"SELECT name FROM stores WHERE id = '118'"}, ran)
	assert.Equal(t, true, out["applies"])
	assert.Equal(t, true, out["replaces"])
	assert.InDelta(t, 1, out["rows"], 0)
	assert.Equal(t, map[string]any{"store_id": "118"}, out["values"])
	assert.Equal(t, []any{map[string]any{"name": "Harbor Street"}}, out["added"])
	assert.Equal(t, map[string]any{"store_id": "118", "store": out["added"]}, out["response"])

	out = try(ruleJSON("warehouse", sql), `{"id":"e1"}`)
	assert.Equal(t, false, out["applies"])
	assert.Equal(t, []any{"$.store_id"}, out["missing"])
	assert.Equal(t, map[string]any{"id": "e1"}, out["response"])

	out = try(ruleJSON("other", sql), `{"store_id":"118"}`)
	assert.Contains(t, out["error"], "did not answer in time")
	assert.Equal(t, false, out["has_added"])
	warnings, ok := out["warnings"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, warnings)
	assert.Contains(t, warnings[0], `"Store"`)
	assert.Empty(t, store.items, "nothing is stored")
}

func TestLimitsOfARule(t *testing.T) {
	var ran []string
	store := newStubStore()
	h := routes(store, warehouse(&ran))
	paths := strings.TrimSuffix(strings.Repeat(`"$.a",`, 21), ",")
	for name, body := range map[string]string{
		"name":   strings.Replace(ruleJSON("warehouse", "SELECT 1"), `"Store"`, `"`+strings.Repeat("ä", 201)+`"`, 1),
		"query":  ruleJSON("warehouse", "SELECT '"+strings.Repeat("x", 20_000)+"'"),
		"fields": strings.Replace(ruleJSON("warehouse", "SELECT 1"), `"$.store_id"]`, paths+`]`, 1),
		"answer": strings.Replace(ruleJSON("warehouse", "SELECT 1"), `"path":"store"`, `"path":"the store"`, 1),
	} {
		code, _ := send(t, h, http.MethodPost, rulesPath, body)
		assert.Equal(t, http.StatusBadRequest, code, name)
	}
	code, _ := send(t, h, http.MethodPost, rulesPath, strings.Replace(ruleJSON("warehouse", "SELECT 1"), `"Store"`, `"`+strings.Repeat("ä", 200)+`"`, 1))
	assert.Equal(t, http.StatusCreated, code, "characters are counted, not bytes")
}
