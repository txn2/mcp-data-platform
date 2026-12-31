package conversations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// Naming is a comment in a project that names the caller and that they have
// not answered.
type Naming struct {
	// ID is the comment, and Thread the conversation it is in.
	ID     string `json:"id" example:"evt_01HK7R8Z"`
	Thread string `json:"thread_id" example:"thr_5QYV0K3MZ1"`
	// Kind is what the comment is on.
	Kind string `json:"kind" enums:"work_item,epic,page" example:"work_item"`
	// Page is its page, and Number with ProjectKey its reference, for an epic
	// or a work item.
	Page        string    `json:"knowledge_page_id" example:"kp_51b2"`
	ProjectKey  string    `json:"project_key,omitempty" example:"WEB"`
	Number      int       `json:"number,omitempty" example:"42"`
	Title       string    `json:"title" example:"Booking form"`
	Project     string    `json:"project" example:"prj_7c1f"`
	ProjectName string    `json:"project_name" example:"Acme website"`
	Author      string    `json:"author_email" example:"lena@example.com"`
	CreatedAt   time.Time `json:"created_at"`
	Body        string    `json:"body" example:"@omar@example.com does the form need a phone number?"`
}

// NamingMe is the newest of them, and how many there are.
type NamingMe struct {
	Items []Naming `json:"items"`
	Total int      `json:"total" example:"2"`
}

// namingShown is how many are listed.
const namingShown = 50

const namingPath = "/api/v1/portal/threads/naming-me"

// namingMe answers the comments in projects that wait for the caller's answer.
//
// @Summary      List the comments that name me and that I have not answered
// @Description  The comments on work items, epics and pages of projects that mention the caller, the newest first, at most 50 with their number in total (#3742). A conversation is listed once, by the last comment that names the caller, and no longer when they wrote in it after that, when it is resolved, or when the work item is archived. Reading a notification changes nothing here.
// @Tags         Feedback
// @Produce      json
// @Success      200  {object}  NamingMe
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/threads/naming-me [get]
func (a *API) namingMe(w http.ResponseWriter, r *http.Request, c caller) {
	out, err := c.naming(r.Context(), a.DB)
	if err != nil {
		failed(w, r, notRead, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// naming reads them. Which pages the caller reads is asked of the pages
// themselves, as every list of threads does.
func (c caller) naming(ctx context.Context, db *sql.DB) (*NamingMe, error) {
	out := &NamingMe{Items: []Naming{}}
	if c.email == "" || !portalperm.Admits(ctx, http.MethodGet, "/api/v1/portal/knowledge-pages") {
		return out, nil
	}
	named, err := json.Marshal([]string{c.email})
	if err != nil {
		return nil, fmt.Errorf("asking for the comments that name the caller: %w", err)
	}
	last := sq.Select("DISTINCT ON (t.id) e.id", "t.id AS thread", "COALESCE(w.kind, 'page') AS kind", "k.id AS page",
		"CASE WHEN w.number IS NULL THEN '' ELSE pr.work_key END AS work_key", "COALESCE(w.number, 0) AS number",
		"k.title", "pr.id AS project", "pr.name", "e.author_email", "e.created_at", words+" AS said").
		From("portal_thread_events e").
		Join("portal_threads t ON t.id = e.thread_id").
		Join("portal_knowledge_pages k ON k.id = t.knowledge_page_id AND k.deleted_at IS NULL").
		Join("projects pr ON pr.id = k.project_id").
		LeftJoin("project_work w ON w.page_id = k.id").
		Where("e.metadata -> 'mentions' @> ?::jsonb", string(named)).
		Where(said).Where("LOWER(e.author_email) <> ?", c.email).
		Where(unsettled).Where("w.archived_at IS NULL").Where(c.visible()).
		Where(`NOT EXISTS (SELECT 1 FROM portal_thread_events o WHERE o.thread_id = t.id AND o.deleted_at IS NULL
			AND LOWER(o.author_email) = ? AND o.created_at > e.created_at)`, c.email).
		OrderBy("t.id", "e.created_at DESC", "e.id DESC")
	if readable := knowledgepage.ReadableJoined(ctx, "t.knowledge_page_id"); readable != nil {
		last = last.Where(readable)
	}
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("n.*", "count(*) OVER ()").FromSelect(last, "n").
		OrderBy("n.created_at DESC", "n.id DESC").Limit(namingShown)
	return out, reading("the comments that name the caller", listquery.SQL{}.Read(ctx, db, q, func(rows *sql.Rows) error {
		var n Naming
		if err := rows.Scan(&n.ID, &n.Thread, &n.Kind, &n.Page, &n.ProjectKey, &n.Number, &n.Title, &n.Project, &n.ProjectName,
			&n.Author, &n.CreatedAt, &n.Body, &out.Total); err != nil {
			return fmt.Errorf("reading a comment: %w", err)
		}
		out.Items = append(out.Items, n)
		return nil
	}))
}

// byMessage finds a conversation by one of its messages, or by its own id.
const byMessage = `SELECT thread_id FROM portal_thread_events WHERE id = $1
	UNION ALL SELECT id FROM portal_threads WHERE id = $1 LIMIT 1`

// ThreadOf is the conversation a message is in, "" when there is no such
// message. It says nothing about who may open it: the routes do.
func ThreadOf(ctx context.Context, db *sql.DB, message string) (string, error) {
	var id string
	err := db.QueryRowContext(ctx, byMessage, message).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("finding the conversation of a message: %w", err)
	}
	return id, nil
}
