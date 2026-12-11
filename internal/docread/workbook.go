package docread

import (
	"context"
	"path"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/xlsxread"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// SheetView names one sheet of a workbook and the row to read it from, for a
// reader that reads a large sheet in pages (#2952). The zero value reads the
// whole workbook.
type SheetView = xlsxread.View

// File is a file to read: its declared type, its name, its bytes, and the
// most text a reading of it returns.
type File struct {
	MIMEType string
	Name     string
	Body     []byte
	Limit    int
}

// ReadView is Read with a sheet named: a workbook renders that sheet alone
// from the row named. A sheet the workbook does not have is an error naming
// the sheets it has, and so is naming a sheet of a file that is not a
// workbook.
func (r *Reader) ReadView(ctx context.Context, f File, view SheetView) (Result, error) {
	if view.Sheet == "" {
		return r.Read(ctx, f.MIMEType, f.Name, f.Body, f.Limit), nil
	}
	if len(f.Body) == 0 || f.Limit <= 0 || !xlsxread.IsWorkbook(f.Body) {
		return Result{}, errNotAWorkbook
	}
	return readWorkbook(ctx, f.Body, f.Limit, view)
}

// errNotAWorkbook refuses a sheet named for a file that has none.
var errNotAWorkbook = notWorkbookError{}

type notWorkbookError struct{}

func (notWorkbookError) Error() string {
	return "sheet and row read an Excel workbook (.xlsx, .xlsm); this file is not one"
}

// readWorkbook renders a workbook's sheets as text. One the reader refuses
// (encrypted, damaged, over a limit) is served as bytes, with the reason.
func readWorkbook(ctx context.Context, body []byte, limit int, view SheetView) (Result, error) {
	wb, err := xlsxread.Read(ctx, body, xlsxread.DefaultLimits)
	if err != nil {
		return Result{Form: FormOpaque, Note: workbookNote(err)}, nil
	}
	out, err := xlsxread.Render(wb, limit, view)
	if err != nil {
		return Result{}, err //nolint:wrapcheck // the sentence names the sheets the workbook has
	}
	res := textResult(out.Text, limit)
	res.Truncated = res.Truncated || out.Truncated
	res.Note = out.Note
	return res, nil
}

// workbookNote is the reason a workbook is served as bytes.
func workbookNote(err error) string {
	return capitalize(err.Error()) + "; the file is served as bytes"
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// workbookNamed reports whether a file is declared or named as a workbook:
// what tells an encrypted workbook from any other OLE file, such as an old
// .xls, which reads as it always has.
func workbookNamed(mimeType, name string) bool {
	switch contenttype.Normalize(mimeType) {
	case contenttype.XLSX, contenttype.XLSM:
		return true
	}
	ext := strings.ToLower(path.Ext(name))
	return ext == ".xlsx" || ext == ".xlsm"
}
