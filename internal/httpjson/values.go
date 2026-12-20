package httpjson

import (
	"net/http"
	"strings"
)

// Values returns the trimmed, non-empty values for a query parameter,
// accepting both repeated keys (?sources=a&sources=b) and comma-separated lists
// (?sources=a,b). It returns nil when none are present so a caller
// reads an absent list as no restriction.
func Values(r *http.Request, key string) []string {
	raw := r.URL.Query()[key]
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		for _, part := range splitOutsideParens(v) {
			if p := strings.TrimSpace(part); p != "" {
				out = append(out, p)
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// splitOutsideParens splits a comma-separated list at the commas outside
// parentheses, so a catalog reference whose tuple holds commas
// (mcp:dataset:(trino,warehouse,a.b.c)) stays one value.
func splitOutsideParens(v string) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range v {
		switch {
		case r == '(':
			depth++
		case r == ')' && depth > 0:
			depth--
		case r == ',' && depth == 0:
			out = append(out, v[start:i])
			start = i + 1
		}
	}
	return append(out, v[start:])
}
