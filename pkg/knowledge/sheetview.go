package knowledge

import (
	"context"
	"errors"

	"github.com/txn2/mcp-data-platform/internal/docread"
)

// sheetViewKey carries the sheet and row a fetch names (#2952).
type sheetViewKey struct{}

// WithSheetView marks a fetch as reading one sheet of a workbook from one
// row: what an agent reads a large sheet in pages with.
func WithSheetView(ctx context.Context, sheet string, row int) context.Context {
	if sheet == "" {
		return ctx
	}
	return context.WithValue(ctx, sheetViewKey{}, docread.SheetView{Sheet: sheet, Row: row})
}

// sheetViewOf is the sheet a fetch names, the zero view when none.
func sheetViewOf(ctx context.Context) docread.SheetView {
	v, _ := ctx.Value(sheetViewKey{}).(docread.SheetView)
	return v
}

// RefusedError is a fetch the caller's own arguments cannot be answered for,
// such as a sheet the workbook does not have. Its text names what to send
// instead and carries nothing a store said, so the fetch tool returns it as
// it is.
type RefusedError struct{ Msg string }

func (e *RefusedError) Error() string { return e.Msg }

// Refusal is the refusal in words for the person asking, as a caller that does
// not import this package reads it.
func (e *RefusedError) Refusal() string { return e.Msg }

// AsRefused is err's refusal, false when it is not one.
func AsRefused(err error) (*RefusedError, bool) {
	var r *RefusedError
	ok := errors.As(err, &r)
	return r, ok
}
