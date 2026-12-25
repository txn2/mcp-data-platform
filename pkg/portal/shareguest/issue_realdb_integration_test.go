//go:build integration

package shareguest

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// Of requests at the same time the most of an hour are recorded, and each of
// those knows how many came before it.
func TestRealDB_LinksAskedForAtTheSameTime(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO portal_assets (id, owner_id, owner_email, name, content_type, s3_bucket, s3_key) VALUES ('a', 'u', 'ann@example.com', 'A', 'text/csv', 'b', 'k')`,
		`INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email) VALUES ('sh1', 'a', 't1', 'ann@example.com', 'lena@example.com')`,
	} {
		_, err := db.ExecContext(ctx, q)
		require.NoError(t, err)
	}
	store := NewPostgresLinkStore(db)
	now := time.Now()
	var wg sync.WaitGroup
	var issued, before atomic.Int32
	for i := range 12 {
		wg.Go(func() {
			n, ok, err := store.Issue(ctx, Link{ID: "l" + strconv.Itoa(i), ShareID: "sh1", TokenHash: "h" + strconv.Itoa(i), CreatedAt: now, ExpiresAt: now.Add(LinkTTL)}, now.Add(-time.Hour), 3)
			assert.NoError(t, err)
			if ok {
				issued.Add(1)
				before.Add(int32(n))
			}
		})
	}
	wg.Wait()
	assert.EqualValues(t, 3, issued.Load())
	assert.EqualValues(t, 0+1+2, before.Load())
	asked, err := store.AskedSince(ctx, "sh1", now.Add(-time.Hour))
	require.NoError(t, err)
	assert.Len(t, asked, 3)
}
