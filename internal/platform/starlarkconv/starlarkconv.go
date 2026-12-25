// Package starlarkconv converts between decoded-JSON Go values and Starlark
// values, in both directions, with a depth bound and a deterministic key
// order.
//
// It is the seam between a managed script's language and everything the
// platform hands it: a tool result going in, a script's own value coming out.
// It knows nothing about runs, hosts or tools, which is what lets a test
// exercise the conversion rules directly -- and what makes it a package rather
// than a file in the engine.
package starlarkconv

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"

	"go.starlark.net/starlark"

	"github.com/txn2/mcp-data-platform/internal/jsonnum"
)

// maxConvertDepth bounds recursion through a converted value. Tool results are
// JSON and JSON nests arbitrarily; without a bound, a deeply nested result
// would recurse the Go stack rather than fail with a message.
const maxConvertDepth = 32

// exactIntFloatLimit is the magnitude past which a float64 no longer represents
// every integer exactly, so a whole-looking number above it stays a float.
const exactIntFloatLimit = 1 << 53

// Object reads a JSON object for a script: a whole number past 2^53 keeps
// every digit (#3540).
func Object(data []byte) (map[string]any, error) {
	m, err := jsonnum.Unmarshal(data)
	if err != nil {
		return nil, fmt.Errorf("reading an object for a script: %w", err)
	}
	return m, nil
}

// ToStarlark converts a decoded-JSON Go value into a Starlark value.
//
// Map keys are visited in SORTED order, which is load-bearing rather than
// cosmetic: Go map iteration is randomized, Starlark dicts preserve insertion
// order, and json.encode follows that order — so unsorted conversion would make
// a script's own output vary run to run, breaking the determinism contract at
// the one place the platform fully controls.
func ToStarlark(v any) (starlark.Value, error) { return convertToStarlark(v, 0) }

// convertToStarlark is ToStarlark's depth-tracking implementation.
func convertToStarlark(v any, depth int) (starlark.Value, error) {
	if depth > maxConvertDepth {
		return nil, fmt.Errorf("value nests deeper than %d levels", maxConvertDepth)
	}
	switch t := v.(type) {
	case []any:
		return convertList(t, depth)
	case map[string]any:
		return convertDict(t, depth)
	default:
		return convertScalarToStarlark(v)
	}
}

// convertScalarToStarlark converts the leaf values of a decoded JSON document.
func convertScalarToStarlark(v any) (starlark.Value, error) {
	switch t := v.(type) {
	case nil:
		return starlark.None, nil
	case bool:
		return starlark.Bool(t), nil
	case string:
		return starlark.String(t), nil
	case int:
		return starlark.MakeInt(t), nil
	case int64:
		return starlark.MakeInt64(t), nil
	case float64:
		// A JSON number that is exactly an integer arrives as float64. Row ids
		// and counts are the common case, and an author comparing one against a
		// literal should not have to know it came back as 42.0.
		if t == math.Trunc(t) && math.Abs(t) < exactIntFloatLimit {
			return starlark.MakeInt64(int64(t)), nil
		}
		return starlark.Float(t), nil
	case json.Number:
		return numberToStarlark(t)
	default:
		return nil, fmt.Errorf("unsupported value of type %T", v)
	}
}

// numberToStarlark converts a number kept as it was written: an integer past
// what a float64 holds exactly (jsonnum.Plain) is that integer in the script,
// and anything else is read as a float64 would be.
func numberToStarlark(n json.Number) (starlark.Value, error) {
	if i, ok := jsonnum.Integer(n); ok {
		return starlark.MakeBigInt(i), nil
	}
	f, err := n.Float64()
	if err != nil {
		return nil, fmt.Errorf("the number %.40s is outside the range a script can hold", n.String())
	}
	return convertScalarToStarlark(f)
}

// convertList converts a JSON array.
func convertList(items []any, depth int) (starlark.Value, error) {
	out := make([]starlark.Value, 0, len(items))
	for _, item := range items {
		v, err := convertToStarlark(item, depth+1)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return starlark.NewList(out), nil
}

// convertDict converts a JSON object with its keys in sorted order.
func convertDict(m map[string]any, depth int) (starlark.Value, error) {
	d := starlark.NewDict(len(m))
	for _, k := range SortedKeys(m) {
		v, err := convertToStarlark(m[k], depth+1)
		if err != nil {
			return nil, fmt.Errorf("key %q: %w", k, err)
		}
		if err := d.SetKey(starlark.String(k), v); err != nil {
			return nil, fmt.Errorf("key %q: %w", k, err)
		}
	}
	return d, nil
}

// SortedKeys returns a map's keys in sorted order.
func SortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// SortedSet renders a set's members in sorted order, for error messages that
// must read the same every time.
func SortedSet(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// FromStarlark converts a Starlark value back to a Go value the platform can
// serialize. Dict iteration keeps the script's own insertion order, which is
// deterministic in Starlark and is the order the author wrote.
func FromStarlark(v starlark.Value) (any, error) { return convertFromStarlark(v, 0) }

// convertFromStarlark is FromStarlark's depth-tracking implementation.
func convertFromStarlark(v starlark.Value, depth int) (any, error) {
	if depth > maxConvertDepth {
		return nil, fmt.Errorf("value nests deeper than %d levels", maxConvertDepth)
	}
	switch t := v.(type) {
	case *starlark.List:
		return listFromStarlark(t, depth)
	case *starlark.Dict:
		return DictFromStarlark(t, depth)
	default:
		return convertScalarFromStarlark(v)
	}
}

// convertScalarFromStarlark converts the leaf values a script can hand back.
// None becomes an untyped Go nil because that is what None MEANS on the way to
// JSON; the nil-error pair here is a successful conversion, not a missing
// result.
func convertScalarFromStarlark(v starlark.Value) (any, error) {
	switch t := v.(type) {
	case starlark.NoneType:
		return nil, nil //nolint:nilnil // None converts to a nil value; the nil error is success
	case starlark.Bool:
		return bool(t), nil
	case starlark.String:
		return string(t), nil
	case starlark.Int:
		i, ok := t.Int64()
		if !ok {
			return nil, fmt.Errorf("integer %s does not fit in 64 bits", t.String())
		}
		return i, nil
	case starlark.Float:
		return float64(t), nil
	default:
		return nil, fmt.Errorf("values of type %s cannot leave the script", v.Type())
	}
}

// listFromStarlark converts a Starlark list.
func listFromStarlark(l *starlark.List, depth int) (any, error) {
	out := make([]any, 0, l.Len())
	for i := range l.Len() {
		item, err := convertFromStarlark(l.Index(i), depth+1)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

// ColumnOrder reads the column order out of a Starlark list of row dicts: the
// keys of the first row in the order the script wrote them, then any key a
// later row introduces, in its own order.
//
// It exists because the Go value a row converts to is a map, and a map has no
// order. A tabular output written from map iteration would put its columns in a
// different place on every run, which is both unreadable and a break of the
// determinism contract. Reading the order here — from the Starlark dict, which
// preserves insertion — gives the author the column order they wrote and gives
// every run of that script the same one.
//
// Non-dict entries contribute no columns; the exporter reports them.
func ColumnOrder(rows starlark.Value) []string {
	list, ok := rows.(*starlark.List)
	if !ok {
		return nil
	}
	var columns []string
	seen := map[string]bool{}
	for i := range list.Len() {
		dict, ok := list.Index(i).(*starlark.Dict)
		if !ok {
			continue
		}
		for _, key := range dict.Keys() {
			name, ok := starlark.AsString(key)
			if !ok || seen[name] {
				continue
			}
			seen[name] = true
			columns = append(columns, name)
		}
	}
	return columns
}

// Arguments converts the argument dict a script passed into the plain Go map
// a tool call takes. A missing dict is an empty argument set, which is what a
// tool taking no arguments wants.
func Arguments(args *starlark.Dict) (map[string]any, error) {
	if args == nil {
		return map[string]any{}, nil
	}
	converted, err := DictFromStarlark(args, 0)
	if err != nil {
		return nil, err
	}
	out, ok := converted.(map[string]any)
	if !ok {
		// DictFromStarlark returns a map[string]any or an error, so this is
		// unreachable; it is here so a future change to that contract fails
		// loudly rather than panicking inside a script.
		return nil, fmt.Errorf("args converted to %T rather than to an argument set", converted)
	}
	return out, nil
}

// DictFromStarlark converts a Starlark dict, refusing non-string keys: the
// result is destined for JSON, where an object key is a string.
func DictFromStarlark(d *starlark.Dict, depth int) (any, error) {
	out := make(map[string]any, d.Len())
	for _, item := range d.Items() {
		key, ok := starlark.AsString(item[0])
		if !ok {
			return nil, fmt.Errorf("dict keys must be strings, got %s", item[0].Type())
		}
		val, err := convertFromStarlark(item[1], depth+1)
		if err != nil {
			return nil, fmt.Errorf("key %q: %w", key, err)
		}
		out[key] = val
	}
	return out, nil
}

// DictOrNone is m as a Starlark dict in key order, each value that does not
// convert read as None. It is for values the platform validated as JSON when
// it stored them, where a value that does not convert is a defect in the
// store rather than author input, and None keeps a run readable rather than
// failing it with a message no author can act on.
func DictOrNone(m map[string]any) *starlark.Dict {
	d := starlark.NewDict(len(m))
	for _, name := range SortedKeys(m) {
		v, err := ToStarlark(m[name])
		if err != nil {
			v = starlark.None
		}
		_ = d.SetKey(starlark.String(name), v)
	}
	return d
}
