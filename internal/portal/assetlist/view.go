package assetlist

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
)

// A saved view is a request for this list (#3358, #3359). It may name a
// collection its reader cannot open, which finds nothing for them, as naming
// it in the list does, and they are not told which collection it is: one value
// of the filter, hiddenOf and the view's id, stands for the collections of
// that view they cannot open.
const hiddenOf = "view:"

// ViewReader reads a view the reach's person may open.
type ViewReader interface {
	Get(ctx context.Context, r *portaldomain.Reach, id string) (*views.View, error)
}

// named are the collections among ids that c can open, with their names.
func (s *Store) named(ctx context.Context, c Caller, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	reach := *c.Reach
	reach.Scope = portaldomain.ScopeAll
	q := sq.StatementBuilder.PlaceholderFormat(sq.Dollar).Select("id", "name").From("portal_collections").
		Where("deleted_at IS NULL AND id = ANY(?::text[])", pq.Array(ids))
	if !c.Everyone {
		q = q.Where(reachstore.CollectionPredicate(&reach))
	}
	rows, err := q.RunWith(s.DB).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the collections of a view: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, fmt.Errorf("reading the collections of a view: %w", err)
		}
		out[id] = name
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the collections of a view: %w", err)
	}
	return out, nil
}

// Requests are the views as requests for this list, each as reach's person
// may read it.
func (s *Store) Requests(ctx context.Context, reach *portaldomain.Reach, all []*views.View) ([]views.ListRequest, error) {
	c := Caller{Reach: reach}
	ids := []string{}
	for _, v := range all {
		ids = append(ids, v.Filters.Collections()...)
	}
	open, err := s.named(ctx, c, ids)
	if err != nil {
		return nil, err
	}
	projects, err := linkfilter.ProjectsOf(ctx, linkfilter.KindAsset, "portal_assets.id")
	if err != nil {
		return nil, wrapped(err)
	}
	out := make([]views.ListRequest, len(all))
	for i, v := range all {
		req := v.Request()
		shown := []string{}
		for _, id := range v.Filters.Collections() {
			if name, ok := open[id]; ok {
				shown = append(shown, id)
				req.Names[id] = name
				continue
			}
			req.HiddenCollections++
		}
		if req.HiddenCollections > 0 {
			shown = append(shown, hiddenOf+v.ID)
		}
		if len(shown) > 0 {
			req.Filters[views.ListCollection] = shown
		}
		for _, id := range req.Filters[linkfilter.ProjectFilter] {
			req.Names[id] = projects.Label(id)
		}
		out[i] = req
	}
	return out, nil
}

// hidden are the collections of the views the values name by hiddenOf that c
// cannot open, by value. A view c cannot open names none.
func (s *Store) hidden(ctx context.Context, c Caller, values []string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, value := range values {
		id, ok := strings.CutPrefix(value, hiddenOf)
		if !ok || s.Views == nil {
			continue
		}
		v, err := s.Views.Get(ctx, c.Reach, id)
		if errors.Is(err, views.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("reading the view of a filter: %w", err)
		}
		open, err := s.named(ctx, c, v.Filters.Collections())
		if err != nil {
			return nil, err
		}
		out[value] = slices.DeleteFunc(v.Filters.Collections(), func(id string) bool { _, can := open[id]; return can })
	}
	return out, nil
}

// Prepare readies v to be saved by reach's person: it holds the collections
// themselves where the request had a value standing for them, and a filter the
// list does not have, or a value it refuses, is refused.
func (s *Store) Prepare(ctx context.Context, reach *portaldomain.Reach, v *views.View) error {
	c := Caller{Reach: reach}
	if err := s.keepCollections(ctx, c, &v.Filters); err != nil {
		return err
	}
	if err := v.Validate(); err != nil {
		return fmt.Errorf("checking a view: %w", err)
	}
	in, err := asked(ctx, c, v.Request())
	if err != nil {
		return err
	}
	in.Query = "" // a search is not run to be saved
	ask, err := s.questionOf(ctx, c, in)
	if err != nil {
		return err
	}
	_, err = ask.list.Rows(ask.req, "portal_assets.id")
	return wrapped(err)
}

// keepCollections puts the collections themselves in f for the values that
// stand for them.
func (s *Store) keepCollections(ctx context.Context, c Caller, f *views.Filters) error {
	given := append(slices.Clone(f.More[views.ListCollection]), f.CollectionID)
	hidden, err := s.hidden(ctx, c, given)
	if err != nil {
		return err
	}
	kept := []string{}
	for _, value := range given {
		if ids, ok := hidden[value]; ok {
			kept = append(kept, ids...)
			continue
		}
		if value != "" {
			kept = append(kept, value)
		}
	}
	f.CollectionID = ""
	if len(kept) > 0 {
		more := maps.Clone(f.More)
		if more == nil {
			more = map[string][]string{}
		}
		more[views.ListCollection] = kept
		f.More = more
	}
	return nil
}

// asked reads a view's request as an address of this list is read.
func asked(ctx context.Context, c Caller, req views.ListRequest) (Asked, error) {
	q := url.Values{"q": {req.Query}, "sort": {req.Sort}, linkfilter.AttributeParam: req.Attributes}
	for name, values := range req.Filters {
		q["f."+name] = values
	}
	return read((&http.Request{Method: http.MethodGet, URL: &url.URL{RawQuery: q.Encode()}}).WithContext(ctx), c)
}

// Run answers a page of a view for reach's person, for the reads that take the
// assets themselves (views.Runner).
func (s *Store) Run(ctx context.Context, v *views.View, reach *portaldomain.Reach, limit, offset int) (views.Listed, error) {
	c := Caller{Reach: reach}
	in, err := asked(ctx, c, v.Request())
	if err != nil {
		return views.Listed{}, err
	}
	ask, err := s.questionOf(ctx, c, in)
	if err != nil {
		return views.Listed{}, err
	}
	ask.req.Page, ask.req.PerPage = 1, offset+limit
	var out views.Listed
	var counts listquery.Counts
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.IDs, err = s.ids(gctx, ask.list, ask.req); return err })
	g.Go(func() (err error) { counts, err = ask.list.Count(gctx, s.DB, ask.req); return wrapped(err) })
	if err := g.Wait(); err != nil {
		return views.Listed{}, fmt.Errorf("running a view: %w", err)
	}
	out.IDs, out.Total = out.IDs[min(offset, len(out.IDs)):], counts.Total
	out.Groups = portaldomain.AssetGroups{Statuses: groups(counts.Filters[filterStatus]), Tags: groups(counts.Filters[filterTag])}
	return out, nil
}

func groups(values []listquery.Value) []portaldomain.FacetCount {
	out := []portaldomain.FacetCount{}
	for _, v := range values {
		if v.Count > 0 {
			out = append(out, portaldomain.FacetCount{Value: v.Value, Count: v.Count})
		}
	}
	return out
}

func (s *Store) ids(ctx context.Context, l listquery.SQL, req listquery.Request) ([]string, error) {
	q, err := l.Rows(req, "portal_assets.id")
	if err != nil {
		return nil, wrapped(err)
	}
	rows, err := q.RunWith(s.DB).QueryContext(ctx)
	return idsOf(rows, err)
}
