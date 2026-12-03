package knowledgepage

import (
	"context"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
)

// TestVendorPredicate: a caller who reads every page adds nothing to a
// hand-written statement; anyone else reads platform pages and the pages of
// the catalogs they see, bound at the placeholder the statement gives.
func TestVendorPredicate(t *testing.T) {
	t.Cleanup(func() { SetVendorScope(nil) })

	clause, args := vendorPredicate(context.Background(), 3)
	assert.Empty(t, clause, "with no scope installed every page is read")
	assert.Nil(t, args)

	SetVendorScope(func(context.Context) VendorAccess { return VendorAccess{All: true} })
	clause, args = vendorPredicate(context.Background(), 3)
	assert.Empty(t, clause)
	assert.Nil(t, args)

	SetVendorScope(func(context.Context) VendorAccess { return VendorAccess{Catalogs: []string{"vectorline"}} })
	clause, args = vendorPredicate(context.Background(), 4)
	assert.Equal(t, " AND (vendor_catalog IS NULL OR vendor_catalog = ANY($4))", clause)
	assert.Equal(t, []any{pq.Array([]string{"vectorline"})}, args)
}
