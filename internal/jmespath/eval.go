package jmespath

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Limits bounds one run. Zero is the default for each.
type Limits struct {
	// Steps is how much work a run does: values visited and compared.
	Steps int
	// Memory is how many bytes of new values a run builds, those it goes on
	// to drop included.
	Memory int64
	// Result is how many bytes the result is as compact JSON.
	Result int64
}

// The default limits.
const (
	DefaultSteps  = 20_000_000
	DefaultMemory = 64 << 20
	DefaultResult = 10 << 20
)

// The memory a value is charged as: a slot of a list, an entry of an object.
const (
	listSlot    = 16
	objectEntry = 64
)

// textPerStep is how many bytes of text one step covers.
const textPerStep = 64

// checkEvery is how many steps go by between looks at the context.
const checkEvery = 4096

// ErrLimit is a run stopped at one of its limits.
var ErrLimit = errors.New("it does more than one call allows")

// Decode reads JSON with its numbers as written, the form Search gives back
// whole numbers past 2^53 from.
func Decode(raw []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("reading JSON: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("reading JSON: there is more after the value")
	}
	return v, nil
}

// Encode writes a result as compact JSON, with <, > and & as they are.
func Encode(v any) ([]byte, error) {
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, fmt.Errorf("writing JSON: %w", err)
	}
	return bytes.TrimSuffix(out.Bytes(), []byte("\n")), nil
}

// Search runs the expression over data: a value Decode or encoding/json gave.
// It returns the result and its size in bytes as compact JSON. The data is not
// changed, and the result may share parts of it.
func (e *Expression) Search(ctx context.Context, data any, limits Limits) (result any, size int64, err error) {
	return e.runOn(&run{ctx: ctx, limits: withDefaults(limits)}, data)
}

// runOn evaluates the expression over data within r's limits and measures
// the result, for Search and SearchReads.
func (e *Expression) runOn(r *run, data any) (result any, size int64, err error) {
	if result, err = e.root.eval(r, data); err == nil {
		size, err = r.measure(result, r.limits.Result, "a result")
	}
	if err != nil {
		return nil, 0, fmt.Errorf("expression %s: %w", quoted(e.source), err)
	}
	return result, size, nil
}

func withDefaults(l Limits) Limits {
	if l.Steps <= 0 {
		l.Steps = DefaultSteps
	}
	if l.Memory <= 0 {
		l.Memory = DefaultMemory
	}
	if l.Result <= 0 {
		l.Result = DefaultResult
	}
	return l
}

// run is one evaluation and what it has used.
type run struct {
	ctx    context.Context
	limits Limits
	steps  int
	memory int64
	looked int
	// reads records the fields read from objects; nil records nothing.
	reads *Reads
}

// step charges n steps.
func (r *run) step(n int) error {
	if r.steps += n; r.steps > r.limits.Steps {
		return fmt.Errorf("more than %d steps: %w", r.limits.Steps, ErrLimit)
	}
	if r.looked += n; r.looked >= checkEvery {
		r.looked = 0
		if err := r.ctx.Err(); err != nil {
			return fmt.Errorf("stopped: %w", err)
		}
	}
	return nil
}

// digitsPerStep is how many digits of a number one step reads.
const digitsPerStep = 8

// read charges reading numbers as values: one can be as long as the body.
func (r *run) read(numbers ...any) error {
	steps := len(numbers)
	for _, v := range numbers {
		n, _ := v.(json.Number)
		steps += len(n) / digitsPerStep
	}
	return r.step(steps)
}

// build charges a new value of n bytes, before it is made.
func (r *run) build(n int64) error {
	if r.memory += n; r.memory > r.limits.Memory {
		return fmt.Errorf("more than %d bytes of values built: %w", r.limits.Memory, ErrLimit)
	}
	return nil
}

// null is JSON's null: what a step gives for data of another shape.
var null any

func (identity) eval(r *run, current any) (any, error) { return current, r.step(1) }

func (n field) eval(r *run, current any) (any, error) {
	obj, isObject := current.(map[string]any)
	if isObject && r.reads != nil {
		r.reads.saw(n.name, obj)
	}
	return obj[n.name], r.step(1)
}

func (n index) eval(r *run, current any) (any, error) {
	items, _ := current.([]any)
	at := n.at
	if at < 0 {
		at += len(items)
	}
	if at < 0 || at >= len(items) {
		return null, r.step(1)
	}
	return items[at], r.step(1)
}

func (n slice) eval(r *run, current any) (any, error) {
	items, ok := current.([]any)
	if !ok {
		return null, r.step(1)
	}
	start, stop := n.bounds(len(items))
	out := []any{}
	for at, left := start, n.count(start, stop); left > 0; at, left = at+n.step, left-1 {
		if err := r.appending(&out, items[at]); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// count is how many items there are from start towards stop.
func (n slice) count(start, stop int) int {
	apart, step := stop-start, n.step
	if step < 0 {
		apart, step = -apart, -step
	}
	if apart <= 0 {
		return 0
	}
	return 1 + (apart-1)/step
}

// bounds is where a slice of n items starts and stops.
func (n slice) bounds(length int) (start, stop int) {
	low, high := 0, length
	if n.step < 0 {
		low, high = -1, length-1
	}
	clamp := func(v *int, absent int) int {
		if v == nil {
			return absent
		}
		at := *v
		if at < 0 {
			at += length
		}
		return max(low, min(at, high))
	}
	if n.step < 0 {
		return clamp(n.start, high), clamp(n.stop, low)
	}
	return clamp(n.start, low), clamp(n.stop, high)
}

// appending adds an item to a list being built, and charges it.
func (r *run) appending(out *[]any, v any) error {
	if err := r.step(1); err != nil {
		return err
	}
	if err := r.build(listSlot); err != nil {
		return err
	}
	*out = append(*out, v)
	return nil
}

func (n literal) eval(r *run, _ any) (any, error) { return n.value, r.step(1) }

func (n chain) eval(r *run, current any) (any, error) {
	left, err := n.left.eval(r, current)
	if err != nil {
		return nil, err
	}
	return n.right.eval(r, left)
}

func (n each) eval(r *run, current any) (any, error) {
	left, err := n.left.eval(r, current)
	if err != nil {
		return nil, err
	}
	items, ok := left.([]any)
	if !ok {
		return null, nil
	}
	return r.project(items, n.cond, n.right)
}

func (n eachValue) eval(r *run, current any) (any, error) {
	left, err := n.left.eval(r, current)
	if err != nil {
		return nil, err
	}
	obj, ok := left.(map[string]any)
	if !ok {
		return null, nil
	}
	values, err := r.values(obj)
	if err != nil {
		return nil, err
	}
	return r.project(values, nil, n.right)
}

// values is an object's values, in the order of their names.
func (r *run) values(obj map[string]any) ([]any, error) {
	names, err := r.names(obj)
	if err != nil {
		return nil, err
	}
	out := make([]any, len(names))
	for i, name := range names {
		out[i] = obj[name]
	}
	return out, r.build(int64(len(out)) * listSlot)
}

// names is an object's names, sorted.
func (r *run) names(obj map[string]any) ([]string, error) {
	if err := r.step(sortSteps(len(obj))); err != nil {
		return nil, err
	}
	if err := r.build(int64(len(obj)) * listSlot); err != nil {
		return nil, err
	}
	return slices.Sorted(maps.Keys(obj)), nil
}

// project runs right over each item cond holds for, leaving the nulls out.
func (r *run) project(items []any, cond, right node) (any, error) {
	out := []any{}
	for _, item := range items {
		keep, err := r.holds(cond, item)
		if err != nil {
			return nil, err
		}
		if !keep {
			continue
		}
		v, err := right.eval(r, item)
		if err != nil {
			return nil, err
		}
		if v == nil {
			continue
		}
		if err := r.appending(&out, v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// holds reports whether cond is true of item. No condition holds for every
// item, which still costs a step.
func (r *run) holds(cond node, item any) (bool, error) {
	if cond == nil {
		return true, r.step(1)
	}
	v, err := cond.eval(r, item)
	return isTrue(v), err
}

func (n flatten) eval(r *run, current any) (any, error) {
	left, err := n.left.eval(r, current)
	if err != nil {
		return nil, err
	}
	items, ok := left.([]any)
	if !ok {
		return null, nil
	}
	out := []any{}
	for _, item := range items {
		inner, ok := item.([]any)
		if !ok {
			inner = []any{item}
		}
		if err := r.step(1 + len(inner)); err != nil {
			return nil, err
		}
		if err := r.build(int64(len(inner)) * listSlot); err != nil {
			return nil, err
		}
		out = append(out, inner...)
	}
	return out, nil
}

func (n list) eval(r *run, current any) (any, error) {
	if current == nil {
		return null, nil
	}
	out := make([]any, 0, len(n.items))
	for _, item := range n.items {
		v, err := item.eval(r, current)
		if err != nil {
			return nil, err
		}
		if err := r.appending(&out, v); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func (n object) eval(r *run, current any) (any, error) {
	if current == nil {
		return null, nil
	}
	if err := r.build(int64(len(n.keys)) * objectEntry); err != nil {
		return nil, err
	}
	out := make(map[string]any, len(n.keys))
	for i, value := range n.values {
		v, err := value.eval(r, current)
		if err != nil {
			return nil, err
		}
		out[n.keys[i]] = v
	}
	return out, r.step(len(n.keys))
}

func (n or) eval(r *run, current any) (any, error) {
	left, err := n.left.eval(r, current)
	if err != nil || isTrue(left) {
		return left, err
	}
	return n.right.eval(r, current)
}

func (n and) eval(r *run, current any) (any, error) {
	left, err := n.left.eval(r, current)
	if err != nil || !isTrue(left) {
		return left, err
	}
	return n.right.eval(r, current)
}

func (n not) eval(r *run, current any) (any, error) {
	v, err := n.of.eval(r, current)
	return !isTrue(v), err
}

// isTrue is false for null, false, and an empty string, list or object.
func isTrue(v any) bool {
	switch v := v.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	}
	return true
}

func (n compare) eval(r *run, current any) (any, error) {
	left, err := n.left.eval(r, current)
	if err != nil {
		return nil, err
	}
	right, err := n.right.eval(r, current)
	if err != nil {
		return nil, err
	}
	if n.op == tEQ || n.op == tNE {
		same, err := r.equal(left, right)
		return same == (n.op == tEQ), err
	}
	if err := r.read(left, right); err != nil {
		return nil, err
	}
	// An order is of numbers alone; of anything else it is null.
	if !isNumber(left) || !isNumber(right) {
		return null, nil
	}
	return inOrder(n.op, compareNumbers(left, right)), nil
}

// inOrder reports whether op holds of two numbers compared as order.
func inOrder(op kind, order int) bool {
	switch op {
	case tLT:
		return order < 0
	case tLTE:
		return order <= 0
	case tGT:
		return order > 0
	default:
		return order >= 0
	}
}

// equal compares two values whole.
func (r *run) equal(a, b any) (bool, error) {
	if err := r.step(1); err != nil || typeOf(a) != typeOf(b) {
		return false, err
	}
	switch a := a.(type) {
	case string:
		return a == b, r.step(len(a) / textPerStep)
	case []any:
		l, _ := b.([]any)
		return r.equalLists(a, l)
	case map[string]any:
		m, _ := b.(map[string]any)
		return r.equalObjects(a, m)
	case nil, bool:
		return a == b, nil
	}
	return compareNumbers(a, b) == 0, r.read(a, b)
}

func (r *run) equalLists(a, b []any) (bool, error) {
	if len(a) != len(b) {
		return false, nil
	}
	for i := range a {
		if ok, err := r.equal(a[i], b[i]); !ok || err != nil {
			return false, err
		}
	}
	return true, nil
}

func (r *run) equalObjects(a, b map[string]any) (bool, error) {
	if len(a) != len(b) {
		return false, nil
	}
	for name, v := range a {
		other, ok := b[name]
		if !ok {
			return false, nil
		}
		if ok, err := r.equal(v, other); !ok || err != nil {
			return false, err
		}
	}
	return true, nil
}

func (n call) eval(r *run, current any) (any, error) {
	if err := r.step(1); err != nil {
		return nil, err
	}
	args := make([]any, len(n.args))
	for i, arg := range n.args {
		if _, ok := arg.(reference); ok {
			args[i] = arg
			continue
		}
		v, err := arg.eval(r, current)
		if err != nil {
			return nil, err
		}
		if want := n.fn.param(i); !want.accepts(v) {
			return nil, fmt.Errorf("function %s() takes %s as argument %d, not %s", n.fn.name, want, i+1, typeName(v))
		}
		args[i] = v
	}
	out, err := n.fn.run(r, args)
	if err != nil {
		return nil, fmt.Errorf("function %s(): %w", n.fn.name, err)
	}
	return out, nil
}

// eval of a reference is never asked for: a function runs what it holds.
func (reference) eval(*run, any) (any, error) {
	return nil, errors.New("an expression (&name) is not a value")
}

// Numbers are read as decimal, into 64 bits.
const (
	decimal    = 10
	numberBits = 64
)

func isNumber(v any) bool { return typeOf(v) == isNum }

// toFloat is a number as a float64; one past it is infinite.
func toFloat(v any) float64 {
	switch v := v.(type) {
	case float64:
		return v
	case json.Number:
		f, _ := strconv.ParseFloat(string(v), numberBits)
		return f
	}
	return 0
}

// compareNumbers orders two numbers, whole ones exactly.
func compareNumbers(a, b any) int {
	x, xOK := whole(a)
	y, yOK := whole(b)
	if xOK && yOK {
		return compareOrdered(x, y)
	}
	return compareOrdered(toFloat(a), toFloat(b))
}

func compareOrdered[T int64 | float64](a, b T) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func whole(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	i, err := strconv.ParseInt(string(n), decimal, numberBits)
	return i, err == nil
}

// measure is the size of v as compact JSON, as Encode writes it. A
// value v holds in two places is counted in both. It stops past most.
func (r *run) measure(v any, most int64, what string) (int64, error) {
	var size int64
	err := r.addSize(v, &size, most)
	if errors.Is(err, errPastMost) {
		return 0, fmt.Errorf("makes %s of more than %d bytes: %w", what, most, ErrLimit)
	}
	return size, err
}

var errPastMost = errors.New("past the most")

func (r *run) addSize(v any, size *int64, most int64) error {
	const empty, separators = 2, 1 // the brackets; a comma after each item but the last
	switch v := v.(type) {
	case []any:
		*size += empty + int64(max(len(v)-1, 0))
		for _, item := range v {
			if err := r.addSize(item, size, most); err != nil {
				return err
			}
		}
	case map[string]any:
		*size += empty + int64(max(len(v)-1, 0))
		for name, item := range v {
			*size += textSize(name) + separators
			if err := r.addSize(item, size, most); err != nil {
				return err
			}
		}
	default:
		return r.addLeaf(v, size, most)
	}
	return r.sized(1, *size, most)
}

// addLeaf adds the size of a value that holds no others.
func (r *run) addLeaf(v any, size *int64, most int64) error {
	steps := 1
	if text, ok := v.(string); ok {
		*size += textSize(text)
		steps += len(text) / textPerStep
	} else {
		*size += scalarSize(v)
	}
	return r.sized(steps, *size, most)
}

// sized charges the steps a value took to measure, and stops past most.
func (r *run) sized(steps int, size, most int64) error {
	if size > most {
		return errPastMost
	}
	return r.step(steps)
}

func scalarSize(v any) int64 {
	switch v := v.(type) {
	case nil:
		return int64(len("null"))
	case json.Number:
		return int64(len(v))
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return 0
	}
	return int64(len(raw))
}

// textSize is the size of s as a JSON string, escapes included.
func textSize(s string) int64 {
	const quotes, short, long = 2, 1, 5 // what an escape adds to its one byte
	size := int64(len(s)) + quotes
	for i := range len(s) {
		switch c := s[i]; {
		case strings.IndexByte("\"\\\n\r\t\b\f", c) >= 0:
			size += short
		case c < ' ':
			size += long
		}
	}
	// U+2028 and U+2029 are three bytes written as six.
	const separator = 3
	return size + separator*int64(strings.Count(s, "\u2028")+strings.Count(s, "\u2029"))
}

// finite refuses a number JSON cannot hold.
func finite(f float64) (any, error) {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return nil, errors.New("the answer is not a number JSON holds")
	}
	return f, nil
}
