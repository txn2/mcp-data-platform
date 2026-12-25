package eventsapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/auditapi"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// Session is the session an event belongs to.
type Session struct {
	ID        string    `json:"id"`
	Calls     int       `json:"calls" example:"4"`
	StartedAt time.Time `json:"started_at"`
}

// Page is one event.
type Page struct {
	Item
	// Event is everything the log holds of it. Its parameters are what was
	// sent, missing when they were not kept.
	Event audit.Event `json:"event"`
	// Session is missing for an event outside a session.
	Session *Session `json:"session_facts,omitempty"`
	// Approval is the request that was filed for a call that waited, missing
	// when none was.
	Approval string `json:"approval_id,omitempty"`
	// Place is where the event stands in the list with the same address.
	Place listquery.Place `json:"place"`
}

// page handles GET /api/v1/admin/audit/events/{id}/page.
//
// @Summary      Get one event with its place in the list
// @Description  Everything the log holds of an event, how many calls its session has and when it began, the approval a call that waited asked for, and the events before and after it in the list. Send the q, f.* and sort of the list. The place of an event further down than the first 5,000 is not looked for.
// @Tags         Audit
// @Produce      json
// @Param        id  path  string  true  "Event"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/audit/events/{id}/page [get]
func (c *Config) page(w http.ResponseWriter, r *http.Request) {
	titles := c.Titles(r.Context())
	l := c.list(titles)
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	id := r.PathValue("id")
	found, err := c.Events.Query(r.Context(), audit.QueryFilter{ID: id, Limit: 1})
	if err != nil {
		listanswer.Failed(w, r, "the event", err)
		return
	}
	if len(found) == 0 {
		httpjson.WriteError(w, http.StatusNotFound, "There is no event with this address. Events are removed after some time.")
		return
	}
	out := Page{Event: found[0]}
	limited, done := context.WithTimeout(r.Context(), patience)
	defer done()
	g, ctx := errgroup.WithContext(limited)
	g.Go(func() error {
		one := l
		one.Search, one.Filters = nil, nil
		q, err := one.Rows(listquery.Request{Page: 1, PerPage: 1}, columns...)
		if err != nil {
			return fmt.Errorf("reading the event: %w", err)
		}
		return one.Read(ctx, c.DB, q.Where("e.id = ?", id), func(rows *sql.Rows) (err error) {
			out.Item, err = scan(rows, titles)
			return err
		})
	})
	g.Go(func() (err error) {
		out.Place, err = l.Place(ctx, c.DB, req, "e.id", id)
		return err
	})
	g.Go(func() error { return c.session(ctx, &out) })
	g.Go(func() error { return c.approval(ctx, &out) })
	if err := g.Wait(); err != nil {
		failed(limited, w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// session reads what the log keeps of the event's session.
func (c *Config) session(ctx context.Context, of *Page) error {
	if of.Event.SessionID == "" {
		return nil
	}
	s := Session{ID: of.Event.SessionID}
	err := c.DB.QueryRowContext(ctx, `SELECT call_count, started_at FROM audit_sessions WHERE session_id = $1 AND user_id = $2`,
		s.ID, of.Event.UserID).Scan(&s.Calls, &s.StartedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading the session of an event: %w", err)
	}
	of.Session = &s
	return nil
}

// approval is the first request filed for the same tool and connection by the
// person whose call waited, within a day of it: the call itself is stored
// before the person is asked.
func (c *Config) approval(ctx context.Context, of *Page) error {
	e := &of.Event
	if e.ErrorCategory != audit.CategoryInputRequired || e.UserEmail == "" {
		return nil
	}
	err := c.DB.QueryRowContext(ctx, `
		SELECT id FROM approval_requests
		WHERE lower(requester_email) = lower($1) AND call_tool = $2 AND call_connection = $3
		  AND created_at >= $4::timestamptz AND created_at < $4::timestamptz + INTERVAL '1 day'
		ORDER BY created_at LIMIT 1`, e.UserEmail, e.ToolName, e.Connection, e.Timestamp).Scan(&of.Approval)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reading the approval of an event: %w", err)
	}
	return nil
}

// export handles GET /api/v1/admin/audit/events/list/export.
//
// @Summary      Save the events of a list as a file
// @Description  The events the list shows with the same q and f.*, newest first and at most 10,000, as CSV or JSON. The file says when more match. The export is recorded in the audit log.
// @Tags         Audit
// @Produce      json
// @Produce      text/csv
// @Param        format  query  string  false  "csv or json (default csv)"
// @Success      200  {file}    file
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/audit/events/list/export [get]
func (c *Config) export(w http.ResponseWriter, r *http.Request) {
	l := c.list(c.Titles(r.Context()))
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	// The newest first, whatever the order on the page.
	req.Sort, req.Page, req.PerPage = "", 1, Bound+1
	limited, done := context.WithTimeout(r.Context(), patience)
	defer done()
	var of auditapi.Chosen
	q, err := l.Rows(req, "e.id", timeColumn)
	if err == nil {
		err = l.Read(limited, c.DB, q, func(rows *sql.Rows) error {
			var id string
			var at time.Time
			if err := rows.Scan(&id, &at); err != nil {
				return fmt.Errorf("reading an event: %w", err)
			}
			if len(of.IDs) == Bound {
				of.More = true
				return nil
			}
			of.IDs, of.Oldest = append(of.IDs, id), at
			return nil
		})
	}
	if err != nil {
		failed(limited, w, r, err)
		return
	}
	c.Save(w, r, of)
}
