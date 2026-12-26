// Package sitenames reads the names of the people in a list of sites, domains
// or access, for the lists that search and order by them (#3584). A page that
// only shows a name asks the portal's names route.
package sitenames

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/pkg/user"
)

// atOnce is how many batches are read side by side.
const atOnce = 4

// Reader gives the names behind addresses; pkg/user.PostgresStore is one.
type Reader interface {
	Names(ctx context.Context, emails []string) (map[string]string, error)
}

// Of returns the name of each address that has one, however many there are, by
// the address in lower case.
func Of(ctx context.Context, r Reader, emails []string) (map[string]string, error) {
	out := map[string]string{}
	if r == nil {
		return out, nil
	}
	asked := map[string]bool{}
	for _, e := range emails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			asked[e] = true
		}
	}
	var mu sync.Mutex
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(atOnce)
	for batch := range slices.Chunk(slices.Sorted(maps.Keys(asked)), user.MaxNames) {
		g.Go(func() error {
			names, err := r.Names(gctx, batch)
			if err != nil {
				return err
			}
			mu.Lock()
			defer mu.Unlock()
			maps.Copy(out, names)
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the names of people: %w", err)
	}
	return out, nil
}
