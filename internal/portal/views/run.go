package views

import (
	"context"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// Run paging bounds.
const (
	DefaultRunLimit = 50
	MaxRunLimit     = 200
)

// Result is one page of a view run for one person: the assets they can open
// that the view's filters match, how many there are in all, and the counts by
// status and by tag over the same set (a board's columns; for a view with a
// query, over the ranked page). Every number counts only what that person can
// open.
type Result struct {
	Assets []portaldomain.Asset     `json:"assets"`
	Total  int                      `json:"total" example:"42"`
	Limit  int                      `json:"limit" example:"50"`
	Offset int                      `json:"offset" example:"0"`
	Groups portaldomain.AssetGroups `json:"groups"`
}

// Runner runs views against the portal's asset store.
type Runner struct {
	// Assets lists assets (portaldomain.AssetStore); when it also ranks
	// (portaldomain.ReachSearcher) a view with a query is ranked, and when it
	// groups (portaldomain.AssetGrouper) a run reports its board counts.
	Assets portaldomain.AssetStore
	// Embed turns a view's query into a vector, nil to rank lexically.
	Embed func(ctx context.Context, query string) []float32
	// Listed answers a view that asks for more than an AssetFilter holds
	// (#3358) with the ids of its page, from the portal's asset list.
	Listed func(ctx context.Context, v *View, reach *portaldomain.Reach, limit, offset int) (Listed, error)
}

// Listed is a page of a view the asset list answered.
type Listed struct {
	IDs    []string
	Total  int
	Groups portaldomain.AssetGroups
}

// listed runs a view through the asset list.
func (rn *Runner) listed(ctx context.Context, v *View, reach *portaldomain.Reach, limit, offset int) (*Result, error) {
	page, err := rn.Listed(ctx, v, reach, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("running the view: %w", err)
	}
	found, err := rn.Assets.GetByIDs(ctx, page.IDs)
	if err != nil {
		return nil, fmt.Errorf("running the view: %w", err)
	}
	out := &Result{Assets: []portaldomain.Asset{}, Total: page.Total, Limit: limit, Offset: offset, Groups: page.Groups}
	for _, id := range page.IDs {
		if a := found[id]; a != nil {
			out.Assets = append(out.Assets, *a)
		}
	}
	return out, nil
}

// ErrNoReach is returned for a run naming nobody: a view is always run for a
// person.
var ErrNoReach = errors.New("a view is run for a signed-in person")

// clampRun bounds a run's paging.
func clampRun(limit, offset int) (clampedLimit, clampedOffset int) {
	if limit <= 0 {
		limit = DefaultRunLimit
	}
	if limit > MaxRunLimit {
		limit = MaxRunLimit
	}
	if offset < 0 {
		offset = 0
	}
	return limit, offset
}

// Run runs a view for the person reach names: the view's filters under their
// reach. A view with a query is ranked by relevance, as the portal's search
// ranks; one without is listed in the view's sort.
func (rn *Runner) Run(ctx context.Context, v *View, reach *portaldomain.Reach, limit, offset int) (*Result, error) {
	if !reach.Identified() {
		return nil, ErrNoReach
	}
	if rn == nil || rn.Assets == nil {
		return nil, errors.New("views cannot be run: the portal has no asset store")
	}
	limit, offset = clampRun(limit, offset)
	if v.beyond() && rn.Listed != nil {
		return rn.listed(ctx, v, reach, limit, offset)
	}
	filter := v.Filter(reach)
	out := &Result{
		Assets: []portaldomain.Asset{}, Limit: limit, Offset: offset,
		Groups: portaldomain.AssetGroups{Statuses: []portaldomain.FacetCount{}, Tags: []portaldomain.FacetCount{}},
	}
	if err := rn.rows(ctx, v, filter, out); err != nil {
		return nil, fmt.Errorf("running the view: %w", err)
	}
	// A ranked view's columns count the page it ranked (ranked sets them),
	// since relevance, not the filter, decides its rows.
	if grouper, ok := rn.Assets.(portaldomain.AssetGrouper); ok && v.Filters.Query == "" {
		groups, err := grouper.AssetGroupCounts(ctx, filter)
		if err != nil {
			return nil, fmt.Errorf("counting the view's groups: %w", err)
		}
		out.Groups = groups
	}
	return out, nil
}

// rows fills out's page: ranked when the view has a query and the store
// ranks, otherwise listed in the view's sort; never a nil page.
func (rn *Runner) rows(ctx context.Context, v *View, filter portaldomain.AssetFilter, out *Result) error {
	var err error
	if searcher, ok := rn.Assets.(portaldomain.ReachSearcher); ok && v.Filters.Query != "" {
		err = rn.ranked(ctx, searcher, v, filter, out)
	} else {
		filter.Limit, filter.Offset = out.Limit, out.Offset
		out.Assets, out.Total, err = rn.Assets.List(ctx, filter)
	}
	if out.Assets == nil {
		out.Assets = []portaldomain.Asset{}
	}
	return err
}

// ranked runs a view with a query through the portal's ranked search.
func (rn *Runner) ranked(ctx context.Context, searcher portaldomain.ReachSearcher, v *View, filter portaldomain.AssetFilter, out *Result) error {
	var emb []float32
	if rn.Embed != nil {
		emb = rn.Embed(ctx, v.Filters.Query)
	}
	limit, offset := portaldomain.RankedPage(out.Limit, out.Offset)
	scored, total, err := searcher.SearchReach(ctx, portaldomain.RankedAssetQuery{
		Embedding: emb, QueryText: v.Filters.Query, Reach: filter.Reach,
		Tags: filter.Tags, Owners: filter.Owners, Status: filter.Status, Verified: filter.Verified,
		Narrow: filter.Narrow, Limit: limit, Offset: offset,
	})
	if err != nil {
		return err
	}
	out.Limit, out.Offset, out.Total = limit, offset, total
	for i := range scored {
		out.Assets = append(out.Assets, scored[i].Asset)
	}
	out.Groups = groupPage(out.Assets)
	return nil
}

// groupPage counts a ranked page by status and by tag.
func groupPage(assets []portaldomain.Asset) portaldomain.AssetGroups {
	statuses, tags := map[string]int{}, map[string]int{}
	var sOrder, tOrder []string
	for i := range assets {
		st := portaldomain.StatusNone
		if assets[i].Status != nil {
			st = assets[i].Status.Value
		}
		if statuses[st] == 0 {
			sOrder = append(sOrder, st)
		}
		statuses[st]++
		for _, t := range assets[i].Tags {
			if tags[t] == 0 {
				tOrder = append(tOrder, t)
			}
			tags[t]++
		}
	}
	out := portaldomain.AssetGroups{Statuses: []portaldomain.FacetCount{}, Tags: []portaldomain.FacetCount{}}
	for _, s := range sOrder {
		out.Statuses = append(out.Statuses, portaldomain.FacetCount{Value: s, Count: statuses[s]})
	}
	for _, t := range tOrder {
		out.Tags = append(out.Tags, portaldomain.FacetCount{Value: t, Count: tags[t]})
	}
	return out
}
