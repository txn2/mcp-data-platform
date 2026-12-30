// Package csvcell is the one rule for text the platform writes into a CSV
// cell a person opens in a spreadsheet: submissions (#2177) and audit events
// (#3557). A second copy is how one of them would come to run a formula.
package csvcell

import (
	"cmp"
	"encoding/csv"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

var negative = regexp.MustCompile(`^-\d+(\.\d+)?$`)

// Text is s as a cell. A value a spreadsheet would read as a formula is
// prefixed with an apostrophe, so opening the file runs nothing its writer
// typed. A negative number is only a number, and stays one.
func Text(s string) string {
	if s != "" && !negative.MatchString(s) && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// Time is a time as a cell, in UTC, empty for none.
func Time(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// Line writes one line of a file.
type Line func(cells ...string) error

// Serve answers with a CSV file: the line of its columns, and those that
// lines writes.
func Serve(w http.ResponseWriter, r *http.Request, name string, columns []string, lines func(Line) error) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
	out := csv.NewWriter(w)
	line := func(cells ...string) error {
		safe := make([]string, len(cells))
		for i, c := range cells {
			safe[i] = Text(c)
		}
		return out.Write(safe)
	}
	err := line(columns...)
	if err == nil {
		err = lines(line)
	}
	out.Flush()
	if err = cmp.Or(err, out.Error()); err != nil {
		// The answer began, so it is cut off: what arrived must not look like
		// the whole file.
		slog.WarnContext(r.Context(), "a CSV download broke off", "path", logsan.SanitizeForLog(r.URL.Path), "error", logsan.SanitizeForLog(err.Error()))
		panic(http.ErrAbortHandler)
	}
}
