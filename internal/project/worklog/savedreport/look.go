package savedreport

import (
	"bytes"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
)

// Look is what a report shows: its choices and never a figure. It names a log, a
// field or a project by its key or id, which is looked up as the reader each
// time the report is read.
type Look struct {
	// Log is a log's key, or work_items.
	Log     string `json:"log" example:"work_items"`
	Show    string `json:"show,omitempty" example:"count"`
	Rows    string `json:"rows,omitempty" example:"attribute:planning.department"`
	Columns string `json:"columns,omitempty" example:"state"`
	// Dates is week, month, last (the last month) or all, counted from the day
	// it is read.
	Dates    string `json:"dates" example:"month"`
	Project  string `json:"project,omitempty" example:"prj_7c1f..."`
	Currency string `json:"currency,omitempty" example:"USD"`
	// States is which work items: open, closed or any.
	States string `json:"states,omitempty" example:"open"`
}

// The dates a report is over.
const (
	DatesWeek  = "week"
	DatesMonth = "month"
	DatesLast  = "last"
	DatesAll   = "all"
)

// maxLook is the most bytes the choices are sent in, and maxChoice the longest of
// them.
const (
	maxLook   = 4 << 10
	maxChoice = 200
)

// The forms of the choices. Each is a key, so none of them holds a text.
var (
	logForm      = regexp.MustCompile(`^(work_items|[a-z0-9-]+)$`)
	showForm     = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)?$`)
	byForm       = regexp.MustCompile(`^([a-z_]+|(field|attribute|project):[a-z0-9-]+(\.[a-z0-9-]+)?)$`)
	projectForm  = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
	currencyForm = regexp.MustCompile(`^[A-Z]{3}$`)
	datesForm    = regexp.MustCompile(`^(week|month|last|all)$`)
	statesForm   = regexp.MustCompile(`^(open|closed|any)$`)
)

// choiceProject is the name of the choice of a project.
const choiceProject = "project"

const saysDates = "is week, month, last or all"

// readLook reads the choices as the page writes them. What they name is not
// looked up: a report over something that is gone, or that the caller does not
// read, is not told from any other.
func readLook(raw json.RawMessage) (Look, error) {
	var l Look
	if len(raw) > maxLook {
		return l, refused("look is an object of at most 4 KB")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&l); err != nil || !bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		return l, refused("look is an object with log, show, rows, columns, dates, project, currency and states, each a text")
	}
	err := l.check()
	return l, err
}

// check refuses choices that no report has.
func (l *Look) check() error {
	l.Currency = strings.ToUpper(l.Currency)
	for _, c := range []struct {
		name, value string
		form        *regexp.Regexp
		needed      bool
		says        string
	}{
		{"log", l.Log, logForm, true, "is a log's key, or work_items"},
		{"show", l.Show, showForm, false, "is a field that adds up, by its key, or count"},
		{"rows", l.Rows, byForm, false, "is one of the dimensions of the report, by its key"},
		{"columns", l.Columns, byForm, false, "is one of the dimensions of the report, by its key"},
		{"dates", l.Dates, datesForm, true, saysDates},
		{choiceProject, l.Project, projectForm, false, "is a project's id"},
		{"currency", l.Currency, currencyForm, false, "is three letters, such as USD"},
		{"states", l.States, statesForm, false, "is open, closed or any"},
	} {
		if c.value == "" && !c.needed {
			continue
		}
		if len(c.value) > maxChoice || !c.form.MatchString(c.value) {
			return refused("%s %s", c.name, c.says)
		}
	}
	if l.States != "" && l.Log != logreport.WorkItems {
		return refused("states is of a report over work_items")
	}
	return nil
}

// Asked is what a report with these choices is asked on a day.
func (l *Look) Asked(today time.Time) (logreport.Asked, error) {
	if l.Dates != "" && !datesForm.MatchString(l.Dates) {
		return logreport.Asked{}, refused("dates %s", saysDates)
	}
	a := logreport.Asked{Log: l.Log, Show: l.Show, Rows: l.Rows, Columns: l.Columns, Project: l.Project, Currency: l.Currency, States: l.States}
	a.From, a.To = span(l.Dates, today)
	return a, nil
}

// span is the days of a choice of dates, both included. A week begins on Monday.
func span(dates string, today time.Time) (from, to string) {
	year, month, day := today.Date()
	at := func(m time.Month, d int) string {
		return time.Date(year, m, d, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	}
	switch dates {
	case DatesWeek:
		const week = 7
		monday := day - (int(today.Weekday())+week-1)%week
		return at(month, monday), at(month, monday+week-1)
	case DatesMonth:
		return at(month, 1), at(month+1, 0)
	case DatesLast:
		return at(month-1, 1), at(month, 0)
	}
	return "", ""
}

// Nothing takes a choice away in a Merge.
const Nothing = "none"

// Path is where the portal shows the report with an id.
func (l *Look) Path(id string) string {
	q := url.Values{"saved": {id}}
	for name, v := range map[string]string{
		"log": l.Log, "show": l.Show, "rows": l.Rows, "columns": l.Columns, choiceProject: l.Project, "currency": l.Currency, "states": l.States, "dates": l.Dates,
	} {
		if v != "" {
			q.Set(name, v)
		}
	}
	return "/portal/work?" + q.Encode() + "#reports"
}

// Merge is the choices with the ones that are set in with in their place, and
// without the ones that are Nothing. Another log begins without the choices of
// the last one, since its fields are others.
func (l *Look) Merge(with Look) Look {
	out := *l
	if with.Log != "" && with.Log != l.Log {
		out = Look{Log: with.Log, Dates: l.Dates}
	}
	for _, c := range []struct {
		to   *string
		from string
	}{
		{&out.Show, with.Show},
		{&out.Rows, with.Rows},
		{&out.Columns, with.Columns},
		{&out.Dates, with.Dates},
		{&out.Project, with.Project},
		{&out.Currency, with.Currency},
		{&out.States, with.States},
	} {
		switch c.from {
		case "":
		case Nothing:
			*c.to = ""
		default:
			*c.to = c.from
		}
	}
	return out
}
