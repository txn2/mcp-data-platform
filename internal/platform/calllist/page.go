package calllist

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"

	sq "github.com/Masterminds/squirrel"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord/callhttp"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord/callsent"
	"github.com/txn2/mcp-data-platform/internal/platform/callrecord/calltarget"
)

// Page is the page of one call.
type Page struct {
	Item
	// SessionTitle is what its session was about.
	SessionTitle string `json:"session_title,omitempty" example:"Weekly sales for the north stores"`
	// Reads are the references of the tables it read, or of the operation it
	// called, that the catalog has.
	Reads []string `json:"reads"`
	// Asked is the operation a request to an API called, as the API catalog
	// describes it. It is missing when nothing describes it, and when the
	// reader may not use it.
	Asked *Asked `json:"asked,omitempty"`
	// Values are what a request sent, without its credentials: what is
	// published with it when with_values is sent. Missing when it sent none, or
	// when the platform did not keep them, or not any more.
	Values *callsent.Values `json:"values,omitempty"`
	// ToolTitle is what a person reads for its tool.
	ToolTitle string `json:"tool_title" example:"Call an API"`
	// RetentionDays is after how many days a call that nothing came of is
	// deleted.
	RetentionDays int `json:"retention_days" example:"90"`
	// Blocked is why it cannot be published whatever is made from it:
	// not_described, reads_nothing, not_in_catalog, not_kept, no_catalog, or
	// empty.
	Blocked string `json:"blocked,omitempty" example:"not_in_catalog" enums:"not_described,reads_nothing,not_in_catalog,not_kept,no_catalog"`
	// CanTakeBack is whether the reader may take back that it was published or
	// declined: an administrator always, the person whose call it is when they
	// decided it themselves.
	CanTakeBack bool `json:"can_take_back" example:"true"`
	// Queue is where it stands among the calls that wait for review.
	Queue Queue `json:"queue"`
}

// Asked is an operation of an API. Its page is the operation's on the
// connection of the call, with spec when it has one.
type Asked struct {
	OperationID string `json:"operation_id" example:"getForecast"`
	Spec        string `json:"spec,omitempty" example:"weather"`
	Method      string `json:"method" example:"GET"`
	Path        string `json:"path" example:"/v1/forecast"`
	Summary     string `json:"summary,omitempty" example:"Get the weekly forecast"`
}

// Queue is the calls that wait for review, the most used first, as seen from
// one call. For a call that does not wait, Next is the first that does.
type Queue struct {
	Total int `json:"total" example:"14"`
	// Position counts from 1, 0 for a call that does not wait.
	Position int    `json:"position" example:"3"`
	Previous string `json:"previous,omitempty" example:"9b1c0f26-1a3e-4c5f-9d0b-2f7a6e5c4d31"`
	Next     string `json:"next,omitempty" example:"3f0a7c11-0b7f-4f0e-8b52-6f1a2f9f0c55"`
}

// page answers one call.
//
// @Summary      Read a call's page
// @Description  One call with what became of it, what was made from it, what it read that the catalog has, for a request to an API the operation it called and what it sent without its credentials, why it could not be published, what its session was about, and where it stands among the calls that wait for review. A call that is not the caller's answers as one that is not there; the administrators' route reads any.
// @Tags         Calls
// @Produce      json
// @Param        id  path  string  true  "Call record ID"
// @Success      200  {object}  Page
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/calls/{id}/page [get]
// @Router       /admin/calls/{id}/page [get]
func (a *api) page(w http.ResponseWriter, r *http.Request, s scope) {
	rec, err := a.Calls.Get(r.Context(), s.of(r))
	if err != nil {
		a.failed(w, r, "the call could not be read", err)
		return
	}
	out, err := a.around(r, rec, s)
	if err != nil {
		a.failed(w, r, "the call could not be read", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// around reads what the page says beside the record.
func (a *api) around(r *http.Request, rec *callrecord.Record, s scope) (*Page, error) {
	out := &Page{
		Record: *rec, Review: rec.Review(), Reads: []string{}, Blocked: callrecord.BlockedNoCatalog,
		ToolTitle: a.ToolTitle(r.Context(), rec.ToolName), RetentionDays: a.RetentionDays,
		CanTakeBack: s.of(r).MayTakeBack(*rec),
	}
	g, ctx := errgroup.WithContext(r.Context())
	if op := calltarget.Operation(rec.OperationID, rec.Targets); rec.Kind == callrecord.KindAPI && op != "" {
		g.Go(func() error {
			template := ""
			if asked, ok := a.Describe(r.WithContext(ctx), rec.Connection, op, s.all); ok {
				out.Asked, template = &asked, asked.Path
			}
			var err error
			out.Values, err = callsent.Reader{DB: a.DB}.Of(ctx, rec.ID, template)
			return err
		})
	}
	g.Go(func() (err error) {
		out.SessionTitle, err = a.Session(ctx, rec.SessionID)
		return err
	})
	g.Go(func() (err error) {
		out.Queue, err = a.queue(ctx, rec.ID, s)
		return err
	})
	if a.Promoter != nil {
		g.Go(func() (err error) {
			var held []string
			held, out.Blocked, err = a.Promoter.Reads(ctx, *rec)
			out.Reads = append(out.Reads, held...)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading what is around a call: %w", err)
	}
	return out, nil
}

func (a *api) queue(ctx context.Context, id string, s scope) (Queue, error) {
	order := "OVER (ORDER BY " + callrecord.ListReuse + " DESC, r.created_at DESC, r.event_id DESC)"
	waiting := sq.Select("r.id", "row_number() "+order+" AS place", "lag(r.id) "+order+" AS before", "lead(r.id) "+order+" AS after", "count(*) OVER () AS total").
		From(callrecord.ListFrom).Where(s.reach()).Where(sq.Eq{callrecord.ListReview: callrecord.ReviewWaiting})
	var q Queue
	var first string
	ask := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).
		Select("COALESCE(max(total), 0)", "COALESCE(max(id::text) FILTER (WHERE place = 1), '')").
		Column("COALESCE(max(place) FILTER (WHERE id::text = ?), 0)", id).
		Column("COALESCE(max(before::text) FILTER (WHERE id::text = ?), '')", id).
		Column("COALESCE(max(after::text) FILTER (WHERE id::text = ?), '')", id).
		FromSelect(waiting, "q")
	err := s.calls().Read(ctx, a.DB, ask, func(rows *sql.Rows) error {
		return rows.Scan(&q.Total, &first, &q.Position, &q.Previous, &q.Next)
	})
	if err != nil {
		return q, fmt.Errorf("reading the calls that wait for review: %w", err)
	}
	if q.Position == 0 {
		q.Next = first
	}
	return q, nil
}

// unpublish takes a published call out of the catalog.
//
// @Summary      Take a published call back
// @Description  Takes the call out of the catalog: a query off every table it was listed on, a request off its operation. The call waits for review again. An administrator takes back any; the person whose call it is only what they published themselves, otherwise 403. Refused with 409 when it is not published any more.
// @Tags         Calls
// @Produce      json
// @Param        id  path  string  true  "Call record ID"
// @Success      200  {object}  callrecord.Record
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/calls/{id}/unpublish [post]
// @Router       /admin/calls/{id}/unpublish [post]
func (a *api) unpublish(w http.ResponseWriter, r *http.Request, s scope) {
	answer(w)(a.Promoter.Unpublish(r.Context(), s.of(r)))
}

// putBack takes the decline of a call back.
//
// @Summary      Put a declined call back for review
// @Description  Takes back that somebody declined the call, with the reason they gave. The call waits for review again. An administrator takes back any; the person whose call it is only what they declined themselves, otherwise 403. Refused with 409 when it is not declined any more.
// @Tags         Calls
// @Produce      json
// @Param        id  path  string  true  "Call record ID"
// @Success      200  {object}  callrecord.Record
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/calls/{id}/put-back [post]
// @Router       /admin/calls/{id}/put-back [post]
func (a *api) putBack(w http.ResponseWriter, r *http.Request, s scope) {
	answer(w)(a.Promoter.PutBack(r.Context(), s.of(r)))
}

func answer(w http.ResponseWriter) func(*callrecord.Record, error) {
	return func(rec *callrecord.Record, err error) {
		if !callhttp.WriteActionError(w, err) {
			httpjson.WriteJSON(w, http.StatusOK, rec)
		}
	}
}
