// Package changesapi serves the Change log to the portal: who changed what, in
// the words of the pages, and what a text was before (#3447).
package changesapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/configlog/changewords"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/toollist"
)

// What was done, as a person tells it apart. Deleting a text of the platform
// brings the original back.
const (
	Created  = "created"
	Changed  = "changed"
	Deleted  = "deleted"
	Original = "original"
)

const (
	actionDelete = "delete"
	wordOfText   = "word"
	fieldKind    = "kind"

	decimal   = 10
	int64Bits = 64
)

// Change is one row of the Change Log, in the words of the pages.
type Change struct {
	ID int64     `json:"id" example:"412"`
	At time.Time `json:"at"`
	// By is the address of who made it, empty when the log does not say.
	By string `json:"by" example:"dana@example.com"`
	// Kind is setting, connection, persona, tool_description, hidden_tools,
	// agent_instructions, description, or other for an entry of an old release.
	Kind     string `json:"kind" example:"setting"`
	KindName string `json:"kind_name" example:"Setting"`
	// Thing is what was changed, as the filter "what" takes it.
	Thing string `json:"thing" example:"setting/smtp"`
	Name  string `json:"name" example:"Email"`
	// Action is created, changed, deleted or original.
	Action string `json:"action" example:"changed"`
	// Summary says in a few words what the change did.
	Summary string `json:"summary" example:"Password, Port, Server"`
	// Fields are the changed fields, as the page of the thing names them. The
	// log holds no value of one.
	Fields []string `json:"fields"`
	// Page is where the thing is set, empty when it is gone or has no page.
	Page string `json:"page" example:"/admin/settings/email"`
	// Gone is whether the thing was deleted since and not made again.
	Gone bool `json:"gone"`
	// Newest is whether this is the last change of the thing: it is in use now.
	Newest bool `json:"newest"`

	key           string
	value         *string
	before        *string
	beforeAt      *time.Time
	hasBefore     bool
	newestID      int64
	newestIsGone  bool
	newestHolding *string
}

// Changes reads the Change Log for its page.
type Changes struct {
	DB *sql.DB
	// Titles are the names of the tools as their pages have them.
	Titles func(context.Context) toollist.Titles
}

const (
	thingSQL  = "c.kind || '/' || c.key"
	personSQL = "c.changed_by"
	// actionSQL is Change.Action.
	actionSQL = "CASE WHEN c.kind = '" + configlog.KindPlatform + "' AND c.action = '" + actionDelete + "' THEN '" + Original +
		"' WHEN c.action = '" + actionDelete + "' THEN '" + Deleted + "' WHEN c.action = 'create' THEN '" + Created + "' ELSE '" + Changed + "' END"
)

// logQuery asks for the entries of the Change Log.
func logQuery(titles toollist.Titles) listquery.SQL {
	return listquery.SQL{
		From: "config_changelog c", Reach: sq.Expr("TRUE"), // every administrator reads the whole log
		Search: func(text string) sq.Sqlizer { return search(text, titles) },
		Filters: map[string]listquery.Filter{
			"at": {Time: "c.changed_at"}, fieldKind: {Column: changewords.KindSQL}, "what": {Column: thingSQL},
			"by": {Column: personSQL}, "act": {Column: actionSQL},
		},
		// The order they were written in: two servers' clocks differ.
		Sorts:   map[string]string{"at": "c.id", "by": listquery.ByName(personSQL), fieldKind: changewords.KindSQL},
		Default: "c.id DESC", Tie: "c.id",
	}
}

// search holds when every word is in the name, the kind, the person, a field,
// what was done or the text of an entry.
func search(text string, titles toollist.Titles) sq.Sqlizer {
	asked := strings.Fields(text)
	and := make(sq.And, 0, len(asked))
	for _, word := range asked {
		found := changewords.Find(word)
		either := make(sq.Or, 0, len(found.Starts))
		either = append(either,
			listquery.Contains(word, "c.key", personSQL, "replace(array_to_string(c.fields, ' '), '_', ' ')"),
			sq.And{sq.Expr(changewords.HoldsTextSQL), listquery.Contains(word, "c.value_text")},
			sq.Expr("(c.kind = ? AND c.key = ANY(?::text[]))", configlog.KindSetting, pq.Array(found.Keys)),
			sq.Expr(changewords.KindSQL+" = ANY(?::text[])", pq.Array(found.Kinds)),
			sq.Expr("c.fields && ?::text[]", pq.Array(found.Fields)),
			sq.Expr(actionSQL+" = ANY(?::text[])", pq.Array(actionsNamed(word))),
			sq.Expr("c.key = ANY(?::text[])", pq.Array(toolKeys(word, titles))),
			sq.Expr("lower("+personSQL+") IN (SELECT u.email FROM users u WHERE ? UNION SELECT a.alias FROM users u JOIN user_aliases a ON a.email = u.email WHERE ?)",
				listquery.Contains(word, "u.first_name", "u.last_name"), listquery.Contains(word, "u.first_name", "u.last_name")),
		)
		for _, start := range found.Starts {
			either = append(either, sq.Expr("(c.kind = ? AND starts_with(c.key, ?))", configlog.KindSetting, start))
		}
		and = append(and, either)
	}
	return and
}

// actionWords is what a person reads for each action.
var actionWords = map[string]string{Created: "Created", Changed: "Changed", Deleted: "Deleted", Original: "Original restored"}

func actionsNamed(word string) []string {
	out := []string{}
	for action, words := range actionWords {
		if strings.Contains(strings.ToLower(words), strings.ToLower(word)) {
			out = append(out, action)
		}
	}
	return out
}

// toolKeys are the keys of the descriptions of the tools whose title has word.
func toolKeys(word string, titles toollist.Titles) []string {
	out := []string{}
	for tool, title := range titles {
		if strings.Contains(strings.ToLower(title), strings.ToLower(word)) {
			out = append(out, changewords.ToolKey(tool))
		}
	}
	return out
}

// List answers a request with a page of changes and the numbers beside it.
func (c *Changes) List(ctx context.Context, req listquery.Request) ([]Change, listquery.Counts, error) {
	var (
		items  []Change
		counts listquery.Counts
	)
	titles := c.Titles(ctx)
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		items, err = c.page(ctx, req, titles)
		return err
	})
	g.Go(func() (err error) {
		counts, err = logQuery(titles).Count(ctx, c.DB, req)
		return err
	})
	if err := g.Wait(); err != nil {
		return nil, counts, fmt.Errorf("reading the change log: %w", err)
	}
	label(counts.Filters, titles)
	return items, counts, nil
}

func label(filters map[string][]listquery.Value, titles toollist.Titles) {
	for i, v := range filters["what"] {
		kind, key, _ := strings.Cut(v.Value, "/")
		filters["what"][i].Label = changewords.Name(changewords.Kind(kind, key), key, titles.Of)
	}
	for i, v := range filters[fieldKind] {
		filters[fieldKind][i].Label = changewords.KindName(v.Value)
	}
	for i, v := range filters["act"] {
		filters["act"][i].Label = actionWords[v.Value]
	}
}

func (c *Changes) page(ctx context.Context, req listquery.Request, titles toollist.Titles) ([]Change, error) {
	q, err := logQuery(titles).Rows(req, "c.id")
	if err != nil {
		return nil, fmt.Errorf("asking for the changes: %w", err)
	}
	rows, err := q.RunWith(c.DB).QueryContext(ctx)
	if err != nil {
		return nil, readingFailed(err)
	}
	defer func() { _ = rows.Close() }()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, readingFailed(err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, readingFailed(err)
	}
	return c.read(ctx, ids, titles)
}

func readingFailed(err error) error { return fmt.Errorf("reading the changes: %w", err) }

// readSQL is some entries with the one before each and the newest of the same
// thing.
const readSQL = `
	SELECT c.id, c.changed_at, c.changed_by, ` + changewords.KindSQL + `, c.kind || '/' || c.key, c.key, ` + actionSQL + `, c.fields,
	       CASE WHEN ` + changewords.HoldsTextSQL + ` THEN c.value_text END,
	       p.id IS NOT NULL, CASE WHEN ` + changewords.HoldsTextSQL + ` THEN p.value_text END, p.changed_at,
	       n.id, n.action = '` + actionDelete + `', CASE WHEN ` + changewords.HoldsTextSQL + ` THEN n.value_text END
	  FROM config_changelog c
	  LEFT JOIN LATERAL (SELECT id, value_text, changed_at FROM config_changelog p
	        WHERE p.kind = c.kind AND p.key = c.key AND p.id < c.id ORDER BY p.id DESC LIMIT 1) p ON true
	  JOIN LATERAL (SELECT id, action, value_text FROM config_changelog n
	        WHERE n.kind = c.kind AND n.key = c.key ORDER BY n.id DESC LIMIT 1) n ON true
	 WHERE c.id = ANY($1::bigint[])`

// read is the entries with the ids, in their order.
func (c *Changes) read(ctx context.Context, ids []int64, titles toollist.Titles) ([]Change, error) {
	rows, err := c.DB.QueryContext(ctx, readSQL, pq.Array(ids))
	if err != nil {
		return nil, readingFailed(err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]Change, 0, len(ids))
	for rows.Next() {
		var one Change
		var fields []string
		if err := rows.Scan(&one.ID, &one.At, &one.By, &one.Kind, &one.Thing, &one.key, &one.Action, pq.Array(&fields),
			&one.value, &one.hasBefore, &one.before, &one.beforeAt, &one.newestID, &one.newestIsGone, &one.newestHolding); err != nil {
			return nil, readingFailed(err)
		}
		one.say(fields, titles)
		out = append(out, one)
	}
	if err := rows.Err(); err != nil {
		return nil, readingFailed(err)
	}
	slices.SortFunc(out, func(a, b Change) int { return slices.Index(ids, a.ID) - slices.Index(ids, b.ID) })
	return out, nil
}

// say fills in the words of an entry.
func (o *Change) say(fields []string, titles toollist.Titles) {
	o.KindName = changewords.KindName(o.Kind)
	o.Name = changewords.Name(o.Kind, o.key, titles.Of)
	o.Fields = changewords.Fields(o.Kind, o.key, fields)
	o.Newest = o.newestID == o.ID
	platforms := changewords.HoldsText(o.Kind) || o.Kind == changewords.Other
	o.Gone = o.newestIsGone && !platforms
	if !o.Gone {
		o.Page = changewords.Page(o.Kind, o.key)
	}
	o.Summary = o.summary()
}

func (o *Change) summary() string {
	switch {
	case o.Action == Original:
		return "The custom text was deleted"
	case o.Kind == changewords.HiddenTools:
		hidden, shown := toolsMoved(o.before, o.value)
		return said(hidden, shown)
	case o.Kind == changewords.Other:
		return "Text from an earlier version of the platform"
	case changewords.HoldsText(o.Kind):
		return textSummary(o.before, o.value)
	case len(o.Fields) == 0:
		return noChanges
	default:
		return strings.Join(o.Fields, ", ")
	}
}

// noChanges is the summary of a version that says the same as the one before.
const noChanges = "No changes"

func said(hidden, shown []string) string {
	parts := []string{}
	if len(hidden) > 0 {
		parts = append(parts, strconv.Itoa(len(hidden))+" more hidden")
	}
	if len(shown) > 0 {
		parts = append(parts, strconv.Itoa(len(shown))+" shown again")
	}
	if len(parts) == 0 {
		return noChanges
	}
	return strings.Join(parts, ", ")
}

func textSummary(before, after *string) string {
	now := words(after)
	if before == nil {
		return "New text, " + counted(now, wordOfText)
	}
	switch d := now - words(before); {
	case after != nil && *after == *before:
		return noChanges
	case d > 0:
		return counted(d, wordOfText) + " more"
	case d < 0:
		return counted(-d, wordOfText) + " fewer"
	default:
		return "Text changed, same length"
	}
}

func words(text *string) int {
	if text == nil {
		return 0
	}
	return len(strings.Fields(*text))
}

func counted(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + one + "s"
}

// toolsMoved is which tools a change of the hidden ones hid, and which it
// showed again.
func toolsMoved(before, after *string) (hidden, shown []string) {
	was, now := toolList(before), toolList(after)
	hidden, shown = []string{}, []string{}
	for _, t := range now {
		if !slices.Contains(was, t) {
			hidden = append(hidden, t)
		}
	}
	for _, t := range was {
		if !slices.Contains(now, t) {
			shown = append(shown, t)
		}
	}
	return hidden, shown
}

// toolList is a stored list of hidden tools: the names and patterns, none when
// the text is not a list.
func toolList(raw *string) []string {
	out := []string{}
	if raw == nil || json.Unmarshal([]byte(*raw), &out) != nil {
		return []string{}
	}
	return out
}

// errNoChange is an id the log does not have.
var errNoChange = errors.New("no change with this id")
