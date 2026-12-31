package notifyhttp

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// readAllKind is the undo step of marking everything read.
const readAllKind = "notifications-read"

// ListAPI is the Inbox's Notifications page (#3309): the caller's own rows
// with search, kinds and numbers, and what marks them. The recipient in every
// statement is the signed-in address, so an id of somebody else's row changes
// and says nothing.
type ListAPI struct {
	DB        *sql.DB
	Steps     *undo.Steps
	UserEmail func(*http.Request) string
	// Retention is how long a notification is kept, zero for no limit.
	Retention time.Duration
}

// ListItem is one notification on the page.
type ListItem struct {
	HistoryItem
	// Channel is the channel a message to everyone in it came through.
	Channel string `json:"channel,omitempty" example:"store-news"`
	// ThreadID is the conversation the notification is about.
	ThreadID string `json:"thread_id,omitempty" example:"th_5QYV0K3MZ1"`
}

// ListPage is a page of the caller's notifications.
type ListPage struct {
	Items []ListItem `json:"items"`
	listquery.Counts
	// RetentionDays is how long they are kept, 0 for no limit.
	RetentionDays int `json:"retention_days" example:"90"`
}

// MarkUnreadRequest names the rows to mark as not read.
type MarkUnreadRequest struct {
	IDs []int64 `json:"ids" validate:"required"`
}

// ReadAllResponse is how many rows were marked read, and how to take it back.
type ReadAllResponse struct {
	Marked int64        `json:"marked" example:"12"`
	Undo   *undo.Ticket `json:"undo,omitempty"`
}

// Mount serves the page behind wrap, the portal's authentication.
func (a *ListAPI) Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	a.Steps.Register(readAllKind, undo.Route("POST", "/api/v1/portal/notifications/read-all"), undo.TheirOwn, a.unreadAgain)
	mux.Handle("GET /api/v1/portal/notifications/list", wrap(a.mine(a.list)))
	mux.Handle("POST /api/v1/portal/notifications/unread", wrap(a.mine(a.markUnread)))
	mux.Handle("POST /api/v1/portal/notifications/read-all", wrap(a.mine(a.readAll)))
}

func (a *ListAPI) mine(next func(http.ResponseWriter, *http.Request, string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		email := notification.NormalizeAddress(a.UserEmail(r))
		if email == "" {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r, email)
	})
}

// shown is the caller's rows the Inbox shows: one still inside its undo window
// is not there yet, and a persona without the Feedback area is shown nothing
// about a conversation.
func shown(r *http.Request, email string) sq.And {
	out := sq.And{sq.Eq{"n.recipient": email}, sq.Expr("n.visible_at <= NOW()")}
	if hidden := hiddenKinds(r); len(hidden) > 0 {
		out = append(out, sq.Expr("COALESCE(n.payload->>'kind', '') <> ALL(?::text[])", pq.Array(hidden)))
	}
	if reads := notifyqueue.Reached(r.Context(), "n"); reads != nil {
		out = append(out, reads)
	}
	return out
}

func notifications(r *http.Request, email string) listquery.SQL {
	return listquery.SQL{
		From: `notifications n LEFT JOIN users u ON u.email = lower(n.payload->>'actor')
			LEFT JOIN portal_thread_events e ON e.id = n.payload->>'event_id'`,
		Reach:  shown(r, email),
		Search: func(text string) sq.Sqlizer { return listquery.Owned(text, did, saidIn...) },
		Filters: map[string]listquery.Filter{
			"category": {Column: "n.category"},
			"unread": {Fixed: []string{"yes"}, Match: func(values []string) (sq.Sqlizer, error) {
				if len(values) != 1 || values[0] != "yes" {
					return nil, &listquery.RefusedError{Msg: "unread is yes, or left out"}
				}
				return sq.Expr("n.read_at IS NULL"), nil
			}},
			"at": {Time: "n.visible_at"},
		},
		Default: "n.visible_at DESC", Tie: "n.id DESC",
	}
}

// list answers a page of the caller's notifications.
//
// @Summary      List my notifications
// @Description  The caller's notifications, the newest first. q searches the sentence, the message, the person, the automation and the channel. f.unread=yes keeps those not read, f.category a kind (share, comment, mention, budget, approval, alert, script_run, connection_auth, review_queue, verification, channel, message, account), f.at a time. A caller without the Feedback area is shown, and counted, nothing about a conversation. A notification about a page of a project the caller can no longer open is left out, and so is one about a budget of an item they cannot open or of figures they may not read.
// @Tags         Notifications
// @Produce      json
// @Param        q           query  string    false  "Words"
// @Param        f.unread    query  string    false  "yes: not read yet"
// @Param        f.category  query  []string  false  "Kind"
// @Param        f.at        query  []string  false  "When it arrived"
// @Param        page        query  integer   false  "Page, from 1"
// @Param        per_page    query  integer   false  "Notifications on a page (default 50, at most 200)"
// @Success      200  {object}  ListPage
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/notifications/list [get]
func (a *ListAPI) list(w http.ResponseWriter, r *http.Request, email string) {
	l := notifications(r, email)
	req, err := listquery.Read(r, l.Fields())
	out := ListPage{RetentionDays: int(a.Retention / (24 * time.Hour))}
	if err == nil {
		out.Counts, err = l.Count(r.Context(), a.DB, req)
	}
	if err == nil {
		out.Items, err = a.items(r.Context(), l, req)
	}
	if err != nil {
		listFailed(w, r, "your notifications could not be loaded", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (a *ListAPI) items(ctx context.Context, l listquery.SQL, req listquery.Request) ([]ListItem, error) {
	q, err := l.Rows(req, "n.id", "n.category", "COALESCE(n.channel, '')", "n.payload", "n.visible_at", "n.read_at IS NULL", "COALESCE(e.thread_id, '')")
	if err != nil {
		return nil, fmt.Errorf("asking for notifications: %w", err)
	}
	out := []ListItem{}
	err = l.Read(ctx, a.DB, q, func(rows *sql.Rows) error {
		var n notification.Notification
		var payload []byte
		var it ListItem
		var unread bool
		if err := rows.Scan(&n.ID, &n.Category, &n.Channel, &payload, &n.VisibleAt, &unread, &it.ThreadID); err != nil {
			return fmt.Errorf("reading a notification: %w", err)
		}
		if err := json.Unmarshal(payload, &n.Payload); err != nil {
			return fmt.Errorf("reading what a notification says: %w", err)
		}
		it.HistoryItem, it.Channel = historyItem(n), n.Channel
		it.Unread = unread
		out = append(out, it)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("reading notifications: %w", err)
	}
	return out, nil
}

// markUnread marks rows of the caller as not read.
//
// @Summary      Mark my notifications as not read
// @Description  Marks the caller's own notifications named in ids as not read. An id that is not the caller's changes nothing. Takes back marking one read.
// @Tags         Notifications
// @Accept       json
// @Produce      json
// @Param        body  body  MarkUnreadRequest  true  "Notifications"
// @Success      200  {object}  MarkReadResponse
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/notifications/unread [post]
func (a *ListAPI) markUnread(w http.ResponseWriter, r *http.Request, email string) {
	var req MarkUnreadRequest
	if err := httpjson.DecodeBody(w, r, &req, maxMarkReadBody); err != nil || len(req.IDs) == 0 || len(req.IDs) > maxMarkRead {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("name 1 to %d notifications", maxMarkRead))
		return
	}
	n, err := changed(a.DB.ExecContext(r.Context(),
		`UPDATE notifications SET read_at = NULL WHERE recipient = $1 AND id = ANY($2) AND read_at IS NOT NULL`, email, pq.Array(req.IDs)))
	if err != nil {
		listFailed(w, r, "the change could not be saved; try again", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, MarkReadResponse{Marked: n})
}

// readAll marks every notification the caller is shown as read.
//
// @Summary      Mark all my notifications read
// @Description  Marks every notification the caller is shown as read. The answer's undo takes it back: the same ones are not read again.
// @Tags         Notifications
// @Produce      json
// @Success      200  {object}  ReadAllResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/notifications/read-all [post]
func (a *ListAPI) readAll(w http.ResponseWriter, r *http.Request, email string) {
	out, err := a.markAll(r, email)
	if err != nil {
		listFailed(w, r, "the change could not be saved; try again", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// markingAllFailed wraps what stopped every notification from being marked.
const markingAllFailed = "marking all read: %w"

// markAll marks and keeps the step in one transaction. The time the rows are
// given is what finds them again.
func (a *ListAPI) markAll(r *http.Request, email string) (out ReadAllResponse, err error) {
	ctx := r.Context()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, fmt.Errorf(markingAllFailed, err)
	}
	defer func() { _ = tx.Rollback() }()
	at := time.Now().UTC().Truncate(time.Microsecond)
	query, args, err := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Update("notifications n").Set("read_at", at).
		Where("n.read_at IS NULL").Where(shown(r, email)).ToSql()
	if err != nil {
		return out, fmt.Errorf(markingAllFailed, err)
	}
	if out.Marked, err = changed(tx.ExecContext(ctx, query, args...)); err != nil {
		return out, err
	}
	if out.Marked > 0 {
		if out.Undo, err = a.Steps.Keep(ctx, tx, undo.Step{Kind: readAllKind, Subject: email, By: a.UserEmail(r), Before: at}); err != nil {
			return out, fmt.Errorf(markingAllFailed, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return out, fmt.Errorf(markingAllFailed, err)
	}
	return out, nil
}

// unreadAgain takes readAll back.
func (a *ListAPI) unreadAgain(ctx context.Context, _, email string, before json.RawMessage) error {
	var at time.Time
	if err := json.Unmarshal(before, &at); err != nil {
		return fmt.Errorf("reading when they were read: %w", err)
	}
	_, err := changed(a.DB.ExecContext(ctx, `UPDATE notifications SET read_at = NULL WHERE recipient = $1 AND read_at = $2`, email, at))
	return err
}

func changed(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, fmt.Errorf("marking notifications: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("counting the marked notifications: %w", err)
	}
	return n, nil
}

// listFailed answers a request the list cannot answer in its own words, and
// anything else as doing, its cause in the log.
func listFailed(w http.ResponseWriter, r *http.Request, doing string, err error) {
	if refused, ok := errors.AsType[*listquery.RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Error())
		return
	}
	reqlog.Failed(r, "notifications page failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, doing)
}
