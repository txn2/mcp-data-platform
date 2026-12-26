package changesets

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/internal/textpassages"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Part is one thing that is different: a text, or a list of words such as tags.
type Part struct {
	Label string `json:"label" example:"Description of the column amount"`
	// Heading is the heading in a long text that the part stands under.
	Heading string `json:"heading,omitempty"`
	Before  string `json:"before" example:"The price a customer paid."`
	After   string `json:"after" example:"The price before tax, in US dollars."`
	// Words is set for a list of words, which has Added, Removed and Kept
	// instead of Before and After.
	Words   bool     `json:"words"`
	Added   []string `json:"added,omitempty"`
	Removed []string `json:"removed,omitempty"`
	Kept    []string `json:"kept,omitempty"`
	// Cut is set when a text goes on.
	Cut bool `json:"cut,omitempty"`
}

const (
	titleField = "title"
	comma      = ", "
)

// longestPart is how much of one part is answered.
const longestPart = 20000

func (p Part) fitted() Part {
	for _, text := range []*string{&p.Before, &p.After} {
		if utf8.RuneCountInString(*text) > longestPart {
			*text, p.Cut = string([]rune(*text)[:longestPart]), true
		}
	}
	return p
}

// parts is everything a change made different, in the order it wrote it.
func (c *change) parts() []Part {
	out := []Part{}
	for i := range c.places {
		p := &c.places[i]
		var of []Part
		if p.isPage() || p.rules != nil && p.next[titleField] != nil {
			of = p.pageParts()
		}
		if p.rules != nil {
			of = append(textParts("Instructions", text(p.prev, "text"), text(p.next, "text")), of...)
		}
		of = append(of, p.catalogParts()...)
		if len(c.places) > 1 {
			for j := range of {
				of[j].Label = p.name() + ": " + lowered(of[j].Label)
			}
		}
		out = append(out, of...)
	}
	return out
}

func (p *place) isPage() bool { return strings.HasPrefix(p.urn, pagePrefix) }

func (p *place) pageParts() []Part {
	var out []Part
	for _, f := range [][2]string{{titleField, "Title"}, {"summary", "Summary"}} {
		if a, b := text(p.prev, f[0]), text(p.next, f[0]); a != b {
			out = append(out, Part{Label: f[1], Before: a, After: b}.fitted())
		}
	}
	out = append(out, textParts("Text", text(p.prev, "body"), text(p.next, "body"))...)
	for _, f := range [][2]string{{"tags", "Tags"}, {"entity_urns", "References"}} {
		if part := words(f[1], list(p.prev, f[0]), list(p.next, f[0])); part.differs() {
			out = append(out, part)
		}
	}
	return out
}

func textParts(label, before, after string) []Part {
	if before == after {
		return nil
	}
	var out []Part
	for _, d := range textpassages.Compare(before, after) {
		out = append(out, Part{Label: label, Heading: d.Heading, Before: d.Before, After: d.After}.fitted())
	}
	return out
}

func words(label string, before, after []string) Part {
	p := Part{Label: label, Words: true}
	for _, w := range after {
		if slices.Contains(before, w) {
			p.Kept = append(p.Kept, w)
		} else {
			p.Added = append(p.Added, w)
		}
	}
	for _, w := range before {
		if !slices.Contains(after, w) {
			p.Removed = append(p.Removed, w)
		}
	}
	return p
}

func (p Part) differs() bool { return len(p.Added)+len(p.Removed) > 0 || p.Before != p.After }

func text(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func list(m map[string]any, key string) []string {
	out := []string{}
	items, _ := m[key].([]any)
	for _, it := range items {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// entry is how one part of a catalog entry is shown: what a table calls it,
// what one of them is called, and its words.
type entry struct {
	label, one, many string
	words            func(json.RawMessage) []string
}

var entries = map[catalog.AspectName]entry{
	catalog.AspectDescription:          {label: "Description"},
	catalog.AspectDomain:               {label: "Domain"},
	catalog.AspectTags:                 {"Tags", "tag", "tags", strs},
	catalog.AspectGlossaryTerms:        {"Terms", "term", "terms", strs},
	catalog.AspectOwners:               {"Owners", "owner", "owners", named[catalog.Owner](func(o catalog.Owner) string { return o.Owner })},
	catalog.AspectCustomProperties:     {"Facts", "fact", "facts", facts},
	catalog.AspectStructuredProperties: {"Properties", "property", "properties", facts},
	catalog.AspectDocumentationLinks:   {"Links", "link", "links", named[catalog.Link](func(l catalog.Link) string { return joined(l.Description, l.URL) })},
	catalog.AspectCuratedQueries:       {"Queries", "query", "queries", named[catalog.CuratedQuery](func(q catalog.CuratedQuery) string { return joined(q.Name, q.SQL) })},
	catalog.AspectIncidents:            {"Problems", "problem", "problems", named[catalog.Incident](func(i catalog.Incident) string { return joined(i.Title, i.State) })},
	catalog.AspectContextDocuments:     {"Notes", "note", "notes", named[catalog.ContextDocument](func(d catalog.ContextDocument) string { return joined(d.Title, d.Content) })},
}

func joined(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + ": " + b
}

func strs(raw json.RawMessage) []string {
	var out []string
	_ = json.Unmarshal(raw, &out) // null is none
	return out
}

func named[T any](name func(T) string) func(json.RawMessage) []string {
	return func(raw json.RawMessage) []string {
		var items []T
		_ = json.Unmarshal(raw, &items) // null is none
		out := make([]string, len(items))
		for i := range items {
			out[i] = name(items[i])
		}
		return out
	}
}

func facts(raw json.RawMessage) []string {
	var m map[string]any
	_ = json.Unmarshal(raw, &m) // null is none
	out := make([]string, 0, len(m))
	for k, v := range m {
		several, ok := v.([]any)
		if !ok {
			several = []any{v}
		}
		values := make([]string, len(several))
		for i, one := range several {
			if values[i], ok = one.(string); !ok {
				b, _ := json.Marshal(one) // read from JSON, so it can be written again
				values[i] = string(b)
			}
		}
		out = append(out, joined(k, strings.Join(values, comma)))
	}
	sort.Strings(out)
	return out
}

func plain(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s) // null is empty
	return s
}

// part is what one write to the catalog made different.
func (w *write) part() Part {
	e, known := entries[w.aspect]
	if !known {
		return Part{Label: string(w.aspect), Before: string(w.prev), After: string(w.value)}.fitted()
	}
	label := e.label
	if w.aspect == catalog.AspectDescription && w.entity.kind != catalog.KindDataset {
		label = "Meaning"
	}
	if w.column != "" {
		label += " of the column " + w.column
	}
	if e.words != nil {
		return words(label, e.words(w.prev), e.words(w.value))
	}
	return Part{Label: label, Before: plain(w.prev), After: plain(w.value)}.fitted()
}

func (p *place) catalogParts() []Part {
	if tables := p.elsewhere(); len(tables) > 0 {
		return []Part{{Label: "Tables with this tag", Words: true, Removed: tables}}
	}
	out := make([]Part, 0, len(p.writes))
	for i := range p.writes {
		if part := p.writes[i].part(); part.differs() {
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return p.askedParts()
	}
	return out
}

// elsewhere is the tables a tag was taken off, when the change was of the tag.
func (p *place) elsewhere() []string {
	if p.entity == nil || p.entity.kind != catalog.KindTag {
		return nil
	}
	var out []string
	for i := range p.writes {
		if w := &p.writes[i]; w.aspect == catalog.AspectTags && !slices.Contains(out, w.entity.name) {
			out = append(out, w.entity.name)
		}
	}
	return out
}

// asked is one change as it was asked for, which is all that is known of one
// made before the catalog kept its history, or of a prompt.
type asked struct{ kind, target, detail string }

func (p *place) asked() []asked {
	var out []asked
	for i := 0; ; i++ {
		m, ok := p.next[fmt.Sprintf("change_%d", i)].(map[string]any)
		if !ok {
			return out
		}
		out = append(out, asked{text(m, "change_type"), text(m, "target"), text(m, "detail")})
	}
}

func (p *place) askedParts() []Part {
	all := p.asked()
	out := make([]Part, 0, len(all))
	for _, a := range all {
		part := Part{Label: sentenceOf(a.kind), After: a.detail}
		if column, ok := strings.CutPrefix(a.target, "column:"); ok {
			part.Label += ", column " + column
		} else if a.kind == "update_description" {
			part.Before = text(p.prev, "description")
		}
		out = append(out, part.fitted())
	}
	return out
}

// sentenceOf writes update_description as "Update description".
func sentenceOf(kind string) string {
	s := strings.ReplaceAll(kind, "_", " ")
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func lowered(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToLower(s[:1]) + s[1:]
}

// how says in a few words what a change did.
func (c *change) how() string {
	var out []string
	for i := range c.places {
		if one := c.places[i].how(); !slices.Contains(out, one) {
			out = append(out, one)
		}
	}
	return strings.Join(out, comma)
}

func (p *place) how() string {
	switch {
	case p.rules != nil:
		return "Rule about " + strings.TrimPrefix(p.urn, rulesPrefix)
	case p.kind == "create_page":
		return "New page"
	case p.isPage():
		return p.pageHow()
	}
	if tables := p.elsewhere(); len(tables) > 0 {
		return "Taken off " + count(len(tables), "table", "tables")
	}
	out := p.wrote()
	for _, a := range p.asked() {
		if one := sentenceOf(a.kind); (len(p.writes) == 0 || a.kind == addPrompt) && !slices.Contains(out, one) {
			out = append(out, one)
		}
	}
	if len(out) == 0 {
		return "Nothing was different"
	}
	return strings.Join(out, comma)
}

// wrote is what the change did to the catalog, the descriptions of several
// columns as one.
func (p *place) wrote() []string {
	var out []string
	var described, columns []string
	for i := range p.writes {
		w := &p.writes[i]
		if w.column != "" && w.aspect == catalog.AspectDescription {
			described, columns = append(described, w.how()), append(columns, w.column)
			continue
		}
		if one := w.how(); one != "" && !slices.Contains(out, one) {
			out = append(out, one)
		}
	}
	if len(columns) > 1 {
		described = []string{"Descriptions of " + count(len(columns), "column", "columns") + " changed"}
	}
	return append(described, out...)
}

func (p *place) pageHow() string {
	var out []string
	if text(p.prev, titleField) != text(p.next, titleField) {
		out = append(out, "Title changed")
	}
	if p.textChanged {
		out = append(out, "Text changed")
	}
	if text(p.prev, "summary") != text(p.next, "summary") {
		out = append(out, "Summary changed")
	}
	if n := words("", list(p.prev, "tags"), list(p.next, "tags")).moved(); n > 0 {
		out = append(out, count(n, "tag", "tags")+" changed")
	}
	if n := words("", list(p.prev, "entity_urns"), list(p.next, "entity_urns")).moved(); n > 0 {
		out = append(out, count(n, "reference", "references")+" changed")
	}
	if len(out) == 0 {
		return "Nothing was different"
	}
	return strings.Join(out, comma)
}

func (p Part) moved() int { return len(p.Added) + len(p.Removed) }

func (w *write) how() string {
	part := w.part()
	if !part.differs() {
		return ""
	}
	if part.Words {
		e := entries[w.aspect]
		return count(part.moved(), e.one, e.many) + " changed"
	}
	what := "changed"
	switch {
	case part.Before == "":
		what = "added"
	case part.After == "":
		what = "removed"
	}
	return strings.Replace(part.Label, "of the column", "of", 1) + " " + what
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// citing are the texts of parts that are references, whose names the page
// shows.
func citing(parts []Part) []*string {
	var out []*string
	add := func(s *string) {
		if strings.HasPrefix(*s, refscheme.Prefix) && !strings.ContainsAny(*s, " \n") {
			out = append(out, s)
		}
	}
	for i := range parts {
		p := &parts[i]
		for _, list := range [][]string{p.Added, p.Removed, p.Kept} {
			for j := range list {
				add(&list[j])
			}
		}
		add(&p.Before)
		add(&p.After)
	}
	return out
}
