package audit

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSanitizeParameters_LogEntries: an audit row names the log, the item and
// the fields of an entry and keeps no value or note, in every form the
// arguments take and through the platform's own routes (#3712, #3714).
func TestSanitizeParameters_LogEntries(t *testing.T) {
	const planted = "kestrel"
	type m = map[string]any
	values := m{"client": planted, "cost": m{"amount": planted, "currency": planted}}
	names := m{"client": redactedSentinel, "cost": m{"amount": redactedSentinel, "currency": redactedSentinel}}
	text, err := json.Marshal(values)
	require.NoError(t, err)
	entry := m{"ref": "WEB-42", "values": values, "note": planted}
	kept := m{"ref": "WEB-42", "values": names, "note": redactedSentinel}
	list, err := json.Marshal([]any{entry})
	require.NoError(t, err)
	body, err := json.Marshal(m{"entries": []any{entry}, "again": true})
	require.NoError(t, err)
	for what, tc := range map[string]struct{ in, want m }{
		"an object":                {m{"command": "log_add", "log": "time", "values": values, "note": planted}, m{"command": "log_add", "log": "time", "values": names, "note": redactedSentinel}},
		"a string of JSON":         {m{"command": "log_update", "entry": "ent_1", "values": string(text)}, m{"command": "log_update", "entry": "ent_1", "values": names}},
		"text that is no JSON":     {m{"command": "log_add", "values": "client is kestrel"}, m{"command": "log_add", "values": redactedSentinel}},
		"a value as a name":        {m{"command": "log_add", "values": m{"Kestrel Inc kestrel": 1}}, m{"command": "log_add", "values": m{redactedSentinel: redactedSentinel}}},
		"a note cleared":           {m{"command": "log_update", "note": ""}, m{"command": "log_update", "note": ""}},
		"several":                  {m{"command": "log_add", "entries": []any{entry, planted}}, m{"command": "log_add", "entries": []any{kept, redactedSentinel}}},
		"several as a string":      {m{"command": "log_add", "entries": string(list)}, m{"command": "log_add", "entries": []any{kept}}},
		"several that are no list": {m{"command": "log_add", "entries": `[{"note": kestrel`}, m{"command": "log_add", "entries": redactedSentinel}},
		"one sent bare":            {m{"command": "log_add", "entries": entry}, m{"command": "log_add", "entries": redactedSentinel}},
		"no command there is":      {m{"command": "add_log", "log": "time", "values": values}, m{"command": "add_log", "log": "time", "values": names}},
		"a figure of a report":     {m{"command": "report", "log": "time", "rows": "field:client", "row": planted, "column": ""}, m{"command": "report", "log": "time", "rows": "field:client", "row": redactedSentinel, "column": ""}},
		"through the API, an object": {
			m{"operation_id": "POST /portal/log-entries", "body": m{"entries": []any{entry}}},
			m{"operation_id": "POST /portal/log-entries", "body": m{"entries": []any{kept}}},
		},
		"through the API, text": {
			m{"path": "/api/v1/portal/log-entries", "method": "POST", "body": string(body)},
			m{"path": "/api/v1/portal/log-entries", "method": "POST", "body": m{"entries": []any{kept}, "again": true}},
		},
		"through the API, broken text": {
			m{"path": "/api/v1/portal/log-entries/ent_1", "body": `{"note": kestrel`},
			m{"path": "/api/v1/portal/log-entries/ent_1", "body": redactedSentinel},
		},
		"through the API, a query": {
			m{"path": "/api/v1/portal/log-report/entries?log=time&row=kestrel", "query_params": m{"log": "time", "row": planted}},
			m{"path": "/api/v1/portal/log-report/entries", "query_params": m{"log": "time", "row": redactedSentinel}},
		},
		"what the portal records": {
			m{"action": "log_add", "entry_ids": []any{"ent_1"}, "logs": []any{"time"}, "fields_set": []any{"client", "cost"}},
			m{"action": "log_add", "entry_ids": []any{"ent_1"}, "logs": []any{"time"}, "fields_set": []any{"client", "cost"}},
		},
		"another tool's": {m{"command": "create", "note": "plain", "values": m{"a": "b"}}, m{"command": "create", "note": "plain", "values": m{"a": "b"}}},
	} {
		t.Run(what, func(t *testing.T) {
			got := SanitizeParameters(tc.in)
			assert.Equal(t, tc.want, got)
			stored, err := json.Marshal(got)
			require.NoError(t, err)
			assert.NotContains(t, string(stored), planted)
		})
	}
	assert.Equal(t, planted, entry["note"], "the call itself is left as it was sent")
}
