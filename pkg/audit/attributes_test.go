package audit

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSanitizeParameters_AttributeValues: an audit row names the attributes a
// call sets or filters by and keeps none of their values, in every form the
// argument takes and through the platform's own routes.
func TestSanitizeParameters_AttributeValues(t *testing.T) {
	const planted = "kestrel"
	names := map[string]any{"client-project": map[string]any{"rate": redactedSentinel, "phone-numbers": redactedSentinel}}
	set := map[string]any{"client-project": map[string]any{
		"rate": "kestrel", "phone-numbers": []any{map[string]any{"value": "kestrel", "label": "kestrel"}},
	}}
	text, err := json.Marshal(set)
	require.NoError(t, err)
	for what, tc := range map[string]struct{ in, want map[string]any }{
		"an object":         {map[string]any{"command": "update", "attributes": set}, map[string]any{"command": "update", "attributes": names}},
		"a string of JSON":  {map[string]any{"attributes": string(text)}, map[string]any{"attributes": names}},
		"a filter's value":  {map[string]any{"attributes": map[string]any{"client-project.rate": "kestrel"}}, map[string]any{"attributes": map[string]any{"client-project.rate": redactedSentinel}}},
		"a filter's test":   {map[string]any{"attributes": map[string]any{"client-project.rate": map[string]any{"op": "is", "value": "kestrel"}}}, map[string]any{"attributes": map[string]any{"client-project.rate": map[string]any{"op": redactedSentinel, "value": redactedSentinel}}}},
		"a value as a name": {map[string]any{"attributes": map[string]any{"Kestrel Inc": map[string]any{"Kestrel": 1}}}, map[string]any{"attributes": map[string]any{redactedSentinel: map[string]any{redactedSentinel: redactedSentinel}}}},
		"not JSON":          {map[string]any{"attributes": "rate is kestrel"}, map[string]any{"attributes": redactedSentinel}},
		"a list":            {map[string]any{"attributes": []any{"kestrel"}}, map[string]any{"attributes": redactedSentinel}},
		"through the API, an object": {
			map[string]any{"path": "/api/v1/portal/item-attributes", "body": map[string]any{"attributes": set, "add_group": "client-project"}},
			map[string]any{"path": "/api/v1/portal/item-attributes", "body": map[string]any{"attributes": names, "add_group": "client-project"}},
		},
		"through the API, text": {
			map[string]any{"path": "/api/v1/portal/attribute-value-id", "body": `{"attribute": "client-project.rate", "value": "kestrel"}`},
			map[string]any{"path": "/api/v1/portal/attribute-value-id", "body": map[string]any{"attribute": "client-project.rate", "value": redactedSentinel}},
		},
		"through the API, a query": {
			map[string]any{"path": "/api/v1/portal/attribute-work?attr=client-project.rate:is:kestrel", "query_params": map[string]any{"attr": "client-project.rate:is:kestrel"}},
			map[string]any{"path": "/api/v1/portal/attribute-work", "query_params": map[string]any{"attr": redactedSentinel}},
		},
		"another route's text": {
			map[string]any{"operation_id": "GET /portal/projects", "body": "plain", "n": 1},
			map[string]any{"operation_id": "GET /portal/projects", "body": "plain", "n": 1},
		},
	} {
		t.Run(what, func(t *testing.T) {
			got := SanitizeParameters(tc.in)
			assert.Equal(t, tc.want, got)
			kept, err := json.Marshal(got)
			require.NoError(t, err)
			assert.NotContains(t, string(kept), planted)
		})
	}
}
