package projectlist

import (
	"cmp"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/duration"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// attrPrefix starts the name of an attribute as a filter and an order.
const attrPrefix = "a:"

// filterLed is the filter and the order by who leads a project.
const filterLed = "led"

// sortOpened is the order by when the reader last opened a project.
const sortOpened = "opened"

// Column is an attribute the list can be filtered and sorted by.
type Column struct {
	// Name is the filter and the order: f.a:<group>.<attribute>.
	Name  string `json:"name" example:"a:client-project.billing-code"`
	Label string `json:"label" example:"Billing code"`
	Group string `json:"group" example:"Client project"`
	Type  string `json:"type" example:"text"`
	// Range is an attribute whose filter also takes two ends, as 100..200,
	// either of them left out, and for an amount the currency: 100..200..USD.
	Range       bool   `json:"range,omitempty"`
	Unit        string `json:"unit,omitempty" example:"km"`
	Currency    string `json:"currency,omitempty" example:"USD"`
	ShowInLists bool   `json:"show_in_lists,omitempty"`
	// Held is how many projects of the reader's have a value they see.
	Held int `json:"held" example:"14"`

	// byID is an attribute whose values an address never holds: a filter names
	// one by its id.
	byID bool
	// ids is, for each such value, the id that stands for it, and same the
	// one that stands for each id.
	ids, same map[string]string
	// labels are the words for each value that is not its own.
	labels map[string]string
}

// ranged are the types a filter takes two ends for.
var ranged = []string{attribute.TypeDate, attribute.TypeWhole, attribute.TypeNumber, attribute.TypeMoney, attribute.TypeDuration}

// columns are the attributes of defs, with what rows hold of them.
func columns(defs []attribute.Group, rows []Row) []*Column {
	out := []*Column{}
	for _, g := range defs {
		for i := range g.Attributes {
			a := &g.Attributes[i]
			if a.Type == attribute.TypeLongText {
				continue
			}
			c := &Column{
				Name: attrPrefix + g.Key + "." + a.Key, Label: a.Label, Group: g.Label, Type: a.Type,
				Range: slices.Contains(ranged, a.Type), Unit: a.Unit, Currency: a.Currency, ShowInLists: a.ShowInLists,
				ids: map[string]string{}, same: map[string]string{}, labels: map[string]string{},
			}
			c.byID = a.Type == attribute.TypeEmail || a.Type == attribute.TypePhone || a.Visibility != attribute.Readers
			c.learn(rows)
			out = append(out, c)
		}
	}
	return out
}

// learn reads the words of the column's values and how many projects have one.
func (c *Column) learn(rows []Row) {
	held := []attribute.ValueView{}
	for i := range rows {
		if v := rows[i].view(c.Name); v != nil && len(v.Values) > 0 {
			c.Held++
			held = append(held, v.Values...)
		}
	}
	for _, x := range held {
		c.stand(x)
	}
	for _, x := range held {
		key := c.key(x)
		c.same[x.ID] = key
		if key != "" && key != x.Text {
			c.labels[key] = x.Text
		}
	}
}

// stand lets the first id of a value the filter names by id stand for all the
// same ones.
func (c *Column) stand(x attribute.ValueView) {
	if x.Hidden || !c.byID {
		return
	}
	same := strings.ToLower(x.Text)
	if at, ok := c.ids[same]; !ok || x.ID < at {
		c.ids[same] = x.ID
	}
}

// key is a value as the filter names it.
func (c *Column) key(x attribute.ValueView) string {
	switch {
	case x.Hidden:
		return ""
	case c.byID:
		return c.ids[strings.ToLower(x.Text)]
	case c.Type == attribute.TypeMoney:
		if m, ok := x.Value.(attribute.Amount); ok {
			return m.Amount.String() + " " + m.Currency
		}
	case c.Type == attribute.TypeChoice || c.Type == attribute.TypeDate:
		if key, ok := x.Value.(string); ok {
			return key
		}
	case c.Type == attribute.TypeWhole || c.Type == attribute.TypeNumber:
		return number(x)
	}
	return x.Text
}

// view is what a row holds for a column, nil when its reader does not read it
// there or the project does not carry it.
func (r *Row) view(name string) *attribute.View {
	group, key, _ := strings.Cut(strings.TrimPrefix(name, attrPrefix), ".")
	for i := range r.groups {
		if r.groups[i].Key != group {
			continue
		}
		for j := range r.groups[i].Attributes {
			if a := &r.groups[i].Attributes[j]; a.Key == key {
				return a
			}
		}
	}
	return nil
}

// values are what a row has for the column's filter: its values, "" for one
// that is not filled in, and each chosen range that holds one.
func (c *Column) values(r *Row, chosen []string) []string {
	v := r.view(c.Name)
	if v == nil {
		return nil
	}
	if len(v.Values) == 0 {
		return []string{""}
	}
	out := []string{}
	for _, x := range v.Values {
		if key := c.key(x); key != "" {
			out = append(out, key)
		}
		if c.Range {
			for _, want := range chosen {
				if within(want, x, c.Type) {
					out = append(out, want)
				}
			}
		}
	}
	return out
}

// within reports whether a value lies in a range such as 100..200.
func within(want string, x attribute.ValueView, typ string) bool {
	ends := strings.Split(want, "..")
	if len(ends) < 2 || (ends[0] == "" && ends[1] == "") {
		return false
	}
	if typ == attribute.TypeDate {
		day, _ := x.Value.(string)
		return day >= ends[0] && (ends[1] == "" || day <= ends[1])
	}
	if m, ok := x.Value.(attribute.Amount); ok && len(ends) > 2 && !strings.EqualFold(m.Currency, ends[2]) {
		return false
	}
	if typ == attribute.TypeDuration {
		return between(number(x), minutes(ends[0]), minutes(ends[1]))
	}
	return between(number(x), ends[0], ends[1])
}

// minutes is a length of time as its number of minutes, and anything else as it
// is, which is within no range.
func minutes(typed string) string {
	n, err := duration.Parse(typed)
	if err != nil {
		return typed
	}
	return strconv.Itoa(n)
}

// between reports whether a number lies between two ends.
func between(raw, from, to string) bool {
	n, err := parsed(raw)
	return err == nil && atEnd(from, func(end float64) bool { return n >= end }) && atEnd(to, func(end float64) bool { return n <= end })
}

// floatBits is the size of the numbers a range is compared with.
const floatBits = 64

func parsed(raw string) (float64, error) {
	n, err := strconv.ParseFloat(raw, floatBits)
	if err != nil {
		return 0, fmt.Errorf("read a number: %w", err)
	}
	return n, nil
}

// atEnd is one end of a range, which an empty one never fails.
func atEnd(raw string, holds func(end float64) bool) bool {
	if raw == "" {
		return true
	}
	end, err := parsed(raw)
	return err == nil && holds(end)
}

// number is a value's number as it is written, a length of time's in minutes, "" for one that is none.
func number(x attribute.ValueView) string {
	switch v := x.Value.(type) {
	case attribute.Amount:
		return v.Amount.String()
	case interface{ String() string }:
		return v.String()
	case string:
		return minutes(v)
	}
	return ""
}

// compare orders two rows by the column, those without a value last.
func (c *Column) compare(a, b Row) int {
	x, y := c.first(&a), c.first(&b)
	if x == nil || y == nil {
		return cmp.Compare(boolRank(x == nil), boolRank(y == nil))
	}
	if c.Range && c.Type != attribute.TypeDate {
		m, _ := parsed(number(*x))
		n, _ := parsed(number(*y))
		return cmp.Compare(m, n)
	}
	if c.Type == attribute.TypeDate {
		return strings.Compare(c.key(*x), c.key(*y))
	}
	return strings.Compare(strings.ToLower(x.Text), strings.ToLower(y.Text))
}

// compareDown is compare for the order that is turned around, which holds the
// rows without a value last too.
func (c *Column) compareDown(a, b Row) int {
	if c.first(&a) == nil || c.first(&b) == nil {
		return -c.compare(a, b)
	}
	return c.compare(a, b)
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (c *Column) first(r *Row) *attribute.ValueView {
	v := r.view(c.Name)
	if v == nil || len(v.Values) == 0 || v.Values[0].Hidden {
		return nil
	}
	return &v.Values[0]
}

func columnsOf(cols []*Column) []Column {
	out := make([]Column, 0, len(cols))
	for _, c := range cols {
		out = append(out, *c)
	}
	return out
}

// withoutUnknown is r without the attribute filters and order the reader does
// not have, and their names. An address kept from before an attribute was
// retired still opens the list, which then says what it left out; one naming a
// managers-only attribute reads the same as one that never existed.
func withoutUnknown(r *http.Request, cols []*Column) (asked *http.Request, removed []string) {
	known := func(name string) bool {
		return !strings.HasPrefix(name, attrPrefix) || slices.ContainsFunc(cols, func(c *Column) bool { return c.Name == name })
	}
	q, removed := r.URL.Query(), []string{}
	for key := range q {
		if name, ok := strings.CutPrefix(key, "f."); ok && !known(name) {
			q.Del(key)
			removed = append(removed, name)
		}
	}
	if !known(strings.TrimPrefix(q.Get("sort"), "-")) {
		q.Del("sort")
	}
	slices.Sort(removed)
	return &http.Request{Method: r.Method, URL: &url.URL{Path: r.URL.Path, RawQuery: q.Encode()}}, removed
}

// table is the list as it is held, with the attributes it knows.
type table struct {
	listquery.Memory[Row]
	cols []*Column
}

func memory(cols []*Column, rows []Row) table {
	names := map[string]string{onTop: "None", underHidden: "A project without access"}
	people := map[string]string{}
	for i := range rows {
		names[rows[i].ID] = rows[i].Name
		for _, l := range rows[i].Leads {
			people[l.key()] = cmp.Or(l.Name, l.Email, l.Persona)
		}
	}
	m := listquery.Memory[Row]{
		Text:    words,
		Owners:  leads,
		Name:    func(r Row) []string { return []string{r.Name, r.Key} },
		Default: func(a, b Row) int { return strings.Compare(a.place, b.place) },
		Filters: map[string]func(Row) []string{
			"status": func(r Row) []string { return []string{r.Status} },
			filterLed: func(r Row) []string {
				out := make([]string, len(r.Leads))
				for i, l := range r.Leads {
					out[i] = l.key()
				}
				return out
			},
			"role": func(r Row) []string { return []string{r.Role} },
			"parent": func(r Row) []string {
				if r.ParentHidden {
					return []string{underHidden}
				}
				return []string{r.ParentID}
			},
			"late": func(r Row) []string {
				if r.Late > 0 {
					return []string{"yes"}
				}
				return nil
			},
		},
		Sorts: map[string]func(a, b Row) int{
			"name":     func(a, b Row) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) },
			filterLed:  func(a, b Row) int { return strings.Compare(firstLead(a), firstLead(b)) },
			"role":     func(a, b Row) int { return strings.Compare(a.Role, b.Role) },
			"late":     func(a, b Row) int { return cmp.Compare(a.Late, b.Late) },
			"open":     func(a, b Row) int { return cmp.Compare(a.Open, b.Open) },
			"people":   func(a, b Row) int { return cmp.Compare(a.People, b.People) },
			"key":      func(a, b Row) int { return strings.Compare(a.Key, b.Key) },
			"updated":  func(a, b Row) int { return a.UpdatedAt.Compare(b.UpdatedAt) },
			sortOpened: compareOpened(false),
			"purpose": func(a, b Row) int {
				return strings.Compare(strings.ToLower(a.Description), strings.ToLower(b.Description))
			},
		},
		Labels: map[string]func(string) string{
			filterLed: func(v string) string { return people[v] },
			"parent":  func(v string) string { return names[v] },
		},
	}
	for _, c := range cols {
		m.Filters[c.Name] = func(r Row) []string { return c.values(&r, nil) }
		m.Sorts[c.Name] = c.compare
		m.Labels[c.Name] = func(v string) string { return c.labels[v] }
	}
	return table{Memory: m, cols: cols}
}

// reading is the list with the ranges and value ids req asks for. An id names
// a value, so every project holding the same value is found by it.
func (t table) reading(req *listquery.Request) table {
	t.Filters, t.Sorts = maps.Clone(t.Filters), maps.Clone(t.Sorts)
	t.Sorts[sortOpened] = compareOpened(req.Desc)
	for _, c := range t.cols {
		if req.Desc {
			t.Sorts[c.Name] = c.compareDown
		}
		chosen := req.Filters[c.Name]
		if len(chosen) == 0 {
			continue
		}
		if c.byID {
			for i, id := range chosen {
				chosen[i] = cmp.Or(c.same[id], id)
			}
		}
		t.Filters[c.Name] = func(r Row) []string { return c.values(&r, chosen) }
	}
	return t
}

// compareOpened orders by when the reader opened a project. Those never opened
// are last in both directions, the last changed of them first: down is the
// order that is turned around afterwards.
func compareOpened(down bool) func(a, b Row) int {
	turn := 1
	if down {
		turn = -1
	}
	return func(a, b Row) int {
		if !a.opened.IsZero() && !b.opened.IsZero() {
			return a.opened.Compare(b.opened)
		}
		return turn * cmp.Or(cmp.Compare(boolRank(a.opened.IsZero()), boolRank(b.opened.IsZero())), b.UpdatedAt.Compare(a.UpdatedAt))
	}
}

func (l Lead) key() string {
	if l.Email != "" {
		return strings.ToLower(l.Email)
	}
	return "persona:" + l.Persona
}

func firstLead(r Row) string {
	if len(r.Leads) == 0 {
		return "\uffff"
	}
	return strings.ToLower(cmp.Or(r.Leads[0].Name, r.Leads[0].Email, r.Leads[0].Persona))
}

// words are what a search looks through: only what the row's reader sees.
// leads are the people a project is found by.
func leads(r Row) []listquery.Owner {
	out := make([]listquery.Owner, len(r.Leads))
	for i, l := range r.Leads {
		out[i] = listquery.Owner{Address: l.Email, Name: l.Name}
	}
	return out
}

func words(r Row) []string {
	out := []string{r.Name, r.Key, r.Description}
	for _, l := range r.Leads {
		out = append(out, l.Persona)
	}
	for _, g := range r.groups {
		for _, a := range g.Attributes {
			for _, v := range a.Values {
				if !v.Hidden {
					out = append(out, v.Text)
				}
			}
		}
	}
	return out
}
