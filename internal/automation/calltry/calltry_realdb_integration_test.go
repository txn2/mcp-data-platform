//go:build integration

package calltry

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const refunds = `def decide(call):
    amount = call["body"]["amount"]
    if amount > 500:
        return platform.require_approval(["finance"], "This refund is over $500.")
    if amount < 0:
        return platform.deny("A refund is a positive amount.")
    return platform.allow()
`

// A policy is tried on the newest past calls it fits, a transform on a pasted
// answer, and neither leaves anything behind but the record of who asked.
func TestTry_RealDB(t *testing.T) {
	db := testdb.New(t)
	store := scriptstore.New(db)
	sc := &script.Script{Name: "check-refunds", OwnerEmail: "sam@example.com", Status: script.StatusActive, Enabled: true, Source: refunds, Tags: []string{}}
	require.NoError(t, store.Create(t.Context(), sc, script.Author{Email: "sam@example.com"}))
	called := func(amount, connection string, ago time.Duration, kept bool) {
		_, err := db.ExecContext(t.Context(), `INSERT INTO audit_logs (id, timestamp, created_date, tool_name, toolkit_kind, connection, user_email, persona, parameters, success, event_kind, arguments_not_kept)
			VALUES ($1, $2::timestamptz, $2::timestamptz::date, 'shop_refund', 'mcp', $3::text, 'dana@example.com', 'analyst', $4, true, CASE WHEN $3::text = 'billing' THEN 'apigateway_invoke' ELSE 'mcp_tool_call' END, $5)`,
			strings.ReplaceAll(uuid.NewString(), "-", ""), time.Now().UTC().Add(-ago), connection, `{"body": {"amount": `+amount+`, "currency": "USD"}}`, !kept)
		require.NoError(t, err)
	}
	called("80", "billing", time.Hour, true)
	called("1250", "billing-eu", 2*time.Hour, true)
	called("-3", "billing", 3*time.Hour, true)
	called(`"many"`, "billing", 4*time.Hour, true)
	called("70", "billing", 5*time.Hour, false)
	called("90", "crm", time.Minute, true)
	called("95", "billing", 8*24*time.Hour, true)

	e := &callrun.Evaluator{Scripts: store, Classifier: &toolwrite.Classifier{}}
	e.SetServer(mcp.NewServer(&mcp.Implementation{Name: "test", Version: "1"}, nil))
	approved, recorded := 0, []map[string]any{}
	mux := http.NewServeMux()
	Mount(mux, "/api/v1/admin", func(h http.Handler) http.Handler { return h }, Deps{
		DB: db, Evaluator: e, Scripts: store,
		Approved:    func(context.Context, string) (int, bool) { return approved, approved > 0 },
		Connections: func(context.Context) []string { return []string{"billing", "billing-eu", "crm"} },
		Admin:       func(*http.Request) (string, []string) { return "alex@example.com", []string{"admin"} },
		Record: func(_ context.Context, by, _ string, params map[string]any, _ error) {
			assert.Equal(t, "alex@example.com", by)
			recorded = append(recorded, params)
		},
	})
	send := func(id string, in Asked) (*httptest.ResponseRecorder, Tried) {
		body, err := json.Marshal(in)
		require.NoError(t, err)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/admin/scripts/"+id+"/call-try", strings.NewReader(string(body))))
		var out Tried
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w, out
	}
	ask := Asked{Kind: callhandler.KindPolicy, Connection: "billing*", Conditions: []callhandler.Condition{{In: "body", Name: "currency", Equals: "USD"}}}

	_, got := send(sc.ID, ask)
	assert.Equal(t, noneApproved, got.Problem)

	ask.Approve = true
	w, got := send(sc.ID, ask)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.Equal(t, 1, got.Version)
	require.Len(t, got.Calls, 4, "neither another connection's nor one older than a week")
	assert.Equal(t, 1, got.NotKept)
	assert.Equal(t, "sent", got.Calls[0].Does)
	assert.Equal(t, "waits", got.Calls[1].Does)
	assert.Equal(t, "This refund is over $500.", got.Calls[1].Says)
	assert.Equal(t, []string{"finance"}, got.Calls[1].Approvers)
	assert.Equal(t, "refused", got.Calls[2].Does)
	assert.Equal(t, "A refund is a positive amount.", got.Calls[2].Says)
	require.NotNil(t, got.Calls[3].Error, "the code stopped")
	assert.Equal(t, 3, got.Calls[3].Error.Line)
	assert.Equal(t, "waits", got.Calls[3].Does)
	assert.Len(t, recorded, 2)
	assert.NotContains(t, w.Body.String(), "Traceback")

	ask.Kind, ask.Answer = callhandler.KindTransform, map[string]any{"phone": "1"}
	_, got = send(sc.ID, ask)
	assert.Equal(t, noFunction, got.Problem)
	sc.Source = "def transform(call, result):\n    result[\"by\"] = call[\"connection\"]\n    return result\n"
	require.NoError(t, store.UpdateWithVersion(t.Context(), sc, script.Author{Email: "sam@example.com"}))
	_, got = send(sc.ID, ask)
	assert.Equal(t, map[string]any{"phone": "1", "by": "billing"}, got.Answer)
	approved = 1
	ask.Approve = false
	_, got = send(sc.ID, ask)
	assert.Equal(t, noFunction, got.Problem, "the approved version is the older one")

	_, err := db.ExecContext(t.Context(), `UPDATE audit_logs SET success = false, error_category = 'upstream_5xx' WHERE connection = 'billing-eu'`)
	require.NoError(t, err)
	watch := Asked{Kind: callhandler.KindWatch, Connection: "billing*", Approve: true}
	_, got = send(sc.ID, watch)
	require.Len(t, got.Calls, 4)
	assert.Equal(t, "starts", got.Calls[0].Does)
	assert.Equal(t, "nothing", got.Calls[1].Does, "the call did not work")

	w, _ = send(uuid.NewString(), ask)
	assert.Equal(t, http.StatusNotFound, w.Code)
	for _, bad := range []Asked{{Kind: "other", Connection: "x"}, {Kind: callhandler.KindTransform, Connection: "x"}, {Kind: callhandler.KindPolicy}} {
		w, _ = send(sc.ID, bad)
		assert.Equal(t, http.StatusBadRequest, w.Code)
	}
	var left int
	require.NoError(t, db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM call_handler_failures`).Scan(&left))
	assert.Zero(t, left)
}
