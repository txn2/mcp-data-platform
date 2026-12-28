//go:build integration

package appdbwatch

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
	"github.com/txn2/mcp-data-platform/internal/platform/migrationstore"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

const deadKey = "appdb:shop:" + ConditionDeadTuples

// deadRig is a target database the loop watches, on a clock the test moves.
// autovacuum is off for its tables, and vacuum() is what autovacuum does, so
// that the order of a replace, a vacuum and a sample is the test's.
type deadRig struct {
	t        *testing.T
	svc      *Service
	conn     *sql.Conn
	db       testdb.AppDB
	alerts   *sent
	clock    time.Time
	interval time.Duration
}

func newDeadRig(t *testing.T) *deadRig {
	t.Helper()
	ctx := context.Background()
	db := testdb.AppDBTarget(t)
	multi, err := postgres.ParseMultiConfig("shop", map[string]map[string]any{"shop": db.Target})
	require.NoError(t, err)
	tk := postgres.NewMulti(multi)
	tk.SetConnectGuard(postgres.OwnDatabaseGuard(db.Platform))
	t.Cleanup(func() { _ = tk.Close() })
	settings := NewSettingsStore(db.Platform)
	s := Defaults()
	s.Recipients = notification.Routing{Channels: []string{"ops"}}
	require.NoError(t, settings.Set(ctx, s, "t"))
	// A clock finer than what PostgreSQL keeps, which rounds this one up: a
	// sample then stands a moment after the time it was taken at.
	clock := time.Now().UTC().Truncate(time.Microsecond).Add(700 * time.Nanosecond)
	rig := &deadRig{t: t, db: db, alerts: &sent{}, clock: clock, interval: s.Interval()}
	rig.svc = New(Deps{
		DB: db.Platform, Settings: settings, Migrations: migrationstore.New(db.Platform),
		Engine: levelalert.New(levelalert.NewPostgresStore(db.Platform), rig.alerts),
		Kit:    func() Kit { return tk },
		Now:    func() time.Time { return rig.clock },
	})
	rig.conn, err = db.TargetDB(t).Conn(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { _ = rig.conn.Close() })
	return rig
}

// do runs statements on one session and has the counts of each in the
// statistics before the next: a session asked to hand them over does so when
// the statement after that ends, and a count that came after a vacuum would be
// added to what the vacuum wrote.
func (r *deadRig) do(statements ...string) {
	r.t.Helper()
	for _, s := range statements {
		for _, q := range []string{s, `SELECT pg_stat_force_next_flush()`, `SELECT 1`} {
			_, err := r.conn.ExecContext(context.Background(), q)
			require.NoError(r.t, err, q)
		}
	}
}

// fill makes a table of rows rows of about 500 bytes.
func (r *deadRig) fill(rows string) {
	r.t.Helper()
	r.do(`CREATE TABLE prices (id bigint, note text) WITH (autovacuum_enabled = false)`,
		`INSERT INTO prices SELECT g, repeat('x', 460) FROM generate_series(1, `+rows+`) g`, `VACUUM ANALYZE prices`)
}

func (r *deadRig) replace() {
	r.t.Helper()
	r.do(`WITH gone AS (DELETE FROM prices RETURNING id, note) INSERT INTO prices SELECT * FROM gone`)
}

func (r *deadRig) vacuum() { r.t.Helper(); r.do(`VACUUM prices`) }

// level is what the dead row alert stands at after one more sample, "" for no
// alert.
func (r *deadRig) level() string {
	r.t.Helper()
	ctx := context.Background()
	r.clock = r.clock.Add(r.interval)
	require.NoError(r.t, r.svc.Pass(ctx))
	recs, err := levelalert.NewPostgresStore(r.db.Platform).List(ctx, AlertFamily)
	require.NoError(r.t, err)
	for _, rec := range recs {
		if rec.Key == deadKey {
			return string(rec.Level)
		}
	}
	return ""
}

func (r *deadRig) newest() Sample {
	r.t.Helper()
	points, err := r.svc.History(context.Background(), "shop", 1)
	require.NoError(r.t, err)
	require.NotEmpty(r.t, points)
	at := points[0]
	for _, p := range points {
		if p.SampledAt.After(at.SampledAt) {
			at = p
		}
	}
	return at.Sample
}

// TestDeadRows_RealDB is #3642 against PostgreSQL.
func TestDeadRows_RealDB(t *testing.T) {
	testdb.OnAppDBTargets(t, func(t *testing.T) {
		t.Run("a table replaced and then vacuumed raises nothing, whenever the sample falls", func(t *testing.T) {
			r := newDeadRig(t)
			r.fill("60000")
			for i := range 4 {
				r.replace()
				assert.Empty(t, r.level(), "round %d, between the replace and the vacuum", i)
				assert.Greater(t, r.newest().MaxDeadRatio, 0.45, "the sample did fall on the dead rows")
				r.vacuum()
			}
			assert.Empty(t, r.level(), "after the vacuum")
			r.replace()
			assert.Empty(t, r.level(), "a replace after a clean sample")
			assert.Empty(t, r.alerts.all())
		})
		t.Run("a table that is never vacuumed raises warning, then critical, and resolves", func(t *testing.T) {
			r := newDeadRig(t)
			r.fill("60000")
			r.do(`UPDATE prices SET note = repeat('y', 460) WHERE id <= 28000`)
			assert.Empty(t, r.level(), "one sample cannot tell")
			assert.Equal(t, "warning", r.level())
			for _, said := range []string{"28,000 dead and 60,000 live rows and takes", "Autovacuum has never finished it.", "at least 5 minutes"} {
				assert.Contains(t, r.alerts.all(), said)
			}
			r.replace()
			assert.Equal(t, "warning", r.level(), "the new dead rows are a moment old")
			assert.Equal(t, "critical", r.level())
			r.vacuum()
			assert.Empty(t, r.level())
			assert.Contains(t, r.alerts.all(), "Resolved: Application database shop")
		})
		t.Run("a vacuum an open transaction holds back raises critical", func(t *testing.T) {
			r := newDeadRig(t)
			r.fill("60000")
			tx, err := r.db.TargetDB(t).BeginTx(context.Background(), &sql.TxOptions{Isolation: sql.LevelRepeatableRead})
			require.NoError(t, err)
			t.Cleanup(func() { _ = tx.Rollback() })
			_, err = tx.Exec(`SELECT count(*) FROM prices`)
			require.NoError(t, err)
			r.replace()
			r.replace()
			r.vacuum()
			assert.Empty(t, r.level())
			r.vacuum()
			assert.Equal(t, "critical", r.level(), "the vacuum ran and removed nothing")
			require.NoError(t, tx.Rollback())
			r.vacuum()
			assert.Empty(t, r.level())
		})
		t.Run("a table of a few megabytes raises nothing, though it is never vacuumed", func(t *testing.T) {
			r := newDeadRig(t)
			r.fill("4000")
			r.replace()
			r.replace()
			for range 3 {
				assert.Empty(t, r.level())
			}
			assert.Greater(t, r.newest().MaxDeadRatio, 0.6)
		})
		t.Run("an alert that stands is kept over samples of the release before", func(t *testing.T) {
			r := newDeadRig(t)
			r.fill("60000")
			r.replace()
			r.replace()
			r.level()
			require.Equal(t, "critical", r.level())
			before := r.alerts.all()
			_, err := r.db.Platform.Exec(`UPDATE appdb_health_samples SET summary = summary - 'dead_tables' - 'behind_after_seconds'`)
			require.NoError(t, err)
			assert.Equal(t, "critical", r.level(), "nothing to compare with yet")
			assert.Equal(t, before, r.alerts.all(), "neither resolved nor sent again")
			assert.Equal(t, "critical", r.level())
			r.vacuum()
			assert.Empty(t, r.level())
		})
	})
}
