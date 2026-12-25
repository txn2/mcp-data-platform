// Package basedon tells a person that somebody else saved first (#3584). A
// page sends the version it was opened with in the If-Match header; a store
// that finds another version refuses the write with a StaleError, and the
// answer is 409 with who changed it and when, so the page can show both.
//
// A write without the header is not checked: a client that never read a
// version replaces what is there, as before.
package basedon

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

// Header carries the version a change began from.
const Header = "If-Match"

// CheckedHeader is set on an answer whose write compared the version. A page
// that sent one and does not see it was not protected.
const CheckedHeader = "X-Base-Checked"

// Code names the refusal in the answer's type.
const Code = "changed-since"

// StaleError refuses a write whose base is no longer the current version.
type StaleError struct {
	// By is who made the newer version, empty when that is not known.
	By string
	At time.Time
	// Asked is the version the change began from, and Current the one there
	// is. Both are empty for a refusal that compared no versions.
	Asked, Current string
}

func (e *StaleError) Error() string {
	if e.By == "" {
		return "this was changed since you opened it"
	}
	return "this was changed by " + e.By + " since you opened it"
}

// Conflict is the 409 body.
type Conflict struct {
	httpjson.ProblemDetail
	// Version is the one that was sent, and LatestVersion the current one.
	Version       string `json:"version,omitempty" example:"5"`
	LatestVersion string `json:"latest_version,omitempty" example:"6"`

	ChangedBy string     `json:"changed_by,omitempty" example:"dana@example.com"`
	ChangedAt *time.Time `json:"changed_at,omitempty"`
}

type baseKey struct{}

// base is one request's version, and what became of it.
type base struct {
	version string
	checked bool
	stale   *StaleError
}

// With is ctx carrying the version a change began from, for a caller that is
// not an HTTP request.
func With(ctx context.Context, version string) context.Context {
	return context.WithValue(ctx, baseKey{}, &base{version: version})
}

// Without is ctx for the later writes of one change, whose first write compared
// the version and made a newer one.
func Without(ctx context.Context) context.Context {
	return context.WithValue(ctx, baseKey{}, nil)
}

// Version is the version the change began from, and whether there is one.
func Version(ctx context.Context) (string, bool) {
	b, ok := ctx.Value(baseKey{}).(*base)
	if !ok {
		return "", false
	}
	return b.version, true
}

// Check compares the version the change began from with the current one. A
// store calls it holding whatever keeps a second writer out until its own
// write is done. by and at are who made the current version, and when.
func Check(ctx context.Context, current, by string, at time.Time) error {
	b, ok := ctx.Value(baseKey{}).(*base)
	if !ok {
		return nil
	}
	b.checked = true
	if b.version == current {
		return nil
	}
	b.stale = &StaleError{By: by, At: at, Asked: b.version, Current: current}
	return b.stale
}

// Write answers err when it is a StaleError or a NewerError, and reports
// whether it was.
func Write(w http.ResponseWriter, err error) bool {
	if newer, ok := errors.AsType[*NewerError](err); ok {
		newer.write(w)
		return true
	}
	var stale *StaleError
	if !errors.As(err, &stale) {
		return false
	}
	body := Conflict{
		Type: httpjson.ProblemTypePrefix + Code, Title: http.StatusText(http.StatusConflict),
		Status: http.StatusConflict, Detail: stale.Error(),
		Version: stale.Asked, LatestVersion: stale.Current, ChangedBy: stale.By,
	}
	if !stale.At.IsZero() {
		body.ChangedAt = &stale.At
	}
	w.Header().Set("Content-Type", "application/problem+json")
	httpjson.WriteJSON(w, http.StatusConflict, body)
	return true
}

// Guard reads the header of every change under prefix. A store's refusal is
// answered here, whatever the handler between them made of the error: many of
// them know a failed write only as a failure of the server.
func Guard(prefix string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		version := strings.Trim(strings.TrimPrefix(r.Header.Get(Header), "W/"), `"`)
		if version == "" || r.Method == http.MethodGet || r.Method == http.MethodHead || !strings.HasPrefix(r.URL.Path, prefix) {
			next.ServeHTTP(w, r)
			return
		}
		b := &base{version: version}
		next.ServeHTTP(&answer{ResponseWriter: w, base: b}, r.WithContext(context.WithValue(r.Context(), baseKey{}, b)))
	})
}

// answer replaces a failed write's own answer with the conflict.
type answer struct {
	http.ResponseWriter
	base     *base
	started  bool
	replaced bool
}

// WriteHeader implements http.ResponseWriter.
func (a *answer) WriteHeader(status int) {
	if a.started {
		return
	}
	a.started = true
	if a.base.checked {
		a.Header().Set(CheckedHeader, "1")
	}
	if a.base.stale != nil && status >= http.StatusBadRequest {
		a.replaced = true
		a.Header().Del("Content-Length")
		Write(a.ResponseWriter, a.base.stale)
		return
	}
	a.ResponseWriter.WriteHeader(status)
}

// Write implements http.ResponseWriter.
func (a *answer) Write(p []byte) (int, error) {
	a.WriteHeader(http.StatusOK)
	if a.replaced {
		return len(p), nil
	}
	n, err := a.ResponseWriter.Write(p)
	if err != nil {
		return n, fmt.Errorf("writing the answer: %w", err)
	}
	return n, nil
}

// Unwrap lets http.ResponseController reach the writer underneath.
func (a *answer) Unwrap() http.ResponseWriter { return a.ResponseWriter }
