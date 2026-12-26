// Package undotest takes a change back in a test the way a person does: by a
// request, which the kind's own check then asks again.
package undotest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/undo"
)

// Open is a gate that lets everybody through.
func Open(next http.Handler) http.Handler { return next }

// Take asks steps for the step id as by, and answers what undo refused with.
func Take(steps *undo.Steps, id, by string) error { return TakeOn(context.Background(), steps, id, by) }

// TakeOn is Take by a request with ctx.
func TakeOn(ctx context.Context, steps *undo.Steps, id, by string) error {
	mux := http.NewServeMux()
	steps.Mount(mux, undo.Portal{SignedIn: Open, Gate: Open, Who: func(*http.Request) string { return by }})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodPost, strings.Replace(undo.Path, "{id}", id, 1), http.NoBody))
	switch w.Code {
	case http.StatusOK:
		var got undo.Answer
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			return fmt.Errorf("reading the answer: %w", err)
		}
		if got.NotRestored > 0 {
			return &undo.PartError{Left: got.NotRestored, Again: got.Again}
		}
		return nil
	case http.StatusForbidden:
		return undo.ErrNotAllowed
	case http.StatusNotFound:
		return undo.ErrNotThere
	case http.StatusConflict:
		return undo.ErrChanged
	}
	return fmt.Errorf("undo answered %d: %s", w.Code, w.Body)
}
