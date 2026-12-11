package xlsxread

import (
	"context"
	"fmt"
	"strings"

	"github.com/xuri/excelize/v2"
)

// Workbook is a workbook's sheets with their values.
type Workbook struct {
	Sheets []Sheet `json:"sheets"`
}

// Sheet is one sheet: its name, whether it is hidden, its size once empty
// trailing rows and columns are left out, the row a table's header most
// likely is, its rows and the comments on its cells.
type Sheet struct {
	Name   string `json:"name"`
	Hidden bool   `json:"hidden"`
	// RowCount is the number of the last row holding a value, and
	// ColCount of the last column: a row or column of formatting alone past
	// them is not counted.
	RowCount int `json:"rows"`
	ColCount int `json:"columns"`
	// HeaderRow is the row a table's header most likely is, 0 when none
	// stands out. Rows above it are a title or notes.
	HeaderRow int       `json:"header_row"`
	Rows      []Row     `json:"-"`
	Comments  []Comment `json:"comments"`
}

// Row is one row holding a value, numbered as the sheet numbers it. Cells
// keep their columns: an empty cell between two values is "".
type Row struct {
	N     int      `json:"n"`
	Cells []string `json:"cells"`
}

// Comment is a comment on one cell.
type Comment struct {
	Cell   string `json:"cell"`
	Row    int    `json:"row"`
	Col    int    `json:"col"`
	Author string `json:"author,omitempty"`
	Text   string `json:"text"`
}

// Sheet is the sheet named so, false when the workbook has none.
func (w *Workbook) Sheet(name string) (*Sheet, bool) {
	for i := range w.Sheets {
		if w.Sheets[i].Name == name {
			return &w.Sheets[i], true
		}
	}
	return nil, false
}

// Names is every sheet's name, in workbook order.
func (w *Workbook) Names() []string {
	out := make([]string, 0, len(w.Sheets))
	for _, s := range w.Sheets {
		out = append(out, s.Name)
	}
	return out
}

// From is the rows numbered at or after row, at most n of them.
func (s *Sheet) From(row, n int) []Row {
	out := []Row{}
	for _, r := range s.Rows {
		if len(out) >= n {
			break
		}
		if r.N >= row {
			out = append(out, r)
		}
	}
	return out
}

// readSheets reads every sheet in workbook order, stopping at lim.MaxCells.
func readSheets(ctx context.Context, f *excelize.File, lim Limits) (*Workbook, error) {
	wb := &Workbook{Sheets: []Sheet{}}
	cells := 0
	for _, name := range f.GetSheetList() {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("reading a workbook: %w", err)
		}
		sh, err := readSheet(f, name, lim.MaxCells-cells)
		if err != nil {
			return nil, err
		}
		for _, r := range sh.Rows {
			cells += filled(r.Cells)
		}
		wb.Sheets = append(wb.Sheets, sh)
	}
	return wb, nil
}

// readSheet reads one sheet, refusing it past budget non-empty cells.
func readSheet(f *excelize.File, name string, budget int) (Sheet, error) {
	visible, _ := f.GetSheetVisible(name)
	sh := Sheet{Name: name, Hidden: !visible, Rows: []Row{}, Comments: []Comment{}}
	rows, err := f.Rows(name)
	if err != nil {
		return sh, ErrDamaged
	}
	defer func() { _ = rows.Close() }()
	used := 0
	for n := 1; rows.Next(); n++ {
		cols, err := rows.Columns()
		if err != nil {
			return sh, ErrDamaged
		}
		if used += filled(cols); used > budget {
			return sh, tooLarge("cells")
		}
		if cols = trimRight(cols); len(cols) > 0 {
			sh.Rows = append(sh.Rows, Row{N: n, Cells: cols})
		}
	}
	if rows.Error() != nil {
		return sh, ErrDamaged
	}
	sh.finish()
	sh.Comments = comments(f, name)
	return sh, nil
}

// finish sets the sheet's size, pads each row to it, and guesses its header.
func (s *Sheet) finish() {
	for _, r := range s.Rows {
		s.ColCount = max(s.ColCount, len(r.Cells))
	}
	if len(s.Rows) > 0 {
		s.RowCount = s.Rows[len(s.Rows)-1].N
	}
	for i := range s.Rows {
		for len(s.Rows[i].Cells) < s.ColCount {
			s.Rows[i].Cells = append(s.Rows[i].Cells, "")
		}
	}
	s.HeaderRow = headerRow(s.Rows, s.ColCount)
}

// headerScan is how many rows from the top a header is looked for in.
const headerScan = 10

// A header row fills at least headerFilled/headerOf of the table's columns.
const (
	headerFilled = 3
	headerOf     = 5
)

// headerRow is the first of the top rows that fills most of the table's
// columns with text: a title row above a table fills one cell, a header row
// names each column. 0 when none does.
func headerRow(rows []Row, cols int) int {
	if cols < 2 {
		return 0
	}
	for i, r := range rows {
		if i >= headerScan {
			break
		}
		if n := filled(r.Cells); n*headerOf >= cols*headerFilled && n >= 2 && allText(r.Cells) {
			return r.N
		}
	}
	return 0
}

// allText reports whether every non-empty cell reads as a word, not a number.
func allText(cells []string) bool {
	for _, c := range cells {
		if c != "" && looksNumeric(c) {
			return false
		}
	}
	return true
}

func looksNumeric(s string) bool {
	s = strings.TrimSpace(strings.NewReplacer(",", "", "$", "", "%", "", "-", "", ".", "", "/", "", ":", "").Replace(s))
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// filled is how many cells hold a value.
func filled(cells []string) int {
	n := 0
	for _, c := range cells {
		if c != "" {
			n++
		}
	}
	return n
}

// trimRight drops the empty cells after a row's last value.
func trimRight(cells []string) []string {
	end := len(cells)
	for end > 0 && cells[end-1] == "" {
		end--
	}
	return cells[:end]
}

// comments is the comments on a sheet's cells, in the order they were read.
func comments(f *excelize.File, sheet string) []Comment {
	got, err := f.GetComments(sheet)
	out := []Comment{}
	if err != nil {
		return out
	}
	for _, c := range got {
		col, row, err := excelize.CellNameToCoordinates(c.Cell)
		if err != nil {
			continue
		}
		out = append(out, Comment{Cell: c.Cell, Row: row, Col: col, Author: c.Author, Text: commentText(c)})
	}
	return out
}

// commentText is a comment's text, from its runs when it has them.
func commentText(c excelize.Comment) string {
	if c.Text != "" {
		return c.Text
	}
	var b strings.Builder
	for _, p := range c.Paragraph {
		_, _ = b.WriteString(p.Text)
	}
	return b.String()
}
