package conversations

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/ftsquery"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// Item is one conversation in a list.
type Item struct {
	ID string `json:"id" example:"thr_5QYV0K3MZ1"`
	// Kind is question, correction, suggestion, comment, rating, approval or
	// rejection.
	Kind   string `json:"kind" example:"question"`
	Status string `json:"status" enums:"open,answered,acknowledged,resolved,wont_fix" example:"open"`
	// MustClose says somebody must still close it: an answer does not.
	MustClose bool   `json:"must_close"`
	About     About  `json:"about"`
	Author    string `json:"author_email" example:"lena@example.com"`
	// Excerpt is the first message, or while searching the first one with the
	// words.
	Excerpt string `json:"excerpt"`
	// Rating is the stars given, for a rating.
	Rating    int       `json:"rating,omitempty" example:"4"`
	Answers   int       `json:"answers" example:"2"`
	CreatedAt time.Time `json:"created_at"`
	// LastAt is when the newest message was written.
	LastAt time.Time `json:"last_at"`
	// New says someone else wrote since the caller last opened it.
	New bool `json:"new"`
}

// About is the item a conversation is about. A topic is about its project, and
// goes by its own title (#3597).
type About struct {
	Type string `json:"type" enums:"asset,collection,prompt,knowledge_page,project,standalone" example:"asset"`
	ID   string `json:"id,omitempty" example:"ast_5QYV0K3MZ1"`
	Name string `json:"name,omitempty" example:"Weekly sales by store"`
	// Gone says it was deleted: the conversation can be read, not continued.
	Gone bool `json:"gone,omitempty"`
}

// said is which events of a thread, under alias e, are messages.
const said = `e.deleted_at IS NULL AND (e.event_type IN ('comment', 'rating', 'approval', 'rejection')
	OR (e.event_type = 'validation_result' AND e.metadata->>'reason' <> ''))`

// words is what a message says.
const words = `COALESCE(NULLIF(e.body, ''), e.metadata->>'reason', '')`

// from is a thread with its item and its messages. The counts of a list read
// the messages of every thread the caller can open, by their index on the
// thread.
const from = `portal_threads t
	LEFT JOIN portal_assets a ON a.id = t.asset_id
	LEFT JOIN portal_collections c ON c.id = t.collection_id
	LEFT JOIN prompts p ON p.id = t.prompt_id
	LEFT JOIN portal_knowledge_pages k ON k.id = t.knowledge_page_id
	JOIN LATERAL (SELECT count(*) AS messages, COALESCE(max(e.created_at), t.created_at) AS last_at
		FROM portal_thread_events e WHERE e.thread_id = t.id AND ` + said + `) s ON TRUE`

const (
	aboutName = "COALESCE(a.name, c.name, NULLIF(p.display_name, ''), p.name, k.title, CASE WHEN t.project_id IS NOT NULL THEN t.title END, '')"
	mustClose = "(t.requires_resolution AND " + unsettled + ")"
	unsettled = "t.status NOT IN ('resolved', 'wont_fix')"
	// kindWord is the word a kind is shown as, so that typing it finds it.
	kindWord = "CASE t.kind WHEN 'rejection' THEN 'decline' ELSE t.kind END"
	// everything is every message.
	everything = `(SELECT string_agg(` + words + `, E'\n') FROM portal_thread_events e WHERE e.thread_id = t.id AND ` + said + `)`
	// wroteIn is whether somebody a word names wrote in the thread.
	wroteIn = `EXISTS (SELECT 1 FROM portal_thread_events e LEFT JOIN users u ON u.email = LOWER(e.author_email)
		WHERE e.thread_id = t.id AND ` + said + ` AND ?)`
	firstMessage = `SELECT LEFT(` + words + `, 20000) FROM portal_thread_events e WHERE e.thread_id = t.id AND ` + said
	inOrder      = ` ORDER BY e.created_at, e.id LIMIT 1`
)

// caller is who asks, as the lists judge them.
type caller struct {
	reach *portaldomain.Reach
	email string
	// external people see only what was opened to them (#2227).
	external bool
}

// yes is a filter that is on or left out.
func yes(name string, cond sq.Sqlizer) listquery.Filter {
	return listquery.Filter{Fixed: []string{"yes"}, Match: func(values []string) (sq.Sqlizer, error) {
		if len(values) != 1 || values[0] != "yes" {
			return nil, &listquery.RefusedError{Msg: name + " is yes, or left out"}
		}
		return cond, nil
	}}
}

// isNew is whether someone else wrote since the caller opened the thread or
// wrote in it. To an address the directory does not hold nothing is new before
// either.
func (c caller) isNew() sq.Sqlizer { return NewTo(c.email) }

// NewTo is isNew for the person at an address in lower case, in a statement that
// reads portal_threads as t: the Discussions of a project mark a topic new by it
// (#3597).
func NewTo(email string) sq.Sqlizer {
	return sq.Expr(`EXISTS (SELECT 1 FROM portal_thread_events e WHERE e.thread_id = t.id AND `+said+` AND LOWER(e.author_email) <> ?
		AND e.created_at > COALESCE(GREATEST((SELECT r.read_at FROM portal_thread_reads r WHERE r.reader = ? AND r.thread_id = t.id),
			(SELECT u.conversations_from FROM users u WHERE u.email = ?),
			(SELECT max(o.created_at) FROM portal_thread_events o WHERE o.thread_id = t.id AND LOWER(o.author_email) = ?)), 'infinity'))`,
		email, email, email, email)
}

func (c caller) wrote() sq.Sqlizer {
	return sq.Expr(`EXISTS (SELECT 1 FROM portal_thread_events e WHERE e.thread_id = t.id AND `+said+` AND LOWER(e.author_email) = ?)`, c.email)
}

// visible is the threads the caller may know of, whatever they are about.
func (c caller) visible() sq.And {
	and := sq.And{sq.Expr("t.deleted_at IS NULL")}
	if c.external {
		and = append(and, sq.Expr("t.visibility = 'shared'"))
	}
	return and
}

// itemsOf is the threads about what the caller has and what was shared with
// them, a deleted one included, about the knowledge pages they read, and the
// topics of the projects they open.
func (c caller) itemsOf(ctx context.Context) sq.Sqlizer {
	about := sq.Or{
		sq.Expr("t.asset_id IN (SELECT portal_assets.id FROM portal_assets WHERE ?)", reachstore.AssetPredicate(c.reach)),
		sq.Expr("t.collection_id IN (SELECT portal_collections.id FROM portal_collections WHERE ?)", reachstore.CollectionPredicate(c.reach)),
		sq.Expr("t.prompt_id IN (SELECT prompts.id FROM prompts WHERE ?)", reachstore.PromptPredicate(c.reach)),
	}
	if portalperm.Admits(ctx, http.MethodGet, "/api/v1/portal/knowledge-pages") {
		pages := sq.And{sq.Expr("t.knowledge_page_id IS NOT NULL")}
		if readable := knowledgepage.ReadableJoined(ctx, "t.knowledge_page_id"); readable != nil {
			pages = append(pages, readable)
		}
		about = append(about, pages)
	}
	topics := sq.And{sq.Expr("t.project_id IS NOT NULL")}
	if opened := knowledgepage.InOpenedProject(ctx, "t.project_id"); opened != nil {
		topics = append(topics, opened)
	}
	return append(c.visible(), append(about, topics))
}

// lastFirst is the order of every list, threadID what tells its rows apart, and
// mustFilter the filter of what has
// to be answered.
const (
	lastFirst  = "s.last_at DESC"
	threadID   = "t.id"
	mustFilter = "must"
	openFilter = "open"
)

// found is the threads with every word of text in what was said, in who said it
// or in one of the columns.
func found(text string, columns ...string) sq.Sqlizer {
	columns = append(columns, everything)
	wrote := []listquery.Owner{{Address: "e.author_email", Name: "concat_ws(' ', u.first_name, u.last_name)"}}
	fields := strings.Fields(text)
	and := make(sq.And, 0, len(fields))
	for _, word := range fields {
		and = append(and, sq.Or{listquery.Contains(word, columns...), sq.Expr(wroteIn, listquery.Owned(word, wrote))})
	}
	return and
}

// recent is the list of the conversations about items (#3307).
func (c caller) recent(ctx context.Context) listquery.SQL {
	return listquery.SQL{
		From: from, Reach: c.itemsOf(ctx),
		Search: func(text string) sq.Sqlizer { return found(text, aboutName, kindWord) },
		Filters: map[string]listquery.Filter{
			"new": yes("new", c.isNew()), mustFilter: yes(mustFilter, sq.Expr(mustClose)), "mine": yes("mine", c.wrote()),
		},
		Default: lastFirst, Tie: threadID,
		// Every thread the caller may read is counted by what was said in it, the
		// topics of their projects included, which is quicker run than compiled.
		Interpreted: true,
	}
}

// general is the list of the General posts (#3308).
func (c caller) general() listquery.SQL {
	return listquery.SQL{
		From: from, Reach: append(c.visible(), sq.Expr("t.target_type = 'standalone'")),
		Search: func(text string) sq.Sqlizer { return found(text, kindWord) },
		Filters: map[string]listquery.Filter{
			openFilter: yes(openFilter, sq.Expr(unsettled)), mustFilter: yes(mustFilter, sq.Expr(mustClose)),
		},
		Default: lastFirst, Tie: threadID,
	}
}

// aboutPage is the target of a thread about a knowledge page.
const aboutPage = "knowledge_page"

// about is the list of the conversations about one knowledge page the caller
// opens (#3320).
func (c caller) about(page string) listquery.SQL {
	return listquery.SQL{
		From: from, Reach: append(c.visible(), sq.Expr("t.knowledge_page_id = ?", page)),
		Filters: map[string]listquery.Filter{openFilter: yes(openFilter, sq.Expr(unsettled))},
		Default: lastFirst, Tie: threadID,
	}
}

// with adds an item's columns to a statement. text picks the message the
// excerpt is from.
func (c caller) with(q sq.SelectBuilder, text string) sq.SelectBuilder {
	excerpt := sq.Expr("(" + firstMessage + inOrder + ")")
	if text != "" {
		excerpt = sq.Expr("COALESCE(("+firstMessage+" AND ?"+inOrder+"), ("+firstMessage+inOrder+"))", listquery.Contains(text, words))
	}
	return q.Columns(threadID, "t.kind", "t.status", mustClose, "t.target_type",
		"COALESCE(t.asset_id, t.collection_id, t.prompt_id::text, t.knowledge_page_id, t.project_id, '')", aboutName,
		"COALESCE(a.deleted_at, c.deleted_at, k.deleted_at) IS NOT NULL", "t.author_email",
		`COALESCE((SELECT e.rating FROM portal_thread_events e WHERE e.thread_id = t.id AND e.deleted_at IS NULL AND e.rating IS NOT NULL`+inOrder+`), 0)`,
		// The opening message is no answer; one that was deleted is not counted.
		`GREATEST(s.messages - (SELECT CASE WHEN e.deleted_at IS NULL THEN 1 ELSE 0 END FROM portal_thread_events e WHERE e.thread_id = t.id`+inOrder+`), 0)`,
		"t.created_at", "s.last_at").
		Column(sq.Expr("COALESCE(?, '')", excerpt)).Column(c.isNew())
}

func scan(rows *sql.Rows, text string) (Item, error) {
	var it Item
	if err := rows.Scan(&it.ID, &it.Kind, &it.Status, &it.MustClose, &it.About.Type, &it.About.ID, &it.About.Name, &it.About.Gone,
		&it.Author, &it.Rating, &it.Answers, &it.CreatedAt, &it.LastAt, &it.Excerpt, &it.New); err != nil {
		return it, fmt.Errorf("reading a conversation: %w", err)
	}
	it.Excerpt = excerptOf(it.Excerpt, text)
	return it, nil
}

// Page is a page of conversations.
type Page struct {
	Items []Item `json:"items"`
	listquery.Counts
}

// read is the page of l that req asks for. Its counts and its rows are asked for at
// once: a search goes over every message for each of them.
func (c caller) read(ctx context.Context, db *sql.DB, l listquery.SQL, req listquery.Request) (Page, error) {
	out := Page{Items: []Item{}}
	q, err := l.Rows(req)
	if err != nil {
		return out, fmt.Errorf("asking for conversations: %w", err)
	}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		if out.Counts, err = l.Count(ctx, db, req); err != nil {
			return fmt.Errorf("counting conversations: %w", err)
		}
		return nil
	})
	g.Go(func() (err error) {
		out.Items, err = c.each(ctx, db, l, q, req.Query)
		return err
	})
	if err := g.Wait(); err != nil {
		return out, fmt.Errorf("reading a page of conversations: %w", err)
	}
	return out, nil
}

func (c caller) each(ctx context.Context, db *sql.DB, l listquery.SQL, q sq.SelectBuilder, text string) ([]Item, error) {
	out := []Item{}
	err := l.Read(ctx, db, c.with(q, text), func(rows *sql.Rows) error {
		it, err := scan(rows, text)
		out = append(out, it)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("reading conversations: %w", err)
	}
	return out, nil
}

// alikeAtMost is how many posts are shown to somebody who writes one.
const alikeAtMost = 3

// alike is the General posts that share two words or more with text, or its
// only one: the ones with the most of them first.
func (c caller) alike(ctx context.Context, db *sql.DB, text string) ([]Item, error) {
	const (
		asked  = "tsvector_to_array(to_tsvector('english', ?))"
		first  = "to_tsvector('english', (" + firstMessage + inOrder + "))"
		shared = "(SELECT count(*) FROM unnest(" + asked + ") w WHERE w = ANY(tsvector_to_array(" + first + ")))"
	)
	l := c.general()
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select().From(l.From).Where(l.Reach).
		Where(first+" @@ "+ftsquery.AnyWord("?"), text).
		Where(shared+" >= LEAST(2, cardinality("+asked+"))", text, text).
		OrderByClause(shared+" DESC", text).OrderBy(lastFirst).Limit(alikeAtMost)
	return c.each(ctx, db, l, q, "")
}

const (
	excerptRunes = 240
	// before is how much of a long message is kept in front of the word that
	// was searched.
	before = 60
)

// excerptOf is the part of a message a row shows: its beginning, or the part
// around the first word of text when that stands further on.
func excerptOf(message, text string) string {
	runes := []rune(strings.Join(strings.Fields(threads.WithFileNames(message)), " "))
	if len(runes) <= excerptRunes {
		return string(runes)
	}
	start := 0
	if w := strings.Fields(text); len(w) > 0 {
		if at := indexFold(runes, []rune(w[0])); at > excerptRunes-before {
			start = min(at-before, len(runes)-excerptRunes)
		}
	}
	out := string(runes[start : start+excerptRunes])
	if start > 0 {
		out = "\u2026" + out
	}
	if start+excerptRunes < len(runes) {
		out += "\u2026"
	}
	return out
}

// indexFold is where word stands in in, in any letters, 0 when it does not.
func indexFold(in, word []rune) int {
	for i := 0; i+len(word) <= len(in); i++ {
		if strings.EqualFold(string(in[i:i+len(word)]), string(word)) {
			return i
		}
	}
	return 0
}

// row reads one thread among the ones reach holds.
func (a *API) row(ctx context.Context, c caller, id string, reach sq.Sqlizer) (Item, error) {
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select().From(from).Where(reach).Where(sq.Eq{threadID: id})
	out, err := c.each(ctx, a.DB, listquery.SQL{From: from}, q, "")
	if err != nil {
		return Item{}, err
	}
	if len(out) == 0 {
		return Item{}, sql.ErrNoRows
	}
	return out[0], nil
}
