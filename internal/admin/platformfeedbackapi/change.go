package platformfeedbackapi

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"
	"golang.org/x/mod/semver"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

const (
	undoStatus = "platform_feedback_status"
	auditTool  = "set_platform_feedback_status"
	auditPosts = "posts"
	maxBody    = 256 << 10
	// ReasonGone is why a post that is not there was skipped.
	ReasonGone = "This post was not found."
)

// Args go with the action.
type Args struct {
	// Release is for done, and Reason for declined.
	Release string `json:"release,omitempty" example:"v1.200.0"`
	Reason  string `json:"reason,omitempty" example:"Prompts do this already."`
}

// Request marks posts.
type Request struct {
	// Action is the status they get.
	Action string   `json:"action" example:"done" enums:"open,planned,done,declined" validate:"required"`
	IDs    []string `json:"ids" example:"pfb_3f9a1000aa01bc02" validate:"required"`
	Args   Args     `json:"args"`
}

// Changed is what was marked.
type Changed struct {
	bulkroute.Result
	// Posts are the changed posts as they are now.
	Posts []Post       `json:"posts"`
	Undo  *undo.Ticket `json:"undo,omitempty"`
}

// was is a post's status before a change, and set when the change was made.
type was struct {
	ID      string     `json:"id"`
	Status  string     `json:"status"`
	Release string     `json:"release"`
	Reason  string     `json:"reason"`
	By      string     `json:"by"`
	At      *time.Time `json:"at"`
	Set     time.Time  `json:"set"`
}

// bulk handles POST /api/v1/admin/platform-feedback/posts/bulk.
//
// @Summary      Mark posts of Platform feedback
// @Description  Gives up to 500 posts a status: open, planned, done with args.release, or declined with args.reason. An agent that reports the same thing again is told the release or the reason. A post that has the status already is skipped. undo takes the change back for 10 minutes.
// @Tags         Platform feedback
// @Accept       json
// @Produce      json
// @Param        body  body  Request  true  "The posts and their new status"
// @Success      200  {object}  Changed
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/platform-feedback/posts/bulk [post]
func (c *Config) bulk(w http.ResponseWriter, r *http.Request) {
	var req Request
	if err := httpjson.DecodeBody(w, r, &req, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The request is not valid.")
		return
	}
	ch, err := platformfeedback.StatusChange{Status: req.Action, Release: req.Args.Release, Reason: req.Args.Reason}.Checked()
	if invalid, ok := errors.AsType[*platformfeedback.InvalidError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, invalid.Msg)
		return
	}
	slices.Sort(req.IDs)
	req.IDs = slices.Compact(req.IDs)
	if len(req.IDs) == 0 || len(req.IDs) > bulkroute.MaxItems {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("Choose from 1 to %d posts.", bulkroute.MaxItems))
		return
	}
	by := c.Admin(r)
	out, err := c.mark(r.Context(), req.IDs, ch, by)
	c.Trail.Record(r.Context(), by, auditTool, map[string]any{auditPosts: req.IDs, "status": ch.Status, "release": ch.Release}, err)
	if err == nil && len(out.Applied) > 0 {
		out.Posts, err = c.byID(r.Context(), out.Applied...)
	}
	if err != nil {
		listanswer.Failed(w, r, "the posts", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (c *Config) mark(ctx context.Context, ids []string, ch platformfeedback.StatusChange, by string) (Changed, error) {
	out := Changed{Action: ch.Status, Requested: len(ids), Applied: []string{}, Skipped: []bulkroute.Skipped{}, Posts: []Post{}}
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, fmt.Errorf("marking posts: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	before, err := lock(ctx, tx, ids)
	if err != nil {
		return out, err
	}
	set := time.Now().UTC().Truncate(time.Microsecond)
	steps := out.sort(ids, before, ch)
	for i := range steps {
		steps[i].Set = set
	}
	if len(steps) == 0 {
		return out, nil
	}
	if _, err := tx.ExecContext(ctx, `UPDATE platform_feedback SET status = $2, status_release = $3, status_reason = $4, status_changed_by = $5, status_changed_at = $6
		WHERE id = ANY($1)`, pq.Array(out.Applied), ch.Status, ch.Release, ch.Reason, by, set); err != nil {
		return out, fmt.Errorf("marking posts: %w", err)
	}
	if out.Undo, err = c.Trail.Steps.Keep(ctx, tx, undo.Step{Kind: undoStatus, Subject: auditPosts, By: by, Before: steps}); err != nil {
		return out, fmt.Errorf("keeping how to undo it: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return out, fmt.Errorf("marking posts: %w", err)
	}
	return out, nil
}

// sort puts each post among the applied or the skipped, and returns what the
// applied ones were.
func (out *Changed) sort(ids []string, before []was, ch platformfeedback.StatusChange) []was {
	steps := []was{}
	for _, id := range ids {
		i := slices.IndexFunc(before, func(w was) bool { return w.ID == id })
		switch {
		case i < 0:
			out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: id, Reason: ReasonGone})
		case before[i].Status == ch.Status && before[i].Release == ch.Release && before[i].Reason == ch.Reason:
			out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: id, Reason: already[ch.Status]})
		default:
			steps, out.Applied = append(steps, before[i]), append(out.Applied, id)
		}
	}
	return steps
}

var already = map[string]string{
	platformfeedback.StatusOpen: "The status is already Open.", platformfeedback.StatusPlanned: "The status is already Planned.",
	platformfeedback.StatusDone: "The post is already marked as shipped in this release.", platformfeedback.StatusDeclined: "The post is already declined for this reason.",
}

func lock(ctx context.Context, tx *sql.Tx, ids []string) ([]was, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, status, status_release, status_reason, status_changed_by, status_changed_at
		FROM platform_feedback WHERE id = ANY($1) ORDER BY id FOR UPDATE`, pq.Array(ids))
	if err != nil {
		return nil, fmt.Errorf("reading the posts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []was
	for rows.Next() {
		var one was
		if err := rows.Scan(&one.ID, &one.Status, &one.Release, &one.Reason, &one.By, &one.At); err != nil {
			return nil, fmt.Errorf("reading the posts: %w", err)
		}
		out = append(out, one)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the posts: %w", err)
	}
	return out, nil
}

// restore gives posts the status they had, all of them or none.
func (c *Config) restore(ctx context.Context, by, _ string, before json.RawMessage) error {
	var steps []was
	if err := json.Unmarshal(before, &steps); err != nil {
		return fmt.Errorf("reading what the posts were: %w", err)
	}
	tx, err := c.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("taking a change of posts back: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	ids := make([]string, 0, len(steps))
	for _, one := range steps {
		ids = append(ids, one.ID)
		done, err := tx.ExecContext(ctx, `UPDATE platform_feedback SET status = $3, status_release = $4, status_reason = $5, status_changed_by = $6, status_changed_at = $7
			WHERE id = $1 AND status_changed_at = $2`, one.ID, one.Set, one.Status, one.Release, one.Reason, one.By, one.At)
		if err != nil {
			return fmt.Errorf("taking a change of posts back: %w", err)
		}
		if n, _ := done.RowsAffected(); n == 0 {
			return undo.ErrChanged
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("taking a change of posts back: %w", err)
	}
	c.Trail.Record(ctx, by, auditTool, map[string]any{auditPosts: ids, "undone": true}, nil)
	return nil
}

// TaskRequest names the task made from a post.
type TaskRequest struct {
	// Task is the id of the work item, empty for none.
	Task string `json:"task" example:"kp_01"`
}

// task handles PUT /api/v1/admin/platform-feedback/{id}/task.
//
// @Summary      Keep the task that was made from a post
// @Description  Keeps the id of the work item that was made from a post, so that its page leads there. An empty id forgets it. The work item itself is not changed.
// @Tags         Platform feedback
// @Accept       json
// @Produce      json
// @Param        id    path  string       true  "Post id"
// @Param        body  body  TaskRequest  true  "The work item"
// @Success      200  {object}  Post
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/platform-feedback/{id}/task [put]
func (c *Config) task(w http.ResponseWriter, r *http.Request) {
	var req TaskRequest
	if err := httpjson.DecodeBody(w, r, &req, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The request is not valid.")
		return
	}
	id := r.PathValue("id")
	done, err := c.DB.ExecContext(r.Context(), `UPDATE platform_feedback SET task_id = $2
		WHERE id = $1 AND ($2 = '' OR EXISTS (SELECT 1 FROM project_work WHERE page_id = $2 AND kind = 'work_item'))`, id, strings.TrimSpace(req.Task))
	if err != nil {
		listanswer.Failed(w, r, "the post", err)
		return
	}
	if n, _ := done.RowsAffected(); n == 0 {
		httpjson.WriteError(w, http.StatusNotFound, "This post or task was not found.")
		return
	}
	c.Trail.Record(r.Context(), c.Admin(r), "set_platform_feedback_task", map[string]any{"post": id, "task": req.Task}, nil)
	now, err := c.byID(r.Context(), id)
	if err != nil || len(now) == 0 {
		listanswer.Failed(w, r, "the post", cmp.Or(err, platformfeedback.ErrNotFound))
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, now[0])
}

// newest puts the newest release first, and what is no release number last.
func newest(a, b Release) int {
	return cmp.Or(semver.Compare(b.Version, a.Version), strings.Compare(b.Version, a.Version))
}

// ReleaseName is how a release is written, with its v, and empty for a build
// that is none.
func ReleaseName(version string) string {
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	if !semver.IsValid(version) {
		return ""
	}
	return version
}

// Ran keeps that a release runs here.
func Ran(ctx context.Context, db *sql.DB, version string) error {
	if version = ReleaseName(version); version == "" {
		return nil
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO releases_run (version) VALUES ($1) ON CONFLICT DO NOTHING`, version); err != nil {
		return fmt.Errorf("keeping which release runs: %w", err)
	}
	return nil
}
