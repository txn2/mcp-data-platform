package pathtemplate

import (
	"fmt"
	"sort"
	"strings"
)

// Filled is a path template with its parameters filled in. Sent is the path
// the request goes to, each value written by Escape. Ruled is the same path as
// a persona's route rules read it (EscapeSegment).
type Filled struct {
	Sent  string
	Ruled string
}

// Fill replaces each {name} placeholder in an OpenAPI
// path template with the matching value from params, percent-encoding
// each value so a substituted id cannot smuggle path structure into the
// request; the template's own text is left as the template has it.
// Placeholders are matched per occurrence rather than per
// segment, so a segment carrying two of them ("/points/{lat},{lon}") or
// mixing one with literal text ("/files/{name}.json") resolves to the
// parameter names the spec actually declares — the same rule
// segmentMatches applies when routing, so substitution and resolution
// agree on what a placeholder is (issue #1297). A template with no
// placeholders returns unchanged.
//
// Errors are returned for a missing required parameter, an empty value
// (which would collapse to an empty path segment), or a stray parameter
// that matches no placeholder (a typo guard — the caller almost always
// meant a different name or a query_params entry).
func Fill(template string, params map[string]string) (Filled, error) {
	sent, err := fillWith(template, params, Escape)
	if err != nil {
		return Filled{}, err
	}
	ruled, err := fillWith(template, params, EscapeSegment)
	return Filled{Sent: sent, Ruled: ruled}, err
}

// fillWith is Fill with each value written by escape.
func fillWith(template string, params map[string]string, escape func(string) string) (string, error) {
	segs := strings.Split(template, "/")
	used := make(map[string]bool, len(params))
	var missing []string
	for i, seg := range segs {
		substituted, absent, err := substituteSegment(seg, params, used, escape)
		if err != nil {
			return "", err
		}
		missing = append(missing, absent...)
		segs[i] = substituted
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return "", fmt.Errorf("apigateway: missing required path parameter(s): %s", strings.Join(missing, ", "))
	}
	if unknown := unusedParams(params, used); len(unknown) > 0 {
		return "", fmt.Errorf("apigateway: path parameter(s) not present in the operation path template: %s", strings.Join(unknown, ", "))
	}
	return strings.Join(segs, "/"), nil
}

// substituteSegment rewrites one path-template segment, replacing every
// placeholder it carries with the escaped value from params, and returns
// the rewritten segment alongside the names params had no value for.
// Names are returned rather than reported so the caller can collect the
// misses across every segment and name them all in one error instead of
// making the caller discover them one retry at a time. A segment with no
// placeholder is returned verbatim; an unsubstituted placeholder is left
// in place, which only ever reaches the caller on the error path.
func substituteSegment(seg string, params map[string]string, used map[string]bool, escape func(string) string) (
	substituted string, missing []string, err error,
) {
	matches := Placeholder.FindAllStringSubmatchIndex(seg, -1)
	if len(matches) == 0 {
		return seg, nil, nil
	}
	var (
		out    strings.Builder
		copied int
	)
	for _, m := range matches {
		name := seg[m[nameStart]:m[nameEnd]]
		val, ok := params[name]
		if !ok {
			missing = append(missing, name)
			continue
		}
		if val == "" {
			return "", nil, fmt.Errorf("apigateway: path parameter %q is empty; provide a non-empty value", name)
		}
		_, _ = out.WriteString(seg[copied:m[holeStart]])
		_, _ = out.WriteString(escape(val))
		copied = m[holeEnd]
		used[name] = true
	}
	_, _ = out.WriteString(seg[copied:])
	return out.String(), missing, nil
}

// Offsets into one FindAllStringSubmatchIndex match for
// Placeholder: the pair bounding the whole "{name}" hole, then
// the pair bounding the captured name inside the braces.
const (
	holeStart = 0
	holeEnd   = 1
	nameStart = 2
	nameEnd   = 3
)

// unusedParams returns the sorted names in params that were not consumed
// by a placeholder. Empty when every supplied parameter matched.
func unusedParams(params map[string]string, used map[string]bool) []string {
	var unknown []string
	for name := range params {
		if !used[name] {
			unknown = append(unknown, name)
		}
	}
	sort.Strings(unknown)
	return unknown
}
