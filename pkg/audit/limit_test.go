package audit

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLimitParameters_NilStaysNil(t *testing.T) {
	assert.Nil(t, LimitParameters(nil, ParameterLimits{}))
}

func TestLimitParameters_ShortValuesKeptWhole(t *testing.T) {
	in := map[string]any{"sql": "SELECT 1", "n": 3, "nested": map[string]any{"a": []any{"x", true}}}
	got := LimitParameters(in, ParameterLimits{})
	assert.Equal(t, in, got)
}

func TestLimitParameters_LongStringKeepsPrefixAndLength(t *testing.T) {
	body := strings.Repeat("a", 50) + strings.Repeat("b", 50)
	got := LimitParameters(map[string]any{"method": "POST", "body": body}, ParameterLimits{MaxValueChars: 50})
	assert.Equal(t, "POST", got["method"])
	assert.Equal(t, strings.Repeat("a", 50)+" [truncated: 100 chars]", got["body"])
}

func TestLimitParameters_CutsAtAnyDepth(t *testing.T) {
	long := strings.Repeat("z", 30)
	got := LimitParameters(map[string]any{
		"body": map[string]any{"items": []any{long, map[string]any{"img": long}}},
	}, ParameterLimits{MaxValueChars: 10})
	body, _ := got["body"].(map[string]any)
	items, _ := body["items"].([]any)
	require.Len(t, items, 2)
	inner, _ := items[1].(map[string]any)
	assert.Equal(t, strings.Repeat("z", 10)+" [truncated: 30 chars]", items[0])
	assert.Equal(t, strings.Repeat("z", 10)+" [truncated: 30 chars]", inner["img"])
}

func TestLimitParameters_CutsOnCharacterBoundary(t *testing.T) {
	got := LimitParameters(map[string]any{"s": strings.Repeat("é", 8)}, ParameterLimits{MaxValueChars: 3})
	assert.Equal(t, "ééé [truncated: 8 chars]", got["s"])
}

func TestLimitParameters_DoesNotChangeInput(t *testing.T) {
	in := map[string]any{"body": strings.Repeat("q", 40)}
	_ = LimitParameters(in, ParameterLimits{MaxValueChars: 5})
	assert.Equal(t, strings.Repeat("q", 40), in["body"])
}

func TestLimitParameters_RowCapReplacesLargestFirst(t *testing.T) {
	in := map[string]any{
		"method": "POST",
		"path":   "/v1/items",
		"body":   map[string]any{"rows": []any{strings.Repeat("r", 90), strings.Repeat("s", 90)}},
		"query":  map[string]any{"page": strings.Repeat("p", 60)},
	}
	got := LimitParameters(in, ParameterLimits{MaxValueChars: 100, MaxTotalChars: 160})
	b, err := json.Marshal(got)
	require.NoError(t, err)
	assert.LessOrEqual(t, len(b), 160)
	assert.Equal(t, "POST", got["method"])
	assert.Equal(t, "/v1/items", got["path"])
	assert.Regexp(t, `^\[truncated: \d+ chars\]$`, got["body"])
	assert.Equal(t, in["query"], got["query"], "the smaller argument stays once the row fits")
}

func TestLimitParameters_DefaultsApply(t *testing.T) {
	big := strings.Repeat("x", DefaultMaxParameterChars+1)
	got := LimitParameters(map[string]any{"body": big}, ParameterLimits{MaxValueChars: -1})
	cut, _ := got["body"].(string)
	assert.True(t, strings.HasSuffix(cut, " [truncated: 16385 chars]"))
	assert.Len(t, strings.TrimSuffix(cut, " [truncated: 16385 chars]"), DefaultMaxParameterChars)
}

// TestLimitParameters_RedactedBeforeCut pins the order the audit row is built
// in: the sanitizer sees the whole value, so a secret past the cut is never
// half kept and one before it is already the sentinel.
func TestLimitParameters_RedactedBeforeCut(t *testing.T) {
	secret := "sk_live_51HxQ" + strings.Repeat("9", 20)
	body := `{"api_key":"` + secret + `","data":"` + strings.Repeat("d", 5000) + `"}`
	got := LimitParameters(SanitizeParameters(map[string]any{"body": body}), ParameterLimits{MaxValueChars: 200})
	b, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(b), "sk_live_51HxQ")
	assert.Contains(t, string(b), redactedSentinel)
}

func TestLimitText(t *testing.T) {
	long := strings.Repeat("é", 5000)
	for name, tt := range map[string]struct {
		text  string
		chars int
		want  string
	}{
		"within the length":           {"trino", 5, "trino"},
		"over it":                     {long, 100, strings.Repeat("é", 76) + " [truncated: 5000 chars]"},
		"no room for the marker":      {long, 20, strings.Repeat("é", 20)},
		"a length that is the marker": {long, 24, strings.Repeat("é", 24)},
	} {
		t.Run(name, func(t *testing.T) {
			got := LimitText(tt.text, tt.chars)
			assert.Equal(t, tt.want, got)
			assert.LessOrEqual(t, utf8.RuneCountInString(got), tt.chars)
		})
	}
}
