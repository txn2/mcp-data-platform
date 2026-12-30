package attribute

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The tests a filter makes of a value.
const (
	OpIs       = "is"
	OpContains = "contains"
	OpBefore   = "before"
	OpAfter    = "after"
	OpBetween  = "between"
	OpSet      = "set"
	OpNotSet   = "not_set"
	// opID is an address naming a stored value by its id.
	opID = "id"
)

// maxTerms is the most attributes one filter tests.
const maxTerms = 10

// Test is one attribute's test in the form a store runs it.
type Test struct {
	AttributeID string
	Type        string
	// Equal are the stored forms a value equals one of.
	Equal []string
	// Contains is lowercased text a value contains; for a long text, its words.
	Contains string
	// From and To bound a date or a number. Open leaves the bound itself out.
	From, To string
	Open     bool
	Currency string
}

// Term is one attribute a filter tests, with who may see it decided.
type Term struct {
	group Group
	attr  Attribute
	op    string
	test  Test
}

// Name is the attribute's name: client-project.billing-code.
func (t Term) Name() string { return name(&t.group, &t.attr) }

// Label is the attribute's label.
func (t Term) Label() string { return t.attr.Label }

// On reports whether items of kind can hold the attribute.
func (t Term) On(kind string) bool { return t.group.appliesTo(kind) }

// ManagersOnly reports whether only the people who manage an item read it.
func (t Term) ManagersOnly() bool { return t.attr.managersOnly() }

// Refused is the answer to a filter on an attribute the caller may not filter
// a list by, in the words used for one that does not exist.
func (t Term) Refused() error { return errNoFilter(t.Name()) }

// condition is a filter's test as a caller writes it.
type condition struct {
	Op    string `json:"op"`
	Value any    `json:"value"`
	From  any    `json:"from"`
	To    any    `json:"to"`
}

// errNoFilter refuses a filter in the same words whether the attribute does not
// exist or is one the caller may not see.
func errNoFilter(named string) error {
	return refused(fmt.Sprintf("%s is not an attribute you can filter by; manage_project command=attributes lists them", sent(named)))
}

// Filter reads a caller's attribute filter: an object of tests by attribute,
// or the same object as a string of JSON. A test is a value, a list of values
// any of which matches, or {"op": "after", "value": ...}.
func (s *Service) Filter(ctx context.Context, who Who, raw json.RawMessage) ([]Term, error) {
	m, err := object(raw, "attributes is an object of filters by attribute, such as {\"client-project.billing-code\": \"ACME-2041\"}")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(m))
	for k := range m {
		names = append(names, k)
	}
	slices.Sort(names)
	conds := make([]namedCondition, 0, len(names))
	for _, n := range names {
		c, err := conditionOf(n, m[n])
		if err != nil {
			return nil, err
		}
		conds = append(conds, namedCondition{n, c})
	}
	return s.terms(ctx, who, conds)
}

type namedCondition struct {
	name string
	condition
}

// conditionOf reads a test: an object with an op, or a value to equal.
func conditionOf(named string, v any) (condition, error) {
	m, isMap := v.(map[string]any)
	if !isMap || m["op"] == nil {
		return condition{Op: OpIs, Value: v}, nil
	}
	op, _ := m["op"].(string)
	for k := range m {
		if !slices.Contains([]string{"op", "value", "from", "to"}, k) {
			return condition{}, refused(fmt.Sprintf("%s: a test takes op, value, from and to", sent(named)))
		}
	}
	return condition{Op: op, Value: m["value"], From: m["from"], To: m["to"]}, nil
}

// object reads a JSON object, or a string holding one. An absent one is empty.
func object(raw json.RawMessage, says string) (map[string]any, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return map[string]any{}, nil
	}
	v, err := decoded(raw)
	if err != nil {
		return nil, refused(says)
	}
	if text, isText := v.(string); isText {
		if strings.TrimSpace(text) == "" {
			return map[string]any{}, nil
		}
		if v, err = decoded(json.RawMessage(text)); err != nil {
			return nil, refused(says)
		}
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, refused(says)
	}
	return m, nil
}

// Address reads the filters of a portal address, each written
// <group>.<attribute>:<op>:<value>: "client-project.billing-code:is:ACME-2041",
// "client-project.start:between:2026-01-01..2026-02-01",
// "client-project.email:id:atv_91b2". An attribute whose values stay out of
// addresses is tested by a stored value's id, or for holding one at all: a
// range's bounds say a value as well as the value does.
func (s *Service) Address(ctx context.Context, who Who, parts []string) ([]Term, error) {
	conds := make([]namedCondition, 0, len(parts))
	for _, p := range parts {
		named, rest, _ := strings.Cut(p, ":")
		op, value, _ := strings.Cut(rest, ":")
		c := condition{Op: op, Value: value}
		if op == OpBetween {
			from, to, _ := strings.Cut(value, "..")
			c = condition{Op: op, From: from, To: to}
		}
		if op == OpIs {
			c.Value = splitValues(value)
		}
		conds = append(conds, namedCondition{named, c})
	}
	terms, err := s.terms(ctx, who, conds)
	if err != nil {
		return nil, err
	}
	for i, t := range terms {
		if t.attr.byID() && !slices.Contains([]string{opID, OpSet, OpNotSet}, conds[i].Op) {
			return nil, refused("an address names this attribute's value by its id")
		}
	}
	return terms, nil
}

// splitValues reads the options an address lists, separated by "|".
func splitValues(v string) any {
	if !strings.Contains(v, "|") {
		return v
	}
	out := []any{}
	for one := range strings.SplitSeq(v, "|") {
		out = append(out, one)
	}
	return out
}

// terms checks each test against its attribute, in the order given.
func (s *Service) terms(ctx context.Context, who Who, conds []namedCondition) ([]Term, error) {
	if len(conds) == 0 {
		return []Term{}, nil
	}
	if len(conds) > maxTerms {
		return nil, refused(fmt.Sprintf("a filter tests at most %d attributes", maxTerms))
	}
	groups, err := s.Repo.Groups(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]Term, 0, len(conds))
	for _, c := range conds {
		t, err := s.term(ctx, who, groups, c)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (s *Service) term(ctx context.Context, who Who, groups []Group, c namedCondition) (Term, error) {
	g, a, err := s.filterable(ctx, who, groups, c.name)
	if err != nil {
		return Term{}, err
	}
	if c.Op == opID {
		if c.condition, err = s.byValueID(ctx, a, c.Value); err != nil {
			return Term{}, err
		}
	}
	t, err := test(a, c.condition)
	if err != nil {
		return Term{}, err
	}
	return Term{group: *g, attr: *a, op: c.Op, test: t}, nil
}

// filterable is the attribute a filter names, refused alike when there is none
// and when who may not see it.
func (s *Service) filterable(ctx context.Context, who Who, groups []Group, named string) (*Group, *Attribute, error) {
	groupKey, key, _ := strings.Cut(named, ".")
	g := group(groups, groupKey)
	if g == nil || (who.External && !who.Admin) {
		return nil, nil, errNoFilter(named)
	}
	a := g.attribute(key)
	if a == nil {
		return nil, nil, errNoFilter(named)
	}
	if a.managersOnly() {
		manages, err := s.managesOne(ctx, who, g)
		if err != nil {
			return nil, nil, err
		}
		if !manages {
			return nil, nil, errNoFilter(named)
		}
	}
	return g, a, nil
}

// byValueID is the test for the values equal to a stored one. An id that names
// nothing of the attribute's matches nothing: the answer says no more.
func (s *Service) byValueID(ctx context.Context, a *Attribute, id any) (condition, error) {
	if a.Type == TypeLongText {
		return condition{}, errByWords(a)
	}
	named, _ := id.(string)
	e, err := s.Repo.Entry(ctx, named)
	if errors.Is(err, ErrNotFound) || (err == nil && e.AttributeID != a.ID) {
		return condition{Op: opID}, nil
	}
	if err != nil {
		return condition{}, err
	}
	return condition{Op: opID, Value: *e}, nil
}

// errByWords refuses comparing a long text whole.
func errByWords(a *Attribute) error {
	return refused(a.Label + " is found by its words: use op contains")
}

// test is a condition in the form the store runs it.
func test(a *Attribute, c condition) (Test, error) {
	t := Test{AttributeID: a.ID, Type: a.Type}
	switch c.Op {
	case OpSet, OpNotSet:
		return t, nil
	case opID:
		if e, ok := c.Value.(Entry); ok {
			return equalTo(t, e), nil
		}
		t.Equal = []string{}
		return t, nil
	case OpIs:
		return testIs(a, t, c.Value)
	case OpContains:
		return testContains(a, t, c.Value)
	case OpBefore, OpAfter, OpBetween:
		return testBounds(a, t, c)
	}
	return Test{}, refused(fmt.Sprintf("%s: a filter's op is one of %s", a.Label,
		strings.Join([]string{OpIs, OpContains, OpBefore, OpAfter, OpBetween, OpSet, OpNotSet}, ", ")))
}

// equalTo is the test for a stored entry's own value.
func equalTo(t Test, e Entry) Test {
	if e.Number != "" {
		t.Equal, t.From, t.To, t.Currency = nil, e.Number, e.Number, e.Currency
		return t
	}
	t.Equal = []string{e.Match(t.Type)}
	return t
}

// numeric are the types compared as numbers, ordered those with an order.
var (
	numeric = []string{TypeWhole, TypeNumber, TypeMoney, TypeDuration}
	ordered = append([]string{TypeDate}, numeric...)
	textual = []string{TypeText, TypeLongText, TypeEmail, TypeLink}
)

func testIs(a *Attribute, t Test, v any) (Test, error) {
	if a.Type == TypeLongText {
		return Test{}, errByWords(a)
	}
	list, several := v.([]any)
	if !several {
		list = []any{v}
	}
	t.Equal = []string{}
	for _, one := range list {
		if empty(one) {
			return Test{}, refused(a.Label + ": a filter names a value")
		}
		e, err := sought(a, one)
		if err != nil {
			return Test{}, err
		}
		if slices.Contains(numeric, a.Type) {
			if len(list) > 1 {
				return Test{}, refused(a.Label + " is filtered by one value, or between two")
			}
			return equalTo(t, e), nil
		}
		t.Equal = append(t.Equal, e.Match(a.Type))
	}
	return t, nil
}

// sought is a value a filter looks for, read as the attribute's type. A
// retired option is found too.
func sought(a *Attribute, v any) (Entry, error) {
	if a.Type == TypeChoice {
		s, _ := scalar(v)
		o := a.option(s)
		if o == nil {
			return Entry{}, refused(fmt.Sprintf("%s is one of: %s", a.Label, offered(a)))
		}
		return Entry{Text: o.ID}, nil
	}
	return parse(a, v, nil)
}

func testContains(a *Attribute, t Test, v any) (Test, error) {
	s, _ := scalar(v)
	if !slices.Contains(textual, a.Type) {
		return Test{}, refused(a.Label + " is filtered by its value, not by text it contains")
	}
	if s == "" {
		return Test{}, refused(a.Label + ": a filter names the text to find")
	}
	t.Contains = strings.ToLower(s)
	return t, nil
}

func testBounds(a *Attribute, t Test, c condition) (Test, error) {
	if !slices.Contains(ordered, a.Type) {
		return Test{}, refused(a.Label + " has no order: filter it by its value")
	}
	from, to := c.From, c.To
	switch c.Op {
	case OpAfter:
		from, to, t.Open = c.Value, nil, true
	case OpBefore:
		from, to, t.Open = nil, c.Value, true
	}
	if empty(from) && empty(to) {
		return Test{}, refused(a.Label + ": a filter names the date or the number to compare with")
	}
	var err error
	if t.From, err = bound(a, &t, from); err != nil {
		return Test{}, err
	}
	if t.To, err = bound(a, &t, to); err != nil {
		return Test{}, err
	}
	return t, nil
}

// bound is one end of a range, "" when it is open-ended. An amount's currency
// is the test's: an amount is compared with amounts of its own currency.
func bound(a *Attribute, t *Test, v any) (string, error) {
	if empty(v) {
		return "", nil
	}
	e, err := parse(a, v, nil)
	if err != nil {
		return "", err
	}
	if t.Currency != "" && e.Currency != t.Currency {
		return "", refused(a.Label + ": both amounts are in one currency")
	}
	t.Currency = e.Currency
	return e.Text + e.Number, nil
}

// OneValue reports whether the term looks for one value, so what it found
// shows the value.
func (t Term) OneValue() bool {
	return t.op == opID || (t.op == OpIs && len(t.test.Equal) <= 1)
}
