// Package itemlist is platform items of every kind as one list (#3317, #3330):
// searched, sorted and counted by kind, a few of each kind or a page of them.
// It is told the items; whoever tells it has left out what the reader cannot
// open, so no row and no number says more than they may see.
package itemlist

import (
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/work"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// The facts a list is sorted by, as each kind's own reader names them.
const (
	factOwner   = "owner"
	factChanged = "updated_at"
)

// maxEach is the most items of one kind an answer starts with.
const maxEach = 50

// Row is an item of the list.
type Row struct {
	project.Item
	// Project and ProjectName are the project the item is linked to.
	Project     string `json:"project,omitempty" example:"prj_7c1f"`
	ProjectName string `json:"project_name,omitempty" example:"Harbor Street"`
	// Below is that it is here through a sub-project alone.
	Below bool `json:"below,omitempty"`
	// CanTakeOut is that the reader may take it out of the project: a page from
	// Knowledge a Lead, a webhook source an administrator, the rest a Member.
	CanTakeOut bool `json:"can_take_out,omitempty"`
	// Reasons is why it is here, where that is what the list is about.
	Reasons []work.Reason `json:"reasons,omitempty"`
}

// Page is a page of items, or the first few of each kind, the kinds in their
// order. f.kind counts every kind.
type Page struct {
	Items []Row `json:"items"`
	listquery.Counts
	// Below is how many items are here through sub-projects alone, whether or
	// not they are in the list.
	Below int `json:"below" example:"2"`
}

func text(it project.Item, fact string) string {
	s, _ := it.Facts[fact].(string)
	return s
}

// changed is when an item last changed, zero where its kind does not say.
func changed(it project.Item) time.Time {
	switch at := it.Facts[factChanged].(type) {
	case time.Time:
		return at
	case *time.Time:
		if at != nil {
			return *at
		}
	}
	return time.Time{}
}

// List answers r from rows: with sub_projects=false without the ones Below, and
// with each=<n> the first n of every kind in place of a page. searched is the
// text of a row a search looks through, and kinds the order of the kinds. db
// holds the names of owners, whom a list is sorted by as the page shows them.
func List(r *http.Request, db *sql.DB, rows []Row, kinds []string, searched func(Row) []string) (*Page, error) {
	names := map[string]string{}
	owner := func(r Row) string {
		return cmp.Or(names[strings.ToLower(text(r.Item, factOwner))], text(r.Item, factOwner))
	}
	list := listquery.Memory[Row]{
		Text:    searched,
		Name:    func(r Row) []string { return []string{r.Name} },
		Filters: map[string]func(Row) []string{"kind": func(r Row) []string { return []string{r.Kind} }},
		Sorts: map[string]func(a, b Row) int{
			"name": func(a, b Row) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) },
			"owner": func(a, b Row) int {
				return cmp.Or(emptyLast(owner(a), owner(b)), strings.Compare(strings.ToLower(owner(a)), strings.ToLower(owner(b))))
			},
			"changed": func(a, b Row) int { return changed(a.Item).Compare(changed(b.Item)) },
		},
		Default: func(a, b Row) int {
			return cmp.Or(changed(b.Item).Compare(changed(a.Item)), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Kind+a.ID, b.Kind+b.ID))
		},
	}
	req, err := listquery.Read(r, list.Fields())
	if err != nil {
		return nil, err
	}
	if req.Sort == factOwner {
		if err := called(r.Context(), db, rows, names); err != nil {
			return nil, err
		}
	}
	each, _ := strconv.Atoi(r.URL.Query().Get("each"))
	out := &Page{Below: below(rows)}
	if r.URL.Query().Get("sub_projects") == "false" {
		rows = slices.DeleteFunc(rows, func(r Row) bool { return r.Below })
	}
	if each <= 0 {
		out.Items, out.Counts = list.Of(rows, req)
		return out, nil
	}
	req.Page, req.PerPage = 1, max(len(rows), 1)
	found, counts := list.Of(rows, req)
	out.Items, out.Counts = firstOf(found, kinds, min(each, maxEach)), counts
	return out, nil
}

// called fills in what the owners of rows are called, by address.
func called(ctx context.Context, db *sql.DB, rows []Row, names map[string]string) error {
	owners := map[string]bool{}
	for _, r := range rows {
		owners[strings.ToLower(text(r.Item, factOwner))] = true
	}
	for some := range slices.Chunk(slices.Sorted(maps.Keys(owners)), user.MaxNames) {
		found, err := user.NewPostgresStore(db).Names(ctx, some)
		if err != nil {
			return fmt.Errorf("read the names of owners: %w", err)
		}
		maps.Copy(names, found)
	}
	return nil
}

func below(rows []Row) int {
	n := 0
	for _, r := range rows {
		if r.Below {
			n++
		}
	}
	return n
}

func emptyLast(a, b string) int {
	switch {
	case (a == "") == (b == ""):
		return 0
	case a == "":
		return 1
	}
	return -1
}

// firstOf is the first each rows of every kind, the kinds in their order.
func firstOf(rows []Row, kinds []string, each int) []Row {
	out, taken := []Row{}, map[string]int{}
	for _, r := range rows {
		taken[r.Kind]++
		if taken[r.Kind] <= each {
			out = append(out, r)
		}
	}
	slices.SortStableFunc(out, func(a, b Row) int { return slices.Index(kinds, a.Kind) - slices.Index(kinds, b.Kind) })
	return out
}
