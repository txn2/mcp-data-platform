//go:build integration

package worklist

import (
	"time"

	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{"what is mine": workDays("="), "what is my teams'": workDays("<>"), "epics": epicDays}
	s := &Service{Now: time.Now}
	for name := range groupings {
		a := &asked{SQL: s.items(Scope{}, nil), req: listquery.Request{Page: 1, PerPage: listquery.DefaultPerPage}}
		a.late, _ = s.due([]string{dueLate})
		_ = a.closedIn("14d", time.Now())
		_ = a.group(name, time.Now())
		if q, err := a.counted(columns...); err == nil {
			out["counted by "+name], _, _ = q.ToSql()
		}
		if q, err := a.Rows(a.req, "w.page_id"); err == nil {
			out["listed by "+name], _, _ = q.ToSql()
		}
	}
	return out
}
