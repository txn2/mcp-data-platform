package webhookapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type auditTrail struct{ events []middleware.AuditEvent }

func (l *auditTrail) Log(_ context.Context, e middleware.AuditEvent) error {
	l.events = append(l.events, e)
	return nil
}

// versioned refuses a change that was based on another version.
type versioned struct{ *fakeService }

func (v versioned) Update(ctx context.Context, name string, u whadmin.Update) (whsource.Source, error) {
	if err := basedon.Check(ctx, "2", "lee@example.com", stored.UpdatedAt); err != nil {
		return whsource.Source{}, err
	}
	return v.fakeService.Update(ctx, name, u)
}

// TestAChangeOfASourceIsRecordedAndRefusedWhenOutOfDate (#3491).
func TestAChangeOfASourceIsRecordedAndRefusedWhenOutOfDate(t *testing.T) {
	log, mux := &auditTrail{}, http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Service: versioned{&fakeService{sources: map[string]whsource.Source{"esp": stored}}}, Audit: log,
		Author: func(*http.Request) string { return "admin@example.com" },
	})
	call := func(method, path, match, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
		if match != "" {
			r.Header.Set("If-Match", match)
		}
		rec := httptest.NewRecorder()
		basedon.Guard("/api/v1/", mux).ServeHTTP(rec, r)
		return rec
	}
	const body = `{"enabled":true,"auth":{"mode":"hmac","secret":"typed-secret","signature_header":"X-Sig"}}`
	rec := call(http.MethodPut, base+"/esp", `"1"`, body)
	require.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "lee@example.com")
	rec = call(http.MethodPut, base+"/esp", `"2"`, body)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"version":`)
	require.Less(t, call(http.MethodPost, base, "", `{"name":"b","connection":"c",`+body[1:]).Code, 300)
	require.Less(t, call(http.MethodDelete, base+"/esp", "", "").Code, 300)

	require.Len(t, log.events, 4)
	assert.False(t, log.events[0].Success)
	for i, tool := range []string{updateTool, updateTool, createTool, deleteTool} {
		assert.Equal(t, tool, log.events[i].ToolName)
		assert.Equal(t, "admin@example.com", log.events[i].UserEmail)
	}
	assert.NotContains(t, fmt.Sprintf("%+v", log.events), "typed-secret")
}
