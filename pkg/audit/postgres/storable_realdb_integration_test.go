//go:build integration

package postgres

// What audit_logs refuses in a value: a text over a column's length, an index
// entry over its size, a character, a number (#3721). No such value may cost
// the record of the call.

import (
	"crypto/rand"
	"encoding/hex"
	"math"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// longText is chars characters PostgreSQL cannot compress to fit an index
// entry.
func longText(t *testing.T, chars int) string {
	t.Helper()
	raw := make([]byte, chars/2)
	_, err := rand.Read(raw)
	require.NoError(t, err)
	return hex.EncodeToString(raw)
}

// TestColumnChars_RealDB_NamesEveryLimitedColumn: the lengths the store cuts to
// are the table's own, for every column that has one. id is the platform's.
func TestColumnChars_RealDB_NamesEveryLimitedColumn(t *testing.T) {
	db := testdb.New(t)
	rows, err := db.QueryContext(t.Context(), `SELECT column_name, character_maximum_length FROM information_schema.columns
		WHERE table_name = 'audit_logs' AND character_maximum_length IS NOT NULL AND column_name <> 'id'`)
	require.NoError(t, err)
	defer func() { _ = rows.Close() }()
	limited := 0
	for rows.Next() {
		var column string
		var chars int
		require.NoError(t, rows.Scan(&column, &chars))
		assert.Equal(t, chars, columnChars[column], column)
		limited++
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, 14, limited)
}

// TestAuditStore_RealDB_ALongTextInAnyColumnIsRecorded writes one event per
// column that is cut, each with a text far over its length, and reads the
// column back as the text's beginning.
func TestAuditStore_RealDB_ALongTextInAnyColumnIsRecorded(t *testing.T) {
	db := testdb.New(t)
	store := New(db, Config{})
	// The indexes a running platform builds beside the migrations' own.
	require.NoError(t, store.EnsureConnectionIndex(t.Context()))
	long := longText(t, 5000)
	for column, set := range map[string]func(e *audit.Event){
		"request_id":            func(e *audit.Event) { e.RequestID = long },
		"user_id":               func(e *audit.Event) { e.UserID = long },
		"user_email":            func(e *audit.Event) { e.UserEmail = long },
		"persona":               func(e *audit.Event) { e.Persona = long },
		"tool_name":             func(e *audit.Event) { e.ToolName = long },
		"toolkit_kind":          func(e *audit.Event) { e.ToolkitKind = long },
		"toolkit_name":          func(e *audit.Event) { e.ToolkitName = long },
		"connection":            func(e *audit.Event) { e.Connection = long },
		"error_category":        func(e *audit.Event) { e.ErrorCategory = long },
		"transport":             func(e *audit.Event) { e.Transport = long },
		"source":                func(e *audit.Event) { e.Source = long },
		"enrichment_mode":       func(e *audit.Event) { e.EnrichmentMode = long },
		"enrichment_match_kind": func(e *audit.Event) { e.EnrichmentMatchKind = long },
		"event_kind":            func(e *audit.Event) { e.EventKind = audit.EventType(long) },
		"session_id":            func(e *audit.Event) { e.SessionID = long },
		"api_key":               func(e *audit.Event) { e.KeyName = long },
		"feedback_prompt":       func(e *audit.Event) { e.FeedbackPrompt = long },
	} {
		t.Run(column, func(t *testing.T) {
			e := audit.NewEvent("trino_query").WithParameters(map[string]any{"connection": long})
			set(e)
			require.NoError(t, store.Log(t.Context(), *e))
			var kept, argument string
			require.NoError(t, db.QueryRowContext(t.Context(),
				`SELECT `+column+`, parameters->>'connection' FROM audit_logs WHERE id = $1`, e.ID).Scan(&kept, &argument))
			assert.LessOrEqual(t, utf8.RuneCountInString(kept), columnChars[column])
			begins, marker, marked := strings.Cut(kept, " [truncated: ")
			assert.True(t, strings.HasPrefix(long, begins) && begins != "", kept)
			if columnChars[column] > 30 {
				assert.True(t, marked, "nothing says it was cut: %s", kept)
				assert.Equal(t, "5000 chars]", marker)
			}
			assert.Equal(t, long, argument)
		})
	}
}

// TestAuditStore_RealDB_WhatAColumnRefusesIsRecorded: the other things a value
// may hold that PostgreSQL does not take.
func TestAuditStore_RealDB_WhatAColumnRefusesIsRecorded(t *testing.T) {
	db := testdb.New(t)
	store := New(db, Config{})
	// As deep as Go's JSON decoder reads a call's arguments.
	list, object := any("end"), any("end")
	for range 9_990 {
		list, object = []any{list}, map[string]any{"a": object}
	}
	for name, tt := range map[string]struct {
		set  func(e *audit.Event)
		kept func(e audit.Event) any
		want any
	}{
		"a NUL in a list": {
			func(e *audit.Event) { e.Personas = []string{"a\x00b"} },
			func(e audit.Event) any { return e.Personas },
			[]string{"a\uFFFDb"},
		},
		"a NUL in a secret's name": {
			func(e *audit.Event) { e.Secrets = []string{"c\x00"} },
			func(e audit.Event) any { return e.Secrets },
			[]string{"c\uFFFD"},
		},
		"a NUL in a handler": {
			func(e *audit.Event) { e.Handlers = []audit.HandlerRun{{Script: "a\x00b"}} },
			func(e audit.Event) any { return e.Handlers[0].Script },
			"a\uFFFDb",
		},
		"broken text in a list": {
			func(e *audit.Event) { e.CallSite = []string{"\xff"} },
			func(e audit.Event) any { return e.CallSite },
			[]string{"\uFFFD"},
		},
		"a number over the column": {
			func(e *audit.Event) { e.ResponseChars = math.MaxInt64 },
			func(e audit.Event) any { return e.ResponseChars },
			math.MaxInt32,
		},
		"a number under the column": {
			func(e *audit.Event) { e.DurationMS = math.MinInt64 },
			func(e audit.Event) any { return e.DurationMS },
			int64(math.MinInt32),
		},
		"a list nested deep": {
			func(e *audit.Event) { e.Parameters = map[string]any{"body": list} },
			func(e audit.Event) any { return len(e.Parameters) },
			1,
		},
		"an object nested deep": {
			func(e *audit.Event) { e.Parameters = map[string]any{"body": object} },
			func(e audit.Event) any { return len(e.Parameters) },
			1,
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := audit.NewEvent("trino_query")
			tt.set(e)
			require.NoError(t, store.Log(t.Context(), *e))
			got, err := store.Query(t.Context(), audit.QueryFilter{ID: e.ID})
			require.NoError(t, err)
			require.Len(t, got, 1)
			assert.Equal(t, tt.want, tt.kept(got[0]))
		})
	}
}
