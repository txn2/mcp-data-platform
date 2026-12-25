package enrichapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

type auditLog struct{ events []middleware.AuditEvent }

func (l *auditLog) Log(_ context.Context, e middleware.AuditEvent) error {
	l.events = append(l.events, e)
	return nil
}

// TestATryIsRecorded (#3466): with who made it and what was looked up, without
// the sample.
func TestATryIsRecorded(t *testing.T) {
	store := newStubStore()
	store.items["rule-1"] = enrichment.Rule{
		ID: "rule-1", ConnectionName: "crm", ToolName: "crm__get",
		EnrichAction: enrichment.Action{Source: enrichment.SourceTrino, Operation: "query"},
	}
	log, mux := &auditLog{}, http.NewServeMux()
	Register(mux, Config{
		Rules: store, Sources: fakeSources(), Trail: adminchange.Trail{Audit: log},
		Decode: func(w http.ResponseWriter, r *http.Request, dst any) error {
			return httpjson.DecodeBody(w, r, dst, 1<<20)
		},
		Author: func(context.Context) string { return "dana@example.com" },
	})
	const sample = `"response":{"name":"a private answer"}`
	for path, body := range map[string]string{
		"rule-1/dry-run": `{` + sample + `}`,
		"test":           `{"rule":{"tool_name":"crm__get","enrich_action":{"source":"trino","operation":"query","parameters":{"sql_template":"SELECT 1"}},"merge_strategy":{"kind":"path","path":"extra"}},` + sample + `}`,
	} {
		log.events = nil
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/admin/gateway/connections/crm/enrichment-rules/"+path, strings.NewReader(body)))
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.Len(t, log.events, 1, path)
		assert.Equal(t, "enrichment_rule_try", log.events[0].ToolName)
		assert.Equal(t, "dana@example.com", log.events[0].UserEmail)
		assert.Equal(t, "crm", log.events[0].Parameters["connection"])
		assert.NotContains(t, fmt.Sprintf("%+v", log.events[0]), "a private answer")
	}
}
