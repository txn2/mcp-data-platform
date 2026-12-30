package worklist

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worksql"
)

// Group is a heading of a grouped list and how many of the matching items are
// under it.
type Group struct {
	// Key is an address, a project's id, a state, or late, today, 7d (the days
	// after today), later, none or closed. It is empty for work assigned to
	// nobody.
	Key string `json:"key" example:"sam@example.com"`
	// Label is the name of the person or the project.
	Label string `json:"label,omitempty" example:"Sam Ortiz"`
	Count int    `json:"count" example:"4"`
}

// The headings of a list grouped by due date beside those the filter has.
const (
	dueLater  = "later"
	dueClosed = "closed"
)

// grouping is what a list is grouped by: the key of an item's heading, and
// what the headings are ordered by.
type grouping struct {
	key, place string
	// join has the tables key and place need, given the list.
	join func(a *asked, now time.Time) sq.Sqlizer
	// named is whether a key is a person's address.
	named bool
}

const (
	dueKey = "(CASE WHEN NOT " + "(" + isOpen + ") THEN '" + dueClosed + "' WHEN " + dueText + " = '' THEN '" + dueNone + "' WHEN " + dueText + " < cal.today THEN '" + dueLate +
		"' WHEN " + dueText + " = cal.today THEN '" + dueToday + "' WHEN " + dueText + " < cal.week THEN '" + dueWeek + "' ELSE '" + dueLater + "' END)"
	personKey = "COALESCE(asg.text_value, '')"
	keyOrNone = "NULLIF(key, '')"
)

// groupings is what a list can be grouped by.
var groupings = map[string]grouping{
	person: {key: personKey, place: listquery.ByName("NULLIF(" + personKey + ", '')"), named: true},
	byProject: {key: "w.project_id", place: "tree.place", join: func(a *asked, _ time.Time) sq.Sqlizer {
		return sq.Expr("JOIN unnest(?::text[]) WITH ORDINALITY AS tree(project, place) ON tree.project = w.project_id", pq.Array(idsOf(a.opens)))
	}},
	byState: {key: worksql.StateKey, place: order},
	byDue: {
		key:   dueKey,
		place: "array_position(ARRAY['" + strings.Join([]string{dueLate, dueToday, dueWeek, dueLater, dueNone, dueClosed}, "', '") + "'], " + dueKey + ")",
		join: func(_ *asked, now time.Time) sq.Sqlizer {
			today := now.UTC()
			return sq.Expr("CROSS JOIN (SELECT ?::text AS today, ?::text AS week) cal", today.Format(time.DateOnly), today.AddDate(0, 0, week).Format(time.DateOnly))
		},
	},
}

// group puts the list under the headings of by. The open items of a heading
// come before its closed ones.
func (a *asked) group(by string, now time.Time) error {
	g, ok := groupings[by]
	if !ok {
		return &listquery.RefusedError{Msg: "group is person, project, state or due"}
	}
	a.by = g
	if g.join != nil {
		a.Join = g.join(a, now)
	}
	a.orderFirst(g.place + " NULLS LAST, " + g.key + ", " + closedLast)
	return nil
}

// closedLast orders the open items before the closed ones.
const closedLast = "NOT (" + isOpen + ")"

// orderFirst puts an order before each the list has.
func (a *asked) orderFirst(by string) {
	a.Default = by + ", " + a.Default
	for name, sort := range a.Sorts {
		a.Sorts[name] = by + ", " + sort
	}
}

// groups counts the matching items under each heading.
func (s *Service) groups(ctx context.Context, a *asked) ([]Group, error) {
	out := []Group{}
	if a.by.key == "" {
		return out, nil
	}
	q, err := a.counted("count(*)")
	if err != nil {
		return nil, err
	}
	names := a.names()
	return out, a.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		var g Group
		if err := rows.Scan(&g.Key, &g.Label, &g.Count); err != nil {
			return fmt.Errorf("count the groups of work items: %w", err)
		}
		g.Label = cmp.Or(g.Label, names[g.Key])
		out = append(out, g)
		return nil
	})
}

// counted is a row for each heading: its key, the name of the person it is,
// and columns, which count the items under it. An item has its state as state
// and whether it is late as late.
func (a *asked) counted(columns ...string) (sq.SelectBuilder, error) {
	place, label, by := a.by.place, "''", "MIN(place)"
	if a.by.named { // a name is looked up once for each person, not for each item
		place, label, by = "0", "COALESCE("+listquery.NameOf(keyOrNone)+", '')", listquery.ByName(keyOrNone)
	}
	items, err := a.Items(a.req, sq.ConcatExpr(a.by.key+" AS key, "+place+" AS place, "+worksql.StateKey+" AS state, (", a.late, ") AS late"))
	if err != nil {
		return sq.SelectBuilder{}, fmt.Errorf("count work items: %w", err)
	}
	return sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("key", label).Columns(columns...).
		FromSelect(items, "items").GroupBy("key").OrderBy(by+" NULLS LAST", "key"), nil
}

// names is what each project the reader opens is called, by id.
func (a *asked) names() map[string]string {
	out := make(map[string]string, len(a.opens))
	for _, p := range a.opens {
		out[p.ID] = p.Name
	}
	return out
}

func idsOf(list []project.Summary) []string {
	out := make([]string, 0, len(list))
	for _, p := range list {
		out = append(out, p.ID)
	}
	return out
}

// inTree is the projects by name, each with the ones below it after it. One
// whose parent the reader does not open stands at the top.
func inTree(opens []project.Summary) []project.Summary {
	below, top := map[string][]project.Summary{}, []project.Summary{}
	known := map[string]bool{}
	for _, p := range opens {
		known[p.ID] = true
	}
	slices.SortFunc(opens, func(a, b project.Summary) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.ID, b.ID))
	})
	for _, p := range opens {
		if known[p.ParentID] {
			below[p.ParentID] = append(below[p.ParentID], p)
			continue
		}
		top = append(top, p)
	}
	out := make([]project.Summary, 0, len(opens))
	var add func([]project.Summary)
	add = func(list []project.Summary) {
		for _, p := range list {
			out = append(out, p)
			add(below[p.ID])
		}
	}
	add(top)
	return out
}

// below is the projects chosen and every one below them that the reader opens.
// The opened projects are in the order of the tree, so a project comes after
// the one it is in.
func (a *asked) below(chosen []string) []string {
	in := make(map[string]bool, len(chosen))
	for _, id := range chosen {
		in[id] = true
	}
	for _, p := range a.opens {
		if in[p.ParentID] && !in[p.ID] {
			in[p.ID] = true
			chosen = append(chosen, p.ID)
		}
	}
	return chosen
}
