// Package codetests is the tests of an automation as its page shows them
// (#3406): what the saved version's tests found, run again when somebody asks,
// and the code no test reaches.
package codetests

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"strings"
	"time"

	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave/plainwords"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttest"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/testreport"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

const (
	maxBody = 1 << 20
	// longest bounds one run of the tests.
	longest = 2 * time.Minute
)

// Deps is what the routes read.
type Deps struct {
	Scripts interface {
		GetByID(ctx context.Context, id string) (*script.Script, error)
	}
	Versions interface {
		GetVersion(ctx context.Context, scriptID string, version int) (*script.Version, error)
	}
	Gate *scriptsave.Gate
	// SignedIn reports whether the request has a signed-in person.
	SignedIn func(*http.Request) bool
	// Owned is the id of the automation in the path for its owner or an
	// administrator, or writes the refusal and reports false.
	Owned func(w http.ResponseWriter, r *http.Request) (id, actor string, ok bool)
	Saver func(*http.Request) scriptsave.Caller
}

type api struct{ Deps }

// Mount serves the routes.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	a := &api{Deps: d}
	mux.Handle("GET /api/v1/portal/scripts/{id}/tests", wrap(http.HandlerFunc(a.saved)))
	mux.Handle("POST /api/v1/portal/scripts/{id}/tests", wrap(http.HandlerFunc(a.run)))
}

// Results is what the tests of a source found.
type Results struct {
	// Version is the version tested, and SavedAt when it was saved. Yours
	// means the unsaved source sent was tested, not the version.
	Version int        `json:"version" example:"9"`
	SavedAt *time.Time `json:"saved_at,omitempty"`
	Yours   bool       `json:"yours,omitempty"`
	// Kept is false for a version saved before results were kept.
	Kept   bool   `json:"kept"`
	Tests  []Test `json:"tests"`
	Passed int    `json:"passed" example:"3"`
	Failed int    `json:"failed" example:"0"`
	// Percent is how much of the code the tests reach, and Needed how much a
	// save asks for.
	Percent int `json:"percent" example:"94"`
	Needed  int `json:"needed" example:"80"`
	// Untested is each stretch of lines no test reaches, and Lines how many
	// lines that is.
	Untested []Stretch `json:"untested"`
	Lines    int       `json:"untested_lines" example:"3"`
	// Unread names each part of the result no test looks at.
	Unread []string `json:"unread,omitempty"`
	// NotRun is why the tests did not run at all.
	NotRun string `json:"not_run,omitempty"`
}

// Test is one test.
type Test struct {
	Name string `json:"name" example:"test_main"`
	// Text is what the author wrote about it.
	Text   string `json:"text,omitempty" example:"The report has one row for each store."`
	Passed bool   `json:"passed"`
	// Line is where it failed, or where the test begins.
	Line    int    `json:"line" example:"41"`
	Failure string `json:"failure,omitempty"`
	NotRun  bool   `json:"not_run,omitempty"`
}

// Stretch is lines no test reaches, with the first of them.
type Stretch struct {
	From int    `json:"from" example:"12"`
	To   int    `json:"to" example:"14"`
	Code string `json:"code" example:"if not region:"`
}

// saved answers what the tests of the saved version found.
//
// @Summary      Read the results of an automation's tests
// @Description  What the tests of the newest version found when it was saved: each test with the words its author wrote about it, how much of the code they reach, and the lines no test reaches. kept is false for a version saved before results were kept.
// @Tags         Scripts
// @Produce      json
// @Param        id   path  string  true  "Script ID"
// @Success      200  {object}  codetests.Results
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/tests [get]
func (a *api) saved(w http.ResponseWriter, r *http.Request) {
	if !a.SignedIn(r) {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	sc := a.script(w, r, r.PathValue("id"))
	if sc == nil {
		return
	}
	v, err := a.Versions.GetVersion(r.Context(), sc.ID, sc.Version)
	if err != nil || v == nil {
		if err != nil {
			reqlog.Failed(r, "automation tests: reading the version failed", err)
		}
		httpjson.WriteError(w, http.StatusInternalServerError, "The tests could not be loaded. Try again.")
		return
	}
	out := of(v.Source, v.Tests)
	out.Version, out.SavedAt = v.Version, &v.CreatedAt
	httpjson.WriteJSON(w, http.StatusOK, out)
}

type runRequest struct {
	// Source is unsaved code to test; empty tests the saved version.
	Source string `json:"source,omitempty"`
}

// run runs the tests now.
//
// @Summary      Run an automation's tests
// @Description  Runs the tests of the saved version, or of the unsaved source sent, with the recorded answers they name, and answers what they found. Nothing is saved or written. Restricted to the automation's owner and administrators.
// @Tags         Scripts
// @Accept       json
// @Produce      json
// @Param        id    path  string                true   "Script ID"
// @Param        body  body  codetests.runRequest  false  "Unsaved code to test"
// @Success      200  {object}  codetests.Results
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/tests [post]
func (a *api) run(w http.ResponseWriter, r *http.Request) {
	id, _, ok := a.Owned(w, r)
	if !ok {
		return
	}
	var in runRequest
	if r.ContentLength != 0 && json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in) != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	sc := a.script(w, r, id)
	if sc == nil {
		return
	}
	source := script.DraftSource(in.Source, sc)
	if refused := plainwords.OfSource(source); refused != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The tests cannot run: the code has a mistake. Press “Check” to see it.")
		return
	}
	ctx, stop := context.WithTimeout(r.Context(), longest)
	defer stop()
	report, err := a.Gate.Tests(ctx, scriptsave.Request{
		Existing: sc, Name: sc.Name, Source: source, Params: sc.Params, Caller: a.Saver(r),
	})
	out := of(source, scriptsave.TestReport(report))
	out.Version, out.Yours, out.Kept = sc.Version, source != sc.Source, true
	switch {
	case ctx.Err() != nil:
		out.NotRun = "The tests took longer than two minutes and were stopped."
	case err != nil:
		out.NotRun = err.Error()
	default:
		out.Unread = report.Unread
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a *api) script(w http.ResponseWriter, r *http.Request, id string) *script.Script {
	sc, err := a.Scripts.GetByID(r.Context(), id)
	if err != nil || sc == nil {
		httpjson.WriteError(w, http.StatusNotFound, "script not found")
		return nil
	}
	return sc
}

// of is the report with the code it is about.
func of(source string, report *testreport.Report) Results {
	out := Results{Tests: []Test{}, Untested: []Stretch{}, Needed: int(scripttest.MinCoverage), Kept: report != nil}
	if report == nil {
		return out
	}
	out.Passed, out.Failed, out.Percent = report.Passed, report.Failed, int(math.Floor(report.Coverage.Percent))
	about := written(source)
	for _, t := range report.Tests {
		if t.Line == 0 {
			t.Line = about[t.Name].line
		}
		out.Tests = append(out.Tests, Test{
			Name: t.Name, Text: about[t.Name].text, Passed: t.Passed, Line: t.Line, Failure: t.Failure, NotRun: t.NotRun,
		})
	}
	lines := strings.Split(source, "\n")
	for _, gap := range plainwords.Gaps(report.Coverage.MissedLines) {
		code := ""
		if gap.Line > 0 && gap.Line <= len(lines) {
			code = strings.TrimSpace(lines[gap.Line-1])
		}
		out.Untested = append(out.Untested, Stretch{From: gap.Line, To: gap.ToLine, Code: code})
	}
	out.Lines = len(report.Coverage.MissedLines)
	return out
}

type def struct {
	line int
	text string
}

// written is each function of source by its name: its line and the first line
// of what its author wrote about it.
func written(source string) map[string]def {
	out := map[string]def{}
	file, err := scriptdialect.Options.Parse("tests", source, 0)
	if err != nil {
		return out
	}
	for _, stmt := range file.Stmts {
		d, ok := stmt.(*syntax.DefStmt)
		if !ok {
			continue
		}
		one := def{line: int(d.Def.Line)}
		if first, ok := d.Body[0].(*syntax.ExprStmt); ok {
			if lit, ok := first.X.(*syntax.Literal); ok {
				said, _ := lit.Value.(string)
				one.text, _, _ = strings.Cut(strings.TrimSpace(said), "\n")
			}
		}
		out[d.Name.Name] = one
	}
	return out
}
