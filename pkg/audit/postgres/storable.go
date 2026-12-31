package postgres

import (
	"math"

	"github.com/txn2/mcp-data-platform/internal/storable"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// columnChars is the most characters each text column of audit_logs is given:
// its length, and for session_id, api_key and feedback_prompt, which have none,
// one that fits the index each is in (an entry holds 2,704 bytes). id, whose
// length is the platform's own, is not cut: two events cut alike would be one.
var columnChars = map[string]int{
	colRequestID:       255,
	colUserID:          255,
	colUserEmail:       255,
	colPersona:         100,
	colToolName:        255,
	colToolkitKind:     100,
	colToolkitName:     100,
	colConnection:      100,
	colErrorCategory:   64,
	colTransport:       30,
	colSource:          30,
	colEnrichmentMode:  20,
	colEnrichmentMatch: 20,
	colEventKind:       64,
	colSessionID:       255,
	colAPIKey:          255,
	colFeedback:        255,
}

// recordable makes values, in the order of insertedColumns, ones the table takes
// (#3721): the text PostgreSQL refuses is replaced, a text over its column's
// length is cut to its beginning and a marker, and a number is held to the
// range of an INTEGER, which every number column is. The call is then recorded
// whatever its caller, a proxied server or a toolkit filled in.
func recordable(values []any) []any {
	storable.Args(values)
	for i, value := range values {
		switch v := value.(type) {
		case string:
			if chars, cut := columnChars[insertedColumns[i]]; cut {
				values[i] = audit.LimitText(v, chars)
			}
		case int:
			values[i] = asInteger(int64(v))
		case int64:
			values[i] = asInteger(v)
		}
	}
	return values
}

func asInteger(n int64) int64 { return min(max(n, math.MinInt32), math.MaxInt32) }
