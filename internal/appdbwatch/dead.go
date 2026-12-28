package appdbwatch

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/appdbhealth"
	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
	"github.com/txn2/mcp-data-platform/internal/timewords"
)

// lookBackIntervals is how many samples more than the time dead rows may stay
// are read: the newest one taken before it is up to one interval older.
const lookBackIntervals = 2

// readingsSQL is what the earlier samples found of dead rows, the newest first.
// A sample of a release before #3642 holds nothing of it and is passed over, as
// is one whose tables could not be read: neither says that the rows were gone.
const readingsSQL = `SELECT sampled_at, summary->'dead_tables' FROM appdb_health_samples
	WHERE connection = $1 AND sampled_at > $2 AND sampled_at < $3
	  AND (summary->>'reachable')::boolean AND jsonb_typeof(summary->'dead_tables') = 'array'
	ORDER BY sampled_at DESC`

// JudgeDead finds the tables of r that autovacuum is behind on (#3642), from
// the samples kept of its connection, which every replica writes to and reads.
// Nothing is read when no table has dead rows worth looking at. When the
// samples cannot be read the tables stay unjudged.
func (s *Service) JudgeDead(ctx context.Context, r *appdbhealth.Report, every time.Duration) error {
	if !r.FindDead() {
		return nil
	}
	at := s.d.Now().UTC()
	earlier, err := s.readings(ctx, r.Connection, at.Add(-r.BehindAfter()-lookBackIntervals*every), at)
	if err != nil {
		return err
	}
	r.JudgeDead(at, earlier)
	return nil
}

func (s *Service) readings(ctx context.Context, connection string, from, to time.Time) ([]appdbhealth.DeadReading, error) {
	rows, err := s.d.DB.QueryContext(ctx, readingsSQL, connection, from, to)
	if err != nil {
		return nil, fmt.Errorf(errReadHistory, err)
	}
	defer func() { _ = rows.Close() }()
	out := []appdbhealth.DeadReading{}
	for rows.Next() {
		var x appdbhealth.DeadReading
		var raw []byte
		if err := rows.Scan(&x.At, &raw); err != nil {
			return nil, fmt.Errorf(errReadHistory, err)
		}
		if err := json.Unmarshal(raw, &x.Tables); err != nil {
			return nil, fmt.Errorf("decoding the dead rows of a health sample: %w", err)
		}
		out = append(out, x)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf(errReadHistory, err)
	}
	return out, nil
}

// Behind is the tables of r that autovacuum is behind on past the warning, as manage_schema describe reports them. A failed read of the
// settings or the samples names none.
func (s *Service) Behind(ctx context.Context, r *appdbhealth.Report) []appdbhealth.DeadTable {
	limits, every := DefaultDeadTuplePercent, Defaults().Interval()
	if view, err := s.Settings(ctx); err == nil {
		every = view.Interval()
		if view.DeadTuplePercent.Warning > 0 {
			limits = view.DeadTuplePercent
		}
	}
	out := []appdbhealth.DeadTable{}
	if err := s.JudgeDead(ctx, r, every); err != nil {
		return out
	}
	for _, t := range r.Dead {
		if t.BehindRatio > 0 && t.BehindRatio*percent >= limits.Warning {
			out = append(out, t)
		}
	}
	return out
}

// behindPercent is the number the dead row thresholds are held to: the share of
// dead rows of the table autovacuum is furthest behind on.
func behindPercent(sum appdbhealth.Summary) float64 {
	t, _ := sum.Behind()
	return t.BehindRatio * percent
}

// deadUnknown reports that a sample cannot say whether autovacuum is behind:
// its tables could not be read, or one is past a threshold and the samples do
// not go back far enough. An alert that stands is then left as it is.
func deadUnknown(sum appdbhealth.Summary, t levelalert.Thresholds) bool {
	if sum.DeadTables == nil {
		return true
	}
	for _, d := range sum.DeadTables {
		if d.Unjudged && t.Of(d.Ratio()*percent) != "" {
			return true
		}
	}
	return false
}

// deadBody is what was seen of a table autovacuum is behind on.
func deadBody(t appdbhealth.DeadTable, sum appdbhealth.Summary, n Notice) string {
	ran := "Autovacuum has never finished it."
	if at, err := time.Parse(time.RFC3339Nano, t.LastAutovacuum); err == nil {
		ran = "Autovacuum last ran on it on " + timewords.Day(at, n.Now, n.Zone) + " at " + timewords.ClockAt(at, n.Zone) + "."
	}
	return fmt.Sprintf("It has %s dead and %s live rows and takes %s with its indexes. %s The dead rows were not removed for at least %s. "+
		"Vacuum the table, and look for what keeps autovacuum from it: a long transaction, or autovacuum turned off for the table.",
		grouped(t.Dead), grouped(t.Live), Bytes(t.SizeBytes), ran, Duration(sum.BehindAfterSeconds))
}
