package webhooklistapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// RefusedLine is a refused request, or several in a row that were refused for
// the same reason.
type RefusedLine struct {
	ID     string `json:"id" example:"4711"`
	Source string `json:"source" example:"stock-counts"`
	// Outcome is what kind of refusal it is, and Reason what the server wrote
	// down: text to show as it is.
	Outcome string `json:"outcome" example:"unauthorized"`
	Reason  string `json:"reason" example:"the signature does not match"`
	// At is the last one and FirstAt the first of Count.
	At      time.Time `json:"at"`
	FirstAt time.Time `json:"first_at"`
	Count   int64     `json:"count" example:"142"`
	// RequestHash is the SHA-256 of the request's body, and EventIDs the ids
	// of its first events, both empty for a request that was not read so far.
	RequestHash string   `json:"request_hash"`
	EventIDs    []string `json:"event_ids"`
}

// RefusedAnswer is the list of what was refused.
type RefusedAnswer struct {
	Items []RefusedLine `json:"items"`
	listquery.Counts
	// Totals is how many were refused with each outcome in the chosen time
	// and sources. A source keeps the last Kept lines of each outcome, so
	// there can be more than the lines show.
	Totals map[string]int64 `json:"totals"`
	Kept   int              `json:"kept" example:"50"`
}

// keptLines is how many lines whstore keeps for each source and outcome.
const keptLines = 50

const (
	filterAt     = "at"
	columnSource = "w.source"
	columnAt     = "w.rejected_at"
)

var refusedList = listquery.SQL{
	From:    "webhook_rejections w",
	Reach:   sq.Expr("TRUE"),
	Default: columnAt + " DESC",
	Tie:     "w.id DESC",
	Search: func(text string) sq.Sqlizer {
		return listquery.Contains(text, columnSource, "w.reason", "w.request_hash", "array_to_string(w.event_ids, ' ')")
	},
	Best: func(text string) sq.Sqlizer {
		return sq.Expr("CASE WHEN w.source = lower(?) THEN 0 WHEN starts_with(w.source, lower(?)) THEN 1 ELSE 2 END", text, text)
	},
	Filters: map[string]listquery.Filter{
		"outcome": {Column: "w.outcome"},
		"source":  {Column: columnSource},
		filterAt:  {Time: columnAt},
	},
	Sorts: map[string]string{filterAt: columnAt, "count": "w.count", "source": columnSource},
}

// refusedColumns are what a line reads.
var refusedColumns = []string{
	"w.id::text", columnSource, "w.outcome", "w.reason", columnAt,
	"COALESCE(w.first_at, w.rejected_at)", "w.count", "w.request_hash", "w.event_ids",
}

// refused handles GET /api/v1/admin/webhooks/refused.
//
// @Summary      List the refused requests of webhook sources
// @Description  Lists the requests, messages and rows that sources refused, the newest first, with their reason (#3490). Those refused in a row for one reason are one line with their number. A message that could not be read is outcome unreadable, so f.source with f.outcome=unreadable lists them for one mailbox (#3495). A source keeps the last 50 lines of each outcome; totals counts all of them.
// @Tags         Webhooks
// @Produce      json
// @Param        q          query  string    false  "Search in the source, the reason, the hash and the event ids"
// @Param        f.outcome  query  []string  false  "unauthorized, too_large, rate_limited, buffer_full, write_failed, invalid_body, sender_gone, spool_full or unreadable"  collectionFormat(multi)
// @Param        f.source   query  []string  false  "Source name"  collectionFormat(multi)
// @Param        f.at       query  string    false  "1h, 24h, 7d or two days such as 2026-12-01..2026-12-05"
// @Param        tz         query  string    false  "The time zone of the days"
// @Param        sort       query  string    false  "at, count or source; a leading minus turns it round"
// @Param        page       query  int       false  "Page, from 1"
// @Param        per_page   query  int       false  "Lines on a page, at most 200"
// @Success      200  {object}  RefusedAnswer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/webhooks/refused [get]
func (h *handler) refused(w http.ResponseWriter, r *http.Request) {
	const lines = "the refused requests"
	req, err := listquery.Read(r, refusedList.Fields())
	if err != nil {
		listanswer.Failed(w, r, lines, err)
		return
	}
	out, err := h.refusedLines(r.Context(), req)
	if err != nil {
		listanswer.Failed(w, r, lines, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (h *handler) refusedLines(ctx context.Context, req listquery.Request) (RefusedAnswer, error) {
	out := RefusedAnswer{Items: []RefusedLine{}, Totals: map[string]int64{}, Kept: keptLines}
	in, err := h.span(req)
	if err != nil {
		return out, err
	}
	q, err := refusedList.Rows(req, refusedColumns...)
	if err != nil {
		return out, fmt.Errorf("building the list: %w", err)
	}
	err = refusedList.Read(ctx, h.cfg.DB, q, func(rows *sql.Rows) error {
		l, err := refusedLine(rows)
		out.Items = append(out.Items, l)
		return err
	})
	if err != nil {
		return out, fmt.Errorf("reading the refused requests: %w", err)
	}
	if out.Counts, err = refusedList.Count(ctx, h.cfg.DB, req); err != nil {
		return out, fmt.Errorf("counting the refused requests: %w", err)
	}
	counts, err := h.cfg.Facts.OutcomeCounts(ctx, req.Filters["source"], in.From, in.To)
	if err != nil {
		return out, err
	}
	for outcome, n := range counts {
		if outcome != outcomeAccepted && outcome != outcomeSetupCheck {
			out.Totals[outcome] = n
		}
	}
	return out, nil
}

func refusedLine(rows *sql.Rows) (RefusedLine, error) {
	var l RefusedLine
	if err := rows.Scan(&l.ID, &l.Source, &l.Outcome, &l.Reason, &l.At, &l.FirstAt, &l.Count, &l.RequestHash, pq.Array(&l.EventIDs)); err != nil {
		return l, fmt.Errorf("reading a refused request: %w", err)
	}
	if l.EventIDs == nil {
		l.EventIDs = []string{}
	}
	return l, nil
}

// span is the time from the earliest to the latest one chosen.
func (h *handler) span(req listquery.Request) (listquery.Period, error) {
	var out listquery.Period
	for i, value := range req.Filters[filterAt] {
		p, err := listquery.Within(value, req.Zone, h.cfg.Now())
		if err != nil {
			return out, fmt.Errorf("reading the time: %w", err)
		}
		if i == 0 {
			out = p
			continue
		}
		if p.From.Before(out.From) {
			out.From = p.From
		}
		if p.To.IsZero() || !out.To.IsZero() && p.To.After(out.To) {
			out.To = p.To
		}
	}
	return out, nil
}
