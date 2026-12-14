package jmespath

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// param is the types an argument may be, as a set.
type param int

const (
	isNull param = 1 << iota
	isBool
	isNum
	isText
	isList
	isObject
	isExpression

	isAny = isNull | isBool | isNum | isText | isList | isObject
)

// typeNames are the types' names, in the order of their bits.
var typeNames = []string{"null", "boolean", "number", "string", "array", "object"}

func typeOf(v any) param {
	switch v.(type) {
	case nil:
		return isNull
	case bool:
		return isBool
	case string:
		return isText
	case []any:
		return isList
	case map[string]any:
		return isObject
	}
	return isNum
}

// typeName is a value's type as an error names it.
func typeName(v any) string { return typeOf(v).String() }

func (p param) accepts(v any) bool { return p&typeOf(v) != 0 }

// String names the types, as "a or b".
func (p param) String() string {
	if p == isAny {
		return "any value"
	}
	var names []string
	for i, name := range typeNames {
		if p&(1<<i) != 0 {
			names = append(names, name)
		}
	}
	return strings.Join(names, " or ")
}

// function is one function: what it takes and what it does. A variadic one
// takes its last parameter once or more.
type function struct {
	name     string
	takes    []param
	variadic bool
	run      func(r *run, args []any) (any, error)
}

func (f *function) param(i int) param { return f.takes[min(i, len(f.takes)-1)] }

// count is how many arguments the function takes, in words.
func (f *function) count() string {
	n := strconv.Itoa(len(f.takes))
	if f.variadic {
		return n + " arguments or more"
	}
	if len(f.takes) == 1 {
		return "1 argument"
	}
	return n + " arguments"
}

// functions is every function the specification defines, by name.
var functions = func() map[string]*function {
	out := map[string]*function{}
	for _, f := range []function{
		{"abs", []param{isNum}, false, rounded(math.Abs)},
		{"avg", []param{isList}, false, average},
		{"ceil", []param{isNum}, false, rounded(math.Ceil)},
		{"contains", []param{isList | isText, isAny}, false, contains},
		{"ends_with", []param{isText, isText}, false, affix(strings.HasSuffix)},
		{"floor", []param{isNum}, false, rounded(math.Floor)},
		{"join", []param{isText, isList}, false, join},
		{"keys", []param{isObject}, false, keys},
		{"length", []param{isText | isList | isObject}, false, length},
		{"map", []param{isExpression, isList}, false, mapped},
		{"max", []param{isList}, false, extreme(1)},
		{"max_by", []param{isList, isExpression}, false, extremeBy(1)},
		{"merge", []param{isObject}, true, merge},
		{"min", []param{isList}, false, extreme(-1)},
		{"min_by", []param{isList, isExpression}, false, extremeBy(-1)},
		{"not_null", []param{isAny}, true, notNull},
		{"reverse", []param{isText | isList}, false, reverse},
		{"sort", []param{isList}, false, sorted},
		{"sort_by", []param{isList, isExpression}, false, sortedBy},
		{"starts_with", []param{isText, isText}, false, affix(strings.HasPrefix)},
		{"sum", []param{isList}, false, func(r *run, args []any) (any, error) {
			total, _, err := r.total(args[0])
			if err != nil {
				return nil, err
			}
			return finite(total)
		}},
		{"to_array", []param{isAny}, false, toArray},
		{"to_number", []param{isAny}, false, toNumber},
		{"to_string", []param{isAny}, false, toText},
		{"type", []param{isAny}, false, func(_ *run, args []any) (any, error) { return typeName(args[0]), nil }},
		{"values", []param{isObject}, false, func(r *run, args []any) (any, error) {
			obj, _ := args[0].(map[string]any)
			return r.values(obj)
		}},
	} {
		out[f.name] = &f
	}
	return out
}()

func rounded(f func(float64) float64) func(*run, []any) (any, error) {
	return func(r *run, args []any) (any, error) {
		if err := r.read(args[0]); err != nil {
			return nil, err
		}
		v := f(toFloat(args[0]))
		if v == toFloat(args[0]) {
			return args[0], nil // a whole number as written, however large
		}
		return finite(v)
	}
}

// total adds up a list of numbers, and says how many there are.
func (r *run) total(v any) (sum float64, n int, err error) {
	items, _ := v.([]any)
	if err := r.read(items...); err != nil {
		return 0, 0, err
	}
	for _, item := range items {
		if !isNumber(item) {
			return 0, 0, fmt.Errorf("takes a list of numbers, not one holding %s", typeName(item))
		}
		sum += toFloat(item)
	}
	return sum, len(items), nil
}

func average(r *run, args []any) (any, error) {
	sum, n, err := r.total(args[0])
	if err != nil || n == 0 {
		return null, err
	}
	return finite(sum / float64(n))
}

func contains(r *run, args []any) (any, error) {
	if text, ok := args[0].(string); ok {
		part, ok := args[1].(string)
		if !ok {
			return nil, fmt.Errorf("looks for string in string, not %s", typeName(args[1]))
		}
		return strings.Contains(text, part), r.step(len(text) / textPerStep)
	}
	items, _ := args[0].([]any)
	for _, item := range items {
		if same, err := r.equal(item, args[1]); same || err != nil {
			return same, err
		}
	}
	return false, nil
}

func affix(has func(text, part string) bool) func(*run, []any) (any, error) {
	return func(r *run, args []any) (any, error) {
		text, _ := args[0].(string)
		part, _ := args[1].(string)
		return has(text, part), r.step(len(part) / textPerStep)
	}
}

func join(r *run, args []any) (any, error) {
	between, _ := args[0].(string)
	items, _ := args[1].([]any)
	parts := make([]string, 0, len(items))
	for _, item := range items {
		s, ok := item.(string)
		if !ok {
			return nil, fmt.Errorf("takes a list of strings, not one holding %s", typeName(item))
		}
		size := len(s) + len(between)
		if err := r.step(1 + size/textPerStep); err != nil {
			return nil, err
		}
		if err := r.build(int64(size) + listSlot); err != nil {
			return nil, err
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, between), nil
}

func keys(r *run, args []any) (any, error) {
	obj, _ := args[0].(map[string]any)
	names, err := r.names(obj)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(names))
	for i, name := range names {
		out[i] = name
	}
	return out, r.build(int64(len(out)) * listSlot)
}

// length counts a string's characters, a list's items, or an object's names.
func length(r *run, args []any) (any, error) {
	switch v := args[0].(type) {
	case string:
		return float64(utf8.RuneCountInString(v)), r.step(len(v) / textPerStep)
	case []any:
		return float64(len(v)), nil
	case map[string]any:
		return float64(len(v)), nil
	}
	return null, nil
}

func mapped(r *run, args []any) (any, error) {
	by, _ := args[0].(reference)
	items, _ := args[1].([]any)
	out := []any{}
	for _, item := range items {
		v, err := by.of.eval(r, item)
		if err != nil {
			return nil, err
		}
		if err := r.appending(&out, v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func merge(r *run, args []any) (any, error) {
	out := map[string]any{}
	for _, arg := range args {
		obj, _ := arg.(map[string]any)
		if err := r.build(int64(len(obj)) * objectEntry); err != nil {
			return nil, err
		}
		maps.Copy(out, obj)
		if err := r.step(len(obj)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func notNull(_ *run, args []any) (any, error) {
	for _, arg := range args {
		if arg != nil {
			return arg, nil
		}
	}
	return null, nil
}

func reverse(r *run, args []any) (any, error) {
	if text, ok := args[0].(string); ok {
		const rune32 = 4
		if err := r.build(int64(len(text)) * (rune32 + 1)); err != nil {
			return nil, err
		}
		chars := []rune(text)
		slices.Reverse(chars)
		return string(chars), r.step(len(text) / textPerStep)
	}
	items, _ := args[0].([]any)
	if err := r.build(int64(len(items)) * listSlot); err != nil {
		return nil, err
	}
	out := slices.Clone(items)
	slices.Reverse(out)
	return out, r.step(len(items))
}

// keyed is an item and what it is ordered by.
type keyed struct{ key, item any }

// keyedBy is each item with what it is ordered by: itself, or what by gives.
// The keys are all numbers or all strings.
func (r *run) keyedBy(v any, by node) ([]keyed, error) {
	items, _ := v.([]any)
	const entry = 2 * listSlot
	if err := r.build(int64(len(items)) * entry); err != nil {
		return nil, err
	}
	out := make([]keyed, len(items))
	for i, item := range items {
		key, err := by.eval(r, item)
		if err != nil {
			return nil, err
		}
		kind := typeOf(key)
		if kind&(isNum|isText) == 0 || i > 0 && kind != typeOf(out[0].key) {
			return nil, fmt.Errorf("orders numbers or strings, all of one type, not %s", typeName(key))
		}
		out[i] = keyed{key, item}
	}
	return out, nil
}

// ordering compares keys. A sort's comparison cannot return an error, so the
// first is kept, and every comparison after it is a tie.
type ordering struct {
	r   *run
	err error
}

func (o *ordering) compare(a, b any) int {
	if o.err != nil {
		return 0
	}
	x, isString := a.(string)
	if !isString {
		o.err = o.r.read(a, b)
		return compareNumbers(a, b)
	}
	y, _ := b.(string)
	o.err = o.r.step(1 + min(len(x), len(y))/textPerStep)
	return strings.Compare(x, y)
}

// extremeOf is the item whose key is furthest in the direction of sign: the
// first of those that tie, and null for an empty list.
func (r *run) extremeOf(v any, by node, sign int) (any, error) {
	items, err := r.keyedBy(v, by)
	if err != nil || len(items) == 0 {
		return null, err
	}
	best, order := items[0], ordering{r: r}
	for _, it := range items[1:] {
		if order.compare(it.key, best.key)*sign > 0 {
			best = it
		}
	}
	return best.item, order.err
}

func extreme(sign int) func(*run, []any) (any, error) {
	return func(r *run, args []any) (any, error) { return r.extremeOf(args[0], identity{}, sign) }
}

func extremeBy(sign int) func(*run, []any) (any, error) {
	return func(r *run, args []any) (any, error) {
		by, _ := args[1].(reference)
		return r.extremeOf(args[0], by.of, sign)
	}
}

// sortSteps is the steps sorting n names is charged before it starts: n for
// each time n halves.
func sortSteps(n int) int {
	steps := 0
	for left := n; left > 0; left /= 2 {
		steps += n
	}
	return steps
}

func (r *run) sort(v any, by node) (any, error) {
	items, err := r.keyedBy(v, by)
	if err != nil {
		return nil, err
	}
	order := ordering{r: r}
	slices.SortStableFunc(items, func(a, b keyed) int { return order.compare(a.key, b.key) })
	if order.err != nil {
		return nil, order.err
	}
	out := make([]any, len(items))
	for i, it := range items {
		out[i] = it.item
	}
	return out, r.build(int64(len(out)) * listSlot)
}

func sorted(r *run, args []any) (any, error) { return r.sort(args[0], identity{}) }

func sortedBy(r *run, args []any) (any, error) {
	by, _ := args[1].(reference)
	return r.sort(args[0], by.of)
}

func toArray(r *run, args []any) (any, error) {
	if _, ok := args[0].([]any); ok {
		return args[0], nil
	}
	return []any{args[0]}, r.build(listSlot)
}

// toNumber reads a string that is written as a JSON number; anything that is
// neither that nor a number is null.
func toNumber(r *run, args []any) (any, error) {
	if isNumber(args[0]) {
		return args[0], nil
	}
	text, ok := args[0].(string)
	if !ok {
		return null, nil
	}
	if err := r.step(len(text)); err != nil {
		return nil, err
	}
	if v, err := Decode([]byte(text)); err == nil && isNumber(v) {
		return v, nil
	}
	return null, nil
}

// toText is a string as it is, and anything else as compact JSON.
func toText(r *run, args []any) (any, error) {
	if _, ok := args[0].(string); ok {
		return args[0], nil
	}
	size, err := r.measure(args[0], r.limits.Memory-r.memory, "a string")
	if err != nil {
		return nil, err
	}
	if err := r.build(size); err != nil {
		return nil, err
	}
	raw, err := Encode(args[0])
	return string(raw), err
}
