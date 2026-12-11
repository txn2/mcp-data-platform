package xlsxread

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"
)

// book writes a workbook with excelize and answers its bytes.
func book(tb testing.TB, build func(f *excelize.File)) []byte {
	tb.Helper()
	f := excelize.NewFile()
	build(f)
	var buf bytes.Buffer
	require.NoError(tb, f.Write(&buf))
	return buf.Bytes()
}

// planBook is a workbook with a title row, a header, a date, a currency, a
// formula with its saved value, a comment, a gap, a hidden sheet and a sheet
// of formatting past its values.
func planBook(tb testing.TB) []byte {
	tb.Helper()
	return book(tb, func(f *excelize.File) {
		_ = f.SetSheetName("Sheet1", "Pages")
		_ = f.SetCellValue("Pages", "A1", "Site plan")
		_ = f.SetSheetRow("Pages", "A3", &[]any{"Path", "Title", "Launch", "Budget"})
		_ = f.SetSheetRow("Pages", "A4", &[]any{"/", "Home", time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC), 4200.5})
		_ = f.SetSheetRow("Pages", "A5", &[]any{"/book", "Book | a\nvisit"})
		_ = f.SetCellValue("Pages", "D5", 6750)
		dateFmt := "m/d/yy"
		date, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &dateFmt})
		_ = f.SetCellStyle("Pages", "C4", "C4", date)
		moneyFmt := `"$"#,##0.00`
		money, _ := f.NewStyle(&excelize.Style{CustomNumFmt: &moneyFmt})
		_ = f.SetCellStyle("Pages", "D4", "D6", money)
		_ = f.SetCellValue("Pages", "D6", 10950.5)
		_ = f.SetCellFormula("Pages", "D6", "SUM(D4:D5)")
		_ = f.AddComment("Pages", excelize.Comment{Cell: "B5", Author: "lee", Text: "Waiting on the sandbox"})

		_, _ = f.NewSheet("Lookups")
		_ = f.SetCellValue("Lookups", "A1", "secret-ish")
		_ = f.SetSheetVisible("Lookups", false)

		_, _ = f.NewSheet("Formatted")
		for r := 1; r <= 100; r++ {
			cell, _ := excelize.CoordinatesToCellName(1, r)
			_ = f.SetCellValue("Formatted", cell, r)
		}
		fill, _ := f.NewStyle(&excelize.Style{Fill: excelize.Fill{Type: "pattern", Color: []string{"FFFF00"}, Pattern: 1}})
		_ = f.SetCellStyle("Formatted", "A1", "F1000", fill)
	})
}

func TestRead_ValuesAsExcelShowsThem(t *testing.T) {
	wb, err := Read(context.Background(), planBook(t), DefaultLimits)
	require.NoError(t, err)
	require.Equal(t, []string{"Pages", "Lookups", "Formatted"}, wb.Names())

	pages, _ := wb.Sheet("Pages")
	assert.Equal(t, 6, pages.RowCount)
	assert.Equal(t, 4, pages.ColCount)
	assert.Equal(t, 3, pages.HeaderRow, "the title row above the header is not the header")
	rows := pages.From(4, 3)
	require.Len(t, rows, 3)
	assert.Equal(t, "2027-01-15", rows[0].Cells[2], "a date-formatted number reads as an ISO date")
	assert.Contains(t, rows[0].Cells[3], "4,200.50", "a currency cell reads formatted")
	assert.Equal(t, []string{"/book", "Book | a\nvisit", "", rows[1].Cells[3]}, rows[1].Cells, "the gap keeps its column")
	// excelize marks the formula cell it writes as text, where Excel writes
	// a number its format applies to: either way it is the saved value.
	assert.Regexp(t, `^\$?10,?950\.50?$`, rows[2].Cells[3], "a formula reads as its saved value")
	require.Len(t, pages.Comments, 1)
	assert.Equal(t, Comment{Cell: "B5", Row: 5, Col: 2, Author: "lee", Text: "Waiting on the sandbox"}, stripAuthor(pages.Comments[0]))

	lookups, _ := wb.Sheet("Lookups")
	assert.True(t, lookups.Hidden)

	formatted, _ := wb.Sheet("Formatted")
	assert.Equal(t, 100, formatted.RowCount, "formatting past the values is not counted")
	assert.Equal(t, 1, formatted.ColCount)
	assert.Len(t, formatted.Rows, 100)
}

// stripAuthor drops the author prefix excelize may write into the text.
func stripAuthor(c Comment) Comment {
	c.Text = strings.TrimPrefix(c.Text, c.Author+":")
	c.Text = strings.TrimSpace(c.Text)
	return c
}

func TestRender_EverySheetNamedAndShown(t *testing.T) {
	wb, err := Read(context.Background(), planBook(t), DefaultLimits)
	require.NoError(t, err)
	out, err := Render(wb, 1<<20, View{})
	require.NoError(t, err)
	assert.False(t, out.Truncated)
	for _, want := range []string{
		"Workbook: 3 sheets", "1. Pages: 6 rows, 4 columns", "2. Lookups: 1 rows, 1 columns, hidden",
		"## Sheet: Pages", "| row | A | B | C | D |", "| 4 | / | Home | 2027-01-15 |",
		`| 5 | /book | Book \| a visit |  |`, "Comment on B5:", "## Sheet: Formatted", "| 100 | 100 |",
	} {
		assert.Contains(t, out.Text, want)
	}
	assert.NotContains(t, out.Text, "<", "no markup")
}

func TestRender_ALargeSheetCannotHideTheOthers(t *testing.T) {
	body := book(t, func(f *excelize.File) {
		_ = f.SetSheetName("Sheet1", "Big")
		for r := 1; r <= 5000; r++ {
			cell, _ := excelize.CoordinatesToCellName(1, r)
			_ = f.SetCellValue("Big", cell, strings.Repeat("x", 40))
		}
		_, _ = f.NewSheet("Last")
		_ = f.SetCellValue("Last", "A1", "the last sheet's text")
	})
	wb, err := Read(context.Background(), body, DefaultLimits)
	require.NoError(t, err)
	out, err := Render(wb, 8<<10, View{})
	require.NoError(t, err)
	assert.True(t, out.Truncated)
	assert.Contains(t, out.Text, "2. Last: 1 rows")
	assert.Contains(t, out.Text, "the last sheet's text")
	assert.Contains(t, out.Note, `"Big" from row`)
	assert.LessOrEqual(t, len(out.Text), 9<<10)

	page, err := Render(wb, 2<<10, View{Sheet: "Big", Row: 4000})
	require.NoError(t, err)
	assert.Contains(t, page.Text, "| 4000 |")
	assert.NotContains(t, page.Text, "| 3999 |")
	assert.Contains(t, page.Note, `giving sheet "Big" and row`)

	_, err = Render(wb, 1024, View{Sheet: "Nope"})
	require.ErrorIs(t, err, ErrUnknownSheet)
	assert.Contains(t, err.Error(), `"Big", "Last"`)
}

func TestRead_Refusals(t *testing.T) {
	ctx := context.Background()
	plan := planBook(t)

	_, err := Read(ctx, append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, make([]byte, 512)...), DefaultLimits)
	require.ErrorIs(t, err, ErrProtected, "an encrypted workbook")

	_, err = Read(ctx, plan[:len(plan)/2], DefaultLimits)
	require.ErrorIs(t, err, ErrDamaged, "a truncated file")

	_, err = Read(ctx, plainZip(t, map[string]string{"readme.txt": "hello"}), DefaultLimits)
	require.ErrorIs(t, err, ErrDamaged, "a plain zip renamed .xlsx")

	lim := DefaultLimits
	lim.MaxCells = 50
	_, err = Read(ctx, plan, lim)
	require.ErrorIs(t, err, ErrTooLarge, "past the cell limit")

	lim = DefaultLimits
	lim.MaxFileBytes = 100
	_, err = Read(ctx, plan, lim)
	require.ErrorIs(t, err, ErrTooLarge)

	bomb := plainZip(t, map[string]string{workbookPart: "<workbook/>", "xl/worksheets/sheet1.xml": strings.Repeat(" ", 4<<20)})
	_, err = Read(ctx, bomb, DefaultLimits)
	require.ErrorIs(t, err, ErrTooLarge, "a part that expands past the ratio")

	lim = DefaultLimits
	lim.MaxParts = 1
	_, err = Read(ctx, plan, lim)
	require.ErrorIs(t, err, ErrTooLarge)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	sem <- struct{}{}
	sem <- struct{}{}
	_, err = Read(canceled, plan, DefaultLimits)
	<-sem
	<-sem
	require.ErrorIs(t, err, context.Canceled, "a caller that stops waiting")
}

func TestIsWorkbook(t *testing.T) {
	assert.True(t, IsWorkbook(planBook(t)))
	assert.False(t, IsWorkbook(plainZip(t, map[string]string{"a.txt": "a"})))
	assert.False(t, IsWorkbook([]byte("plain text")))
	assert.False(t, errors.Is(ErrDamaged, ErrProtected))
}

func TestCustomDateForm(t *testing.T) {
	for code, want := range map[string]string{
		"m/d/yy": isoDate, "dd-mmm-yyyy": isoDate, "yyyy-mm-dd h:mm": isoDateTime, "h:mm AM/PM": isoTime,
		`"Day "d`: isoDate, `"days"0`: "", "[h]:mm": "", "#,##0.00": "", `\d0`: "", "[Red]0.00": "", "0;[Red]d": "",
	} {
		assert.Equal(t, want, customDateForm(code), code)
	}
}

func plainZip(tb testing.TB, parts map[string]string) []byte {
	tb.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range parts {
		w, err := zw.Create(name)
		require.NoError(tb, err)
		_, err = w.Write([]byte(body))
		require.NoError(tb, err)
	}
	require.NoError(tb, zw.Close())
	return buf.Bytes()
}

// FuzzRead feeds the reader arbitrary bytes, and mutations of a real
// workbook: it must refuse or read, never panic, and a read must render.
func FuzzRead(f *testing.F) {
	f.Add(planBook(f))
	f.Add([]byte("PK\x03\x04"))
	f.Add(plainZip(f, map[string]string{workbookPart: "<workbook><sheets><sheet name=\"a\" sheetId=\"1\" r:id=\"rId1\"/></sheets></workbook>"}))
	lim := Limits{MaxFileBytes: 1 << 20, MaxUnzipBytes: 4 << 20, MaxParts: 200, MaxRatio: 200, MaxCells: 10_000}
	f.Fuzz(func(t *testing.T, body []byte) {
		wb, err := Read(context.Background(), body, lim)
		if err != nil {
			return
		}
		out, err := Render(wb, 4096, View{})
		if err != nil {
			t.Fatalf("a workbook that read did not render: %v", err)
		}
		if strings.Count(out.Text, "\n## Sheet: ") != len(wb.Sheets) {
			t.Fatalf("a sheet heading is missing or extra: %q", out.Text)
		}
	})
}

// A negative limit admits nothing, and a ratio past int64 is capped rather
// than wrapped negative.
func TestOverAndRatioBounds(t *testing.T) {
	if !over(0, -1) || over(10, 10) || !over(11, 10) {
		t.Error("over does not bound by the limit")
	}
	huge := &zip.File{UncompressedSize64: math.MaxUint64, CompressedSize64: 1}
	if got := ratio(huge); got != math.MaxInt64 {
		t.Errorf("ratio = %d, want the int64 cap", got)
	}
}
