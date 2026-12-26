package codeversions

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Detail is one version beside another.
type Detail struct {
	Version
	Source string         `json:"source"`
	Params []script.Param `json:"params"`
	// Next is the version after it, 0 for the newest.
	Next int `json:"next" example:"8"`
	// With is the version it is compared with, absent for the first alone. The
	// lines, the form and Changed above are the difference from that one.
	With *Compared `json:"with,omitempty"`
	// Functions are the functions of a library that are new, changed or gone.
	Functions []Function `json:"functions"`
	// Between are the versions after the other one up to this one, newest
	// first, when there are several: at most 200 of them.
	Between []Said `json:"between"`
}

// Compared is the version on the other side.
type Compared struct {
	Version int       `json:"version" example:"6"`
	SavedAt time.Time `json:"saved_at"`
	Source  string    `json:"source"`
}

// Said is what one version was said to change.
type Said struct {
	Version       int       `json:"version" example:"6"`
	SavedAt       time.Time `json:"saved_at"`
	SavedBy       string    `json:"saved_by" example:"jane@example.com"`
	ChangeSummary string    `json:"change_summary,omitempty"`
}

// errNotSaved is that the automation has no version of the number.
var errNotSaved = errors.New("no such version of the automation")

// noOtherError is that there is no version to compare with.
type noOtherError struct{ version int }

func (e *noOtherError) Error() string {
	return fmt.Sprintf("There is no version %d to compare with.", e.version)
}

// read is one version, errNotSaved when there is none of the number.
func (a *api) read(ctx context.Context, id string, version int) (*snapshot, error) {
	s, err := scanSnapshot(a.DB.QueryRowContext(ctx, `SELECT `+snapshotColumns+` FROM `+versionsFrom+
		` WHERE v.script_id = $1::uuid AND v.version = $2`, id, version).Scan)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotSaved
	}
	return s, err
}

func numbered(raw string) int {
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > math.MaxInt32 {
		return 0
	}
	return n
}

// one answers one version compared with another.
//
// @Summary      Read one version of an automation
// @Description  One version with its code and run form, and what it does differently from another one: the version before it, or the one with names. with=0 compares with none. For a library, functions says which functions are new, changed or gone; for any other automation GET .../versions/{version}/graph?compare= draws the steps. An older version can be compared with a newer one too: the answer then says what this version has that the other does not. runs_now, environments and roles are as in GET .../versions/list.
// @Tags         Scripts
// @Produce      json
// @Param        id       path   string  true   "Script ID"
// @Param        version  path   int     true   "Version number"
// @Param        with     query  int     false  "Version to compare with; the one before without it"
// @Success      200  {object}  Detail
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/versions/{version} [get]
func (a *api) one(w http.ResponseWriter, r *http.Request, au *automation) {
	out, err := a.detail(r.Context(), au, numbered(r.PathValue("version")), r.URL.Query()["with"])
	if none, ok := errors.AsType[*noOtherError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, none.Error())
		return
	}
	if errors.Is(err, errNotSaved) {
		httpjson.WriteError(w, http.StatusNotFound, "There is no such version.")
		return
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// detail is a version beside the one asked for, or else the one before it.
func (a *api) detail(ctx context.Context, au *automation, number int, asked []string) (*Detail, error) {
	s, err := a.read(ctx, au.id, number)
	if err != nil {
		return nil, err
	}
	previous, next, err := a.around(ctx, au.id, number)
	if err != nil {
		return nil, err
	}
	with := previous
	if len(asked) > 0 {
		with = numbered(asked[0])
	}
	var other *snapshot
	if with > 0 && with != number {
		if other, err = a.other(ctx, au.id, with); err != nil {
			return nil, err
		}
	}
	in, err := a.running(ctx, au)
	if err != nil {
		return nil, err
	}
	out := &Detail{Version: s.shown(other, au, in), Source: s.source, Params: s.form(), Next: next, Functions: []Function{}, Between: []Said{}}
	out.Previous = previous
	if other == nil {
		return out, nil
	}
	out.With = &Compared{Version: other.version, SavedAt: other.saved.SavedAt.UTC(), Source: other.source}
	if au.library {
		out.Functions = differ(other.source, s.source)
	}
	out.Between, err = a.between(ctx, au.id, other.version, s.version)
	return out, err
}

// other is the version to compare with.
func (a *api) other(ctx context.Context, id string, version int) (*snapshot, error) {
	s, err := a.read(ctx, id, version)
	if errors.Is(err, errNotSaved) {
		return nil, &noOtherError{version}
	}
	return s, err
}

// form is the questions of the version, empty for none.
func (s *snapshot) form() []script.Param {
	if s.params == nil {
		return []script.Param{}
	}
	return s.params
}

func (a *api) around(ctx context.Context, id string, number int) (previous, next int, err error) {
	err = a.DB.QueryRowContext(ctx, `SELECT COALESCE(MAX(version) FILTER (WHERE version < $2), 0), COALESCE(MIN(version) FILTER (WHERE version > $2), 0)
		FROM script_versions WHERE script_id = $1::uuid`, id, number).Scan(&previous, &next)
	if err != nil {
		return 0, 0, fmt.Errorf("reading the versions around: %w", err)
	}
	return previous, next, nil
}

func (a *api) between(ctx context.Context, id string, from, to int) ([]Said, error) {
	out := []Said{}
	if to-from < 2 {
		return out, nil
	}
	rows, err := a.DB.QueryContext(ctx, `SELECT version, created_at, author, change_summary FROM script_versions
		WHERE script_id = $1::uuid AND version > $2 AND version <= $3 ORDER BY version DESC LIMIT 200`, id, from, to)
	if err != nil {
		return nil, fmt.Errorf("reading the versions between: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s Said
		if err := rows.Scan(&s.Version, &s.SavedAt, &s.SavedBy, &s.ChangeSummary); err != nil {
			return nil, fmt.Errorf("reading the versions between: %w", err)
		}
		s.SavedAt = s.SavedAt.UTC()
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the versions between: %w", err)
	}
	return out, nil
}

// restore makes the code and the form of an older version the newest version.
//
// @Summary      Go back to a version
// @Description  Saves the code and the run form of an older version as a new version; the name, the description, the category and the tags stay as they are, and no version is lost. It passes the same checks as a save of the code: a test that fails refuses it with 400, and other results are answered 409 with the differences until change_summary and user_agreed are sent. Send If-Match with the automation's version to be told when somebody else saved in between. Restricted to the owner and administrators.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id       path  string     true   "Script ID"
// @Param        version  path  int        true   "Version to go back to"
// @Param        body     body  Agreement  false  "What is different"
// @Success      200  {object}  map[string]any
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/versions/{version}/restore [post]
func (a *api) restore(w http.ResponseWriter, r *http.Request, au *automation) {
	var body Agreement
	if !decode(w, r, &body) {
		return
	}
	number := numbered(r.PathValue("version"))
	s, err := a.read(r.Context(), au.id, number)
	switch {
	case errors.Is(err, errNotSaved):
		httpjson.WriteError(w, http.StatusNotFound, "There is no such version.")
		return
	case err != nil:
		a.fail(w, r, err)
		return
	case number == au.version:
		httpjson.WriteError(w, http.StatusBadRequest, "This version is the newest one already.")
		return
	}
	a.Save(w, r, Save{Source: s.source, Params: s.form(), Summary: said(body, fmt.Sprintf("It is version %d again.", number)), Agreed: body.UserAgreed})
}

// said is what the person wrote, or usual when they agreed without writing.
func said(body Agreement, usual string) string {
	if body.ChangeSummary == "" && body.UserAgreed {
		return usual
	}
	return body.ChangeSummary
}
