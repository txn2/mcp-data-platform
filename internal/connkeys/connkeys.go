// Package connkeys reads a connection's config against its kind's schema
// (#3248): the keys the kind does not read, the nearest key it does, and
// whether a value is one of a key's fixed choices, which a refusal may repeat.
package connkeys

import (
	"encoding/json"
	"slices"
	"sort"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// Unknown is each top-level key of cfg that kind's config schema does
// not name, sorted: a key the kind does not read, stored and ignored, which a
// save reports as a warning (#3248). A kind with no schema has none.
func Unknown(kind string, cfg map[string]any) []string {
	raw := registry.ConnectionConfigSchema(kind)
	if raw == nil {
		return []string{}
	}
	schema, ok := parseSchema(raw)
	if !ok {
		return []string{}
	}
	unknown := []string{}
	for key := range cfg {
		if _, ok := schema.Properties[key]; !ok {
			unknown = append(unknown, key)
		}
	}
	sort.Strings(unknown)
	return unknown
}

// configSchema is what Unknown and IsEnumValue read of a schema.
type configSchema struct {
	Properties map[string]struct {
		Enum []any `json:"enum"`
	} `json:"properties"`
}

func parseSchema(raw json.RawMessage) (configSchema, bool) {
	var schema configSchema
	if raw == nil {
		return schema, false
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		return schema, false
	}
	return schema, true
}

// IsEnumValue reports whether value is one of the values kind's schema lists
// for key: a word of the schema's own, never a value the caller made up, so a
// refusal may repeat it (#3248).
func IsEnumValue(kind, key string, value any) bool {
	raw := registry.ConnectionConfigSchema(kind)
	if raw == nil {
		return false
	}
	schema, ok := parseSchema(raw)
	if !ok {
		return false
	}
	return slices.Contains(schema.Properties[key].Enum, value)
}

// Nearest is the key of kind's schema an unknown key was most likely
// meant as: the same letters apart from case, "_" and "-", or at most two
// edits away; empty when none is that close (#3248).
func Nearest(kind, key string) string {
	schema, ok := parseSchema(registry.ConnectionConfigSchema(kind))
	if !ok {
		return ""
	}
	best, bestDist := "", maxSuggestDistance+1
	for name := range schema.Properties {
		d := editDistance(squash(key), squash(name))
		if d < bestDist || d == bestDist && name < best {
			best, bestDist = name, d
		}
	}
	return best
}

// maxSuggestDistance is the most edits Nearest reads as a misspelling.
const maxSuggestDistance = 2

func squash(s string) string {
	return strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(s))
}

// editDistance is the Levenshtein distance between a and b.
func editDistance(a, b string) int {
	prev := make([]int, 0, len(b))
	for j := 0; j <= len(b); j++ {
		prev = append(prev, j)
	}
	for i := 1; i <= len(a); i++ {
		cur := append(make([]int, 0, len(b)), i)
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur = append(cur, min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost))
		}
		prev = cur
	}
	return prev[len(b)]
}
