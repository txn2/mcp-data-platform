package catalogcopies

import (
	"context"
	"database/sql"

	"github.com/txn2/mcp-data-platform/internal/platform/catalogstore"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/registry"
)

// lister lists the live toolkits at each call: the semantic provider is built
// before the registry holds any.
type lister func() []registry.Toolkit

// All lists the toolkits.
func (l lister) All() []registry.Toolkit { return l() }

// Over is the finder over the platform's database and live toolkits.
func Over(db *sql.DB, toolkits func() []registry.Toolkit) *Finder {
	return New(catalogstore.New(db), lister(toolkits))
}

// FollowerFor is what fetch follows a retired entry with, nil on a deployment
// with no database, whose catalog is nil too.
func FollowerFor(db *sql.DB, toolkits func() []registry.Toolkit) knowledge.CopyFollower {
	if db == nil {
		return nil
	}
	return Over(db, toolkits)
}

// CitePages has knowledge page citations follow a retired entry to the live
// one reach allows the caller.
func (f *Finder) CitePages(reach func(ctx context.Context, reference string) bool) {
	knowledgepage.SetCatalogCopies(knowledgepage.CatalogCopies{
		Live: func(ctx context.Context, reference string) (string, error) {
			ref, err := catalog.ParseRef(reference)
			if err != nil {
				return "", nil //nolint:nilerr // not a catalog reference: it has no copies
			}
			live, _, err := f.Live(ctx, ref, func(r string) bool { return reach(ctx, r) })
			return live, err
		},
		Elsewhere: f.Elsewhere,
	})
}
