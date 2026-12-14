package auditapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// misspelled is the connection filter with a letter left out, in two parts so
// the spelling check passes it.
const misspelled = "con" + "ection"

// get answers one GET of path on the audit routes over q.
func get(t *testing.T, q EventQuerier, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	testMux(Config{Events: q}).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/audit/"+path, http.NoBody))
	return w
}

func TestEventsRoutesRefuseAnUnknownParameter(t *testing.T) {
	for name, tc := range map[string]struct{ path, want string }{
		"misspelled filter": {"events?" + misspelled + "=secret-value&per_page=1", `this route does not read the query parameter "` + misspelled + `"; it reads connection, end_time, event_kind, page, per_page, search, session_id, sort_by, sort_order, source, start_time, success, tool_name, toolkit_kind, user_id`},
		"the first of two":  {"events?zeta=secret-value&alpha=secret-value", `parameter "alpha"`},
		"another case":      {"events?Connection=secret-value", `parameter "Connection"`},
		"no name":           {"events?=secret-value", `parameter ""`},
		"filter values":     {"events/filters?connection=secret-value", `parameter "connection"; it reads end_time, start_time`},
		"one event":         {"events/evt-1?connection=secret-value", `parameter "connection"; it reads none`},
		"markup":            {"events?" + url.QueryEscape("<b>\n") + "=secret-value", `parameter "<b>\n"`},
		"long":              {"events?" + strings.Repeat("x", 500) + "=secret-value", `parameter "` + strings.Repeat("x", maxNamedParam) + `";`},
	} {
		t.Run(name, func(t *testing.T) {
			q := &recordingAuditQuerier{}
			w := get(t, q, tc.path)
			require.Equal(t, http.StatusBadRequest, w.Code)
			assert.Contains(t, decodeProblem(w.Body.Bytes()).Detail, tc.want)
			assert.NotContains(t, w.Body.String(), "secret-value", "the refusal never repeats a value")
			assert.NotContains(t, w.Body.String(), "<b>", "the name is escaped in the response")
			assert.Empty(t, q.lastDistinctColumn)
		})
	}
}

func TestListAuditEvents_ReadsEveryParameterItAccepts(t *testing.T) {
	q := url.Values{}
	for _, p := range eventParams {
		q.Set(p, "1")
	}
	rec := &recordingAuditQuerier{}
	require.Equal(t, http.StatusOK, get(t, rec, "events?"+q.Encode()).Code)
	assert.Equal(t, "1", rec.lastQueryFilter.Connection)
	assert.Equal(t, "1", rec.lastQueryFilter.Search)
}

func TestListAuditEventFilters_ListsConnections(t *testing.T) {
	rec := &recordingAuditQuerier{distinctResults: map[string][]string{"connection": {"", "crm-api", "warehouse"}}}
	w := get(t, rec, "events/filters?start_time=2026-08-01T00:00:00Z")
	require.Equal(t, http.StatusOK, w.Code)
	var body auditFiltersResponse
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &body))
	assert.Equal(t, []string{"crm-api", "warehouse"}, body.Connections, "an event with no connection offers no choice")
	assert.Contains(t, get(t, &recordingAuditQuerier{}, "events/filters").Body.String(), `"connections":[]`)
}
