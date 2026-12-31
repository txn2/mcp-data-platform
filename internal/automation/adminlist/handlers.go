package adminlist

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/eachrow"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/namesort"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// How a handler is doing.
const (
	StateOn          = "on"
	StateOff         = "off"
	StateCannotStart = "cannot_start"
	StateMissed      = "missed"
)

// The filters and orders both lists have.
const (
	fieldState      = "state"
	fieldOwner      = "owner"
	fieldAutomation = "automation"
)

const typeSchedule = "schedule"

// Handler is one thing that starts an automation.
type Handler struct {
	ID         string     `json:"id" example:"5b1c4e2a-7d0f-4a63-9d5e-1f2a3b4c5d6e"`
	Type       string     `json:"type" example:"webhook" enums:"schedule,endpoint,form,webhook,data,project,policy,transform,watch,integration"`
	Automation Automation `json:"automation"`
	// CronSpec, Timezone and EndsOn are when a schedule starts it.
	CronSpec string `json:"cron_spec,omitempty" example:"0 7 * * 1"`
	Timezone string `json:"timezone,omitempty" example:"UTC"`
	EndsOn   string `json:"ends_on,omitempty" example:"2026-12-31"`
	// Endpoint is the name of an endpoint's or a form's address.
	Endpoint string `json:"endpoint,omitempty" example:"holiday-hours"`
	// Source is the webhook source, the name of the file or the connection it
	// is about; FileKind and FileID are the file, and FileGone that it was
	// deleted. Operations are the calls of the connection, none for all.
	Source     string   `json:"source,omitempty" example:"supplier-prices"`
	FileKind   string   `json:"file_kind,omitempty" example:"asset"`
	FileID     string   `json:"file_id,omitempty"`
	FileGone   bool     `json:"file_gone,omitempty"`
	Operations []string `json:"operations,omitempty" example:"POST /refunds"`
	// Task is what an integration does for the portal.
	Task        string `json:"task,omitempty" example:"site_routing"`
	Environment string `json:"environment,omitempty" example:"dev"`

	// State says how it is doing: missed is that it is on but some events or
	// versions started nothing, and Reason why it, or the last of them, did not.
	State  string  `json:"state" example:"missed" enums:"on,off,cannot_start,missed"`
	Reason string  `json:"reason,omitempty" example:"The file was deleted. Nothing starts this automation any more."`
	Missed *Missed `json:"missed,omitempty"`
	// RunsOnResume is that a paused schedule missed a planned time, and runs
	// once as soon as it is turned on.
	RunsOnResume bool `json:"runs_on_resume,omitempty"`
	// CanTurnOff is false for an integration, which is changed in Settings.
	CanTurnOff bool      `json:"can_turn_off"`
	AddedAt    time.Time `json:"added_at"`
}

// Missed is the events or versions that started nothing since the last run.
type Missed struct {
	Count  int       `json:"count" example:"12"`
	LastAt time.Time `json:"last_at"`
}

// HandlerList is a page of handlers.
type HandlerList struct {
	Items []Handler `json:"items"`
	listquery.Counts
}

// handlers answers a page of all handlers.
//
// @Summary      List what starts the automations
// @Description  For administrators: a page of all handlers. q searches what starts the automation, the automation, its owner and the reason of a problem. Filters, each repeatable: f.show (attention: on, but it cannot start its automation or some events started nothing; off), f.type, f.owner (an address), f.state (on, off, cannot_start, missed), f.source (a webhook source, a file, a project or a connection), f.automation (an id). sort: automation (the order without one), state, owner, added, with - for descending. Turn several off or on with POST /portal/handlers/bulk.
// @Tags         Scripts
// @Produce      json
// @Param        q         query  string  false  "Search words"
// @Param        sort      query  string  false  "Order, such as state"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Items on a page (50, at most 200)"
// @Success      200  {object}  HandlerList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/handlers/list [get]
func (a *api) handlers(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, handlerColumns.Fields())
	if err != nil {
		answer(w, r, "handlers", nil, err)
		return
	}
	all, err := a.allHandlers(r.Context())
	out := &HandlerList{}
	out.Items, out.Counts = handlerColumns.Of(all, req)
	names := map[string]string{}
	for i := range all {
		names[all[i].Automation.ID] = all[i].Automation.title()
	}
	for i, v := range out.Filters[fieldAutomation] {
		out.Filters[fieldAutomation][i].Label = names[v.Value]
	}
	answer(w, r, "handlers", out, err)
}

var stateOrder = map[string]int{StateCannotStart: 0, StateMissed: 1, StateOn: 2, StateOff: 3}

var handlerColumns = listquery.Memory[Handler]{
	Text: func(h Handler) []string {
		return append([]string{h.CronSpec, h.Endpoint, h.Source, h.Task, h.Reason, strings.Join(h.Operations, "\n")}, h.Automation.names()...)
	},
	Owners: func(h Handler) []listquery.Owner { return h.Automation.owners() },
	Name:   func(h Handler) []string { return h.Automation.names() },
	Filters: map[string]func(Handler) []string{
		"show": func(h Handler) []string {
			switch h.State {
			case StateOff:
				return []string{"off"}
			case StateCannotStart, StateMissed:
				return []string{"attention"}
			}
			return nil
		},
		"type":     func(h Handler) []string { return []string{h.Type} },
		fieldOwner: func(h Handler) []string { return h.Automation.ownerKey() },
		fieldState: func(h Handler) []string { return []string{h.State} },
		"source": func(h Handler) []string {
			if h.Source == "" && !h.FileGone {
				return nil
			}
			return []string{h.Source}
		},
		fieldAutomation: func(h Handler) []string { return []string{h.Automation.ID} },
	},
	Sorts: map[string]func(x, y Handler) int{
		fieldAutomation: byAutomation,
		fieldState:      func(x, y Handler) int { return cmp.Compare(stateOrder[x.State], stateOrder[y.State]) },
		fieldOwner:      func(x, y Handler) int { return byText(x.Automation.ownerShown(), y.Automation.ownerShown()) },
		"added":         func(x, y Handler) int { return x.AddedAt.Compare(y.AddedAt) },
	},
	Default: func(x, y Handler) int {
		return cmp.Or(byAutomation(x, y), strings.Compare(x.Type, y.Type), strings.Compare(x.ID, y.ID))
	},
}

func byAutomation(x, y Handler) int {
	return cmp.Or(namesort.Compare(x.Automation.title(), y.Automation.title()), strings.Compare(x.Automation.ID, y.Automation.ID))
}

const handlersStmt = `SELECT h.id::text, h.type, h.enabled, h.created_at, s.id::text, s.name, s.display_name, s.owner_email,
	       COALESCE(u.first_name || ' ' || u.last_name, ''),
	       COALESCE(c.cron_spec, ''), COALESCE(c.timezone, ''), COALESCE(TO_CHAR(c.ends_on, 'YYYY-MM-DD'), ''), c.next_run_at,
	       CASE WHEN h.kind IN ('endpoint', 'integration') THEN h.target ELSE '' END, COALESCE(w.source, f.name, k.connection, CASE WHEN h.kind = 'project' THEN h.target END, ''),
	       COALESCE(d.file_kind, ''), COALESCE(d.file_id, ''), d.id IS NOT NULL AND f.file_id IS NULL, COALESCE(k.operations, '{}'),
	       COALESCE(c.environment, w.environment, d.environment, j.environment, ''), COALESCE(w.not_run_count, d.not_run_count, j.not_run_count, 0),
	       COALESCE(w.not_run_received_at, d.not_run_at, j.not_run_at), COALESCE(w.not_run_reason, d.not_run_reason, j.not_run_reason, ''), COALESCE(j.stopped, '')
	  FROM script_handlers h JOIN scripts s ON s.id = h.script_id
	  LEFT JOIN users u ON u.email = lower(s.owner_email)
	  LEFT JOIN script_schedules c ON h.kind = 'schedule' AND c.id = h.id
	  LEFT JOIN script_webhook_handlers w ON h.kind = 'webhook' AND w.id = h.id
	  LEFT JOIN script_data_handlers d ON h.kind = 'data' AND d.id = h.id
	  LEFT JOIN script_project_handlers j ON h.kind = 'project' AND j.id = h.id
	  LEFT JOIN stored_files f ON f.kind = d.file_kind AND f.file_id = d.file_id
	  LEFT JOIN call_handlers k ON h.kind IN ('policy', 'transform', 'watch') AND k.id = h.id`

func (a *api) allHandlers(ctx context.Context) ([]Handler, error) {
	all, reasons := []Handler{}, map[string]string{}
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return eachrow.Do(gctx, a.DB, eachrow.Query{What: "the handlers", SQL: handlersStmt}, func(rows *sql.Rows) error {
			h, err := a.scan(rows)
			all = append(all, h)
			return err
		})
	})
	g.Go(func() error {
		problems, err := a.Problems(gctx, nil)
		for _, p := range problems {
			reasons[p.Handler] = p.Reason
		}
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading what starts the automations: %w", err)
	}
	for i := range all {
		h := &all[i]
		if why := reasons[h.ID]; why != "" && h.State != StateOff {
			h.State, h.Reason, h.Missed = StateCannotStart, why, nil
		}
	}
	return all, nil
}

func (a *api) scan(rows *sql.Rows) (Handler, error) {
	h := Handler{State: StateOn}
	var on bool
	var name, reason, stopped string
	var due, last sql.NullTime
	var missed int
	au := &h.Automation
	if err := rows.Scan(&h.ID, &h.Type, &on, &h.AddedAt, &au.ID, &au.Name, &au.DisplayName, &au.Owner, &au.ownerName,
		&h.CronSpec, &h.Timezone, &h.EndsOn, &due, &name, &h.Source, &h.FileKind, &h.FileID, &h.FileGone, pq.Array(&h.Operations),
		&h.Environment, &missed, &last, &reason, &stopped); err != nil {
		return h, fmt.Errorf("a handler: %w", err)
	}
	h.AddedAt = h.AddedAt.UTC()
	h.CanTurnOff = h.Type != "integration"
	if h.CanTurnOff {
		h.Endpoint = name
	} else {
		h.Task = name
	}
	switch {
	case !on:
		h.State, h.Reason = StateOff, stopped
		h.RunsOnResume = h.Type == typeSchedule && a.missedOne(&h, due)
	case missed > 0:
		h.State, h.Reason, h.Missed = StateMissed, reason, &Missed{Count: missed, LastAt: last.Time.UTC()}
	}
	return h, nil
}

// missedOne is that a paused schedule has a planned time behind it.
func (a *api) missedOne(h *Handler, due sql.NullTime) bool {
	now := a.Now()
	sched := script.Schedule{CronSpec: h.CronSpec, Timezone: h.Timezone, EndsOn: h.EndsOn}
	return due.Valid && !due.Time.After(now) && !sched.Ended(now)
}
