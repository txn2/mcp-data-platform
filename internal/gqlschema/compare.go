package gqlschema

import (
	"fmt"
	"slices"
	"strings"

	"github.com/vektah/gqlparser/v2/ast"
)

// Snapshot is a schema with the operations a connection reads out of it.
type Snapshot struct {
	Schema     *Schema
	Operations []Operation
}

// Difference is what one schema changed from another (#3465).
type Difference struct {
	Added, Removed []Operation
	Changed        []ChangedOperation
}

// ChangedOperation is an operation both schemas have, with what is different,
// each a sentence for a person.
type ChangedOperation struct {
	Operation
	What []string
}

// Compare says what next changed from prev. An operation is changed when its
// values, the input types they are made of, or the fields of its answer's own
// type are different. A change deeper in the answer is not looked for: in most
// schemas every type is reached from every operation.
func Compare(prev, next Snapshot) Difference {
	before := byID(prev.Operations)
	after := byID(next.Operations)
	c := comparer{prev: prev.Schema.types(), next: next.Schema.types(), inputs: map[string][]string{}}
	var out Difference
	for _, op := range next.Operations {
		old, ok := before[op.ID]
		if !ok {
			out.Added = append(out.Added, op)
			continue
		}
		if what := c.changes(old, op); len(what) > 0 {
			out.Changed = append(out.Changed, ChangedOperation{Operation: op, What: what})
		}
	}
	for _, op := range prev.Operations {
		if _, ok := after[op.ID]; !ok {
			out.Removed = append(out.Removed, op)
		}
	}
	return out
}

func byID(ops []Operation) map[string]Operation {
	out := make(map[string]Operation, len(ops))
	for _, op := range ops {
		out[op.ID] = op
	}
	return out
}

func (s *Schema) types() map[string]*ast.Definition {
	if s == nil || s.ast == nil {
		return nil
	}
	return s.ast.Types
}

type comparer struct {
	prev, next map[string]*ast.Definition
	// inputs is what changed in an input type and the ones inside it, so that
	// a type many operations take is compared once.
	inputs map[string][]string
}

func (c comparer) changes(old, op Operation) []string {
	what := c.arguments(old.Arguments, op.Arguments)
	if old.ReturnType != op.ReturnType {
		what = append(what, fmt.Sprintf("it gives back %s, before %s", op.ReturnType, old.ReturnType))
	} else {
		what = append(what, c.fields(named(op.ReturnType))...)
	}
	if op.Deprecated && !old.Deprecated {
		what = append(what, "it is marked as outdated")
	}
	return what
}

func (c comparer) arguments(old, now []Argument) []string {
	var what []string
	before := map[string]Argument{}
	for _, a := range old {
		before[a.Name] = a
	}
	for _, a := range now {
		b, ok := before[a.Name]
		delete(before, a.Name)
		switch {
		case !ok:
			what = append(what, added(a))
		case a.Required && !b.Required:
			what = append(what, fmt.Sprintf("“%s” is needed now", a.Name))
		case a.Type != b.Type:
			what = append(what, fmt.Sprintf("“%s” is %s, before %s", a.Name, a.Type, b.Type))
		default:
			what = append(what, c.input(named(a.Type), a.Name)...)
		}
	}
	for _, b := range old {
		if _, gone := before[b.Name]; gone {
			what = append(what, fmt.Sprintf("“%s” is gone", b.Name))
		}
	}
	return what
}

func added(a Argument) string {
	if a.Required {
		return fmt.Sprintf("“%s” is new and needed", a.Name)
	}
	return fmt.Sprintf("“%s” is new", a.Name)
}

// input is what changed inside the input type a value is made of.
func (c comparer) input(name, argument string) []string {
	changed, ok := c.inputs[name]
	if !ok {
		c.inputs[name] = nil // a type that holds itself is looked at once
		changed = c.inputChanges(name)
		c.inputs[name] = changed
	}
	out := make([]string, len(changed))
	for i, w := range changed {
		out[i] = fmt.Sprintf("in “%s”: %s", argument, w)
	}
	return out
}

func (c comparer) inputChanges(name string) []string {
	old, now := c.prev[name], c.next[name]
	if old == nil || now == nil {
		return nil
	}
	if now.Kind == ast.Enum {
		return enumChanges(old, now)
	}
	if now.Kind != ast.InputObject {
		return nil
	}
	return c.arguments(inputFields(old), inputFields(now))
}

func inputFields(def *ast.Definition) []Argument {
	out := make([]Argument, len(def.Fields))
	for i, f := range def.Fields {
		out[i] = Argument{Name: f.Name, Type: f.Type.String(), Required: f.Type.NonNull && f.DefaultValue == nil}
	}
	return out
}

func enumChanges(old, now *ast.Definition) []string {
	var what []string
	for _, v := range old.EnumValues {
		if now.EnumValues.ForName(v.Name) == nil {
			what = append(what, fmt.Sprintf("the choice %s is gone", v.Name))
		}
	}
	for _, v := range now.EnumValues {
		if old.EnumValues.ForName(v.Name) == nil {
			what = append(what, fmt.Sprintf("the choice %s is new", v.Name))
		}
	}
	return what
}

// fields is what changed in the fields of the type an operation gives back. A
// new field breaks nothing and is not named.
func (c comparer) fields(name string) []string {
	old, now := c.prev[name], c.next[name]
	if old == nil || now == nil || (now.Kind != ast.Object && now.Kind != ast.Interface) {
		return nil
	}
	var what []string
	for _, f := range old.Fields {
		if strings.HasPrefix(f.Name, "__") {
			continue
		}
		g := now.Fields.ForName(f.Name)
		switch {
		case g == nil:
			what = append(what, fmt.Sprintf("“%s” was removed from the answer", f.Name))
		case g.Type.String() != f.Type.String():
			what = append(what, fmt.Sprintf("“%s” of the answer is %s, before %s", f.Name, g.Type, f.Type))
		}
	}
	return what
}

// named is the type inside lists and marks of being needed.
func named(rendered string) string { return strings.Trim(rendered, "[]!") }

// Uses reports whether a text calls the operation: every part of its name is
// in it as a word, and a name that is an ordinary word stands where a call or
// code puts one, so that a sentence with the word "notes" calls nothing.
func (o Operation) Uses(text string) bool {
	last := len(o.Path) - 1
	if last < 0 {
		return false
	}
	for _, part := range o.Path[:last] {
		if !hasWord(text, part, false) {
			return false
		}
	}
	name := o.Path[last]
	return hasWord(text, name, strings.ToLower(name) == name && !strings.Contains(name, "_"))
}

// hasWord looks for a whole word, in a call when asCode: before a parenthesis
// or a brace, or between quotes or backticks.
func hasWord(text, word string, asCode bool) bool {
	for from := 0; ; {
		i := strings.Index(text[from:], word)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(word)
		from = end
		if start > 0 && isWord(text[start-1]) || end < len(text) && isWord(text[end]) {
			continue
		}
		if !asCode || calls(text[end:]) || quoted(text, start, end) {
			return true
		}
	}
}

func isWord(b byte) bool {
	return b == '_' || b >= '0' && b <= '9' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

func calls(after string) bool {
	after = strings.TrimLeft(after, " \t\r\n")
	return after != "" && (after[0] == '(' || after[0] == '{')
}

func quoted(text string, start, end int) bool {
	return start > 0 && end < len(text) && slices.Contains([]byte("`\"'"), text[start-1]) && text[end] == text[start-1] ||
		start > 0 && text[start-1] == ':'
}
