//go:build integration

package testdb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strings"
	"sync"
	"testing"

	"github.com/lib/pq"
)

// everyPlan makes PostgreSQL compile each statement whatever its cost, as it
// does one over a large table, and tell the client the plan it ran.
const everyPlan = `LOAD 'auto_explain'; SET auto_explain.log_min_duration = 0; SET auto_explain.log_level = notice;
	SET jit_above_cost = 0; SET jit_inline_above_cost = -1; SET jit_optimize_above_cost = -1`

// Compiled holds the statements PostgreSQL compiled with JIT.
type Compiled struct {
	mu    sync.Mutex
	plans []string
}

// Reading returns the statements that read the table and were compiled.
func (c *Compiled) Reading(table string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []string
	for _, p := range c.plans {
		if strings.Contains(p, table) {
			out = append(out, p)
		}
	}
	return out
}

func (c *Compiled) note(n *pq.Error) {
	if _, plan, ok := strings.Cut(n.Message, "plan:\n"); ok && strings.Contains(plan, "\nJIT:") {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.plans = append(c.plans, plan)
	}
}

type planning struct{ driver.Connector }

func (p planning) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := p.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := conn.(driver.ExecerContext).ExecContext(ctx, everyPlan, nil); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return conn, nil
}

// Compiling is New over connections on which PostgreSQL compiles every
// statement that does not turn JIT off, so a read is seen as it would run over
// a table large enough to be compiled for.
func Compiling(t *testing.T) (*sql.DB, *Compiled) {
	t.Helper()
	_, dsn := NewWithDSN(t)
	conn, err := pq.NewConnector(dsn)
	if err != nil {
		t.Fatalf("connector: %v", err)
	}
	seen := &Compiled{}
	db := sql.OpenDB(planning{pq.ConnectorWithNoticeHandler(conn, seen.note)})
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`SELECT count(*) FROM schema_migrations WHERE NOT dirty`); err != nil {
		t.Fatalf("a first read: %v", err)
	}
	if len(seen.Reading("schema_migrations")) == 0 {
		t.Fatal("this server does not compile statements, so nothing can be said about JIT")
	}
	return db, seen
}
