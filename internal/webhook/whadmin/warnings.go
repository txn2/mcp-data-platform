package whadmin

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// slowPartitionRead is how long a read of a source's partitions may take
// before the save that made it is answered with a warning (#2134). A cached
// metastore answers in a second or two; an uncached file metastore over a
// slow store took close to a minute.
const slowPartitionRead = 5 * time.Second

// partitionReadBound is the longest a save waits on that read: past it the
// read is reported slow without waiting for it to finish, so a save on the
// metastore the warning is about is not held for a minute.
const partitionReadBound = 3 * slowPartitionRead

// Warnings returns what a save of src should tell the administrator who made
// it without refusing it: a slow read of its partitions, which an uncached
// file metastore causes. A check that cannot be made says so rather than
// staying silent.
func (s *Service) Warnings(ctx context.Context, src whsource.Source) []string {
	src = src.WithDefaults()
	out := make([]string, 0, 1)
	if src.WaitsForPassword() && src.Auth.SecretSetter != "" {
		out = append(out, "the source is off until "+src.Auth.SecretSetter+" enters the password of "+src.Auth.Username)
	}
	if w := waitingCheck(src); w != "" {
		out = append(out, w)
	}
	if w := s.partitionWarning(ctx, src); w != "" {
		out = append(out, w)
	}
	return out
}

// waitingCheck says a disabled postgres source's database was not read
// (#3152): it is read when the source is enabled.
func waitingCheck(src whsource.Source) string {
	if !src.IsPostgres() || src.Enabled || src.Config.Postgres == nil {
		return ""
	}
	return fmt.Sprintf("the source is disabled, so its %s was not read; it is checked when the source is enabled, "+
		"which is refused while it cannot be read", readWhat(src.Config.Postgres))
}

// readWhat names what a postgres source reads: its outbox table or its
// channels, on its connection, so a refusal names the schema and table a
// release has not created yet (#3152).
func readWhat(p *whsource.Postgres) string {
	what := "channels " + strings.Join(p.Channels, ", ")
	if p.Mode == whsource.PostgresOutbox {
		what = "outbox " + p.Table
	}
	return what + " on connection " + p.Connection
}

// partitionWarning times a read of the source's partitions.
func (s *Service) partitionWarning(ctx context.Context, src whsource.Source) string {
	tg, err := s.deps.Tables.TargetFor(src.Connection)
	if err != nil {
		return "the partitions of " + src.RawTableName() + " could not be read: " + err.Error()
	}
	readCtx, cancel := context.WithTimeout(ctx, partitionReadBound)
	defer cancel()
	took, err := s.deps.Tables.PartitionReadTime(readCtx, tg, src)
	switch {
	case err != nil && readCtx.Err() != nil:
		took = partitionReadBound
	case err != nil:
		return err.Error()
	case took < slowPartitionRead:
		return ""
	}
	return fmt.Sprintf("reading the partitions of %s took %.0f s or more; on a file metastore set hive.metastore-cache-ttl "+
		"(for example 10m) and hive.metastore-refresh-interval (1m) on the %s catalog and restart the coordinator "+
		"and every worker, or the compactor's partition calls and table registrations time out when the store is slow",
		src.RawTableName(), took.Seconds(), tg.Catalog)
}
