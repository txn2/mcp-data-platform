package retention

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprefusal"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epstore"
	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
	"github.com/txn2/mcp-data-platform/internal/platform/assetbucket"
	"github.com/txn2/mcp-data-platform/internal/portal/assetsources"
	"github.com/txn2/mcp-data-platform/internal/portal/portalpurge"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
)

// Config is what Assemble builds the sweeps from. Each *Days is already
// resolved by Days: 0 turns its sweep off.
type Config struct {
	DB *sql.DB
	// Objects deletes the portal's stored objects; nil deletes rows only.
	Objects portalpurge.ObjectDeleter
	// Bucket is the portal bucket, where collection mosaics are stored.
	Bucket string
	// Portal is false where the portal is off, which purges nothing of it.
	Portal                                  bool
	DeletedDays, ArchivedDays, ProducerDays int
	Every                                   time.Duration
}

// Assemble builds the loop over every sweep cfg turns on. It is nil without
// a database.
func Assemble(cfg Config) *Loop {
	if cfg.DB == nil {
		return nil
	}
	var sweeps []Sweep
	if cfg.Portal {
		// Ahead of the purge, so an asset it names the bucket on is purged
		// from that bucket in the same pass.
		sweeps = append(sweeps, AssetBucket(cfg.DB, cfg.Bucket)...)
		sweeps = append(sweeps, AssetSources(cfg.DB)...)
		sweeps = append(sweeps, PortalDeleted(portalpurge.NewPurger(cfg.DB, cfg.Objects, cfg.Bucket), cfg.DeletedDays)...)
	}
	sweeps = append(sweeps, MemoryArchived(cfg.DB, cfg.ArchivedDays)...)
	sweeps = append(sweeps, OrphanedProducers(cfg.DB, cfg.ProducerDays)...)
	sweeps = append(sweeps, SupersededGraphQL(cfg.DB)...)
	sweeps = append(sweeps, ExpiredCallTasks(cfg.DB)...)
	sweeps = append(sweeps, EndpointFailures(cfg.DB)...)
	sweeps = append(sweeps, EndpointRefusals(cfg.DB)...)
	sweeps = append(sweeps, BotCheckAnswers(cfg.DB)...)
	sweeps = append(sweeps, ScriptTokenUses(cfg.DB)...)
	sweeps = append(sweeps, FeedbackPrompts(cfg.DB)...)
	return New(cfg.DB, cfg.Every, sweeps...)
}

// Advisory lock keys, one per sweep. They sit beside the call catalog's
// (4713210001) and are distinct from it and from each other.
const (
	lockPortalDeleted     int64 = 4713210101
	lockMemoryArchived    int64 = 4713210102
	lockOrphanedProducers int64 = 4713210103
	lockGraphQLSuperseded int64 = 4713210104
	lockAssetBucket       int64 = 4713210105
	lockCallTasks         int64 = 4713210106
	lockEndpointFailures  int64 = 4713210107
	lockBotCheckAnswers   int64 = 4713210108
	lockScriptTokenUses   int64 = 4713210109
	lockEndpointRefusals  int64 = 4713210110
	lockCollectionItems   int64 = 4713210111
	lockAssetSources      int64 = 4713210112
	lockFeedbackPrompts   int64 = 4713210113
)

// FeedbackPrompts is the sweep that deletes the feedback prompt records
// (#2885) older than feedbackprompt.RecordRetention: a session's recent calls
// and the prompts it was given.
func FeedbackPrompts(db *sql.DB) []Sweep {
	store := feedbackprompt.NewPostgres(db)
	return []Sweep{{Name: "feedback_prompts", LockKey: lockFeedbackPrompts, Run: func(ctx context.Context) (int64, error) {
		return store.Sweep(ctx, time.Now().Add(-feedbackprompt.RecordRetention)) //nolint:wrapcheck // the store names the delete
	}}}
}

// AssetSources is the pass that derives the sources of every asset whose
// sources were derived from fewer captures than it holds (#2505): the assets
// saved before views existed, and any write whose note failed. It removes
// nothing; it reports how many assets it read.
func AssetSources(db *sql.DB) []Sweep {
	return []Sweep{{Name: "asset_sources", LockKey: lockAssetSources, Run: func(ctx context.Context) (int64, error) {
		return assetsources.Backfill(ctx, db) //nolint:wrapcheck // the loop logs the sweep's error with its name
	}}}
}

// CollectionItems is the sweep that removes from each collection the items
// its owner cannot open (#2752), run by remove. Nothing without one.
func CollectionItems(remove func(ctx context.Context) (int64, error)) []Sweep {
	if remove == nil {
		return nil
	}
	return []Sweep{{Name: "collection_items", LockKey: lockCollectionItems, Run: remove}}
}

// PortalDeleted is the sweep that purges portal items deleted more than days
// ago, with their objects. Nothing when days is 0.
func PortalDeleted(p *portalpurge.Purger, days int) []Sweep {
	if p == nil || days <= 0 {
		return nil
	}
	return []Sweep{{Name: "portal_deleted", LockKey: lockPortalDeleted, Run: func(ctx context.Context) (int64, error) {
		res, err := p.Purge(ctx, cutoff(days))
		return int64(res.Total()), err
	}}}
}

// archivedMemoryQuery deletes memory records archived before $1. Recall
// never reads an archived record; it is kept only so a deletion can be
// examined for the retention window.
const archivedMemoryQuery = `DELETE FROM memory_records WHERE status = 'archived' AND updated_at < $1`

// MemoryArchived is the sweep that deletes memory records archived more than
// days ago. Nothing when days is 0.
func MemoryArchived(db *sql.DB, days int) []Sweep {
	if days <= 0 {
		return nil
	}
	return []Sweep{{Name: "memory_archived", LockKey: lockMemoryArchived, Run: exec(db, archivedMemoryQuery, days)}}
}

// AssetBucket is the pass that names the portal bucket on asset rows an early
// release wrote with none (#1931); see assetbucket. It removes nothing, so it
// reports nothing to the loop and logs what it wrote itself. Nothing without a
// portal bucket.
func AssetBucket(db *sql.DB, bucket string) []Sweep {
	if bucket == "" {
		return nil
	}
	return []Sweep{{Name: "asset_bucket", LockKey: lockAssetBucket, Run: func(ctx context.Context) (int64, error) {
		assetbucket.RunLogged(ctx, db, bucket)
		return 0, nil
	}}}
}

// orphanedProducersQuery deletes producer rows whose asset or resource no
// longer exists and that were last written before $1. content_producers holds
// no foreign key, because a target is one of two tables; a resource delete
// removes the resource row only, so its producers outlive it. The age keeps a
// row written a moment before its target's row is from being taken for an
// orphan.
const orphanedProducersQuery = `
	DELETE FROM content_producers cp
	 WHERE cp.last_write_at < $1
	   AND ((cp.target_kind = 'asset' AND NOT EXISTS (SELECT 1 FROM portal_assets a WHERE a.id = cp.target_id))
	     OR (cp.target_kind = 'resource' AND NOT EXISTS (SELECT 1 FROM resources r WHERE r.id = cp.target_id)))`

// OrphanedProducers is the sweep that deletes producer rows whose file is
// gone. Nothing when days is 0.
func OrphanedProducers(db *sql.DB, days int) []Sweep {
	if days <= 0 {
		return nil
	}
	return []Sweep{{Name: "orphaned_producers", LockKey: lockOrphanedProducers, Run: exec(db, orphanedProducersQuery, days)}}
}

// supersededGraphQLQuery deletes the operation embeddings of every schema a
// connection no longer holds. graphql_connection_schemas keeps one row per
// connection, its current schema, and nothing reads another hash's vectors;
// the embeddings were keyed by hash, so each schema change left the previous
// schema's behind. A connection with no stored schema row is not touched.
const supersededGraphQLQuery = `
	DELETE FROM graphql_operation_embeddings e
	 USING graphql_connection_schemas s
	 WHERE s.connection = e.connection AND s.schema_hash <> e.schema_hash`

// SupersededGraphQL is the sweep that deletes embeddings of superseded
// GraphQL schemas. It takes no age: a superseded schema's vectors are never
// read again.
func SupersededGraphQL(db *sql.DB) []Sweep {
	return []Sweep{{Name: "graphql_superseded_embeddings", LockKey: lockGraphQLSuperseded, Run: func(ctx context.Context) (int64, error) {
		return execQuery(ctx, db, supersededGraphQLQuery)
	}}}
}

// expiredCallTasksQuery deletes the tool calls executed as MCP tasks (#2009)
// past the expiry each was created with (tasks.retention_days). The expiry is
// days after a call that runs for minutes at most, so a row still marked
// working by then belongs to a replica that stopped long ago.
const expiredCallTasksQuery = `DELETE FROM call_tasks WHERE expires_at < now()`

// ExpiredCallTasks is the sweep that deletes call tasks past their expiry. It
// takes no age of its own: each row carries the one it was created with.
func ExpiredCallTasks(db *sql.DB) []Sweep {
	return []Sweep{{Name: "call_tasks", LockKey: lockCallTasks, Run: func(ctx context.Context) (int64, error) {
		return execQuery(ctx, db, expiredCallTasksQuery)
	}}}
}

// EndpointFailures is the sweep that deletes the failed endpoint requests
// kept for their script's owner (#2172) once they are older than
// epbinding.FailureRetention.
func EndpointFailures(db *sql.DB) []Sweep {
	store := epstore.New(db)
	return []Sweep{{Name: "endpoint_failures", LockKey: lockEndpointFailures, Run: func(ctx context.Context) (int64, error) {
		return store.SweepFailures(ctx, time.Now().UTC().Add(-epbinding.FailureRetention)) //nolint:wrapcheck // the store names the delete
	}}}
}

// EndpointRefusals is the sweep that deletes the counts of requests an
// endpoint refused (#2208) once their hour is older than
// eprefusal.Retention.
func EndpointRefusals(db *sql.DB) []Sweep {
	store := eprefusal.NewStore(db)
	return []Sweep{{Name: "endpoint_refusals", LockKey: lockEndpointRefusals, Run: func(ctx context.Context) (int64, error) {
		return store.Sweep(ctx, time.Now().UTC().Add(-eprefusal.Retention)) //nolint:wrapcheck // the store names the delete
	}}}
}

// BotCheckAnswers is the sweep that deletes answered bot check challenges
// (#2173) whose challenge can no longer be answered, so a replay of one is
// refused by its expiry instead.
func BotCheckAnswers(db *sql.DB) []Sweep {
	store := botcheck.NewAnswerStore(db)
	return []Sweep{{Name: "bot_check_answers", LockKey: lockBotCheckAnswers, Run: func(ctx context.Context) (int64, error) {
		return store.Sweep(ctx, time.Now()) //nolint:wrapcheck // the store names the delete
	}}}
}

// ScriptTokenUses is the sweep that deletes the uses of single-use script
// tokens (#2175) that have expired, so a second use is refused by the
// token's expiry instead.
func ScriptTokenUses(db *sql.DB) []Sweep {
	store := scripttoken.NewUses(db)
	return []Sweep{{Name: "script_token_uses", LockKey: lockScriptTokenUses, Run: func(ctx context.Context) (int64, error) {
		return store.Sweep(ctx, time.Now()) //nolint:wrapcheck // the store names the delete
	}}}
}

// exec runs a delete taking the retention cutoff as its only argument.
func exec(db *sql.DB, query string, days int) func(context.Context) (int64, error) {
	return func(ctx context.Context) (int64, error) {
		return execQuery(ctx, db, query, cutoff(days))
	}
}

func execQuery(ctx context.Context, db *sql.DB, query string, args ...any) (int64, error) {
	res, err := db.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("retention delete: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// cutoff is the instant days before now.
func cutoff(days int) time.Time {
	return time.Now().UTC().AddDate(0, 0, -days)
}
