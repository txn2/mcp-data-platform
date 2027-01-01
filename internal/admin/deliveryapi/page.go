package deliveryapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyworker"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
)

const mostTries = notifyworker.DefaultMaxAttempts

// Whether a mail server is there.
const (
	mailReady = "ready"
	mailOff   = "off"
	mailNone  = "none"
)

func (c *Config) mailServer(ctx context.Context) (string, error) {
	if c.Mail == nil {
		return mailNone, nil
	}
	set, err := c.Mail.Get(ctx)
	switch {
	case errors.Is(err, smtp.ErrNotFound):
		return mailNone, nil
	case err != nil:
		return "", fmt.Errorf("reading whether a mail server is set up: %w", err)
	case !set.Enabled:
		return mailOff, nil
	}
	return mailReady, nil
}

// About is the item a message is about.
type About struct {
	// Kind is asset, collection, prompt, resource, site, knowledge_page,
	// project, thread, automation, connection or approval.
	Kind string `json:"kind" example:"asset"`
	ID   string `json:"id" example:"as_5QYV0K3MZ1"`
	Name string `json:"name" example:"Returns by reason"`
	// Gone says that it was deleted since.
	Gone bool `json:"gone,omitempty"`
}

// Page is one message.
type Page struct {
	Item
	// About is missing for a message that is about no item.
	About *About          `json:"about,omitempty"`
	Place listquery.Place `json:"place"`
}

// about is what a message's payload names: a kind of aboutSQL and its id.
type about struct{ kind, id, name string }

const (
	kindAsset      = "asset"
	kindThread     = "thread"
	kindRun        = "run"
	kindConnection = "connection"
	kindApproval   = "approval"
)

// sameKind are the payload kinds that name their item by its own kind.
var sameKind = map[string]string{
	notification.KindAsset: kindAsset, notification.KindCollection: "collection", notification.KindPrompt: "prompt",
	notification.KindResource: "resource", notification.KindSite: "site", notification.KindVerificationExpiring: kindAsset, notification.KindAssetGone: kindAsset,
	notification.KindApprovalRequest: kindApproval, notification.KindApprovalDecision: kindApproval, notification.KindScriptRun: kindRun,
}

func aboutOf(p notification.Payload) about {
	switch kind, ok := sameKind[p.Kind]; {
	case ok:
		return about{kind, p.ItemID, p.ItemTitle}
	case (p.Kind == notification.KindRequestHanded || p.Kind == notification.KindRequestReminder) && strings.Contains(p.Link, "/approvals/"):
		return about{kindApproval, p.ItemID, p.ItemTitle}
	case notification.IsThreadKind(p.Kind):
		return about{kindThread, p.ItemID, p.ItemTitle}
	case p.Kind == notification.KindMessage && p.ItemID != "":
		return about{kindAsset, p.ItemID, p.ItemTitle}
	case p.Connection != nil:
		return about{kindConnection, p.Connection.Kind + "/" + p.Connection.Name, p.Connection.Name}
	case p.Document != nil && p.Document.Source != nil && p.Document.Source.RunID != "":
		return about{kindRun, p.Document.Source.RunID, ""}
	}
	return about{}
}

// aboutSQL reads an item by id: its kind, its id, its name and whether it is
// there. No row is one that is not kept any more.
var aboutSQL = map[string]string{
	kindAsset:    `SELECT 'asset', id, name, deleted_at IS NULL FROM portal_assets WHERE id = $1`,
	"collection": `SELECT 'collection', id, name, deleted_at IS NULL FROM portal_collections WHERE id = $1`,
	"prompt":     `SELECT 'prompt', id::text, name, TRUE FROM prompts WHERE id::text = $1`,
	"resource":   `SELECT 'resource', id, display_name, deleted_at IS NULL FROM resources WHERE id = $1`,
	"site":       `SELECT 'site', id, name, TRUE FROM sites WHERE id = $1`,
	kindApproval: `SELECT 'approval', id, '', TRUE FROM approval_requests WHERE id = $1`,
	kindConnection: `SELECT 'connection', kind || '/' || name, name, TRUE FROM connection_instances
		WHERE kind || '/' || name = $1`,
	kindRun: `SELECT 'automation', s.id, s.name, TRUE FROM script_runs r JOIN scripts s ON s.id = r.script_id WHERE r.id = $1`,
	kindThread: `SELECT CASE WHEN t.asset_id IS NOT NULL THEN 'asset' WHEN t.collection_id IS NOT NULL THEN 'collection'
			WHEN t.prompt_id IS NOT NULL THEN 'prompt' WHEN t.knowledge_page_id IS NOT NULL THEN 'knowledge_page'
			WHEN t.project_id IS NOT NULL THEN 'project' ELSE 'thread' END,
			COALESCE(t.asset_id, t.collection_id, t.prompt_id::text, t.knowledge_page_id, t.project_id, t.id),
			COALESCE(a.name, c.name, p.name, k.title, j.name, t.title),
			t.deleted_at IS NULL AND a.deleted_at IS NULL AND c.deleted_at IS NULL AND k.deleted_at IS NULL
		FROM portal_threads t LEFT JOIN portal_assets a ON a.id = t.asset_id LEFT JOIN portal_collections c ON c.id = t.collection_id
			LEFT JOIN prompts p ON p.id = t.prompt_id LEFT JOIN portal_knowledge_pages k ON k.id = t.knowledge_page_id
			LEFT JOIN projects j ON j.id = t.project_id
		WHERE t.id = $1`,
}

// addAbout reads what the message is about, if anything.
func (c *Config) addAbout(ctx context.Context, to *Page) error {
	of := to.about
	query := aboutSQL[of.kind]
	if query == "" || of.id == "" {
		return nil
	}
	out := About{Kind: of.kind, ID: of.id, Name: of.name}
	if of.kind == kindRun {
		out.Kind = "automation"
	}
	var there bool
	err := c.DB.QueryRowContext(ctx, query, of.id).Scan(&out.Kind, &out.ID, &out.Name, &there)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reading what a message is about: %w", err)
	}
	out.Gone = !there
	to.About = &out
	return nil
}

// page handles GET /api/v1/admin/notifications/{id}/page.
//
// @Summary      Get what became of one message
// @Description  One message with what it is about and the messages before and after it in the list. Send the q, f.* and sort of the list. The text of the message is not in the answer.
// @Tags         Notifications
// @Produce      json
// @Param        id  path  integer  true  "Message"
// @Success      200  {object}  Page
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/notifications/{id}/page [get]
func (c *Config) page(w http.ResponseWriter, r *http.Request) {
	l, id := deliveries(), r.PathValue("id")
	req, err := listquery.Read(r, l.Fields())
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	var out Page
	var found bool
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() (err error) {
		out.Item, found, err = c.one(ctx, id)
		if err != nil || !found {
			return err
		}
		return c.addAbout(ctx, &out)
	})
	g.Go(func() (err error) {
		out.Place, err = l.Place(ctx, c.DB, req, "n.id::text", id)
		return err
	})
	if err := g.Wait(); err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	if !found {
		httpjson.WriteError(w, http.StatusNotFound, "This message was not found. Old messages are deleted automatically.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

const (
	decimal   = 10
	int64Bits = 64
)

// numberOf is the id of a message as the table has it. An address can name
// something that is none.
func numberOf(id string) (number int64, ok bool) {
	number, err := strconv.ParseInt(id, decimal, int64Bits)
	return number, err == nil
}

func (c *Config) one(ctx context.Context, id string) (it Item, found bool, err error) {
	number, ok := numberOf(id)
	if !ok {
		return it, false, nil
	}
	l := deliveries()
	q, err := l.Rows(listquery.Request{Page: 1, PerPage: 1}, columns...)
	if err != nil {
		return it, false, fmt.Errorf("asking for a message: %w", err)
	}
	err = l.Read(ctx, c.DB, q.Where("n.id = ?", number), func(rows *sql.Rows) (err error) {
		it, err = scan(rows)
		found = true
		return err
	})
	if err != nil {
		return it, false, fmt.Errorf("reading a message: %w", err)
	}
	return it, found, nil
}
