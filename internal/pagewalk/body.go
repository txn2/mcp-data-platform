package pagewalk

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// Where a walk writes the parameter that reaches the next page (#3004).
const (
	// InQuery is the query string, the default.
	InQuery = "query"
	// InBody is the JSON request body, for an operation that pages by a
	// field of the body, such as a POST search.
	InBody = "body"
)

// BodyObject returns the request body as an object: one sent as a map,
// or one sent as a string of JSON that decodes to a map. The gateway
// accepts a body in either form (a string that parses as JSON passes
// through as JSON), so both are paged. A string's numbers are kept as
// written: one past what a float64 holds is not rounded.
func BodyObject(body any) (map[string]any, bool) {
	switch b := body.(type) {
	case map[string]any:
		return b, true
	case string:
		var m map[string]any
		dec := json.NewDecoder(strings.NewReader(b))
		dec.UseNumber()
		if dec.Decode(&m) != nil || m == nil {
			return nil, false
		}
		if _, err := dec.Token(); !errors.Is(err, io.EOF) {
			return nil, false
		}
		return m, true
	}
	return nil, false
}

// bodyAddress addresses a page by a field of the JSON request body. A next
// link is followed as on any other walk; only where a parameter is read and
// written differs. The caller's own body is never written to.
type bodyAddress struct {
	*pathAddress
	fields map[string]any
	// text is set when the caller sent the body as a string of JSON: a moved
	// body goes out in the same form, so every page is sent with the
	// Content-Type the first one was.
	text bool
}

func newBodyAddress(spec AddressSpec) (*bodyAddress, error) {
	if spec.WalkBodyURL {
		if fields, ok := BodyObject(spec.Body); ok {
			if _, ok := fields["url"].(string); ok {
				return nil, errors.New("apigateway: paginate.in is \"body\", but this connection pages the url in its body: leave in out")
			}
		}
	}
	fields, ok := BodyObject(spec.Body)
	if !ok {
		return nil, errors.New("apigateway: paginate.in is \"body\", so body must be a JSON object")
	}
	path, err := newPathAddress(spec)
	if err != nil {
		return nil, err
	}
	_, text := spec.Body.(string)
	return &bodyAddress{pathAddress: path, fields: maps.Clone(fields), text: text}, nil
}

// Param implements Address over the body.
func (a *bodyAddress) Param(name string) string {
	v, ok := bodyField(a.fields, fieldPath(a.fields, name))
	if !ok || v == nil {
		return ""
	}
	return pathtemplate.ScalarString(v)
}

// Place implements Address.
func (*bodyAddress) Place() string { return InBody }

// SetParam implements Address over the body. A field the caller sent as a
// number stays a number and one sent as a string stays a string; a field the
// body did not hold takes the form the value came in.
func (a *bodyAddress) SetParam(name string, value any) error {
	path := fieldPath(a.fields, name)
	was, _ := bodyField(a.fields, path)
	if err := setBodyField(a.fields, path, inFormOf(was, value)); err != nil {
		return fmt.Errorf("apigateway: paginate names body field %q: %w", name, err)
	}
	if !a.text {
		a.body = maps.Clone(a.fields)
		return nil
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(a.fields); err != nil {
		return fmt.Errorf("apigateway: writing the next page's body: %w", err)
	}
	a.body = strings.TrimSpace(out.String())
	return nil
}

// inFormOf is value as was is written: text where was is text, and a number
// where was is one and value reads as one.
func inFormOf(was, value any) any {
	switch was.(type) {
	case string:
		return pathtemplate.ScalarString(value)
	case float64, int, json.Number:
		if s, ok := value.(string); ok && isNumber(s) {
			return json.Number(s)
		}
	}
	return value
}

// isNumber reports whether s is written as one JSON number.
func isNumber(s string) bool {
	var n json.Number
	return s != "" && s[0] != '"' && s != "null" && json.Unmarshal([]byte(s), &n) == nil
}

// fieldPath is the keys a parameter name leads through: the name itself when
// the body holds a field of exactly that name, else its dotted parts.
func fieldPath(fields map[string]any, name string) []string {
	if _, ok := fields[name]; ok {
		return []string{name}
	}
	return strings.Split(name, ".")
}

func bodyField(fields map[string]any, path []string) (any, bool) {
	in := fields
	for _, key := range path[:len(path)-1] {
		inner, ok := in[key].(map[string]any)
		if !ok {
			return nil, false
		}
		in = inner
	}
	v, ok := in[path[len(path)-1]]
	return v, ok
}

// setBodyField writes the field at path, copying each object it goes through
// so one shared with the caller's body is left as it was.
func setBodyField(fields map[string]any, path []string, value any) error {
	in := fields
	for _, key := range path[:len(path)-1] {
		inner, ok := in[key].(map[string]any)
		if !ok && in[key] != nil {
			return fmt.Errorf("the field %q is not an object", key)
		}
		moved := make(map[string]any, len(inner))
		maps.Copy(moved, inner)
		in[key] = moved
		in = moved
	}
	in[path[len(path)-1]] = value
	return nil
}
