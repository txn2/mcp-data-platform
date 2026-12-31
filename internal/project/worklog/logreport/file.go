package logreport

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/csvcell"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
)

// File is what a report counts, one a line: entries with the first day first, and
// work items in the order of their list.
type File struct {
	// Name is the file's, without its ending.
	Name    string
	Columns []string
	lines   func(ctx context.Context, line csvcell.Line) error
}

// Lines writes the file. It holds what there was when it was started.
func (f *File) Lines(ctx context.Context, line csvcell.Line) error { return f.lines(ctx, line) }

// entryFile is the file of a report over a log.
type entryFile struct {
	p      *plan
	fields []*attribute.Attribute
}

// File starts the file of a report. Asked for nothing to show, it holds every
// entry or work item, whatever their amounts are in.
func (s *Service) File(ctx context.Context, actor project.Actor, a Asked) (*File, error) {
	a.Show = cmp.Or(a.Show, Count)
	if a.Log == WorkItems {
		return s.itemFile(ctx, actor, a)
	}
	p, err := s.plan(ctx, actor, a)
	if err != nil {
		return nil, err
	}
	of := &entryFile{p: p}
	f := &File{Name: p.log.Key, Columns: []string{"Day", "Person", labelProject, "Number", "Title"}, lines: of.lines}
	for i := range p.log.Fields {
		// One that no longer takes values is in the file: entries hold it.
		if field := &p.log.Fields[i]; p.whole || !logdef.ForLeads(field) {
			of.fields = append(of.fields, field)
			f.Columns = append(f.Columns, headings(field)...)
		}
	}
	f.Columns = append(f.Columns, "Note")
	return f, nil
}

// headings is the columns of a field. A length of time and an amount have two,
// so that a spreadsheet adds up the one that is a number.
func headings(f *attribute.Attribute) []string {
	switch {
	case f.Type == attribute.TypeDuration:
		return []string{f.Label, f.Label + " (minutes)"}
	case f.Type == attribute.TypeMoney:
		return []string{f.Label, f.Label + " (currency)"}
	case f.Unit != "":
		return []string{f.Label + " (" + f.Unit + ")"}
	}
	return []string{f.Label}
}

// inFile is how many entries are read at once.
const inFile = 1000

func idsSQL(k *reading) string {
	return `SELECT e.id` + k.Rows() + ` ORDER BY e.day, e.created_at, e.id`
}

func (f *entryFile) lines(ctx context.Context, line csvcell.Line) error {
	k := f.p.kept()
	ids := []string{}
	if err := f.p.s.each(ctx, idsSQL(k), func(scan scanner) error {
		var id string
		err := scan(&id)
		ids = append(ids, id)
		return err
	}, k.Args...); err != nil {
		return err
	}
	for some := range slices.Chunk(ids, inFile) {
		k := f.p.r.Keep(worklog.Filter{})
		inIDs(k, some)
		list, err := f.p.s.Entries.Entries(ctx, f.p.r, k, ` ORDER BY e.day, e.created_at, e.id`)
		if err != nil {
			return err
		}
		for i := range list {
			if err := line(f.cells(&list[i])...); err != nil {
				return err
			}
		}
	}
	return nil
}

func (f *entryFile) cells(e *worklog.Entry) []string {
	out := append(make([]string, 0, len(f.fields)), e.Day, cmp.Or(e.Person.Name, e.Person.Email), e.On.Project.Name, e.On.Reference, e.On.Title)
	for _, field := range f.fields {
		at := slices.IndexFunc(e.Values, func(v worklog.Value) bool { return v.Field == field.Key })
		if at < 0 {
			out = append(out, make([]string, len(headings(field)))...)
			continue
		}
		out = append(out, written(field, e.Values[at])...)
	}
	return append(out, e.Note)
}

// written is a value in the columns of its field.
func written(f *attribute.Attribute, v worklog.Value) []string {
	switch f.Type {
	case attribute.TypeDuration:
		return []string{v.Text, plain(v.Number)}
	case attribute.TypeMoney:
		if m, ok := v.Value.(attribute.Amount); ok {
			return []string{m.Amount.String(), m.Currency}
		}
	case attribute.TypeNumber, attribute.TypeWhole:
		return []string{plain(v.Number)}
	}
	return []string{v.Text}
}

const float64Bits = 64

// plain is a number with no more digits than it has, and no exponent.
func plain(n float64) string { return strconv.FormatFloat(n, 'f', -1, float64Bits) }
