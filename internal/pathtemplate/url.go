package pathtemplate

import (
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// On is the URL of a call to the address on a connection's base URL, with
// params, its query_params, encoded after the query written in the path.
// Defense against SSRF: the base URL is parsed independently of the path; the
// path is joined with url.URL.JoinPath rather than string-concatenated; and the
// resulting URL's scheme and host must equal the base's. If any of those checks
// fail (a model-crafted path that escapes the base, a future Go change to
// JoinPath semantics) the call is refused before the request is built.
func (a Address) On(baseURL string, params map[string]any) (string, error) {
	base, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("apigateway: parsing base_url: %w", err)
	}
	if base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("apigateway: base_url %q must include scheme and host", baseURL)
	}
	sent, err := a.Encoded()
	if err != nil {
		return "", err
	}
	u := base.JoinPath(sent.Path)
	if u.Scheme != base.Scheme || u.Host != base.Host {
		return "", fmt.Errorf("apigateway: path %q would change the request host (base=%q, joined=%q); refusing", a.Path, base.Host, u.Host)
	}
	added, err := encodeParams(sent.Query, params)
	if err != nil {
		return "", err
	}
	parts := []string{base.RawQuery, sent.Query, added}
	u.RawQuery = strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), "&")
	return u.String(), nil
}

// encodeParams is query_params as a query string. A name that written, the
// query in path, gives too is refused: which of the two an upstream reads is
// not known.
func encodeParams(written string, params map[string]any) (string, error) {
	q := url.Values{}
	for name, value := range params {
		appendParam(q, name, value)
	}
	given := QueryValues(written)
	for _, name := range slices.Sorted(maps.Keys(q)) {
		if _, twice := given[name]; twice {
			return "", fmt.Errorf("apigateway: %q is given both in the query of path and in query_params; give it in one of them", name)
		}
	}
	return q.Encode(), nil
}

// appendParam adds one of query_params: a list as one pair an item, null as
// none.
func appendParam(q url.Values, name string, value any) {
	switch v := value.(type) {
	case nil:
	case []any:
		for _, item := range v {
			appendParam(q, name, item)
		}
	default:
		q.Add(name, ScalarString(v))
	}
}

// AllParams is every query parameter a call passes: those in the query written
// after its path, and params, its query_params.
func AllParams(query string, params map[string]any) map[string]any {
	if query == "" {
		return params
	}
	all := QueryValues(query)
	maps.Copy(all, params)
	return all
}

// SplitParams is the reverse of AllParams: the query and query_params of the
// same call passing all. A parameter that stands in query is changed there, or
// dropped when all has none, and any other is in params.
func SplitParams(query string, all map[string]any) (written string, params map[string]any) {
	params = maps.Clone(all)
	for name, before := range QueryValues(query) {
		now, kept := all[name]
		switch {
		case !kept:
			query = DropQuery(query, name)
		case ScalarString(now) != ScalarString(before):
			query = SetQuery(query, name, ScalarString(now))
		}
		delete(params, name)
	}
	return query, params
}

// The strconv knobs of ScalarString.
const (
	base10      = 10
	float64Bits = 64
)

// ScalarString renders one JSON scalar as the text a wire format carries it
// in: a query parameter, a multipart field, or a page parameter a walk reads
// back. A number then reads the same whichever side of the request it travels
// on, notably float64, which the JSON decoder produces for every number and
// which %v would otherwise render in exponent form.
func ScalarString(val any) string {
	switch v := val.(type) {
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case int:
		return strconv.Itoa(v)
	case int64:
		return strconv.FormatInt(v, base10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, float64Bits)
	default:
		return fmt.Sprintf("%v", v)
	}
}
