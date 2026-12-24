// Package connkeys reads a connection's config against its kind's schema
// (#3248): the keys the kind does not read, the nearest key it does, and
// whether a value is one of a key's fixed choices, which a refusal may repeat.
package connkeys

import (
	"encoding/json"
	"maps"
	"slices"
	"sort"
	"strings"
	"unicode"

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

// Known is each key kind's config schema names, sorted; none for a kind with no
// schema.
func Known(kind string) []string {
	schema, _ := parseSchema(registry.ConnectionConfigSchema(kind))
	return slices.Sorted(maps.Keys(schema.Properties))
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

// SentValues is every value of a sent config that a refusal must not repeat
// (#3248): each string value, nested maps and lists included, except one
// shorter than minScrubbedValue, one of letters alone, and a word kind's
// schema lists for its key.
func SentValues(kind string, config map[string]any) []string {
	return collectValues(kind, "", config, nil)
}

// collectValues is every string value of v, nested maps and lists included, long
// enough to take out, not a word the kind's schema lists for its key, and not
// a plain word: a value of letters alone ("platform") cannot be told from the
// refusal's own words, which it would blank, and no validator repeats one.
func collectValues(kind, key string, v any, out []string) []string {
	switch x := v.(type) {
	case string:
		if len(x) >= minScrubbedValue && !plainWord(x) && !IsEnumValue(kind, key, x) {
			out = append(out, x)
		}
	case map[string]any:
		for k, item := range x {
			out = collectValues(kind, k, item, out)
		}
	case []any:
		for _, item := range x {
			out = collectValues(kind, key, item, out)
		}
	}
	return out
}

// plainWord is true for a value made of letters alone.
func plainWord(s string) bool {
	return strings.IndexFunc(s, func(r rune) bool { return !unicode.IsLetter(r) }) < 0
}

// minScrubbedValue is the shortest value a refusal has taken out of it: a
// shorter one (a "1", an "s3") would blank the words around it.
const minScrubbedValue = 4
