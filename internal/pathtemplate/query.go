package pathtemplate

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// CheckQuery refuses a query written after a path that has characters a query
// cannot hold, naming them. It never quotes the query: that can hold a value
// nobody should read in an error.
func CheckQuery(query string) error {
	var bad []string
	for i := 0; i < len(query); {
		_, size := utf8.DecodeRuneInString(query[i:])
		if !holds(query[i:], inQuery) {
			if named := strconv.QuoteToASCII(query[i : i+size]); !slices.Contains(bad, named) {
				bad = append(bad, named)
			}
		}
		i += size
	}
	if len(bad) == 0 {
		return nil
	}
	return fmt.Errorf("apigateway: the query in path has characters a query cannot hold: %s. Percent-encode them, or give the values in query_params, which are encoded for you", strings.Join(bad, ", "))
}

// pair is one name and value of a query as it is written, and the separator
// before it. A ";" separates too, as some servers read it: a name after one is
// a name to them.
type pair struct{ sep, text string }

// gives stands between a name and its value.
const gives = "="

func pairsOf(query string) []pair {
	var out []pair
	sep := ""
	for query != "" {
		end := strings.IndexAny(query, "&;")
		if end < 0 {
			return append(out, pair{sep, query})
		}
		out = append(out, pair{sep, query[:end]})
		sep, query = query[end:end+1], query[end+1:]
	}
	if sep != "" {
		out = append(out, pair{sep: sep})
	}
	return out
}

func joinPairs(pairs []pair) string {
	var out strings.Builder
	for i, p := range pairs {
		if i > 0 {
			_, _ = out.WriteString(p.sep)
		}
		_, _ = out.WriteString(p.text)
	}
	return out.String()
}

// read is the pair's name and value, decoded.
func (p pair) read() (name, value string) {
	name, value, _ = strings.Cut(p.text, gives)
	return decode(name), decode(value)
}

// decode reads a name or a value of a query. A "%" that opens no escape is
// read as it is, so a malformed name cannot hide one a rule looks for.
func decode(s string) string {
	out, err := url.QueryUnescape(encode(s, inQuery))
	if err != nil {
		return s
	}
	return out
}

// QueryValues reads a query as query_params gives one: each name with its
// value, a list for a name given more than once.
func QueryValues(query string) map[string]any {
	out := map[string]any{}
	for _, p := range pairsOf(query) {
		name, value := p.read()
		switch before := out[name].(type) {
		case nil:
			if p.text != "" {
				out[name] = value
			}
		case []any:
			out[name] = append(before, value)
		default:
			out[name] = []any{before, value}
		}
	}
	return out
}

// SetQuery gives name the value in query: where it stands when the query has
// it, any repeat of it dropped, and at the end when it does not. The rest is
// left as it was written.
func SetQuery(query, name, value string) string {
	set := Escape(name) + gives + Escape(value)
	var out []pair
	found := false
	for _, p := range pairsOf(query) {
		if had, _ := p.read(); had != name || p.text == "" {
			out = append(out, p)
			continue
		}
		if !found {
			found = true
			out = append(out, pair{p.sep, set})
		}
	}
	if !found {
		out = append(out, pair{"&", set})
	}
	return joinPairs(out)
}

// DropQuery takes every value of name out of query. The rest is left as it was
// written.
func DropQuery(query, name string) string {
	return joinPairs(slices.DeleteFunc(pairsOf(query), func(p pair) bool {
		had, _ := p.read()
		return had == name && p.text != ""
	}))
}

// EditQuery replaces the values of a query for which edit answers true, given
// each name and value decoded. The answer is written as it is. The rest is
// left as it was written.
func EditQuery(query string, edit func(name, value string) (string, bool)) string {
	pairs := pairsOf(query)
	for i, p := range pairs {
		name, _, given := strings.Cut(p.text, gives)
		if !given {
			continue
		}
		if value, changed := edit(p.read()); changed {
			pairs[i].text = name + gives + value
		}
	}
	return joinPairs(pairs)
}
