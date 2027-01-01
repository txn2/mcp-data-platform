package topics

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/project/workref"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// Work is a work item that was made from a topic.
type Work struct {
	Reference string `json:"reference" example:"WEB-14"`
	Title     string `json:"title" example:"Ask the owner of the building about parking"`
	State     string `json:"state" enums:"backlog,todo,blocked,closed" example:"todo"`
	// Event is the message it was made from.
	Event string `json:"event,omitempty" example:"evt_5QYV0K3MZ1"`
}

// workSQL is the work items made from the topic $1 that are still in its project
// $2: one that was moved to another project is not told to who reads this one.
func workSQL() string {
	return `SELECT pr.work_key, w.number, pg.title, ` + worksql.StateKey + `, COALESCE(l.event_id, '')
	FROM portal_thread_work l
	JOIN project_work w ON w.page_id = l.page_id AND w.project_id = $2
	JOIN projects pr ON pr.id = w.project_id
	JOIN portal_knowledge_pages pg ON pg.id = w.page_id AND pg.deleted_at IS NULL` + worksql.Value("st", "w.page_id", worksql.State) + `
	WHERE l.thread_id = $1 ORDER BY l.made_at, w.number`
}

func workOf(ctx context.Context, db *sql.DB, topicID, projectID string) ([]Work, error) {
	rows, err := db.QueryContext(ctx, workSQL(), topicID, projectID)
	if err != nil {
		return nil, fmt.Errorf("reading the work items of a topic: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Work{}
	for rows.Next() {
		var it Work
		var key string
		var number int
		if err := rows.Scan(&key, &number, &it.Title, &it.State, &it.Event); err != nil {
			return nil, fmt.Errorf("reading a work item of a topic: %w", err)
		}
		it.Reference = workref.New(key, number)
		out = append(out, it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the work items of a topic: %w", err)
	}
	return out, nil
}

// WorkLink is the message a work item was made from.
type WorkLink struct {
	// Event is the message, the first one of the topic when it is left out.
	Event string `json:"event,omitempty" example:"evt_5QYV0K3MZ1"`
}

const linkSQL = `INSERT INTO portal_thread_work (thread_id, page_id, event_id, made_by)
	SELECT $1, w.page_id, e.id, $6
	  FROM project_work w JOIN projects p ON p.id = w.project_id
	  JOIN portal_thread_events e ON e.thread_id = $1 AND e.deleted_at IS NULL AND e.event_type = '` + threads.EventTypeComment + `'
	   AND e.id = COALESCE(NULLIF($5, ''), (SELECT o.id FROM portal_thread_events o WHERE o.thread_id = $1 ORDER BY o.created_at, o.id LIMIT 1))
	 WHERE w.project_id = $2 AND p.work_key = $3 AND w.number = $4 AND w.kind = 'work_item'
	ON CONFLICT (thread_id, page_id) DO UPDATE SET event_id = EXCLUDED.event_id`

// linkWork keeps that a work item was made from a message.
//
// @Summary      Link a work item to a topic
// @Description  Keeps that a work item of the same project was made from a message of the topic, which then shows it under that message and beside it. For a person who makes work items in the project: a Member, a Lead or an administrator.
// @Tags         Projects
// @Accept       json
// @Param        id         path  string    true  "Project ID"
// @Param        topic      path  string    true  "Topic ID"
// @Param        reference  path  string    true  "The work item, such as WEB-14"
// @Param        body       body  WorkLink  true  "The message it was made from"
// @Success      204
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/projects/{id}/topics/{topic}/work/{reference} [put]
func (s *Service) linkWork(w http.ResponseWriter, r *http.Request, c caller, t *threads.Thread) {
	var asked WorkLink
	if err := httpjson.DecodeBody(w, r, &asked, maxBody); err != nil {
		failed(w, r, "", refused(http.StatusBadRequest, "invalid request body"))
		return
	}
	if err := s.link(r.Context(), c, t.ID, r.PathValue("reference"), asked.Event); err != nil {
		failed(w, r, "the work item could not be linked"+tryAgain, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// link keeps that the work item ref was made from a message of a topic.
func (s *Service) link(ctx context.Context, c caller, topicID, ref, event string) error {
	if !writes(ctx, c.project) {
		return refused(http.StatusForbidden, "only a Member or a Lead of the project makes work items")
	}
	key, number, ok := workref.Split(ref)
	if !ok {
		return refused(http.StatusBadRequest, "a work item is named by its reference, such as WEB-14")
	}
	res, err := s.cfg.DB.ExecContext(ctx, linkSQL, topicID, c.project, key, number, event, c.email)
	if err != nil {
		return fmt.Errorf("linking a work item to a topic: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("linking a work item to a topic: %w", err)
	}
	if n == 0 {
		return refused(http.StatusNotFound, "no work item by that reference in this project, or no message by that id in this topic")
	}
	return nil
}
