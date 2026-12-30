// Package logreport is a report over a log (#3714): what a field adds up to, or
// how many entries there are, by one thing down and one across. It counts the
// entries its reader opens now, by the rules of worklog, and reads each figure's
// entries and the file by the same statement as the figure.
package logreport

import (
	"cmp"
	"context"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
)

// Service reads reports.
type Service struct{ Entries *worklog.Service }

// Asked is what a report is asked. What is left out is chosen here, and the
// answer says what it was.
type Asked struct {
	Log string
	// Show is a field that adds up, or Count.
	Show string
	// Rows and Columns are dimensions.
	Rows, Columns string
	From, To      string
	// Project keeps one project with its sub-projects.
	Project string
	// Currency is the one an amount of money is shown in.
	Currency string
}

// Count shows the number of entries.
const Count = "count"

// The most lines and columns a report has. More is a report nobody reads, and
// is refused rather than cut short.
const (
	maxLines   = 2000
	maxColumns = 200
)

// RefusedError is a report the rules refuse.
type RefusedError struct {
	Msg string
	// Missing is a refusal of something that is not there, or that the reader
	// is not told is there.
	Missing bool
	// Currencies is the ones to choose from, when that is what is missing.
	Currencies []string
}

func (e *RefusedError) Error() string { return e.Msg }

func missing(msg string) error { return &RefusedError{Msg: msg, Missing: true} }

// Choice is something to choose, by key.
type Choice struct {
	Key   string `json:"key" example:"person"`
	Label string `json:"label" example:"Person"`
}

// Choices is what a report of a log can be asked.
type Choices struct {
	Shows      []Choice `json:"shows"`
	Dimensions []Choice `json:"dimensions"`
	// Currencies is the ones the amounts that are shown are in.
	Currencies []string `json:"currencies,omitempty" example:"USD,EUR"`
}

// Cell is one figure, and how many entries it counts.
type Cell struct {
	Text  string  `json:"text" example:"5h 15m"`
	Value float64 `json:"value" example:"315"`
	Count int     `json:"count" example:"4"`
}

// Cells is a row's figures by the key of their column, one without entries left
// out, and what they add up to.
type Cells struct {
	Cells map[string]Cell `json:"cells"`
	Total Cell            `json:"total"`
}

// Line is one row. The entries without what the rows are by have the key "".
type Line struct {
	Choice
	Cells
}

// Report is a report's answer.
type Report struct {
	Log string `json:"log" example:"time"`
	// Show is the field that is added up, or count.
	Show     string  `json:"show" example:"hours"`
	Currency string  `json:"currency,omitempty" example:"USD"`
	Rows     Choice  `json:"rows"`
	Columns  *Choice `json:"columns"`
	Choices  Choices `json:"choices"`
	// Found is the columns there are, and Lines the rows, in their order.
	Found   []Choice `json:"columns_found"`
	Lines   []Line   `json:"lines"`
	All     Cells    `json:"all"`
	Entries int      `json:"entries" example:"42"`
}

// plan is a report that was asked, with everything it names found.
type plan struct {
	s    *Service
	r    *worklog.Reader
	log  *logdef.Log
	show *attribute.Attribute
	// whole is a reader who leads every project with an entry of the log. For
	// anyone else what is for Leads only is not there: a figure without some
	// projects would be read as all of them.
	whole         bool
	filter        worklog.Filter
	dims          []*dimension
	rows, columns *dimension
	currency      string
	currencies    []string
}

func (s *Service) plan(ctx context.Context, actor project.Actor, a Asked) (*plan, error) {
	if err := worklog.Days(a.From, a.To); err != nil {
		return nil, err
	}
	p := &plan{s: s}
	if err := p.find(ctx, actor, a); err != nil {
		return nil, err
	}
	if err := p.dimensions(ctx); err != nil {
		return nil, err
	}
	if err := p.choose(a); err != nil {
		return nil, err
	}
	p.filter.From, p.filter.To = a.From, a.To
	if err := p.inOneCurrency(ctx, a.Currency); err != nil {
		return nil, err
	}
	return p, nil
}

// colCurrency is the column of an amount's currency.
const colCurrency = "currency"

// find reads who asks, the log and the project.
func (p *plan) find(ctx context.Context, actor project.Actor, a Asked) error {
	seen, err := p.s.Entries.List(ctx, actor)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(seen, func(l logdef.Log) bool { return l.Key == a.Log }) {
		return missing("there is no log by that name")
	}
	if p.r, err = p.s.Entries.Read(ctx, actor); err != nil {
		return err
	}
	if p.log, err = p.r.Log(a.Log); err != nil {
		return missing("there is no log by that name")
	}
	p.filter.Log = p.log
	of := p.r.Projects()
	if a.Project != "" {
		if !p.r.Opens(a.Project) {
			return missing("no project by that id that you are on the team of")
		}
		p.filter.On, p.filter.Under = &worklog.Place{Kind: attribute.KindProject, ID: a.Project, Project: a.Project}, true
		of = p.r.Under(a.Project)
	}
	return p.leads(ctx, of)
}

// leads finds whether the reader leads every project the log has entries in. One
// who leads none of the report's projects does not, whatever it has.
func (p *plan) leads(ctx context.Context, of []string) error {
	others := slices.DeleteFunc(slices.Clone(of), p.r.Leads)
	if len(others) == 0 || len(others) == len(of) {
		p.whole = len(others) == 0
		return nil
	}
	k := p.r.Keep(p.filter)
	q := elsewhereSQL(k, others)
	return p.s.each(ctx, q, func(scan scanner) error { return scan(&p.whole) }, k.Args...)
}

// elsewhereSQL is whether none of the entries is in one of the projects.
func elsewhereSQL(k worklog.Kept, projects []string) string {
	k.Keep(worklog.ProjectOf + " = ANY(" + k.Arg(pq.Array(projects)) + ")")
	return `SELECT NOT EXISTS (SELECT 1` + k.Rows() + `)`
}

// reads reports whether the reader is shown an attribute or a field.
func (p *plan) reads(a *attribute.Attribute) bool {
	return !a.Retired && (p.whole || !logdef.ForLeads(a))
}

// summed is the fields that can be shown.
func (p *plan) summed() []*attribute.Attribute {
	out := []*attribute.Attribute{}
	for i := range p.log.Fields {
		if f := &p.log.Fields[i]; logdef.Adds(f) && p.reads(f) {
			out = append(out, f)
		}
	}
	return out
}

// choose finds what is shown and by what. A field for Leads only is refused in
// the words for one that does not exist.
func (p *plan) choose(a Asked) error {
	fields := p.summed()
	switch {
	case a.Show == Count, a.Show == "" && len(fields) == 0:
	case a.Show == "":
		p.show = fields[0]
	default:
		at := slices.IndexFunc(fields, func(f *attribute.Attribute) bool { return f.Key == a.Show })
		if at < 0 {
			return p.noField()
		}
		p.show = fields[at]
	}
	if p.rows = p.dimension(cmp.Or(a.Rows, byPerson)); p.rows == nil {
		return p.noField()
	}
	if p.columns = p.dimension(a.Columns); p.columns == nil && a.Columns != "" {
		return p.noField()
	}
	return nil
}

func (p *plan) noField() error {
	return missing(p.log.Label + " has no field by that name to show or to group by")
}

func (p *plan) dimension(key string) *dimension {
	at := slices.IndexFunc(p.dims, func(d *dimension) bool { return d.Key == key })
	if at < 0 {
		return nil
	}
	return p.dims[at]
}

// currencyForm is how long a currency's code is.
const currencyForm = 3

// inOneCurrency finds the currencies of what is shown. Amounts in two of them
// are not added together, so with several one has to be named.
func (p *plan) inOneCurrency(ctx context.Context, asked string) error {
	if p.show == nil || p.show.Type != attribute.TypeMoney {
		return nil
	}
	k := &reading{Kept: p.r.Keep(p.filter)}
	q := currenciesSQL(k, p.show)
	if err := p.s.each(ctx, q, func(scan scanner) error {
		var c string
		err := scan(&c)
		p.currencies = append(p.currencies, c)
		return err
	}, k.Args...); err != nil {
		return err
	}
	p.currency = strings.ToUpper(strings.TrimSpace(asked))
	switch {
	case p.currency != "" && len(p.currency) != currencyForm:
		return &RefusedError{Msg: "a currency is three letters, such as USD", Currencies: p.currencies}
	case p.currency != "":
	case len(p.currencies) > 1:
		return &RefusedError{Msg: "The amounts are in several currencies. Choose one.", Currencies: p.currencies}
	case len(p.currencies) == 1:
		p.currency = p.currencies[0]
	default:
		p.currency = p.show.Currency
	}
	return nil
}

func currenciesSQL(k *reading, f *attribute.Attribute) string {
	c := k.holds(f, colCurrency, colCurrency)
	return `SELECT DISTINCT ` + c + k.Rows() + ` AND ` + c + ` <> '' ORDER BY 1`
}

// reading is the entries a report reads with what each holds. The values are
// read by their entry, once for each, as worklog reads them.
type reading struct {
	worklog.Kept
	held []string
}

// holds reads a column of what an entry holds for a field as name.
func (r *reading) holds(f *attribute.Attribute, column, name string) string {
	r.held = append(r.held, `max(v.`+column+`) FILTER (WHERE v.attribute_id = `+r.Arg(f.ID)+`) AS `+name)
	return "h." + name
}

// Rows is the entries kept, from FROM on.
func (r *reading) Rows() string { return r.all().Rows() }

// all is the entries kept with what is read of each.
func (r *reading) all() worklog.Kept {
	k := r.Kept
	if len(r.held) > 0 {
		k.Joins += `
	  LEFT JOIN LATERAL (SELECT ` + strings.Join(r.held, ", ") + `
	         FROM item_attribute_values v WHERE v.item_kind = 'log_entry' AND v.item_id = e.id) h ON TRUE`
	}
	return k
}

// kept is the entries of the report. An amount in another currency than the one
// that is shown is left out, with its entry.
func (p *plan) kept() *reading {
	k := &reading{Kept: p.r.Keep(p.filter)}
	if p.currency != "" {
		in := k.holds(p.show, colCurrency, colCurrency)
		k.Keep("(" + in + " IS NULL OR " + in + " = " + k.Arg(p.currency) + ")")
	}
	return k
}

// sum is what some entries add up to.
type sum struct {
	count int
	of    *big.Rat
}

func (s *sum) add(o *sum) {
	s.count += o.count
	s.of.Add(s.of, o.of)
}

func zero() *sum { return &sum{of: new(big.Rat)} }

// grid is the sums of a report, by row and column and for each of them alone.
type grid struct {
	cells         map[string]map[string]*sum
	rows, columns map[string]*sum
	all           *sum
}

func (g *grid) add(row, column string, s *sum) {
	if g.rows[row] == nil {
		g.rows[row], g.cells[row] = zero(), map[string]*sum{}
	}
	if g.columns[column] == nil {
		g.columns[column] = zero()
	}
	g.cells[row][column] = s
	g.rows[row].add(s)
	g.columns[column].add(s)
	g.all.add(s)
}

// gridSQL counts and adds up what a report keeps by row and column.
func gridSQL(k *reading, row, column, added string) string {
	return `SELECT ` + row + `, ` + column + `, COUNT(*), ` + added + `::text` + k.Rows() + ` GROUP BY 1, 2`
}

func (p *plan) grid(ctx context.Context) (*grid, error) {
	k := p.kept()
	row, column, added := p.rows.sql(k, "down"), `''`, `0`
	if p.columns != nil {
		column = p.columns.sql(k, "across")
	}
	if p.show != nil {
		added = `COALESCE(SUM(` + k.holds(p.show, "number_value", "shown") + `), 0)`
	}
	g := &grid{cells: map[string]map[string]*sum{}, rows: map[string]*sum{}, columns: map[string]*sum{}, all: zero()}
	err := p.s.each(ctx, gridSQL(k, row, column, added), func(scan scanner) error {
		var row, column, n string
		s := zero()
		if err := scan(&row, &column, &s.count, &n); err != nil {
			return err
		}
		s.of.SetString(n)
		g.add(row, column, s)
		return nil
	}, k.Args...)
	if err == nil && (len(g.rows) > maxLines || len(g.columns) > maxColumns) {
		err = &RefusedError{Msg: "this report has too many rows or columns to show; choose fewer days, a project, or something else to group by"}
	}
	return g, err
}

// Read is a report as actor sees it.
func (s *Service) Read(ctx context.Context, actor project.Actor, a Asked) (*Report, error) {
	p, err := s.plan(ctx, actor, a)
	if err != nil {
		return nil, err
	}
	if err := p.resolve(ctx); err != nil {
		return nil, err
	}
	g, err := p.grid(ctx)
	if err != nil {
		return nil, err
	}
	out := &Report{
		Log: p.log.Key, Show: p.shown(), Currency: p.currency, Rows: p.rows.Choice, Choices: p.choices(),
		Found: []Choice{}, Lines: make([]Line, 0, len(g.rows)), Entries: g.all.count,
	}
	if p.columns != nil {
		out.Columns = &p.columns.Choice
		if out.Found, err = p.named(ctx, p.columns, g.columns); err != nil {
			return nil, err
		}
	}
	rows, err := p.named(ctx, p.rows, g.rows)
	if err != nil {
		return nil, err
	}
	if p.rows.Key != byMonth {
		slices.SortStableFunc(rows, func(a, b Choice) int { return p.compare(g.rows[p.rows.stored[b.Key]], g.rows[p.rows.stored[a.Key]]) })
	}
	for _, c := range rows {
		stored := p.rows.stored[c.Key]
		out.Lines = append(out.Lines, Line{Choice: c, Cells: p.cells(ctx, g.cells[stored], g.rows[stored])})
	}
	out.All = p.cells(ctx, g.columns, g.all)
	return out, nil
}

// compare orders two sums by what is shown of them.
func (p *plan) compare(a, b *sum) int {
	if p.show == nil {
		return cmp.Compare(a.count, b.count)
	}
	return a.of.Cmp(b.of)
}

func (p *plan) shown() string {
	if p.show == nil {
		return Count
	}
	return p.show.Key
}

func (p *plan) cells(ctx context.Context, by map[string]*sum, total *sum) Cells {
	out := Cells{Cells: map[string]Cell{}, Total: p.cell(ctx, total)}
	if p.columns == nil {
		return out
	}
	for stored, s := range by {
		out.Cells[p.columns.key(stored)] = p.cell(ctx, s)
	}
	return out
}

func (p *plan) cell(ctx context.Context, s *sum) Cell {
	if p.show == nil {
		return Cell{Text: strconv.Itoa(s.count), Value: float64(s.count), Count: s.count}
	}
	a := p.s.Entries.Amount(ctx, p.show, worklog.Decimal(s.of), p.currency)
	return Cell{Text: a.Text, Value: a.Value, Count: s.count}
}

func (p *plan) choices() Choices {
	out := Choices{Shows: []Choice{}, Dimensions: make([]Choice, 0, len(p.dims)), Currencies: p.currencies}
	for _, f := range p.summed() {
		out.Shows = append(out.Shows, Choice{Key: f.Key, Label: "Total " + lowerFirst(f.Label)})
	}
	out.Shows = append(out.Shows, Choice{Key: Count, Label: "Number of entries"})
	for _, d := range p.dims {
		out.Dimensions = append(out.Dimensions, d.Choice)
	}
	return out
}

// lowerFirst is a label inside a sentence. One that starts with an abbreviation
// keeps it.
func lowerFirst(s string) string {
	r := []rune(s)
	if len(r) > 1 && strings.ToUpper(string(r[1])) == string(r[1]) && strings.ToLower(string(r[1])) != string(r[1]) {
		return s
	}
	return strings.ToLower(string(r[:1])) + string(r[1:])
}

// Behind is one figure of a report by the keys of its row and column, nil for
// all of them. "" is the entries that have none.
type Behind struct{ Row, Column *string }

// Page is some of the entries a figure counts.
type Page struct {
	Entries []worklog.Entry `json:"entries"`
	Total   int             `json:"total" example:"4"`
}

// Behind is the entries a figure counts, the newest day first.
func (s *Service) Behind(ctx context.Context, actor project.Actor, a Asked, b Behind, part worklog.Part) (*Page, error) {
	p, err := s.plan(ctx, actor, a)
	if err != nil {
		return nil, err
	}
	if b.Column != nil && p.columns == nil {
		return nil, &RefusedError{Msg: "this report has no columns"}
	}
	if err := p.resolve(ctx); err != nil {
		return nil, err
	}
	k := p.kept()
	if b.Row != nil {
		k.Keep(p.rows.sql(k, "down") + " = " + k.Arg(p.rows.storedAs(*b.Row)))
	}
	if b.Column != nil {
		k.Keep(p.columns.sql(k, "across") + " = " + k.Arg(p.columns.storedAs(*b.Column)))
	}
	out := &Page{}
	if err := s.each(ctx, countSQL(k), func(scan scanner) error { return scan(&out.Total) }, k.Args...); err != nil {
		return nil, err
	}
	out.Entries, err = s.Entries.Page(ctx, p.r, k.all(), part)
	return out, err
}

func countSQL(k *reading) string { return `SELECT COUNT(*)` + k.Rows() }

type scanner = func(dest ...any) error

func (s *Service) each(ctx context.Context, q string, read func(scanner) error, args ...any) error {
	return worklog.Reading{DB: s.Entries.DB, What: "the report"}.Each(ctx, q, read, args...)
}

// inIDs keeps the entries with ids.
func inIDs(k worklog.Kept, ids []string) { k.Keep("e.id = ANY(" + k.Arg(pq.Array(ids)) + ")") }
