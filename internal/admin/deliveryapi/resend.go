package deliveryapi

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// resendTool is the name of a resend in the audit log.
const resendTool = "resend_notifications"

const (
	maxResendBody = 64 << 10
	goneMessage   = "It is not in the history any more."
)

// ResendRequest names the messages to send again: some by id, or all that
// failed for one reason.
type ResendRequest struct {
	IDs    []string `json:"ids,omitempty" example:"4211"`
	Reason string   `json:"reason,omitempty" example:"no_answer"`
}

// ResendAnswer is what is being sent again. A message that is not is in
// skipped with the reason.
type ResendAnswer struct {
	bulkroute.Result
	// Batch is the address of what comes of them. Empty when none is sent.
	Batch string `json:"batch,omitempty" example:"5f0c1b7e2d9a4c33"`
}

// BatchState is what came of the messages that were sent again together.
type BatchState struct {
	Batch    string    `json:"batch"`
	ResentAt time.Time `json:"resent_at"`
	Total    int       `json:"total" example:"52"`
	Sending  int       `json:"sending" example:"0"`
	// Waiting are the ones not tried yet, and Retrying those of them whose
	// last try failed.
	Waiting  int `json:"waiting" example:"12"`
	Retrying int `json:"retrying" example:"12"`
	Sent     int `json:"sent" example:"40"`
	Failed   int `json:"failed" example:"0"`
}

func (req ResendRequest) refused() string {
	_, known := reasonOf(req.Reason)
	switch {
	case (len(req.IDs) == 0) == (req.Reason == ""):
		return "Name the messages to send again, or one reason."
	case len(req.IDs) > bulkroute.MaxItems:
		return fmt.Sprintf("At most %d messages can be named at once.", bulkroute.MaxItems)
	case req.Reason != "" && !known:
		return "There is no such reason."
	}
	return ""
}

// resend handles POST /api/v1/admin/notifications/resend.
//
// @Summary      Send failed messages again
// @Description  Sends the named messages again, at most 500, or all that failed for one reason. Each gets its tries and its 7 days anew. Only a message that failed can be sent again, and only while its channel is there and on, the person still has access, and the message or request it is about still stands: any other is left as it is, with why. Recorded in the audit log.
// @Tags         Notifications
// @Accept       json
// @Produce      json
// @Param        body  body  ResendRequest  true  "Messages, or a reason"
// @Success      200  {object}  ResendAnswer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/notifications/resend [post]
func (c *Config) resend(w http.ResponseWriter, r *http.Request) {
	var req ResendRequest
	if err := httpjson.DecodeBody(w, r, &req, maxResendBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The request is not readable.")
		return
	}
	if msg := req.refused(); msg != "" {
		httpjson.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	out, err := c.sendAgain(r.Context(), req)
	params := map[string]any{"sent_again": len(out.Applied), "skipped": len(out.Skipped), "batch": out.Batch}
	if req.Reason != "" {
		params["reason"] = req.Reason
	} else {
		params["messages"] = req.IDs
	}
	c.Trail.Record(r.Context(), c.Admin(r), resendTool, params, err)
	if err != nil {
		listanswer.Failed(w, r, "the messages to send again", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (c *Config) sendAgain(ctx context.Context, req ResendRequest) (ResendAnswer, error) {
	slices.Sort(req.IDs)
	req.IDs = slices.Compact(req.IDs)
	out := ResendAnswer{Action: "resend", Requested: len(req.IDs), Applied: []string{}, Skipped: []bulkroute.Skipped{}}
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, fmt.Errorf("beginning to send messages again: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	seen, again, err := choose(ctx, tx, req, &out)
	if err != nil {
		return out, err
	}
	if req.Reason != "" {
		out.Requested = len(seen)
	}
	for _, id := range req.IDs {
		if !seen[id] {
			out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: id, Reason: goneMessage})
		}
	}
	if len(again) == 0 {
		return out, nil
	}
	if out.Batch, err = queueAgain(ctx, tx, again); err != nil {
		return out, err
	}
	for _, id := range again {
		out.Applied = append(out.Applied, strconv.FormatInt(id, decimal))
	}
	return out, nil
}

// queueAgain makes the messages wait to be sent, all of them as one batch, and
// commits tx.
func queueAgain(ctx context.Context, tx *sql.Tx, again []int64) (string, error) {
	batch := audit.NewEventID()
	if _, err := tx.ExecContext(ctx, `UPDATE notifications SET status = 'pending', attempts = 0, last_error = '', locked_until = NULL,
		scheduled_for = NOW(), resent_at = NOW(), resent_batch = $2 WHERE id = ANY($1)`, pq.Array(again), batch); err != nil {
		return "", fmt.Errorf("sending messages again: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_notify($1, '')`, notifyqueue.NotifyChannel); err != nil {
		return "", fmt.Errorf("waking the sender of messages: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", fmt.Errorf("sending messages again: %w", err)
	}
	return batch, nil
}

// chosen locks the messages a request names, by reason or by id.
func chosen(req ResendRequest) sq.SelectBuilder {
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("n.id", refusalSQL).From(from).OrderBy("n.id").Suffix("FOR UPDATE OF n")
	if req.Reason != "" {
		q = q.Where("n.status = 'failed'").Where(reasonSQL+" = ?", req.Reason)
	} else {
		numbers := []int64{}
		for _, id := range req.IDs {
			if n, ok := numberOf(id); ok {
				numbers = append(numbers, n)
			}
		}
		q = q.Where("n.id = ANY(?)", pq.Array(numbers)).Where("n.status <> 'inbox'")
	}
	return q
}

// choose locks the messages req names and tells those that can be sent again.
// The ones that cannot go to out.Skipped, for a reason at most as many as a
// request can name.
func choose(ctx context.Context, tx *sql.Tx, req ResendRequest, out *ResendAnswer) (seen map[string]bool, again []int64, err error) {
	text, args, err := chosen(req).ToSql()
	if err != nil {
		return nil, nil, fmt.Errorf("asking for the messages to send again: %w", err)
	}
	rows, err := tx.QueryContext(ctx, text, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("reading the messages to send again: %w", err)
	}
	defer func() { _ = rows.Close() }()
	seen = map[string]bool{}
	for rows.Next() {
		var id int64
		var refusal string
		if err := rows.Scan(&id, &refusal); err != nil {
			return nil, nil, fmt.Errorf("reading a message to send again: %w", err)
		}
		name := strconv.FormatInt(id, decimal)
		seen[name] = true
		switch {
		case refusal == "":
			again = append(again, id)
		case len(out.Skipped) < bulkroute.MaxItems:
			out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: name, Reason: refusals[refusal]})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("reading the messages to send again: %w", err)
	}
	return seen, again, nil
}

// cameOf counts what came of a batch.
func cameOf(batch string) sq.SelectBuilder {
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("COUNT(*)", "COALESCE(MAX(resent_at), NOW())",
		"COUNT(*) FILTER (WHERE status = 'sending')", "COUNT(*) FILTER (WHERE status = 'pending')",
		"COUNT(*) FILTER (WHERE status = 'pending' AND last_error <> '')",
		"COUNT(*) FILTER (WHERE status = 'sent')", "COUNT(*) FILTER (WHERE status = 'failed')").
		From("notifications").Where(sq.Eq{"resent_batch": batch})
}

// batch handles GET /api/v1/admin/notification-batches/{batch}.
//
// @Summary      Get what came of messages sent again together
// @Description  How many of them are being sent, wait, were sent and failed. The list shows them with f.batch.
// @Tags         Notifications
// @Produce      json
// @Param        batch  path  string  true  "The batch of the answer to sending them again"
// @Success      200  {object}  BatchState
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/notification-batches/{batch} [get]
func (c *Config) batch(w http.ResponseWriter, r *http.Request) {
	out := BatchState{Batch: r.PathValue("batch")}
	err := listquery.SQL{}.Read(r.Context(), c.DB, cameOf(out.Batch), func(rows *sql.Rows) error {
		if err := rows.Scan(&out.Total, &out.ResentAt, &out.Sending, &out.Waiting, &out.Retrying, &out.Sent, &out.Failed); err != nil {
			return fmt.Errorf("counting the messages sent again: %w", err)
		}
		return nil
	})
	if err != nil {
		listanswer.Failed(w, r, "the messages sent again", err)
		return
	}
	if out.Total == 0 {
		httpjson.WriteError(w, http.StatusNotFound, "There are no messages that were sent again together with this address.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
