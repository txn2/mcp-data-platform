package resource

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// When sites show a file (#3253). The times are read by the sites that make
// pages from the file's folder or serve it raw; who may open the file in
// Resources does not change with them.

// The fields the times are written with, on every surface.
const (
	fieldVisibleFrom  = "visible_from"
	fieldVisibleUntil = "visible_until"
)

// timeLayouts are the ISO 8601 forms a time is read in, each with a zone, and
// zonelessLayouts the forms of a caller who left the zone out, to tell them so.
var (
	timeLayouts     = []string{time.RFC3339Nano, "2006-01-02T15:04Z07:00"}
	zonelessLayouts = []string{"2006-01-02T15:04:05", "2006-01-02T15:04", "2006-01-02 15:04:05", "2006-01-02 15:04"}
)

// siteTimes is a change as a writer asks for it: nil leaves a time, "" clears it.
type siteTimes struct{ From, Until *string }

// Named reports whether the change names either time.
func (a siteTimes) Named() bool { return a.From != nil || a.Until != nil }

// formTimes is the times an upload form asks for; an empty field names none.
func formTimes(fields url.Values) siteTimes {
	var out siteTimes
	if v := strings.TrimSpace(fields.Get(fieldVisibleFrom)); v != "" {
		out.From = &v
	}
	if v := strings.TrimSpace(fields.Get(fieldVisibleUntil)); v != "" {
		out.Until = &v
	}
	return out
}

// timeChange is a change to one time, nil at to clear it.
type timeChange struct {
	set bool
	at  *time.Time
}

// over is the time after the change.
func (c timeChange) over(had *time.Time) *time.Time {
	if c.set {
		return c.at
	}
	return had
}

// timesChange is a change to when sites show a file, read and checked; the zero
// timesChange changes nothing. Only a time the caller named is written, so two
// people each setting one keep both.
type timesChange struct{ from, until timeChange }

// Named reports whether the change writes either time.
func (c timesChange) Named() bool { return c.from.set || c.until.set }

// Over is the times after the change, given the ones a file has.
func (c timesChange) Over(from, until *time.Time) (newFrom, newUntil *time.Time) {
	return c.from.over(from), c.until.over(until)
}

// parseTimes reads a change against the times a file has, nil for a file that
// is not there yet: each time an ISO 8601 one with a zone, and the end after
// the start whichever of the two the caller sent.
func parseTimes(had *Resource, asked siteTimes) (timesChange, error) {
	if !asked.Named() {
		return timesChange{}, nil
	}
	var (
		out timesChange
		err error
	)
	if out.from, err = parseTime(fieldVisibleFrom, asked.From); err != nil {
		return timesChange{}, err
	}
	if out.until, err = parseTime(fieldVisibleUntil, asked.Until); err != nil {
		return timesChange{}, err
	}
	if had == nil {
		had = &Resource{}
	}
	from, until := out.Over(had.VisibleFrom, had.VisibleUntil)
	if from != nil && until != nil && !until.After(*from) {
		return timesChange{}, &validationError{msg: fmt.Sprintf("%s (%s) must be after %s (%s): a file is shown from the first until the second",
			fieldVisibleUntil, until.Format(time.RFC3339), fieldVisibleFrom, from.Format(time.RFC3339))}
	}
	return out, nil
}

// parseTime reads one time as a caller wrote it.
func parseTime(field string, asked *string) (timeChange, error) {
	if asked == nil {
		return timeChange{}, nil
	}
	v := strings.TrimSpace(*asked)
	if v == "" {
		return timeChange{set: true}, nil
	}
	for _, layout := range timeLayouts {
		if at, err := time.Parse(layout, v); err == nil {
			at = at.UTC().Truncate(time.Microsecond) // what the database keeps
			return timeChange{set: true, at: &at}, nil
		}
	}
	for _, layout := range zonelessLayouts {
		if _, err := time.Parse(layout, v); err == nil {
			return timeChange{}, &validationError{msg: fmt.Sprintf("%s %q names no time zone: end it with Z or an offset, such as 2026-12-24T09:00:00-08:00", field, v)}
		}
	}
	return timeChange{}, &validationError{msg: fmt.Sprintf("%s %q is not a time: write an ISO 8601 date and time with its zone, such as 2026-12-24T09:00:00-08:00, or an empty string to clear it", field, v)}
}

// setClauses are the change as assignments of an UPDATE whose next argument is
// $idx, and their arguments.
func (c timesChange) setClauses(idx int) (set []string, args []any) {
	for _, f := range []struct {
		column string
		change timeChange
	}{{fieldVisibleFrom, c.from}, {fieldVisibleUntil, c.until}} {
		if !f.change.set {
			continue
		}
		set = append(set, fmt.Sprintf("%s = $%d", f.column, idx+len(args)))
		args = append(args, nullTime(f.change.at))
	}
	return set, args
}

// writeTimesSQL sets the times a change names and keeps the other.
const writeTimesSQL = `UPDATE resources SET
	visible_from  = CASE WHEN $2::boolean THEN $3::timestamptz ELSE visible_from END,
	visible_until = CASE WHEN $4::boolean THEN $5::timestamptz ELSE visible_until END
	WHERE id = $1`

// write makes the change inside the write it belongs to, so a file is never on
// a site between being put in its folder and being hidden.
func (c timesChange) write(ctx context.Context, tx *sql.Tx, id string) error {
	if !c.Named() {
		return nil
	}
	if _, err := tx.ExecContext(ctx, writeTimesSQL, id, c.from.set, nullTime(c.from.at), c.until.set, nullTime(c.until.at)); err != nil {
		return fmt.Errorf("setting when sites show the file: %w", err)
	}
	return nil
}

// nullTime is a time as the database is given it.
func nullTime(at *time.Time) sql.NullTime {
	if at == nil {
		return sql.NullTime{}
	}
	return sql.NullTime{Time: *at, Valid: true}
}

// utcTime is a stored time in the one zone it is answered in.
func utcTime(at sql.NullTime) *time.Time {
	if !at.Valid {
		return nil
	}
	t := at.Time.UTC()
	return &t
}

// checkViolationCode is PostgreSQL's SQLSTATE for a check constraint, and
// timesConstraint the one that keeps the end after the start.
const (
	checkViolationCode = "23514"
	timesConstraint    = "resources_visible_order_check"
)

// timesError is a write's error, or the refusal it stands for when someone
// else moved the other time after this write read it.
func timesError(err error) error {
	if pqErr, ok := errors.AsType[*pq.Error](err); ok && pqErr.Code == checkViolationCode && pqErr.Constraint == timesConstraint {
		return &validationError{msg: fieldVisibleUntil + " must be after " + fieldVisibleFrom + ", which changed while this was being saved: read the file and try again"}
	}
	return err
}

// fileSites is the sites that make pages from a file.
type fileSites struct {
	// Names are the ones the reader can open.
	Names []string `json:"names" example:"autumn-fair"`
	// Others is whether a site they cannot open does too.
	Others bool `json:"others" example:"false"`
}

// applyOnSites fills the sites that make pages from a file on its detail read.
// A read that fails is logged and leaves them out: the file is still the file.
func (h *Handler) applyOnSites(ctx context.Context, claims *Claims, res *Resource) {
	if h.deps.OnSites == nil {
		return
	}
	names, others, err := h.deps.OnSites(ctx, claims, res)
	if err != nil {
		slog.Error("reading the sites that show a resource failed", msgError, logsan.SanitizeForLog(err.Error()))
		return
	}
	if len(names) > 0 || others {
		res.OnSites = &fileSites{Names: append([]string{}, names...), Others: others}
	}
}
