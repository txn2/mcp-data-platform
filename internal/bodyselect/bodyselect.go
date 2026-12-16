// Package bodyselect applies a call's `select`, a JMESPath expression, to the
// body an upstream answered with (#3014), before the body is rendered, cut,
// merged or exported.
package bodyselect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/calltransform"
	"github.com/txn2/mcp-data-platform/internal/jmespath"
	"github.com/txn2/mcp-data-platform/internal/listcut"
)

// ErrorPrefix starts every error of this package.
const ErrorPrefix = "select: "

var (
	errCovered = errors.New(ErrorPrefix + "a transform covers this call and reads the whole response, so fields cannot be selected from it; call again without select")
	errNotJSON = errors.New(ErrorPrefix + "the response is not JSON, nor XML the gateway reads as a tree, so there are no fields to select")
)

// Selector is one call's compiled expression, and what it has read of the
// bodies it was applied to.
type Selector struct {
	expr  *jmespath.Expression
	reads *jmespath.Reads
}

// New compiles expr, or returns nil when the call sends none. It is refused
// when it does not compile, with the parser's message, and on a call a
// transform covers: the transform masks fields by where they are in the
// whole body, and a selection could move them out of its reach.
func New(ctx context.Context, expr string) (*Selector, error) {
	if expr == "" {
		return nil, nil //nolint:nilnil // no select on the call is not an error, and there is nothing to apply
	}
	if calltransform.Covered(ctx) {
		return nil, errCovered
	}
	compiled, err := jmespath.Compile(expr)
	if err != nil {
		return nil, fmt.Errorf(ErrorPrefix+"%w", err)
	}
	return &Selector{expr: compiled, reads: &jmespath.Reads{}}, nil
}

// Selection is what an expression gives for one body.
type Selection struct {
	// Value is the result. Bytes is its size as compact JSON.
	Value any
	Bytes int64
	// PerItem is set when Value holds one value for each item of the list
	// the body carries, in its order, so what pages through that list pages
	// through the selection.
	PerItem bool
}

// Note says that a selection is empty, which a misspelled name gives as
// readily as an empty response does. It is empty for any other.
func (s Selection) Note() string {
	what := ""
	switch v := s.Value.(type) {
	case nil:
		what = "null"
	case []any:
		if len(v) == 0 {
			what = "an empty list"
		}
	}
	if what == "" {
		return ""
	}
	return "select gives " + what + " for this response. A name that is not in the response gives null and is left out of a list: " +
		"call without select to see the names it has."
}

// Parse reads a body that is JSON.
func Parse(raw []byte) (any, error) {
	body, err := jmespath.Decode(raw)
	if err != nil {
		return nil, errNotJSON // the cause can repeat a character of the body
	}
	return body, nil
}

// The memory one evaluation builds: so many bytes for each byte of the body,
// within the two bounds. An object of one short field takes about ten.
const (
	memoryPerByte = 16
	leastMemory   = 4 << 20
	mostMemory    = jmespath.DefaultMemory
)

// Size is what was read of a body, in bytes, and the most its selection may
// be. What an evaluation builds is bounded by what was read, so the memory
// budget a body is read under bounds it too.
type Size struct{ Read, Most int64 }

// Body is what the expression gives for a parsed body.
func (s *Selector) Body(ctx context.Context, body any, size Size) (Selection, error) {
	value, kept, err := s.expr.SearchReads(ctx, body, jmespath.Limits{
		Result: size.Most, Memory: min(max(size.Read*memoryPerByte, leastMemory), mostMemory),
	}, s.reads)
	if err != nil {
		return Selection{}, fmt.Errorf(ErrorPrefix+"%w", err)
	}
	return Selection{Value: value, Bytes: kept, PerItem: s.perItem(body, value)}, nil
}

// perItem reports whether value holds one value for each item of the list
// body carries.
func (s *Selector) perItem(body, value any) bool {
	over, ok := s.expr.Projection()
	if !ok {
		return false
	}
	items, ok := listcut.FindItems(body)
	if !ok || !slices.Equal(items.Path, over.Path) {
		return false
	}
	if obj, isObject := value.(map[string]any); isObject {
		value = obj[over.Key]
	}
	selected, _ := value.([]any)
	return len(selected) == items.Total && (!over.Opens || !holdsList(body, items.Path))
}

// holdsList reports whether an item of the list at path is itself a list.
func holdsList(body any, path []string) bool {
	at := body
	for _, key := range path {
		obj, _ := at.(map[string]any)
		at = obj[key]
	}
	items, _ := at.([]any)
	return slices.ContainsFunc(items, func(item any) bool {
		_, isList := item.([]any)
		return isList
	})
}

// Page is the items the expression gives for one page of a walk: a list, each
// item as compact JSON.
func (s *Selector) Page(ctx context.Context, raw []byte, most int64) ([]json.RawMessage, error) {
	body, err := Parse(raw)
	if err != nil {
		return nil, err
	}
	got, err := s.Body(ctx, body, Size{Read: int64(len(raw)), Most: most})
	if err != nil {
		return nil, err
	}
	list, ok := got.Value.([]any)
	if !ok {
		return nil, fmt.Errorf(ErrorPrefix+"%q does not give a list for this page, and a walk merges lists: select over the list, such as items[].{id: id}", s.expr)
	}
	out := make([]json.RawMessage, 0, len(list))
	for _, item := range list {
		one, err := jmespath.Encode(item)
		if err != nil {
			return nil, fmt.Errorf(ErrorPrefix+"%w", err)
		}
		out = append(out, one)
	}
	return out, nil
}

// Document is the JSON an export of a parsed body writes.
func (s *Selector) Document(ctx context.Context, body any, size Size) ([]byte, error) {
	got, err := s.Body(ctx, body, size)
	if err != nil {
		return nil, err
	}
	raw, err := jmespath.Encode(got.Value)
	if err != nil {
		return nil, fmt.Errorf(ErrorPrefix+"%w", err)
	}
	return raw, nil
}
