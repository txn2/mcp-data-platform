package memory

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

const (
	// defaultStalenessInterval is the default staleness check interval.
	defaultStalenessInterval = 15 * time.Minute
	// defaultStalenessBatchSize is the default number of records per check.
	defaultStalenessBatchSize = 50
	// urnTablePathParts is the minimum number of dot-separated segments in a table path.
	urnTablePathParts = 3
)

// StalenessConfig configures the staleness watcher.
type StalenessConfig struct {
	Interval  time.Duration
	BatchSize int
}

// StalenessWatcher periodically checks active memories against the catalog
// entity state and flags stale records.
type StalenessWatcher struct {
	store            Store
	semanticProvider semantic.Provider
	cfg              StalenessConfig
	stopCh           chan struct{}
	wg               sync.WaitGroup
	started          atomic.Bool
	stopOnce         sync.Once
}

// NewStalenessWatcher creates a new watcher.
func NewStalenessWatcher(store Store, sp semantic.Provider, cfg StalenessConfig) *StalenessWatcher {
	if cfg.Interval <= 0 {
		cfg.Interval = defaultStalenessInterval
	}
	if cfg.BatchSize <= 0 {
		cfg.BatchSize = defaultStalenessBatchSize
	}
	return &StalenessWatcher{
		store:            store,
		semanticProvider: sp,
		cfg:              cfg,
		stopCh:           make(chan struct{}),
	}
}

// Start begins the periodic staleness check loop.
// It is safe to call multiple times; only the first call starts the loop.
func (w *StalenessWatcher) Start(_ context.Context) {
	if !w.started.CompareAndSwap(false, true) {
		return
	}
	w.wg.Add(1)
	go w.run() // #nosec G118 -- background goroutine intentionally uses its own context per tick
}

// Stop signals the watcher to stop and waits for completion.
// It is safe to call multiple times.
func (w *StalenessWatcher) Stop() {
	w.stopOnce.Do(func() {
		close(w.stopCh)
	})
	w.wg.Wait()
}

// run is the main loop that checks batches of records at the configured interval.
func (w *StalenessWatcher) run() {
	defer w.wg.Done()
	bgloop.Run(context.Background(), bgloop.Loop{
		Name: bgloop.NameMemoryStaleness, Every: w.cfg.Interval, Stop: w.stopCh,
		Body: func(parent context.Context) error {
			ctx, cancel := context.WithTimeout(parent, w.cfg.Interval/2)
			defer cancel()
			if err := w.checkBatch(ctx); err != nil {
				slog.ErrorContext(ctx, "staleness check failed", "error", err)
				return err
			}
			return nil
		},
	})
}

// checkBatch checks one batch of the oldest-verified active memories.
//
// The batch is entity-linked records only. What this watcher does is ask the
// catalog whether the entities a record names still say what the record says,
// so a record naming none of them is not something it can verify: marking one
// verified recorded that the cursor passed a row, and review_stale read that as
// a fresh check (#1625). Filtering in the query rather than skipping in the
// loop is what makes a batch of N cost N checks; skipping alone would spend the
// batch on rows that were never candidates.
func (w *StalenessWatcher) checkBatch(ctx context.Context) error {
	records, _, err := w.store.List(ctx, Filter{
		Status:        StatusActive,
		EntityLinked:  true,
		Limit:         w.cfg.BatchSize,
		SortBy:        "last_verified",
		SortDirection: SortAscNullsFirst,
	})
	if err != nil {
		return fmt.Errorf("listing records for staleness check: %w", err)
	}

	stale := map[string][]string{}
	var verifiedIDs []string

	for _, record := range records {
		if len(record.EntityURNs) == 0 {
			// A store that does not honor EntityLinked still must not have
			// last_verified stamped on a record this watcher cannot check.
			continue
		}

		reason, looked := w.checkEntityStaleness(ctx, record)
		switch {
		case reason != "":
			stale[reason] = append(stale[reason], record.ID)
			slog.InfoContext(ctx, "memory flagged as stale",
				"id", record.ID, "reason", logsan.SanitizeForLog(reason),
				"entity_urns", record.EntityURNs)
		case looked:
			verifiedIDs = append(verifiedIDs, record.ID)
		}
	}

	for reason, ids := range stale {
		if err := w.store.MarkStale(ctx, ids, reason); err != nil {
			return fmt.Errorf("marking stale: %w", err)
		}
	}

	if len(verifiedIDs) > 0 {
		if err := w.store.MarkVerified(ctx, verifiedIDs); err != nil {
			return fmt.Errorf("marking verified: %w", err)
		}
	}

	return nil
}

// checkEntityStaleness looks at the tables a memory is about. reason says, for
// the person whose memory it is, which of them are marked as outdated (#3341),
// and is empty when none is. A table that the person was asked about already,
// and said that the memory is still right, is no reason again. looked is false
// when a table could not be read: that says nothing about the memory, which is
// then neither marked nor noted as checked.
func (w *StalenessWatcher) checkEntityStaleness(ctx context.Context, record Record) (reason string, looked bool) {
	var reasons []string
	looked = true
	confirmed := stillRight(record)
	for _, urn := range record.EntityURNs {
		table, err := ParseURNToTable(urn)
		if err != nil || slices.Contains(confirmed, urn) {
			continue
		}
		tc, err := w.semanticProvider.GetTableContext(ctx, table)
		if err != nil {
			// A catalog that holds no entity for the URN is not evidence the
			// record went stale: most deployments catalog only some of the
			// tables their memories cite, and a URN that was never ingested
			// looks exactly like one that was removed. Marking on it would flag
			// every such memory at once, so it is left verified (#1610).
			if !errors.Is(err, semantic.ErrNotFound) {
				slog.WarnContext(ctx, "staleness: a cited table could not be read", "urn", urn, "error", logsan.SanitizeForLog(err.Error()))
				looked = false
			}
			continue
		}
		if tc.Deprecation != nil {
			reasons = append(reasons, fmt.Sprintf("The table %s is marked as Outdated.", table.Table))
		}
	}
	return strings.Join(reasons, " "), looked
}

// stillRight are the tables the person was asked about already.
func stillRight(record Record) []string {
	items, _ := record.Metadata[MetaKeyStillRight].([]any)
	out := make([]string, 0, len(items))
	for _, it := range items {
		if s, ok := it.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// ParseURNToTable extracts the TableIdentifier a platform catalog reference to
// a Trino table names (#1919). Any other string names no table.
func ParseURNToTable(urn string) (semantic.TableIdentifier, error) {
	ref, err := catalog.ParseRef(urn)
	if err != nil || ref.Kind != catalog.KindDataset {
		return semantic.TableIdentifier{}, fmt.Errorf("not a dataset reference: %q", urn)
	}
	if len(ref.Path) != urnTablePathParts {
		return semantic.TableIdentifier{}, fmt.Errorf("reference %s does not name a table", urn)
	}
	return semantic.TableIdentifier{Catalog: ref.Path[0], Schema: ref.Path[1], Table: ref.Path[2]}, nil
}
