package trino

import (
	"cmp"
	"time"

	"github.com/txn2/mcp-data-platform/internal/trinotool"
)

// What a statement may take on a connection that sets no timeout of its own:
// a call that names none, and the most a call may ask for.
const (
	usualStatementTime = 2 * time.Minute
	mostStatementTime  = 5 * time.Minute
)

// boundsFrom is a connection's rows and time, the default connection's where it
// sets none. A timeout it sets is both what a statement gets and the most it
// may ask for (#3472).
func boundsFrom(def Config, rows, most int, timeout time.Duration) trinotool.Bounds {
	l := limitsOf(Config{DefaultLimit: cmp.Or(rows, def.DefaultLimit), MaxLimit: cmp.Or(most, def.MaxLimit)})
	b := trinotool.Bounds{Rows: l.defaultRows, MostRows: l.maxRows, Time: usualStatementTime, MostTime: mostStatementTime}
	if timeout > 0 {
		b.Time, b.MostTime = timeout, timeout
	}
	return b
}

// boundsOf is every instance's rows and time.
func boundsOf(def Config, instances map[string]Config) map[string]trinotool.Bounds {
	out := make(map[string]trinotool.Bounds, len(instances))
	for name, cfg := range instances {
		rows, most, timeout := cfg.DefaultLimit, cfg.MaxLimit, cfg.Timeout
		if cfg.unset.rows {
			rows = 0
		}
		if cfg.unset.mostRows {
			most = 0
		}
		if cfg.unset.timeout {
			timeout = 0
		}
		out[name] = boundsFrom(def, rows, most, timeout)
	}
	return out
}

// configuredTimeout is the timeout a connection's settings name, zero for none
// and for one that cannot be read.
func configuredTimeout(config map[string]any) time.Duration {
	d, err := getDuration(config, "timeout")
	if err != nil {
		return 0
	}
	return d
}

// boundsFor is what a call to connection may take, and the name it is served
// under: a call that names none is one to the default connection.
func (t *Toolkit) boundsFor(connection string) (string, trinotool.Bounds) {
	name := cmp.Or(connection, t.name)
	t.connMu.RLock()
	defer t.connMu.RUnlock()
	b, ok := t.bounds[name]
	if !ok {
		b = boundsFrom(t.config, 0, 0, 0)
	}
	return name, b
}
