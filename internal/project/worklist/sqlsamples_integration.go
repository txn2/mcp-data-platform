//go:build integration

package worklist

import (
	"strconv"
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
	r := &Reported{asked: &asked{SQL: s.items(Scope{}, nil), req: listquery.Request{Zone: time.UTC}}, s: s}
	_ = r.created("2027-01-01..2027-01-31")
	held := &Held{ID: "a1", On: []string{"p1"}}
	for _, by := range []By{{Held: held}, {Of: map[string]string{"p1": "o1"}}, {Key: ByClosedWeek}, {Key: ByCreatedMonth}, {Key: ByEpic}} {
		if q, err := r.added(Counting{Row: by, Column: By{Key: ByState}, Sum: held, Currency: "USD"}); err == nil {
			out["reported by "+by.Key+strconv.Itoa(len(by.Of))+strconv.FormatBool(by.Held != nil)], _, _ = q.ToSql()
		}
	}
	if q, err := r.differing(held); err == nil {
		out["currencies of a report"], _, _ = q.ToSql()
	}
	return out
}
