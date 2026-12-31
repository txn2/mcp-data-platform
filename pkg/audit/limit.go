package audit

import (
	"encoding/json"
	"fmt"
	"maps"
	"sort"
	"unicode/utf8"
)

// Default bounds on what audit_logs.parameters keeps of a call's arguments
// (#2970). A string argument longer than DefaultMaxParameterChars is kept as
// its prefix, and the serialized arguments of one row are held under
// DefaultMaxParametersChars. A statement or a path is far shorter than either;
// a request body carrying an image, a browser script or a batch is not.
const (
	DefaultMaxParameterChars  = 16384
	DefaultMaxParametersChars = 65536
)

// ParameterLimits bounds what an audit row keeps of a call's arguments. A
// field at zero or below takes its default.
type ParameterLimits struct {
	// MaxValueChars is the most characters one string argument keeps, at any
	// depth; a longer one keeps its prefix and a marker naming its length.
	// Zero takes DefaultMaxParameterChars.
	MaxValueChars int `yaml:"max_parameter_chars"`
	// MaxTotalChars is the most characters the serialized arguments of one
	// row take, after each string is cut; past it the largest arguments are
	// replaced by a marker naming their size. Zero takes the default.
	MaxTotalChars int `yaml:"max_parameters_chars"`
}

// withDefaults returns the limits with every unset field at its default.
func (l ParameterLimits) withDefaults() ParameterLimits {
	if l.MaxValueChars <= 0 {
		l.MaxValueChars = DefaultMaxParameterChars
	}
	if l.MaxTotalChars <= 0 {
		l.MaxTotalChars = DefaultMaxParametersChars
	}
	return l
}

// truncatedMarker ends a value the audit row keeps only part of, naming the
// characters the whole value held, so a reader never takes a cut argument for
// the whole one.
func truncatedMarker(chars int) string {
	return fmt.Sprintf(" [truncated: %d chars]", chars)
}

// LimitParameters returns a copy of already sanitized arguments that fits the
// limits (#2970). Redaction runs first, on the whole of every value
// (SanitizeParameters), so nothing redacted can survive in a kept prefix. Each
// string longer than MaxValueChars keeps its first MaxValueChars characters
// followed by a marker naming its length; a value stays a string, so the
// readers of stored rows (provenance, the audit views) read it as before. When
// the serialized result is still over MaxTotalChars, the largest top-level
// arguments are replaced by a marker naming their serialized size until it
// fits, so the small arguments that say what was called (a method, a path, a
// connection) are kept whole.
func LimitParameters(params map[string]any, limits ParameterLimits) map[string]any {
	if params == nil {
		return nil
	}
	l := limits.withDefaults()
	out, _ := cutStrings(params, l.MaxValueChars).(map[string]any)
	if serializedChars(out) <= l.MaxTotalChars {
		return out
	}
	return shrinkLargest(out, l.MaxTotalChars)
}

// cutStrings returns v with every string longer than limit characters cut to
// its prefix and the marker.
func cutStrings(v any, limit int) any {
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, inner := range t {
			out[k] = cutStrings(inner, limit)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, inner := range t {
			out[i] = cutStrings(inner, limit)
		}
		return out
	case string:
		return cutString(t, limit)
	}
	return v
}

// cutString keeps the first limit characters of s and the marker after them.
func cutString(s string, limit int) string {
	n := utf8.RuneCountInString(s)
	if n <= limit {
		return s
	}
	return firstChars(s, limit) + truncatedMarker(n)
}

// LimitText returns s in maxChars characters at most, for a column of that
// length: a longer one keeps its beginning and, where that leaves room for it,
// the marker naming how long it was.
func LimitText(s string, maxChars int) string {
	n := utf8.RuneCountInString(s)
	if n <= maxChars {
		return s
	}
	marker := truncatedMarker(n)
	if len(marker) >= maxChars {
		marker = ""
	}
	return firstChars(s, maxChars-len(marker)) + marker
}

// firstChars is the first n characters of s, on a character boundary.
func firstChars(s string, n int) string {
	i := 0
	for ; i < len(s) && n > 0; n-- {
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return s[:i]
}

// shrinkLargest replaces top-level arguments, largest first, by a marker
// naming their serialized size until the whole fits max. The arguments it
// leaves are kept as they are.
func shrinkLargest(params map[string]any, maxChars int) map[string]any {
	type sized struct {
		key   string
		chars int
	}
	keys := make([]sized, 0, len(params))
	for k, v := range params {
		keys = append(keys, sized{key: k, chars: serializedChars(v)})
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].chars != keys[j].chars {
			return keys[i].chars > keys[j].chars
		}
		return keys[i].key < keys[j].key
	})
	out := make(map[string]any, len(params))
	maps.Copy(out, params)
	for _, k := range keys {
		if serializedChars(out) <= maxChars {
			break
		}
		out[k.key] = fmt.Sprintf("[truncated: %d chars]", k.chars)
	}
	return out
}

// serializedChars is the length of v as the store writes it. A value that
// cannot be serialized counts as nothing; the store writes {} for it.
func serializedChars(v any) int {
	b, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return len(b)
}
