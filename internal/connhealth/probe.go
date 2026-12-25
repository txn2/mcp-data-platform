package connhealth

import (
	"context"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/connprobe"
	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// Testing asks prober about the connection and says whether a failure was a
// refused key, which the probe records as it sees the answer.
func Testing(ctx context.Context, prober connprobe.Prober, id ID, by string) Test {
	began := time.Now()
	found := prober.ProbeConnection(ctx, id.Name)
	seen, ok := connstate.Observed(id.Kind, id.Name)
	return Test{
		At: time.Now().UTC(), OK: found.OK, Detail: found.Detail, Error: found.Error, By: by,
		Refused: !found.OK && ok && !seen.At.Before(began) && seen.State == connstate.AuthFailed,
	}
}

// KeepTest is SaveTest for a caller whose answer does not depend on it.
func (s Store) KeepTest(ctx context.Context, kind, name string, t Test) {
	ctx, cancel := context.WithTimeout(ctx, keepTimeout)
	defer cancel()
	if err := s.SaveTest(ctx, ID{Kind: kind, Name: name}, t); err != nil {
		slog.WarnContext(ctx, "a connection's test was not kept", "kind", kind,
			"name", logsan.SanitizeForLog(name), "error", logsan.SanitizeForLog(err.Error()))
	}
}
