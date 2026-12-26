//go:build integration

package apichange

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/catalogapi"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

type decided struct {
	db       *sql.DB
	store    *Store
	catalogs *apicatalog.PostgresStore
	r        *Refresher
}

func newDecided(t *testing.T) *decided {
	t.Helper()
	db := testdb.New(t)
	d := &decided{db: db, store: &Store{DB: db}, catalogs: apicatalog.NewPostgresStore(db)}
	require.NoError(t, d.catalogs.CreateCatalog(t.Context(), apicatalog.Catalog{ID: key.CatalogID, Name: "acme", DisplayName: "Acme"}))
	d.r = &Refresher{
		Catalogs: d.catalogs, Prepare: catalogapi.PrepareSpec, Store: d.store,
		Write: catalogapi.Config{Catalogs: d.catalogs}.WriteSpec,
	}
	return d
}

// waits puts the first text in use and has a change to the second wait.
func (d *decided) waits(t *testing.T, id string) {
	t.Helper()
	require.NoError(t, d.catalogs.UpsertSpec(t.Context(), key.CatalogID, apicatalog.SpecEntry{
		SpecName: key.SpecName, Content: specV1, SourceKind: apicatalog.SourceURL, SourceURL: "https://vendor.example/s",
	}))
	require.NoError(t, d.store.AddChange(t.Context(), Change{
		ID: id, CatalogID: key.CatalogID, SpecName: key.SpecName, Status: StatusPending, Trigger: TriggerSchedule, PendingContent: specV2,
	}))
}

func (d *decided) state(t *testing.T, id string) (Change, string) {
	t.Helper()
	c, err := d.store.GetChange(t.Context(), key, id)
	require.NoError(t, err)
	s, err := d.catalogs.GetSpec(t.Context(), key.CatalogID, key.SpecName)
	require.NoError(t, err)
	return c, s.Content
}

func TestApplyAndDiscardAtOnce_RealDB(t *testing.T) {
	d := newDecided(t)
	for i := range 25 {
		id := fmt.Sprintf("c%d", i)
		d.waits(t, id)
		var applied, discarded error
		var both sync.WaitGroup
		start := make(chan struct{})
		both.Go(func() { <-start; _, applied = d.r.Apply(t.Context(), key, id, "alex@example.com") })
		both.Go(func() { <-start; discarded = d.r.Discard(t.Context(), key, id, "sam@example.com") })
		close(start)
		both.Wait()

		c, text := d.state(t, id)
		require.NotNil(t, c.DecidedAt)
		if applied == nil {
			require.ErrorIs(t, discarded, ErrNotPending)
			assert.Equal(t, []string{StatusApplied, "alex@example.com", specV2}, []string{c.Status, c.DecidedBy, text})
			continue
		}
		require.ErrorIs(t, applied, ErrNotPending)
		require.NoError(t, discarded)
		assert.Equal(t, []string{StatusDiscarded, "sam@example.com", specV1}, []string{c.Status, c.DecidedBy, text})
	}
}

// Each order for certain: a discard that comes while the text is saved, and
// one that is made after Apply read the change and before it decided.
func TestTheFirstDecisionStands_RealDB(t *testing.T) {
	d := newDecided(t)
	d.waits(t, "c1")
	write, late := d.r.Write, make(chan error, 1)
	d.r.Write = func(ctx context.Context, id string, e apicatalog.SpecEntry) error {
		go func() { late <- d.r.Discard(context.Background(), key, "c1", "sam@example.com") }()
		require.Eventually(t, func() bool {
			var n int
			err := d.db.QueryRowContext(ctx, `SELECT count(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&n)
			return err == nil && n == 1
		}, 10*time.Second, 5*time.Millisecond, "the discard waits for the apply")
		return write(ctx, id, e)
	}
	_, err := d.r.Apply(t.Context(), key, "c1", "alex@example.com")
	require.NoError(t, err)
	require.ErrorIs(t, <-late, ErrNotPending)
	c, text := d.state(t, "c1")
	assert.Equal(t, []string{StatusApplied, "alex@example.com", specV2}, []string{c.Status, c.DecidedBy, text})

	d.waits(t, "c2")
	d.r.Write = write
	d.r.Store = discardedMeanwhile{d.store}
	_, err = d.r.Apply(t.Context(), key, "c2", "alex@example.com")
	require.ErrorIs(t, err, ErrNotPending)
	c, text = d.state(t, "c2")
	assert.Equal(t, []string{StatusDiscarded, "sam@example.com", specV1}, []string{c.Status, c.DecidedBy, text})
}

type discardedMeanwhile struct{ *Store }

func (s discardedMeanwhile) GetChange(ctx context.Context, k SpecKey, id string) (Change, error) {
	c, err := s.Store.GetChange(ctx, k, id)
	return c, errors.Join(err, s.Decide(ctx, k, id, StatusDiscarded, "sam@example.com"))
}

func TestAChangeThatCouldNotBeSavedStillWaits_RealDB(t *testing.T) {
	d := newDecided(t)
	d.waits(t, "c1")
	write, down := d.r.Write, errors.New("down")
	d.r.Write = func(context.Context, string, apicatalog.SpecEntry) error { return down }
	_, err := d.r.Apply(t.Context(), key, "c1", "alex@example.com")
	require.ErrorIs(t, err, down)
	c, text := d.state(t, "c1")
	assert.Equal(t, []string{StatusPending, "", specV2, specV1}, []string{c.Status, c.DecidedBy, c.PendingContent, text})

	// Somebody who goes away once the text is saved has still decided.
	ctx, leave := context.WithCancel(t.Context())
	d.r.Write = func(ctx context.Context, id string, e apicatalog.SpecEntry) error {
		defer leave()
		return write(ctx, id, e)
	}
	_, err = d.r.Apply(ctx, key, "c1", "alex@example.com")
	require.NoError(t, err)
	c, text = d.state(t, "c1")
	assert.Equal(t, []string{StatusApplied, specV2}, []string{c.Status, text})
}
