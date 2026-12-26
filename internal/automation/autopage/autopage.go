// Package autopage is what the page of one automation shows beside the
// automation itself: how its last runs went in a row, whether its connections
// can be reached with the rights it runs with, its newest files, who uses it
// (#3405, #3421), and the files it wrote as a list (#3420).
package autopage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/autolist"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore/streaks"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// Deps is what the routes read.
type Deps struct {
	DB *sql.DB
	// Caller is the signed-in person, nil for nobody.
	Caller func(*http.Request) *autolist.Caller
	// Reach is the connections somebody with the roles reaches, or everyone's
	// for nil.
	Reach func(ctx context.Context, roles []string) []connreach.Connection
}

type api struct{ Deps }

// Mount serves the routes.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, d Deps) {
	a := &api{Deps: d}
	mux.Handle("GET /api/v1/portal/scripts/{id}/overview", wrap(http.HandlerFunc(a.overview)))
	mux.Handle("GET /api/v1/portal/scripts/{id}/files/list", wrap(http.HandlerFunc(a.files)))
}

// Overview is what the first part of the page shows.
type Overview struct {
	// FailedInRow is how many of its newest runs failed one after the other,
	// and LastWorkedAt when one last worked.
	FailedInRow  int        `json:"failed_in_row" example:"4"`
	LastWorkedAt *time.Time `json:"last_worked_at,omitempty"`
	// UsualMS is how long half of its last runs took or less.
	UsualMS *int64 `json:"usual_ms,omitempty" example:"41000"`
	// Connections are the ones its code names, with what is wrong with each.
	Connections []Connection `json:"connections"`
	// MoreConnections is that the code works out the name of another one, so
	// Connections may not be all.
	MoreConnections bool `json:"more_connections,omitempty"`
	// UsedBy is how many automations load it, when it is a library, and Behind
	// how many of them an older version.
	UsedBy int `json:"used_by" example:"3"`
	Behind int `json:"behind" example:"1"`
	// Files are its three newest, Owner's sign-in and FileCount are for the
	// owner and administrators.
	Files     []File `json:"files,omitempty"`
	FileCount int    `json:"file_count,omitempty" example:"41"`
	// OwnerSignedInAt is when the owner last used the portal, and OwnerKnown
	// that the portal knows them at all.
	OwnerSignedInAt *time.Time `json:"owner_signed_in_at,omitempty"`
	OwnerKnown      *bool      `json:"owner_known,omitempty"`
}

// Connection is one the code names.
type Connection struct {
	Name        string `json:"name" example:"warehouse"`
	Kind        string `json:"kind,omitempty" example:"trino"`
	Description string `json:"description,omitempty"`
	// Problem is missing when there is no connection of the name, and
	// no_access when the rights the automation runs with do not reach it.
	Problem string `json:"problem,omitempty" example:"no_access" enums:"missing,no_access"`
}

// The problems of a connection.
const (
	problemMissing  = "missing"
	problemNoAccess = "no_access"
)

// automation is the row the routes start from.
type automation struct {
	id, name, owner, source string
	version                 int
	library, mine           bool
	roles                   []string
}

// find reads the automation of the request. Everyone signed in reads what an
// automation is; mine is that the caller is its owner or an administrator.
func (a *api) find(w http.ResponseWriter, r *http.Request) (*automation, *autolist.Caller, bool) {
	c := a.Caller(r)
	if c == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return nil, nil, false
	}
	au := &automation{id: r.PathValue("id")}
	err := sql.ErrNoRows
	if uuid.Validate(au.id) == nil {
		err = a.DB.QueryRowContext(r.Context(), `SELECT s.name, s.owner_email, s.source_code, s.version, s.library,
			COALESCE((SELECT v.author_roles FROM script_versions v WHERE v.script_id = s.id ORDER BY v.version DESC LIMIT 1), '{}')
			FROM scripts s WHERE s.id = $1::uuid`, au.id).Scan(&au.name, &au.owner, &au.source, &au.version, &au.library, pq.Array(&au.roles))
	}
	if errors.Is(err, sql.ErrNoRows) {
		httpjson.WriteError(w, http.StatusNotFound, "script not found")
		return nil, nil, false
	}
	if err != nil {
		a.fail(w, r, fmt.Errorf("reading the automation: %w", err))
		return nil, nil, false
	}
	au.mine = c.Admin || (au.owner != "" && strings.EqualFold(au.owner, c.Email))
	return au, c, true
}

func (*api) fail(w http.ResponseWriter, r *http.Request, err error) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Msg)
		return
	}
	reqlog.Failed(r, "automation page: reading failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "This part could not be loaded. Try again.")
}

// overview answers how one automation is doing.
//
// @Summary      How one automation is doing
// @Description  What the page of an automation shows beside its row of GET /portal/scripts/list?f.automation={id}: how many runs failed in a row and when one last worked, how long a run usually takes, the connections its code names with the ones that are missing or that its rights do not reach, and for a library how many automations load it. For its owner and administrators also its newest files and when the owner last used the portal.
// @Tags         Scripts
// @Produce      json
// @Param        id  path  string  true  "Script ID"
// @Success      200  {object}  Overview
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/overview [get]
func (a *api) overview(w http.ResponseWriter, r *http.Request) {
	au, c, ok := a.find(w, r)
	if !ok {
		return
	}
	out := &Overview{Connections: []Connection{}}
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() error { return a.lately(ctx, au, out) })
	g.Go(func() error { a.reached(ctx, au, out); return nil })
	if au.library {
		g.Go(func() error { return a.usedBy(ctx, au, out) })
	}
	if au.mine {
		g.Go(func() error {
			page, err := a.filesOf(ctx, au, c, listquery.Request{Page: 1, PerPage: 3})
			if err == nil {
				out.Files, out.FileCount = page.Items, page.Total
			}
			return err
		})
		g.Go(func() error { return a.owner(ctx, au, out) })
	}
	if err := g.Wait(); err != nil {
		a.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a *api) lately(ctx context.Context, au *automation, out *Overview) error {
	found, err := streaks.Read(ctx, a.DB, []string{au.id})
	if err != nil {
		return fmt.Errorf("reading the runs in a row: %w", err)
	}
	out.FailedInRow, out.LastWorkedAt = found[au.id].Failed, found[au.id].LastSuccessAt
	var usual sql.NullFloat64
	err = a.DB.QueryRowContext(ctx, `SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY ms) FROM (
		SELECT (metrics->>'duration_ms')::bigint AS ms FROM script_runs
		 WHERE script_id = $1::uuid AND status = 'succeeded' ORDER BY created_at DESC LIMIT 50) t WHERE ms > 0`, au.id).Scan(&usual)
	if err != nil {
		return fmt.Errorf("reading how long a run takes: %w", err)
	}
	if usual.Valid {
		ms := int64(usual.Float64)
		out.UsualMS = &ms
	}
	return nil
}

// reached checks the connections the code names against the rights of whoever
// saved it last, which its runs work with.
func (a *api) reached(ctx context.Context, au *automation, out *Overview) {
	report := scriptrun.Validate(au.source)
	out.MoreConnections = report.DynamicConnections
	if len(report.Connections) == 0 {
		return
	}
	all, theirs := map[string]connreach.Connection{}, map[string]bool{}
	for _, c := range a.Reach(ctx, nil) {
		all[c.Name] = c
	}
	for _, c := range a.Reach(ctx, append([]string{}, au.roles...)) {
		theirs[c.Name] = true
	}
	for _, name := range report.Connections {
		found, there := all[name]
		one := Connection{Name: name, Kind: found.Kind, Description: found.Description}
		switch {
		case !there:
			one.Problem = problemMissing
		case !theirs[name]:
			one.Problem = problemNoAccess
			one.Description = ""
		}
		out.Connections = append(out.Connections, one)
	}
}

func (a *api) usedBy(ctx context.Context, au *automation, out *Overview) error {
	err := a.DB.QueryRowContext(ctx, `SELECT COUNT(DISTINCT s.id), COUNT(DISTINCT s.id) FILTER (WHERE split_part(l, '@', 2) <> $2)
		FROM scripts s, unnest(s.library_loads) l WHERE split_part(l, '@', 1) = $1`, au.name, fmt.Sprint(au.version)).Scan(&out.UsedBy, &out.Behind)
	if err != nil {
		return fmt.Errorf("counting who loads the library: %w", err)
	}
	return nil
}

func (a *api) owner(ctx context.Context, au *automation, out *Overview) error {
	if au.owner == "" {
		return nil
	}
	var seen sql.NullTime
	err := a.DB.QueryRowContext(ctx, `SELECT last_seen_at FROM users WHERE email = lower($1)`, au.owner).Scan(&seen)
	known := err == nil
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reading when the owner was here: %w", err)
	}
	out.OwnerKnown = &known
	if seen.Valid {
		at := seen.Time.UTC()
		out.OwnerSignedInAt = &at
	}
	return nil
}
