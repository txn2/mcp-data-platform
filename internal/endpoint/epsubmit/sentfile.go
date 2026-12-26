package epsubmit

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/csvcell"
	"github.com/txn2/mcp-data-platform/internal/tablexlsx"
)

// ErrTooLarge is an Excel file over what Excel or the portal takes.
var ErrTooLarge = errors.New("the workbook is too large")

// unreadableText stands in an export for an encrypted answer that cannot be
// read.
const unreadableText = "(cannot be read)"

// FileWish is what a file of submissions is asked for as, and by whom.
type FileWish struct {
	Format    string
	Encrypted bool // with the encrypted answers readable
	Viewer    Viewer
}

// SentFile is the submissions asked for as a file, at most MaxLimit rows with
// the questions as people read them as its columns. The encrypted answers are
// in it only when the wish says so, which is recorded.
func (r *Reader) SentFile(ctx context.Context, scriptID string, a Asked, wish FileWish) (File, error) {
	form, err := r.Form(ctx, scriptID)
	if err != nil {
		return File{}, err
	}
	at, err := r.where(ctx, scriptID)
	if err != nil {
		return File{}, err
	}
	cond, err := r.condition(ctx, a)
	if err != nil {
		return File{}, err
	}
	stored, err := r.ask(ctx, at, "SELECT event_id, received_at, payload FROM "+at.table+" WHERE "+cond+a.order()+fmt.Sprintf(" LIMIT %d", MaxLimit))
	if err != nil {
		return File{}, err
	}
	columns := slices.DeleteFunc(slices.Clone(form.Questions), func(q Question) bool { return q.Encrypted && !wish.Encrypted })
	rows, opened := make([][]any, 0, len(stored)), map[string]bool{}
	for _, row := range stored {
		one, values, err := sentOf(row)
		if err != nil {
			return File{}, err
		}
		if wish.Encrypted {
			r.fillIn(at.src.Name, &one, values, opened)
		}
		rows = append(rows, one.cells(columns))
	}
	if len(opened) > 0 {
		names := slices.Sorted(maps.Keys(opened))
		r.audit(ctx, wish.Viewer, at.src, Page{Form: at.src.Config.Form.Endpoint, Sensitive: names, Submissions: make([]Submission, len(stored))})
	}
	return fileOf(at.src.Config.Form.Endpoint, wish.Format, headerOf(columns), rows)
}

// headerOf is the first row of the file: the questions as people read them.
func headerOf(columns []Question) []string {
	out := make([]string, 0, len(columns))
	out = append(out, "Received (UTC)", "Sent by")
	for _, q := range columns {
		out = append(out, csvcell.Text(q.Label))
	}
	return out
}

// cells is the row of a submission, under headerOf the same columns.
func (s *Sent) cells(columns []Question) []any {
	out := make([]any, 0, len(columns))
	out = append(out, s.ReceivedAt.UTC().Format("2006-01-02 15:04:05"), s.By)
	for _, q := range columns {
		out = append(out, cell(s.Answers[q.Name]))
	}
	return out
}

// fillIn adds the encrypted answers of a submission to it, and their names to
// opened.
func (r *Reader) fillIn(source string, one *Sent, values map[string]any, opened map[string]bool) {
	shown := r.open(source, one.Encrypted, values, nil)
	for name, v := range shown.Answers {
		one.Answers[name], opened[name] = v, true
	}
	for name := range shown.Unreadable {
		one.Answers[name] = unreadableText
	}
}

func fileOf(name, format string, header []string, rows [][]any) (File, error) {
	if format == FormatCSV {
		data, err := writeCSV(header, rows)
		return File{Data: data, ContentType: "text/csv; charset=utf-8", Name: name + ".csv"}, err
	}
	wb := tablexlsx.Workbook{Sheets: []tablexlsx.Sheet{{Name: "Submissions", Columns: header, Rows: rows, Freeze: "A2"}}}
	data, err := wb.Write(maxExportBytes)
	if err != nil {
		return File{}, fmt.Errorf("writing the workbook: %w: %w", ErrTooLarge, err)
	}
	return File{Data: data, ContentType: tablexlsx.ContentType, Name: name + tablexlsx.Extension}, nil
}
