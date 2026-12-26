package appdbwatch

import (
	"context"
	"database/sql"
	"time"

	"github.com/txn2/mcp-data-platform/internal/appdbhealth"
	"github.com/txn2/mcp-data-platform/internal/connhealth"
	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
)

// statusOf is the one rule for how a database stands (#3584): the worst level
// its numbers reach. The health report is judged by it, and so is the sample
// that the connection's own state is read from.
func statusOf(sum appdbhealth.Summary, drift int, s Settings) string {
	status := appdbhealth.StatusHealthy
	for _, lvl := range []levelalert.Level{
		s.TransactionIDAge.Of(float64(sum.TransactionIDAge)),
		s.IdleInTransactionSeconds.Of(sum.LongestIdleSeconds),
		s.ConnectionsPercent.Of(sum.ConnectionShare() * percent),
		s.InvalidIndexes.Of(float64(sum.InvalidIndexes)),
		s.DeadTuplePercent.Of(sum.MaxDeadRatio * percent),
		s.DriftObjects.Of(float64(drift)),
	} {
		switch lvl {
		case levelalert.Critical:
			return appdbhealth.StatusCritical
		case levelalert.Warning:
			status = appdbhealth.StatusWarning
		}
	}
	return status
}

// Standings is how each application database stands, by its connection's name:
// its newest sample judged against the settings of now. A database without a
// recent sample, or whose last one was not answered, is not in it: whether it
// answers is told by the calls to it.
func Standings(ctx context.Context, db *sql.DB) (map[string]connhealth.Database, error) {
	view, err := Read(ctx, NewSettingsStore(db))
	if err != nil {
		return nil, err
	}
	points, err := Newest(ctx, db, time.Now().UTC().Add(-staleIntervals*view.Interval()))
	if err != nil {
		return nil, err
	}
	out := make(map[string]connhealth.Database, len(points))
	for _, p := range points {
		if p.Sample.Reachable {
			out[p.Connection] = connhealth.Database{Status: statusOf(p.Sample.Summary, p.Sample.DriftObjects, view.Settings), CheckedAt: p.SampledAt}
		}
	}
	return out, nil
}
