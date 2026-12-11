package docread_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/txn2/mcp-data-platform/internal/docread"
	"github.com/txn2/mcp-data-platform/internal/xlsxread"
)

// bigWorkbook is three sheets whose XML is well over 1 MiB, with the shared
// strings part moved to the end of the archive: what a parts reader never
// reached, leaving every text cell a bare index (#2952).
func bigWorkbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "First")
	_, _ = f.NewSheet("Middle")
	_, _ = f.NewSheet("Last")
	for _, sheet := range []string{"First", "Middle", "Last"} {
		for r := 1; r <= 4000; r++ {
			_ = f.SetSheetRow(sheet, fmt.Sprintf("A%d", r), &[]any{fmt.Sprintf("%s text %d", sheet, r), r, r * 2, "padding padding padding"})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))
	return moveToEnd(t, buf.Bytes(), "xl/sharedStrings.xml")
}

// moveToEnd rewrites a zip with one part last.
func moveToEnd(t *testing.T, body []byte, part string) []byte {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	var last *zip.File
	copyPart := func(f *zip.File) {
		r, err := f.Open()
		require.NoError(t, err)
		w, err := zw.Create(f.Name)
		require.NoError(t, err)
		_, err = io.Copy(w, r) // #nosec G110 -- a workbook this test wrote
		require.NoError(t, err)
	}
	total := uint64(0)
	for _, f := range zr.File {
		total += f.UncompressedSize64
		if f.Name == part {
			last = f
			continue
		}
		copyPart(f)
	}
	require.NotNil(t, last)
	copyPart(last)
	require.NoError(t, zw.Close())
	require.Greater(t, total, uint64(1<<20), "the workbook's XML is over 1 MiB")
	return out.Bytes()
}

func TestRead_AWorkbookReadsAsItsSheets(t *testing.T) {
	got := docread.New(nil).Read(context.Background(), "application/zip", "plan.xlsx", bigWorkbook(t), 256<<10)
	require.Equal(t, docread.FormText, got.Form)
	for _, want := range []string{"Workbook: 3 sheets", "1. First: 4000 rows", "3. Last: 4000 rows", "| 1 | First text 1 |", "| 1 | Last text 1 |"} {
		assert.Contains(t, got.Text, want)
	}
	assert.NotContains(t, got.Text, "<row", "no XML markup")
	assert.True(t, got.Truncated)
	assert.Contains(t, got.Note, "giving sheet and row")
	assert.LessOrEqual(t, len(got.Text), 256<<10)
}

func TestReadView_OneSheetFromARow(t *testing.T) {
	r := docread.New(nil)
	body := bigWorkbook(t)
	got, err := r.ReadView(context.Background(), docread.File{MIMEType: xlsxMIME, Name: "plan.xlsx", Body: body, Limit: 4 << 10}, docread.SheetView{Sheet: "Last", Row: 3000})
	require.NoError(t, err)
	assert.Contains(t, got.Text, "| 3000 | Last text 3000 |")
	assert.NotContains(t, got.Text, "First text")

	_, err = r.ReadView(context.Background(), docread.File{MIMEType: xlsxMIME, Name: "plan.xlsx", Body: body, Limit: 4 << 10}, docread.SheetView{Sheet: "Nope"})
	require.ErrorIs(t, err, xlsxread.ErrUnknownSheet)
	assert.Contains(t, err.Error(), `"First", "Middle", "Last"`)

	_, err = r.ReadView(context.Background(), docread.File{MIMEType: "text/plain", Name: "a.txt", Body: []byte("hello"), Limit: 4 << 10}, docread.SheetView{Sheet: "First"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "not one")

	whole, err := r.ReadView(context.Background(), docread.File{MIMEType: "text/plain", Name: "a.txt", Body: []byte("hello"), Limit: 4 << 10}, docread.SheetView{})
	require.NoError(t, err)
	assert.Equal(t, "hello", whole.Text)
}

const xlsxMIME = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

func TestRead_AWorkbookThatCannotBeReadSaysWhy(t *testing.T) {
	r := docread.New(nil)
	ctx := context.Background()
	ole := append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, make([]byte, 600)...)

	enc := r.Read(ctx, xlsxMIME, "payroll.xlsx", ole, 1<<20)
	assert.Equal(t, docread.FormOpaque, enc.Form)
	assert.Contains(t, enc.Note, "protected with a password")

	xls := r.Read(ctx, "application/vnd.ms-excel", "old.xls", ole, 1<<20)
	assert.NotContains(t, xls.Note, "protected", "an old .xls reads as it always has")

	damaged := r.Read(ctx, xlsxMIME, "export.xlsx", zipOf(t, [2]string{"xl/workbook.xml", "<workbook"}), 1<<20)
	assert.Equal(t, docread.FormOpaque, damaged.Form)
	assert.Contains(t, damaged.Note, "damaged or is not an Excel workbook")
	assert.Contains(t, damaged.Note, "served as bytes")
	assert.False(t, errors.Is(nil, xlsxread.ErrDamaged))
	assert.True(t, strings.HasPrefix(damaged.Note, "This file"))
}
