//go:build integration

package appdbapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/appdbops/maintruns"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/appdbdrift"
	"github.com/txn2/mcp-data-platform/internal/appdbhealth"
	"github.com/txn2/mcp-data-platform/internal/appdbwatch"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// liveKit answers statements from a real database, READ ONLY as the toolkit
// does, so that the statements of these pages are tried on any server the
// tests have. The toolkit itself is tried in the packages that read health.
type liveKit struct {
	*kit
	pool *pgxpool.Pool
}

func (k liveKit) Query(ctx context.Context, s postgres.Statement) (*postgres.Result, error) {
	tx, err := k.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	params, _ := s.Params.([]any)
	for i, p := range params {
		if list, ok := p.([]any); ok {
			params[i] = typed(list)
		}
	}
	rows, err := tx.Query(ctx, s.SQL, params...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := &postgres.Result{}
	for _, f := range rows.FieldDescriptions() {
		out.Columns = append(out.Columns, postgres.Column{Name: f.Name})
	}
	for rows.Next() {
		values, err := rows.Values()
		if err != nil {
			return nil, err
		}
		for i, v := range values {
			switch v := v.(type) {
			case time.Time:
				values[i] = v.Format(time.RFC3339Nano)
			case pgtype.Numeric:
				f, _ := v.Float64Value()
				values[i] = f.Float64
			}
		}
		out.Rows = append(out.Rows, values)
	}
	return out, rows.Err()
}

// typed is a list as pgx sends one.
func typed(list []any) any {
	texts, numbers := []string{}, []int64{}
	for _, v := range list {
		switch v := v.(type) {
		case string:
			texts = append(texts, v)
		case int64:
			numbers = append(numbers, v)
		}
	}
	if len(numbers) > 0 {
		return numbers
	}
	return texts
}

func (liveKit) ConnectionRoles(string) []string { return []string{"test"} }

// TestPages_RealDB runs every statement of the database pages: names, tables,
// schemas, who holds a lock, what maintenance runs and ran, and the days.
func TestPages_RealDB(t *testing.T) {
	ctx := context.Background()
	db, dsn := testdb.NewWithDSN(t)
	pool, err := pgxpool.New(ctx, dsn)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	k := liveKit{kit: &kit{}, pool: pool}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := pool.Exec(ctx, sql, args...)
		require.NoError(t, err)
	}
	exec(`CREATE SCHEMA shop; CREATE SCHEMA mcp_schema; CREATE TABLE mcp_schema.migrations (v int);
		CREATE TABLE shop."Zebra" (id bigint PRIMARY KEY, "Stripe count" int, gone int); ALTER TABLE shop."Zebra" DROP COLUMN gone;
		CREATE TABLE zebra_near (id int, stripes numeric(5,2)); CREATE VIEW zebra_view AS SELECT id FROM zebra_near;
		INSERT INTO shop."Zebra" SELECT g, g FROM generate_series(1, 50) g; ANALYZE shop."Zebra"`)
	watch := appdbwatch.New(appdbwatch.Deps{DB: db, Settings: &settings{}, Kit: func() appdbwatch.Kit { return nil }})
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, Config{
		Kit: func() Kit { return k }, DB: db, Store: &store{}, Watch: watch, Actor: func(*http.Request) string { return "admin@example.com" },
	})
	r := &rig{mux: mux}
	get := func(path string, into any) {
		t.Helper()
		rec, _ := r.do(http.MethodGet, shopBase+path, "")
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), into))
	}

	t.Run("names", func(t *testing.T) {
		var got namesResponse
		get("/names?q=zebra", &got)
		texts := []string{}
		for _, n := range got.Items {
			texts = append(texts, n.Text+" "+n.Type)
		}
		assert.Equal(t, []string{
			"zebra_near table", "zebra_view view", `shop."Zebra" table`,
			"id integer", "stripes numeric(5,2)", "id integer", "id bigint", `"Stripe count" integer`,
		}, texts, "what the connection finds by itself comes first; a removed column is not there")
		assert.False(t, got.More)
		get("/names", &got)
		assert.Len(t, got.Items, 200)
		assert.True(t, got.More)
		get("/names?q=100%25", &got)
		assert.Empty(t, got.Items, "a percent sign is only a percent sign")
	})

	t.Run("tables", func(t *testing.T) {
		var got tablesResponse
		get("/tables/list?q=zebra&sort=-rows", &got)
		require.Equal(t, 2, got.Total)
		assert.Equal(t, "Zebra", got.Items[0].Name)
		assert.Equal(t, int64(50), got.Items[0].RowEstimate)
		assert.NotEmpty(t, got.Items[0].LastAnalyze)
		assert.Greater(t, got.All, 200, "more than the health report lists")
	})

	t.Run("schemas", func(t *testing.T) {
		exec(`INSERT INTO applications (id, name, owner_email, created_by, connection, schema_name) VALUES ('app_1', 'store-app', 'dana@example.com', 'dana@example.com', 'shop', 'shop')`)
		exec(`INSERT INTO application_environments (application_id, name, position, schema_name) VALUES ('app_1', 'dev', 0, 'shop_dev'), ('app_1', 'test', 1, ''), ('app_1', 'prod', 2, '')`)
		for v, schema := range map[int]string{1: "shop", 2: "shop", 3: "old"} {
			exec(`INSERT INTO appdb_migrations (connection, schema_name, version, name, up_sql, down_sql, transactional, checksum, author) VALUES ('shop', $1, $2, 'm', '', '', true, 'x', 'dana@example.com')`, schema, v)
		}
		var got schemasResponse
		get("/schemas", &got)
		names := map[string]string{}
		for _, s := range got.Items {
			raw, _ := json.Marshal(s)
			names[s.Name] = string(raw)
		}
		assert.JSONEq(t, `{"name":"shop","exists":true,"tables":1,"migrations":2,"application":{"id":"app_1","name":"store-app","environments":["test","prod"]}}`, names["shop"])
		assert.JSONEq(t, `{"name":"shop_dev","exists":false,"tables":0,"migrations":2,"application":{"id":"app_1","name":"store-app","environments":["dev"]}}`, names["shop_dev"])
		assert.JSONEq(t, `{"name":"old","exists":false,"tables":0,"migrations":1,"application":null}`, names["old"])
		assert.NotContains(t, names, "mcp_schema")
		assert.Contains(t, names, "public")
	})

	t.Run("a held lock", func(t *testing.T) {
		holder, err := pool.Begin(ctx)
		require.NoError(t, err)
		defer func() { _ = holder.Rollback(ctx) }()
		_, err = holder.Exec(ctx, `LOCK TABLE zebra_near IN ACCESS EXCLUSIVE MODE`)
		require.NoError(t, err)
		waited, cancel := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			_, _ = pool.Exec(waited, `ANALYZE zebra_near`)
		}()
		defer func() { cancel(); <-done }()

		var report appdbhealth.Report
		require.Eventually(t, func() bool {
			get("/health", &report)
			return len(report.Blocking) == 1
		}, 20*time.Second, 50*time.Millisecond)
		assert.Empty(t, report.Errors)
		b := report.Blocking[0]
		assert.Equal(t, "ANALYZE zebra_near", b.Query)
		require.Len(t, b.Holders, 1)
		assert.Contains(t, b.Holders[0].Query, "LOCK TABLE")
		assert.Equal(t, "idle in transaction", b.Holders[0].State)
		assert.True(t, b.Holders[0].MayStop)
		assert.Positive(t, report.Server.Tables)

		var running maintenanceAnswer
		get("/maintenance", &running)
		require.Len(t, running.Running, 1)
		assert.Equal(t, "ANALYZE zebra_near", running.Running[0].Statement)
		assert.True(t, running.Running[0].MayStop)
	})

	t.Run("what was done", func(t *testing.T) {
		for i, conn := range []string{"shop", "shop", "other"} {
			exec(`INSERT INTO audit_logs (id, timestamp, user_id, user_email, tool_name, connection, parameters, success, duration_ms, error_message) VALUES
				($1::text, now() - $2::int * interval '1 hour', 'u', 'admin@example.com', 'appdb_maintenance', $3, $4, $5, 9120, $6)`,
				"run"+string(rune('a'+i)), i, conn, `{"command":"vacuum","table":"orders","reason":"too_long"}`, i == 1,
				"postgres: statement failed with SQLSTATE 57014 (query_canceled)\x1b[2J\n"+strings.Repeat("x", 900))
		}
		var got maintenanceAnswer
		get("/maintenance", &got)
		require.Len(t, got.Items, 2, "another connection's are not among them")
		assert.Equal(t, "runa", got.Items[0].ID)
		assert.Equal(t, maintruns.ReasonTooLong, got.Items[0].Reason)
		assert.Equal(t, int64(9120), got.Items[0].DurationMS)
		assert.Contains(t, got.Items[0].Said, "SQLSTATE 57014")
		assert.NotContains(t, got.Items[0].Said, "\x1b", "what a terminal would act on is taken out")
		assert.LessOrEqual(t, len(got.Items[0].Said), 503)
		assert.Empty(t, got.Items[1].Said, "nothing is said of one that was done")
	})

	t.Run("days", func(t *testing.T) {
		zone, err := time.LoadLocation("America/New_York")
		require.NoError(t, err)
		now := time.Now().In(zone)
		noon := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 1, 0, zone)
		sample := func(at time.Time, s appdbwatch.Sample) {
			raw, err := json.Marshal(s)
			require.NoError(t, err)
			exec(`INSERT INTO appdb_health_samples (connection, sampled_at, summary) VALUES ('shop', $1, $2)`, at, raw)
		}
		sample(noon.Add(-3*time.Hour), appdbwatch.Sample{Reachable: true, Summary: appdbhealth.Summary{SizeBytes: 10, IdleInTransaction: 3, LongestIdleSeconds: 90, MaxDeadRatio: 0.31, MaxDeadTable: "public.a", Connections: 9}})
		sample(noon.Add(-2*time.Hour), appdbwatch.Sample{Reachable: true, Summary: appdbhealth.Summary{SizeBytes: 12, MaxDeadRatio: 0.1, MaxDeadTable: "public.b", Connections: 4}})
		sample(noon.Add(-time.Hour), appdbwatch.Sample{})
		sample(now, appdbwatch.Sample{Reachable: true, DriftObjects: 1, Summary: appdbhealth.Summary{SizeBytes: 20}, Drift: []appdbdrift.Result{
			{Schema: "shop", Checked: true, Differences: []appdbdrift.Difference{{}}}, {Schema: "old", Why: appdbdrift.WhyNotApplied},
		}})
		sample(noon.AddDate(0, 0, -20), appdbwatch.Sample{Reachable: true})
		var got daysResponse
		get("/health/days?tz=America/New_York", &got)
		require.Len(t, got.Days, 2)
		assert.Equal(t, appdbwatch.Day{
			Date: noon.AddDate(0, 0, -1).Format(time.DateOnly), SizeBytes: 12, IdleInTransaction: 3, LongestIdleSeconds: 90,
			DeadPercent: 31, DeadTable: "public.a", Connections: 9, Samples: 2,
		}, got.Days[0], "the size at the end of the day, and the highest of the rest")
		assert.Equal(t, now.Format(time.DateOnly), got.Days[1].Date)

		var report appdbhealth.Report
		get("/health", &report)
		require.NotNil(t, report.Drift)
		assert.Equal(t, []string{"shop"}, report.Drift.Schemas)
		assert.Equal(t, []string{"old"}, report.Drift.Unchecked)
	})
}
