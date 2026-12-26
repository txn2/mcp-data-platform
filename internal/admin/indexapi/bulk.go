package indexapi

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
)

var psql = sq.StatementBuilder.PlaceholderFormat(sq.Dollar)

// What can be done with items that failed.
const (
	doRetry  = "retry"
	doRemove = "remove"

	maxBody = 256 << 10
)

// changeTools are the names of the changes in the audit log.
var changeTools = map[string]string{doRetry: "retry_indexing", doRemove: "remove_from_failed_indexing"}

// BulkRequest names items that failed: some by key, or all with one reason.
type BulkRequest struct {
	Action string   `json:"action" example:"retry" enums:"retry,remove"`
	Keys   []string `json:"keys,omitempty" example:"resources/0b8f6f0e-5f0f-4c39-9d35-7a4c1c9a8a11"`
	Reason string   `json:"reason,omitempty" example:"too_long"`
}

// BulkAnswer is what became of them. For a reason only the numbers are given.
type BulkAnswer struct {
	bulkroute.Result
	// Done is how many are being indexed again, or left the list.
	Done int `json:"done" example:"19100"`
}

func (req BulkRequest) refused() string {
	_, known := reasonOf(req.Reason)
	switch {
	case changeTools[req.Action] == "":
		return "The action must be retry or remove."
	case (len(req.Keys) == 0) == (req.Reason == ""):
		return "Choose the items, or a reason."
	case len(req.Keys) > bulkroute.MaxItems:
		return fmt.Sprintf("You can choose up to %d items at once.", bulkroute.MaxItems)
	case req.Reason != "" && !known:
		return "This reason was not found."
	}
	return ""
}

// bulk handles POST /api/v1/admin/index-jobs/failed/bulk.
//
// @Summary      Index items that failed again, or take them off the list
// @Description  retry puts the named items, at most 500, or all that failed for one reason, in front of the queue. remove takes them off the list of what failed and repairs nothing: an item that fails again comes back to it. An item that is no longer on the list is skipped. Recorded in the audit log.
// @Tags         System
// @Accept       json
// @Produce      json
// @Param        body  body  BulkRequest  true  "Items, or a reason"
// @Success      200  {object}  BulkAnswer
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/index-jobs/failed/bulk [post]
func (c *Config) bulk(w http.ResponseWriter, r *http.Request) {
	var req BulkRequest
	if err := httpjson.DecodeBody(w, r, &req, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The request is not valid.")
		return
	}
	if msg := req.refused(); msg != "" {
		httpjson.WriteError(w, http.StatusBadRequest, msg)
		return
	}
	slices.Sort(req.Keys)
	req.Keys = slices.Compact(req.Keys)
	out, err := c.change(r.Context(), req)
	params := map[string]any{"done": out.Done}
	if req.Reason != "" {
		params["reason"] = req.Reason
	} else {
		params["items"] = req.Keys
	}
	c.Trail.Record(r.Context(), c.Admin(r), changeTools[req.Action], params, err)
	if err != nil {
		reqlog.Failed(r, "changing what could not be indexed failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The change could not be saved. Try again.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// chosen are the items on the list that a request names.
const chosen = `WITH chosen AS (SELECT DISTINCT j.source_kind, j.source_id FROM index_jobs j
	WHERE j.status = 'failed' AND j.resolved_at IS NULL AND `

// The newest error of an item is its reason, as on the list.
const newestOnly = ` AND NOT EXISTS (SELECT 1 FROM index_jobs n WHERE n.source_kind = j.source_kind AND n.source_id = j.source_id
	AND n.status = 'failed' AND n.resolved_at IS NULL AND n.id > j.id)`

// changeSQL is what a request does to the items it names, by their keys or by
// their reason. It answers the keys of those it changed.
func changeSQL(req BulkRequest, kinds []string) (query string, args []any) {
	where, arg := `(j.source_kind || '/' || j.source_id) = ANY($1)`+newestOnly, any(pq.Array(req.Keys))
	if req.Reason != "" {
		where, arg = `(`+reasonSQL+`) = $1`+newestOnly, any(req.Reason)
	}
	write, args := `) INSERT INTO index_jobs (source_kind, source_id, trigger_kind) SELECT source_kind, source_id, $2 FROM chosen
		WHERE source_kind = ANY($3) ON CONFLICT (source_kind, source_id) WHERE status IN ('pending', 'running') DO NOTHING
		RETURNING source_kind || '/' || source_id`, []any{arg, string(indexjobs.TriggerManualRetry), pq.Array(kinds)}
	if req.Action == doRemove {
		write, args = `), gone AS (UPDATE index_jobs f SET resolved_at = NOW() FROM chosen WHERE f.source_kind = chosen.source_kind AND f.source_id = chosen.source_id
			AND f.status = 'failed' AND f.resolved_at IS NULL RETURNING f.source_kind, f.source_id)
			SELECT DISTINCT source_kind || '/' || source_id FROM gone`, []any{arg}
	}
	return chosen + where + write, args
}

func (c *Config) change(ctx context.Context, req BulkRequest) (BulkAnswer, error) {
	out := BulkAnswer{Action: req.Action, Applied: []string{}, Skipped: []bulkroute.Skipped{}}
	query, args := changeSQL(req, c.kindsIndexed())
	rows, err := c.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return out, fmt.Errorf("changing what failed: %w", err)
	}
	defer func() { _ = rows.Close() }()
	done := map[string]bool{}
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return out, fmt.Errorf("changing what failed: %w", err)
		}
		done[key] = true
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("changing what failed: %w", err)
	}
	out.Done = len(done)
	out.Requested = max(out.Done, len(req.Keys))
	for _, key := range req.Keys {
		if done[key] {
			out.Applied = append(out.Applied, key)
			continue
		}
		out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: key, Reason: skipped[req.Action]})
	}
	if req.Action == doRetry && out.Done > 0 {
		// The queue is read every few seconds without this too.
		_, _ = c.DB.ExecContext(ctx, `SELECT pg_notify($1, '')`, indexjobs.NotifyChannel)
	}
	return out, nil
}

var skipped = map[string]string{
	doRetry:  "The item is already being indexed or is no longer on the list.",
	doRemove: "The item is no longer on the list.",
}

func (c *Config) kindsIndexed() []string {
	if c.Queue == nil {
		return []string{}
	}
	return c.Queue.Kinds()
}
