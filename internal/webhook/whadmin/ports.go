package whadmin

import (
	"context"
	"time"

	"github.com/txn2/mcp-data-platform/internal/platform/tableregister"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whoutbox"
	"github.com/txn2/mcp-data-platform/internal/webhook/whpgstate"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
)

// The ports the service acts through.

// Sources is the source record store. whsource.Store satisfies it.
type Sources interface {
	List(ctx context.Context) ([]whsource.Source, error)
	Get(ctx context.Context, name string) (whsource.Source, error)
	Create(ctx context.Context, src whsource.Source) error
	// Update writes src and returns the updated_at it stamped.
	Update(ctx context.Context, src whsource.Source) (time.Time, error)
	Delete(ctx context.Context, name string) error
	SetEnabled(ctx context.Context, name string, on bool) (time.Time, error)
	// Reminded records a reminder unless one went out within gap.
	Reminded(ctx context.Context, name string, now time.Time, gap time.Duration) (bool, error)
	NotReminded(ctx context.Context, name string) error
	LastReminded(ctx context.Context, name string) (time.Time, error)
}

// Tables is the query-engine side. whtable.Tables satisfies it.
type Tables interface {
	TargetFor(connection string) (whtable.Target, error)
	S3Location(prefix string) string
	Create(ctx context.Context, tg whtable.Target, src whsource.Source) error
	Probe(ctx context.Context, tg whtable.Target, src whsource.Source) error
	Drop(ctx context.Context, tg whtable.Target, src whsource.Source) error
	SyncRaw(ctx context.Context, tg whtable.Target, src whsource.Source) error
	PartitionReadTime(ctx context.Context, tg whtable.Target, src whsource.Source) (time.Duration, error)
}

// Registrations records the source's table. tableregister's store satisfies
// it.
type Registrations interface {
	Insert(ctx context.Context, r tableregister.Registration) error
	ByName(ctx context.Context, connection, catalog, schema, table string) (*tableregister.Registration, error)
	BySource(ctx context.Context, kind, sourceID string) ([]tableregister.Registration, error)
	Delete(ctx context.Context, id string) error
}

// Windows reads a source's status, the overview of every source, and the
// resources a source's windows were written as.
type Windows interface {
	// RestartReleases makes retention unregister again every window whose
	// files it has still to delete.
	RestartReleases(ctx context.Context, source string) error
	Status(ctx context.Context, source string, now time.Time) (whstore.Status, error)
	Overview(ctx context.Context, source string, now time.Time, span whstore.Span) (whstore.Overview, error)
	// Health reads each source's window aggregates alone, what its health
	// is read from (#3098).
	Health(ctx context.Context, source string, now time.Time) (map[string]whstore.Summary, error)
	ResourceIDs(ctx context.Context, source string) ([]string, error)
	// SpoolStates reads every receiver's spool state (#2121).
	SpoolStates(ctx context.Context) ([]whstore.SpoolState, error)
}

// Database is the postgres input's admin side (#2408): the check a source's
// database passes when it is saved, and its listener's state.
type Database interface {
	Check(ctx context.Context, src whsource.Source) error
	Listener(ctx context.Context, source string) (whpgstate.State, error)
	// Tables lists a database's tables and which are an outbox (#3493).
	Tables(ctx context.Context, connection string) (tables []whoutbox.Table, more bool, err error)
	// Waiting counts the rows in the outbox src reads.
	Waiting(ctx context.Context, src whsource.Source) (OutboxWaiting, error)
}

// OutboxWaiting is what an outbox holds that is not an event yet.
type OutboxWaiting = whoutbox.Waiting

// Mailbox is the imap input's admin side (#2247): the check a source's
// mailbox passes when it is saved, and its folders' polls.
type Mailbox interface {
	Check(ctx context.Context, src whsource.Source) error
	Marks(ctx context.Context, source string) ([]whimap.Mark, error)
	Repair(ctx context.Context, source string) (*whimap.RepairRecord, error)
	// StartReread records a re-read of a folder for a poller to take up,
	// and LatestReread is the source's latest one (#3096).
	StartReread(ctx context.Context, r whimap.Reread) (whimap.Reread, error)
	LatestReread(ctx context.Context, source string) (*whimap.Reread, error)
	StopReread(ctx context.Context, source string) (whimap.Reread, error)
	// Look signs in and lists what is there, and CountSince counts a
	// folder's messages from a day on (#3492, #3495).
	Look(ctx context.Context, src whsource.Source) (whimap.Look, error)
	CountSince(ctx context.Context, src whsource.Source, folder string, day time.Time) (int, error)
}
