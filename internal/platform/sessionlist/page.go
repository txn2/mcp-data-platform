package sessionlist

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/sessionview"
	"github.com/txn2/mcp-data-platform/internal/toollist"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// Page is what the page of one session says above its steps.
type Page struct {
	Item
	// Tools and Connections are what its calls used.
	Tools       []string `json:"tools"`
	Connections []string `json:"connections"`
	// Script is the script that ran, of a session that is one.
	Script *Script `json:"script,omitempty"`
	// SavedAssets and SavedInsights are what it saved, the first one first. An
	// asset somebody deleted since says when.
	SavedAssets   []SavedAsset             `json:"saved_assets"`
	SavedInsights []sessionview.InsightRef `json:"saved_insights"`
	RetentionDays int                      `json:"retention_days" example:"90"`
}

// Script is a script and the run that made a session's calls.
type Script struct {
	ID      string `json:"id"`
	Name    string `json:"name" example:"nightly-store-report"`
	Version int    `json:"version" example:"4"`
	// Status is the run's: running, succeeded, failed and so on.
	Status string `json:"status" example:"succeeded"`
}

// SavedAsset is an asset a session saved, as it is now.
type SavedAsset struct {
	ID          string     `json:"id" example:"ast_7c1e"`
	Name        string     `json:"name" example:"Q3 revenue by region"`
	ContentType string     `json:"content_type" example:"text/csv"`
	Version     int        `json:"version" example:"3"`
	CreatedAt   time.Time  `json:"created_at"`
	DeletedAt   *time.Time `json:"deleted_at,omitempty"`
}

// page answers one session without its steps.
//
// @Summary      Read a session's page
// @Description  What one session was about, who had it, when, how many calls it made and failed, the script that ran it, and the assets and insights it saved. A session that is not the caller's answers as one that is not there; the administrators' route reads any. Its steps are at /steps.
// @Tags         Sessions
// @Produce      json
// @Param        id  path  string  true  "Session number"
// @Success      200  {object}  Page
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sessions/{id}/page [get]
// @Router       /admin/sessions/{id}/page [get]
func (a *api) page(w http.ResponseWriter, r *http.Request, s scope) {
	out, err := a.read(r.Context(), r.PathValue("id"), s)
	if err != nil {
		failed(w, r, "the session could not be read", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// read reads a session the scope admits, and only then what it saved.
func (a *api) read(ctx context.Context, id string, s scope) (*Page, error) {
	sum, err := a.sessions.Get(ctx, sessionview.Scope{SessionID: id, UserID: s.user})
	if err != nil {
		return nil, fmt.Errorf("reading a session: %w", err)
	}
	out := &Page{
		Tools: sum.Tools, Connections: sum.Connections, RetentionDays: a.RetentionDays,
		ID: sum.SessionID, Kind: sum.Kind, Person: sum.UserEmail, Persona: sum.Persona, StartedAt: sum.StartedAt, LastActiveAt: sum.LastActiveAt,
		Calls: sum.CallCount, Failed: sum.FailureCount, Assets: sum.AssetCount, Insights: sum.InsightCount,
	}
	if out.Person == "" {
		out.Person = sum.UserID
	}
	var purpose, tool string
	var script Script
	var scripted bool
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { purpose, tool, err = a.began(ctx, id, s); return err })
	g.Go(func() (err error) { script, scripted, err = a.script(ctx, id); return err })
	g.Go(func() (err error) { out.SavedAssets, err = a.saved(ctx, id); return err })
	g.Go(func() (err error) { out.SavedInsights, err = a.sessions.Insights(ctx, id); return err })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading what a session was about: %w", err)
	}
	if scripted {
		out.Script, out.Running = &script, script.Status == "running"
	}
	out.Title, out.TitleFrom = titleOf(out.Kind, purpose, script.Name, a.Titles(ctx).Of(tool))
	return out, nil
}

func (a *api) began(ctx context.Context, id string, s scope) (purpose, tool string, err error) {
	err = a.DB.QueryRowContext(ctx, `
		SELECT COALESCE((array_agg(purpose ORDER BY timestamp, id) FILTER (WHERE purpose <> ''))[1], ''),
		       COALESCE((array_agg(tool_name ORDER BY timestamp, id))[1], '')
		  FROM audit_logs WHERE session_id = $1 AND ($2 OR user_id = $3)`, id, s.all, s.user).Scan(&purpose, &tool)
	if err != nil {
		return "", "", fmt.Errorf("reading a session's first call: %w", err)
	}
	return purpose, tool, nil
}

func (a *api) script(ctx context.Context, id string) (s Script, found bool, err error) {
	err = a.DB.QueryRowContext(ctx, `SELECT s.id, s.name, r.version, r.status
		FROM script_runs r JOIN scripts s ON s.id = r.script_id WHERE r.id = $1`, id).Scan(&s.ID, &s.Name, &s.Version, &s.Status)
	if errors.Is(err, sql.ErrNoRows) {
		return s, false, nil // no script ran it, or it was deleted
	}
	if err != nil {
		return s, false, fmt.Errorf("reading a session's script: %w", err)
	}
	return s, true, nil
}

func (a *api) saved(ctx context.Context, id string) ([]SavedAsset, error) {
	rows, err := a.DB.QueryContext(ctx, `SELECT id, name, content_type, current_version, created_at, deleted_at
		FROM portal_assets WHERE session_id = $1 ORDER BY created_at, id`, id)
	if err != nil {
		return nil, fmt.Errorf("reading a session's assets: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []SavedAsset{}
	for rows.Next() {
		var s SavedAsset
		if err := rows.Scan(&s.ID, &s.Name, &s.ContentType, &s.Version, &s.CreatedAt, &s.DeletedAt); err != nil {
			return nil, fmt.Errorf("reading a session's asset: %w", err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading a session's assets: %w", err)
	}
	return out, nil
}

// Step is one call of a session.
type Step struct {
	EventID string `json:"event_id" example:"evt_a1b2c3d4e5f6"`
	// CallID opens the page of the call, for a query or a request that has
	// one.
	CallID string    `json:"call_id,omitempty" example:"9b1c0f26-1a3e-4c5f-9d0b-2f7a6e5c4d31"`
	At     time.Time `json:"at"`
	Tool   string    `json:"tool" example:"trino_query"`
	// ToolTitle is what a person reads for the tool: its name in words, when the
	// platform no longer has it.
	ToolTitle  string `json:"tool_title" example:"Run a query"`
	Purpose    string `json:"purpose,omitempty" example:"Sizing Q3 revenue by region"`
	Connection string `json:"connection,omitempty" example:"acme-warehouse"`
	Failed     bool   `json:"failed"`
	// Held is a call that ran nothing: it waited for a person.
	Held       bool   `json:"held"`
	Error      string `json:"error,omitempty"`
	DurationMS int64  `json:"duration_ms" example:"143"`
	// Line is where in its script the call is written, 0 outside a script.
	Line int `json:"line,omitempty" example:"14"`
}

// Steps is a page of a session's calls.
type Steps struct {
	Items []Step `json:"items"`
	listquery.Counts
}

func (s scope) steps(id string, titles toollist.Titles) listquery.SQL {
	return listquery.SQL{
		From:  "audit_logs e LEFT JOIN call_records c ON c.event_id = e.id",
		Reach: sq.And{sq.Eq{"e.session_id": id}, s.reach("e.user_id")},
		Search: func(text string) sq.Sqlizer {
			return inTitles(text, titles, "e.tool_name", nil, "e.purpose", "e.connection", "e.error_message")
		},
		Filters: map[string]listquery.Filter{withFailed: having("(NOT e.success AND NOT " + ranNothing + ")")},
		Sorts:   map[string]string{"at": "e.timestamp"},
		Default: "e.timestamp", Tie: "e.id",
	}
}

// ranNothing is audit.SQLRanNothing, whose column only audit_logs has.
const ranNothing = audit.SQLRanNothing

// steps answers a page of a session's calls.
//
// @Summary      List a session's steps
// @Description  The calls of one session, the first one first, each with the title of its tool. q searches the reason, the title and the name of the tool, the connection and the error; f.failed=yes keeps the ones that failed. sort=-at puts the last one first. A session that is not the caller's answers as one that is not there; the administrators' route reads any.
// @Tags         Sessions
// @Produce      json
// @Param        id        path   string   true   "Session number"
// @Param        q         query  string   false  "Words"
// @Param        f.failed  query  string   false  "yes: failed calls only"
// @Param        sort      query  string   false  "at, or -at"
// @Param        page      query  integer  false  "Page, from 1"
// @Param        per_page  query  integer  false  "Steps on a page (default 50, at most 200)"
// @Success      200  {object}  Steps
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/sessions/{id}/steps [get]
// @Router       /admin/sessions/{id}/steps [get]
func (a *api) steps(w http.ResponseWriter, r *http.Request, s scope) {
	l := s.steps(r.PathValue("id"), a.Titles(r.Context()))
	req, err := listquery.Read(r, l.Fields())
	var out Steps
	if err == nil {
		out.Counts, err = l.Count(r.Context(), a.DB, req)
	}
	if err == nil && out.All == 0 {
		err = sessionview.ErrNotFound
	}
	if err == nil {
		out.Items, err = a.stepRows(r.Context(), l, req)
	}
	if err != nil {
		failed(w, r, "the session's steps could not be read", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a *api) stepRows(ctx context.Context, l listquery.SQL, req listquery.Request) ([]Step, error) {
	q, err := l.Rows(req, "e.id", "COALESCE(c.id::text, '')", "e.timestamp", "e.tool_name", "COALESCE(e.purpose, '')", "COALESCE(e.connection, '')",
		"e.success", ranNothing, "COALESCE(e.error_message, '')", "COALESCE(e.duration_ms, 0)", "e.call_site")
	if err != nil {
		return nil, fmt.Errorf("asking for steps: %w", err)
	}
	out, titles := []Step{}, a.Titles(ctx)
	err = l.Read(ctx, a.DB, q, func(rows *sql.Rows) error {
		var st Step
		var ok bool
		var site pq.StringArray
		if err := rows.Scan(&st.EventID, &st.CallID, &st.At, &st.Tool, &st.Purpose, &st.Connection, &ok, &st.Held, &st.Error, &st.DurationMS, &site); err != nil {
			return fmt.Errorf("reading a step: %w", err)
		}
		st.Failed, st.Line, st.ToolTitle = !ok && !st.Held, lineOf(site), titles.Of(st.Tool)
		out = append(out, st)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading steps: %w", err)
	}
	return out, nil
}

// lineOf is the line the call is written on: the innermost of the positions
// a script's call records, each "line:column".
func lineOf(site []string) int {
	if len(site) == 0 {
		return 0
	}
	line, _, _ := strings.Cut(site[len(site)-1], ":")
	n, err := strconv.Atoi(line)
	if err != nil {
		return 0
	}
	return n
}
