package conversations

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// Detail is a conversation as an entry of the Inbox's Waiting for you shows it
// and answers it in place (#3306).
type Detail struct {
	Item
	// Said is what the entry quotes, whole: the message that names the reader
	// of a mention, else the opening message.
	Said string `json:"said,omitempty" example:"Which week does this start with?"`
	// Newest is the event to send as after with an answer or a status, so that
	// it is refused when somebody else was faster.
	Newest string `json:"newest" example:"evt_01HK7R8Z"`
	// Reply is the newest message by somebody else than the reader.
	Reply *Reply `json:"reply,omitempty"`
	// Asked is who asked the reader to confirm that it is fixed.
	Asked *Reply `json:"asked,omitempty"`
	// SignOff is on feedback about an asset or a collection that is shared
	// with people, for those who may see with whom.
	SignOff *SignOff `json:"sign_off,omitempty"`
}

// Reply is who said something, when and what.
type Reply struct {
	By   string    `json:"by" example:"marcus@example.com"`
	At   time.Time `json:"at"`
	Said string    `json:"said,omitempty" example:"I put it in, after the sales."`
}

// SignOff is how many of an item's people have approved it, its owner among
// them, and the first of those who have not.
type SignOff struct {
	Approved int      `json:"approved" example:"1"`
	People   int      `json:"people" example:"3"`
	Missing  []string `json:"missing" example:"alex@example.com"`
}

// missingShown is how many of those who have not approved are named.
const missingShown = 3

// Describe gives each entry that is about a conversation its Conversation. One
// whose item the reader can no longer open, or that was deleted, stays without.
func (a *API) Describe(r *http.Request, user *access.User, entries []waiting.Entry) error {
	ctx, c := r.Context(), a.callerOf(r.Context(), user)
	ids := []string{}
	for _, e := range entries {
		if e.Thread != "" {
			ids = append(ids, e.Thread)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var about map[string]*Detail
	var signed map[string]*SignOff
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { about, err = c.details(gctx, a.DB, ids); return err })
	g.Go(func() (err error) { signed, err = c.signOffs(gctx, a.DB, ids); return err })
	mentions, err := a.messages(gctx, entries)
	if waited := g.Wait(); waited != nil {
		return fmt.Errorf("reading what the entries are about: %w", waited)
	}
	if err != nil {
		return err
	}
	for i := range entries {
		e := &entries[i]
		found := about[e.Thread]
		if found == nil {
			continue
		}
		d := *found
		switch e.Kind {
		case waiting.KindMention:
			d.Asked, d.Said = nil, mentions[e.Message]
		case waiting.KindFeedback:
			d.Asked, d.SignOff = nil, signed[e.Thread]
		}
		e.Conversation = d
	}
	return nil
}

// details reads the conversations with these ids the caller may read.
func (c caller) details(ctx context.Context, db *sql.DB, ids []string) (map[string]*Detail, error) {
	reach := sq.Or{c.itemsOf(ctx), append(c.visible(), sq.Expr("t.target_type = 'standalone'"))}
	q := c.with(sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select().From(from), "").
		Column("COALESCE(("+firstMessage+inOrder+"), '')").
		Column("COALESCE((SELECT e.id FROM portal_thread_events e WHERE e.thread_id = t.id ORDER BY e.created_at DESC, e.id DESC LIMIT 1), '')").
		Columns("COALESCE(r.author_email, '')", "r.created_at", "COALESCE(r.said, '')", "COALESCE(v.author_email, '')", "v.created_at").
		LeftJoin(`LATERAL (SELECT e.author_email, e.created_at, LEFT(`+words+`, 20000) AS said FROM portal_thread_events e
			WHERE e.thread_id = t.id AND `+said+` AND LOWER(e.author_email) <> ? ORDER BY e.created_at DESC, e.id DESC LIMIT 1) r ON TRUE`, c.email).
		LeftJoin(`LATERAL (SELECT e.author_email, e.created_at FROM portal_thread_events e
			WHERE e.thread_id = t.id AND e.event_type = 'validation_request' AND t.validation_state = 'pending'
			ORDER BY e.created_at DESC, e.id DESC LIMIT 1) v ON TRUE`).
		Where("t.id = ANY(?)", pq.Array(ids)).Where(reach)
	out := map[string]*Detail{}
	return out, reading("the conversations", listquery.SQL{Interpreted: true}.Read(ctx, db, q, func(rows *sql.Rows) error {
		var d Detail
		var reply, asked Reply
		var replied, wanted *time.Time
		it := &d.Item
		if err := rows.Scan(&it.ID, &it.Kind, &it.Status, &it.MustClose, &it.About.Type, &it.About.ID, &it.About.Name, &it.About.Gone,
			&it.Author, &it.Rating, &it.Answers, &it.CreatedAt, &it.LastAt, &it.Excerpt, &it.New,
			&d.Said, &d.Newest, &reply.By, &replied, &reply.Said, &asked.By, &wanted); err != nil {
			return fmt.Errorf("reading a conversation: %w", err)
		}
		it.Excerpt = excerptOf(it.Excerpt, "")
		if replied != nil {
			reply.At, d.Reply = *replied, &reply
		}
		if wanted != nil {
			asked.At, d.Asked = *wanted, &asked
		}
		out[it.ID] = &d
		return nil
	}))
}

// signOffsSQL counts the people an item is shared with and those of them who
// approved it, for each of the conversations in $1.
const signOffsSQL = `WITH item AS (
		SELECT t.id AS thread, t.asset_id, t.collection_id, COALESCE(a.owner_id, c.owner_id) AS owner_id, LOWER(COALESCE(a.owner_email, c.owner_email, '')) AS owner_email
		  FROM portal_threads t LEFT JOIN portal_assets a ON a.id = t.asset_id LEFT JOIN portal_collections c ON c.id = t.collection_id
		 WHERE t.id = ANY($1) AND COALESCE(t.asset_id, t.collection_id) IS NOT NULL),
	named AS (
		SELECT thread, asset_id, collection_id, owner_id AS id, owner_email AS email FROM item
		UNION
		SELECT i.thread, i.asset_id, i.collection_id, COALESCE(s.shared_with_user_id, ''), LOWER(COALESCE(s.shared_with_email, ''))
		  FROM item i JOIN portal_shares s ON (s.asset_id = i.asset_id OR s.collection_id = i.collection_id)
		   AND NOT s.revoked AND (s.expires_at IS NULL OR s.expires_at > NOW())
		   AND COALESCE(NULLIF(s.shared_with_user_id, ''), s.shared_with_email, '') <> ''
		   AND COALESCE(s.shared_with_user_id, '') <> i.owner_id
		   AND (i.owner_email = '' OR LOWER(COALESCE(s.shared_with_email, '')) <> i.owner_email)),
	person AS (
		SELECT n.thread, n.email, EXISTS (SELECT 1 FROM portal_threads o JOIN portal_thread_events e ON e.thread_id = o.id
			WHERE (o.asset_id = n.asset_id OR o.collection_id = n.collection_id) AND o.deleted_at IS NULL AND e.event_type = $2
			  AND ((n.id <> '' AND e.author_id = n.id) OR (n.email <> '' AND LOWER(e.author_email) = n.email))) AS signed
		  FROM (SELECT DISTINCT ON (thread, COALESCE(NULLIF(email, ''), id)) * FROM named ORDER BY thread, COALESCE(NULLIF(email, ''), id), id DESC) n)
	SELECT thread, count(*) FILTER (WHERE signed), count(*),
	       COALESCE((array_agg(email ORDER BY email) FILTER (WHERE NOT signed AND email <> ''))[1:$3], '{}')
	  FROM person GROUP BY thread HAVING count(*) > 1`

// signOffs counts who has approved what these conversations are about, by the
// rule of the item's own sign-off: the owner and the people it is shared with
// by name, and their approvals in any of its conversations. Only a feedback
// entry shows it, and those are the owner's and the editors'.
func (c caller) signOffs(ctx context.Context, db *sql.DB, ids []string) (map[string]*SignOff, error) {
	out := map[string]*SignOff{}
	if c.external {
		return out, nil
	}
	rows, err := db.QueryContext(ctx, signOffsSQL, pq.Array(ids), threads.EventTypeApproval, missingShown)
	if err != nil {
		return nil, reading("the sign-offs", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var thread string
		s := SignOff{}
		if err := rows.Scan(&thread, &s.Approved, &s.People, pq.Array(&s.Missing)); err != nil {
			return nil, fmt.Errorf("reading a sign-off: %w", err)
		}
		out[thread] = &s
	}
	return out, reading("the sign-offs", rows.Err())
}

// messages reads what the messages these entries name say. One that was
// deleted says nothing.
func (a *API) messages(ctx context.Context, entries []waiting.Entry) (map[string]string, error) {
	out, ids := map[string]string{}, []string{}
	for _, e := range entries {
		if e.Message != "" {
			ids = append(ids, e.Message)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("e.id", "LEFT(e.body, 20000)").
		From("portal_thread_events e").Where("e.id = ANY(?) AND e.deleted_at IS NULL", pq.Array(ids))
	return out, reading("the messages", listquery.SQL{}.Read(ctx, a.DB, q, func(rows *sql.Rows) error {
		var id, text string
		if err := rows.Scan(&id, &text); err != nil {
			return fmt.Errorf("reading a message: %w", err)
		}
		out[id] = text
		return nil
	}))
}

func reading(what string, err error) error {
	if err != nil {
		return fmt.Errorf("reading %s behind what waits: %w", what, err)
	}
	return nil
}
