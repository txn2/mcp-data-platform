package knowledgepage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync/atomic"
)

// CatalogCopies is how the store tells that two catalog references are one
// table seen through two connections (#3039).
type CatalogCopies struct {
	// Live returns the table's live entry for a dataset or column reference,
	// among those the caller on ctx reaches, or "" when there is none.
	Live func(ctx context.Context, reference string) (string, error)
	// Elsewhere returns the references the same table or column would have on
	// the other connections to its engine, whether or not they are cataloged.
	Elsewhere func(reference string) []string
}

// catalogCopies is installed once at startup, like vendorScope: every store
// instance the platform builds serves the same catalog.
//
//nolint:gochecknoglobals // one process-wide decision, like vendorScope
var catalogCopies atomic.Pointer[CatalogCopies]

// SetCatalogCopies installs it. Until then a citation names exactly the entry
// it was written with.
func SetCatalogCopies(c CatalogCopies) { catalogCopies.Store(&c) }

// otherCopies is the references the same table or column would have on the
// engine's other connections.
func otherCopies(reference string) []string {
	c := catalogCopies.Load()
	if c == nil || c.Elsewhere == nil {
		return nil
	}
	return c.Elsewhere(reference)
}

// attachable reports whether a citation's target exists. A citation of a table attaches to the table's live entry, whichever
// connection it was written with. One whose live entry is out of the caller's
// reach stays as written, so the answer does not name that connection.
func (s *postgresStore) attachable(ctx context.Context, ref EntityRef) (bool, error) {
	live, err := liveCitation(ctx, s.db, ref)
	if err != nil {
		return false, err
	}
	return s.refTargetExists(ctx, live)
}

// liveCitation is ref naming the live entry of the table or column it cites,
// when the catalog holds one the caller reaches, else ref as it is.
func liveCitation(ctx context.Context, q rowQueryer, ref EntityRef) (EntityRef, error) {
	c := catalogCopies.Load()
	if ref.TargetType != RefTargetCatalog || c == nil || c.Live == nil {
		return ref, nil
	}
	live, err := c.Live(ctx, ref.EntityURN)
	if err != nil {
		return ref, fmt.Errorf("finding the live entry of a citation: %w", err)
	}
	if live == "" || live == ref.EntityURN {
		return ref, nil
	}
	// The live table may not have a column the retired one had.
	var one int
	switch err := q.QueryRowContext(ctx, selectCatalogEntity, catalogEntityArgs(live)...).Scan(&one); {
	case errors.Is(err, sql.ErrNoRows):
		return ref, nil
	case err != nil:
		return ref, fmt.Errorf("finding the live entry of a citation: %w", err)
	}
	ref.EntityURN = live
	return ref, nil
}

// liveCitations is liveCitation over a page's references, into a new slice.
func liveCitations(ctx context.Context, q rowQueryer, refs []EntityRef) ([]EntityRef, error) {
	out := make([]EntityRef, 0, len(refs))
	for _, ref := range refs {
		live, err := liveCitation(ctx, q, ref)
		if err != nil {
			return nil, err
		}
		out = append(out, live)
	}
	return out, nil
}
