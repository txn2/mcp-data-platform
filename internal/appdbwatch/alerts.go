package appdbwatch

import (
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/appdbdrift"
	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// The conditions an application database is alerted on, the last part of
// each alert's key.
const (
	ConditionTransactionIDAge  = "transaction_id_age"
	ConditionIdleInTransaction = "idle_in_transaction"
	ConditionConnections       = "connections"
	ConditionInvalidIndexes    = "invalid_indexes"
	ConditionDeadTuples        = "dead_tuples"
	ConditionDrift             = "drift"
)

// percent scales a ratio to a percent.
const percent = 100

// driftListed is how many differences an alert names.
const driftListed = 5

// keyPrefix opens every alert key of connection.
func keyPrefix(connection string) string { return AlertFamily + ":" + connection + ":" }

// Stopped says why a recorded condition is no longer checked, or "" when
// this pass checked it (#2876): a connection that was removed, or a schema
// whose drift could not be checked (its ledger disagrees with its
// migrations, it has none, or the expected schema could not be built). Such
// a condition used to be posted as resolved.
func Stopped(conns []toolkit.ConnectionDetail, samples []Sample) func(key string) string {
	present := map[string]bool{}
	drift := map[string]appdbdrift.Result{}
	for i, c := range conns {
		present[c.Name] = true
		if i >= len(samples) {
			continue
		}
		for _, r := range samples[i].Drift {
			drift[keyPrefix(c.Name)+ConditionDrift+":"+r.Schema] = r
		}
	}
	return func(key string) string {
		rest, ok := strings.CutPrefix(key, AlertFamily+":")
		if !ok {
			return ""
		}
		conn := connectionOf(rest, present)
		if conn == "" {
			return "Its connection was removed, so it is no longer checked."
		}
		if !strings.HasPrefix(key, keyPrefix(conn)+ConditionDrift+":") {
			return ""
		}
		return driftStopped(drift, key)
	}
}

// connectionOf is the longest connection name rest starts with, "" for none.
func connectionOf(rest string, present map[string]bool) string {
	conn := ""
	for name := range present {
		if strings.HasPrefix(rest, name+":") && len(name) > len(conn) {
			conn = name
		}
	}
	return conn
}

// driftStopped is why a schema's drift condition is no longer checked. The
// check's own reason stays on the connection's page: it can carry the
// database's error text, which no alert repeats.
func driftStopped(drift map[string]appdbdrift.Result, key string) string {
	r, found := drift[key]
	switch {
	case !found:
		return "Its schema is no longer checked for drift."
	case !r.Checked:
		return "Its schema's drift could not be checked on this pass; the connection's drift report says why."
	}
	return ""
}

// Notice is what an alert says besides what was found.
type Notice struct {
	// Link is the connection's page, "" for none.
	Link string
	// Now and Zone say a time as a person does; a nil Zone is UTC.
	Now  time.Time
	Zone *time.Location
}

// Findings judges one connection's sample against the settings. Titles and
// bodies carry counts and object names, never statement or session text.
func Findings(connection string, s Sample, settings Settings, n Notice) []levelalert.Finding {
	out := []levelalert.Finding{}
	add := func(condition string, t levelalert.Thresholds, v float64, title, body string) {
		lvl := t.Of(v)
		if lvl == "" {
			return
		}
		limit := map[levelalert.Level]float64{levelalert.Warning: t.Warning, levelalert.Critical: t.Critical}[lvl]
		out = append(out, levelalert.Finding{
			Key: keyPrefix(connection) + condition, Level: lvl, Link: n.Link,
			Title: "Application database " + connection + ": " + title,
			Body:  fmt.Sprintf("%s The %s threshold is %s.", body, lvl, trim(limit)),
		})
	}
	add(ConditionTransactionIDAge, settings.TransactionIDAge, float64(s.TransactionIDAge),
		fmt.Sprintf("transaction id age is %d", s.TransactionIDAge),
		"PostgreSQL refuses writes as the age nears 2^31. A vacuum that cannot freeze old rows, usually held back by a "+
			"long transaction or an idle-in-transaction session, lets it climb.")
	add(ConditionIdleInTransaction, settings.IdleInTransactionSeconds, s.LongestIdleSeconds,
		fmt.Sprintf("a session has been idle in a transaction for %.0f seconds", s.LongestIdleSeconds),
		fmt.Sprintf("%d session(s) hold a transaction open with no statement running; each holds its locks and keeps "+
			"vacuum from reclaiming rows. The connection page lists them and can terminate one.", s.IdleInTransaction))
	add(ConditionConnections, settings.ConnectionsPercent, s.ConnectionShare()*percent,
		fmt.Sprintf("%.0f%% of max_connections are in use", s.ConnectionShare()*percent),
		fmt.Sprintf("%d of %d connections are in use.", s.Connections, s.MaxConnections))
	add(ConditionInvalidIndexes, settings.InvalidIndexes, float64(s.InvalidIndexes),
		fmt.Sprintf("%d invalid index(es)", s.InvalidIndexes),
		"A failed CREATE INDEX CONCURRENTLY or REINDEX left an index PostgreSQL maintains on every write and never reads. "+
			"Reindex the table, or drop the index in a migration.")
	if t, ok := s.Behind(); ok {
		add(ConditionDeadTuples, settings.DeadTuplePercent, behindPercent(s.Summary),
			fmt.Sprintf("%.0f%% of %s's rows are dead", t.Ratio()*percent, t.Table), deadBody(t, s.Summary, n))
	}
	// Each schema is its own condition: a schema is one application's, and
	// one schema's drift neither hides nor stands in for another's.
	for _, r := range s.Drift {
		if !r.Checked || len(r.Differences) == 0 {
			continue
		}
		add(ConditionDrift+":"+r.Schema, settings.DriftObjects, float64(len(r.Differences)),
			fmt.Sprintf("%d object(s) in schema %s differ from what its migrations build", len(r.Differences), r.Schema),
			"Changed outside migrations: "+driftText(r)+".")
	}
	return out
}

// driftText names a schema's first differences.
func driftText(r appdbdrift.Result) string {
	parts := []string{}
	for _, d := range r.Differences {
		if len(parts) == driftListed {
			parts = append(parts, fmt.Sprintf("and %d more", len(r.Differences)-driftListed))
			break
		}
		parts = append(parts, fmt.Sprintf("%s %s.%s %s", d.Kind, r.Schema, d.Object, d.Change))
	}
	return strings.Join(parts, ", ")
}

// trim writes a threshold without a trailing .0.
func trim(v float64) string {
	return strings.TrimSuffix(fmt.Sprintf("%.2f", v), ".00")
}
