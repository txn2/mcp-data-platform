package xlsxread

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// View narrows Render to one sheet from one row: what fetch reads a sheet
// in pages with.
type View struct {
	Sheet string
	Row   int
}

// UnknownSheetError is a View naming a sheet the workbook does not have.
type UnknownSheetError struct {
	Name   string
	Sheets []string
}

func (e *UnknownSheetError) Error() string {
	return fmt.Sprintf("this workbook has no sheet %q; its sheets are %s", e.Name, quoteAll(e.Sheets))
}

// ErrUnknownSheet is what every UnknownSheetError matches.
var ErrUnknownSheet = errors.New("no such sheet")

// Is lets errors.Is match ErrUnknownSheet.
func (*UnknownSheetError) Is(target error) bool { return target == ErrUnknownSheet }

// minRows is how many rows of every sheet a whole-workbook rendering shows,
// whatever the others take: a large first sheet cannot hide the rest.
const minRows = 5

// Rendered is a workbook as text.
type Rendered struct {
	Text string
	// Truncated reports that the limit cut a sheet short, and Note says
	// which and how to read the rest.
	Truncated bool
	Note      string
}

// Render writes w as text in at most limit bytes: every sheet's name and
// size first, then each sheet as a table with row numbers. With v.Sheet set
// it writes that sheet alone, from v.Row.
func Render(w *Workbook, limit int, v View) (Rendered, error) {
	if v.Sheet != "" {
		sh, ok := w.Sheet(v.Sheet)
		if !ok {
			return Rendered{}, &UnknownSheetError{Name: v.Sheet, Sheets: w.Names()}
		}
		return renderOne(sh, limit, max(v.Row, 1)), nil
	}
	return renderAll(w, limit), nil
}

// renderAll lists every sheet, then gives each sheet its first rows before
// spending what is left on the sheets in order.
func renderAll(w *Workbook, limit int) Rendered {
	var b strings.Builder
	writeInventory(&b, w)
	if len(w.Sheets) == 0 {
		return Rendered{Text: b.String()}
	}
	share := max((limit-b.Len())/len(w.Sheets), 0)
	var cut []string
	for i := range w.Sheets {
		sh := &w.Sheets[i]
		// Each sheet may take its share, plus what the sheets before it
		// left unused.
		budget := max(limit-b.Len()-share*(len(w.Sheets)-i-1), share)
		shown := writeSheet(&b, sh, 1, budget)
		if left := rowsAfter(sh, shown); left > 0 {
			cut = append(cut, fmt.Sprintf("%q from row %d (%d more rows)", sh.Name, shown+1, left))
		}
	}
	out := Rendered{Text: b.String()}
	if len(cut) > 0 {
		out.Truncated = true
		out.Note = "Sheets cut short: " + strings.Join(cut, "; ") + ". Read the rest of a sheet with fetch, giving sheet and row."
	}
	return out
}

// renderOne writes one sheet from row.
func renderOne(sh *Sheet, limit, row int) Rendered {
	var b strings.Builder
	shown := writeSheet(&b, sh, row, limit)
	out := Rendered{Text: b.String()}
	if left := rowsAfter(sh, shown); left > 0 {
		out.Truncated = true
		out.Note = fmt.Sprintf("Sheet %q stops at row %d here; %d more rows follow. Read them with fetch, giving sheet %q and row %d.",
			sh.Name, shown, left, sh.Name, shown+1)
	}
	return out
}

// writeInventory writes the sheet list.
func writeInventory(b *strings.Builder, w *Workbook) {
	_, _ = fmt.Fprintf(b, "Workbook: %d %s\n", len(w.Sheets), plural(len(w.Sheets), "sheet", "sheets"))
	for i, s := range w.Sheets {
		hidden := ""
		if s.Hidden {
			hidden = ", hidden"
		}
		_, _ = fmt.Fprintf(b, "%d. %s: %d rows, %d columns%s\n", i+1, s.Name, s.RowCount, s.ColCount, hidden)
	}
}

// writeSheet writes a sheet's heading and its rows from row while they fit
// budget, at least minRows of them, and answers the number of the last row
// written (row-1 when none was).
func writeSheet(b *strings.Builder, sh *Sheet, row, budget int) int {
	start := b.Len()
	_, _ = fmt.Fprintf(b, "\n## Sheet: %s (%d rows, %d columns)\n", sh.Name, sh.RowCount, sh.ColCount)
	if len(sh.Rows) == 0 {
		_, _ = b.WriteString("(no values)\n")
		return row - 1
	}
	writeHeader(b, sh.ColCount)
	last, written := row-1, 0
	for _, r := range sh.From(row, len(sh.Rows)) {
		line := tableLine(strconv.Itoa(r.N), r.Cells)
		if written >= minRows && b.Len()-start+len(line) > budget {
			break
		}
		_, _ = b.WriteString(line)
		last, written = r.N, written+1
	}
	writeComments(b, sh, row, last)
	return last
}

// writeHeader writes the column letters, as a reader of the sheet names them.
func writeHeader(b *strings.Builder, cols int) {
	names := make([]string, cols)
	for c := range names {
		names[c], _ = excelize.ColumnNumberToName(c + 1)
	}
	_, _ = b.WriteString(tableLine("row", names))
	_, _ = b.WriteString("|" + strings.Repeat(" --- |", cols+1) + "\n")
}

// writeComments writes the comments on the rows written.
func writeComments(b *strings.Builder, sh *Sheet, from, to int) {
	for _, c := range sh.Comments {
		if c.Row >= from && c.Row <= to {
			_, _ = fmt.Fprintf(b, "Comment on %s: %s\n", c.Cell, cellText(c.Text))
		}
	}
}

// tableLine is one row of a Markdown table.
func tableLine(first string, cells []string) string {
	var b strings.Builder
	_, _ = b.WriteString("| " + first + " |")
	for _, c := range cells {
		_, _ = b.WriteString(" " + cellText(c) + " |")
	}
	_, _ = b.WriteString("\n")
	return b.String()
}

// cellText is a cell's value as it can sit in one table cell: a pipe escaped
// and a line break written as a space, so no value ends its row or starts a
// new one.
func cellText(s string) string {
	return strings.NewReplacer("\\", "\\\\", "|", "\\|", "\r\n", " ", "\n", " ", "\r", " ").Replace(s)
}

// rowsAfter is how many of a sheet's rows come after row last.
func rowsAfter(sh *Sheet, last int) int {
	n := 0
	for _, r := range sh.Rows {
		if r.N > last {
			n++
		}
	}
	return n
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func quoteAll(names []string) string {
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = strconv.Quote(n)
	}
	return strings.Join(q, ", ")
}
