//go:build integration

package callrecord_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	auditpostgres "github.com/txn2/mcp-data-platform/pkg/audit/postgres"
)

// TestABackgroundExportShowsHowItEnded_RealDB: the call is recorded when it is
// handed over and again when its work ends, and the call history has one record,
// of the ending (#3614).
func TestABackgroundExportShowsHowItEnded_RealDB(t *testing.T) {
	db := testdb.New(t)
	calls := callrecord.NewPostgresStore(db, callrecord.Config{RetentionDays: 90})
	logger := callrecord.NewRecorder(auditpostgres.New(db, auditpostgres.Config{RetentionDays: 30}), calls, nil, calls.Exclusion())
	at := time.Now().UTC()
	event := func(id string, ok bool, message string, ms int64) audit.Event {
		return audit.Event{
			ID: id, Timestamp: at, ToolName: "api_export", ToolkitKind: "api", Connection: "crm",
			UserID: "ann", SessionID: "dps_bg", Success: ok, ErrorMessage: message, DurationMS: ms, ResponseChars: int(ms),
			Parameters: map[string]any{"method": "GET", "path": "/v1/pages"}, WorkEnded: ms != 20,
		}
	}
	for _, e := range []audit.Event{
		event("late", true, "", 20), event("late", false, "page 3 answered 503", 90_000),
		event("early", false, "page 3 answered 503", 90_000), event("early", true, "", 20),
		event("fine", true, "", 20), event("fine", true, "", 90_000),
		// Work that ended before its hand-over was written took no longer.
		event("at once", false, "answered 500", 5), event("at once", true, "", 20),
		event("just after", true, "", 20), event("just after", false, "answered 500", 5),
	} {
		require.NoError(t, logger.Log(t.Context(), e))
	}
	for id, want := range map[string]struct {
		ok      bool
		message string
		ms      int64
	}{
		"late": {false, "page 3 answered 503", 90_000}, "early": {false, "page 3 answered 503", 90_000}, "fine": {true, "", 90_000},
		"at once": {false, "answered 500", 5}, "just after": {false, "answered 500", 5},
	} {
		var (
			ok       bool
			message  string
			ms, size int64
		)
		require.NoError(t, db.QueryRowContext(t.Context(),
			`SELECT success, error_message, duration_ms, response_chars FROM call_records WHERE event_id = $1`, id).Scan(&ok, &message, &ms, &size))
		assert.Equal(t, want.ok, ok, id)
		assert.Equal(t, want.message, message, id)
		assert.Equal(t, want.ms, ms, id)
		assert.Equal(t, want.ms, size, id)
	}
}
