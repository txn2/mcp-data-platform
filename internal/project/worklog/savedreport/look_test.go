package savedreport

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
)

// TestTheDaysOfAReport (#3739): counted from the day it is read, with a week from
// Monday to Sunday and months of their own length.
func TestTheDaysOfAReport(t *testing.T) {
	for _, c := range []struct{ dates, today, from, to string }{
		{DatesWeek, "2027-01-20", "2027-01-18", "2027-01-24"},
		{DatesWeek, "2027-01-18", "2027-01-18", "2027-01-24"},
		{DatesWeek, "2027-01-31", "2027-01-25", "2027-01-31"},
		{DatesWeek, "2027-01-01", "2026-12-28", "2027-01-03"},
		{DatesMonth, "2028-02-10", "2028-02-01", "2028-02-29"},
		{DatesLast, "2027-01-31", "2026-12-01", "2026-12-31"},
		{DatesLast, "2027-03-31", "2027-02-01", "2027-02-28"},
		{DatesAll, "2027-01-20", "", ""},
		{"", "2027-01-20", "", ""},
	} {
		today, err := time.Parse(time.DateOnly, c.today)
		require.NoError(t, err)
		l := Look{Log: "time", Show: "hours", Rows: "person", Columns: "week", Dates: c.dates, Project: "prj_1", Currency: "USD"}
		got, err := l.Asked(today)
		require.NoError(t, err)
		assert.Equal(t, logreport.Asked{Log: "time", Show: "hours", Rows: "person", Columns: "week", From: c.from, To: c.to, Project: "prj_1", Currency: "USD"}, got, "%s on %s", c.dates, c.today)
	}
	_, err := (&Look{Log: "time", Dates: "year"}).Asked(time.Now())
	require.ErrorContains(t, err, "dates is week, month, last or all")
}

// TestALookIsChanged (#3739): what is sent takes the place of what was there, none
// takes it away, and another logbook begins without the last one's fields.
func TestALookIsChanged(t *testing.T) {
	was := Look{Log: logreport.WorkItems, Show: "count", Rows: "state", Columns: "epic", Dates: DatesMonth, Project: "prj_1", States: "open"}
	assert.Equal(t, was, was.Merge(Look{}))
	assert.Equal(t, was, was.Merge(Look{Log: logreport.WorkItems}))
	assert.Equal(t, Look{Log: logreport.WorkItems, Show: "count", Rows: "person", Dates: DatesWeek, States: "any"},
		was.Merge(Look{Rows: "person", Columns: Nothing, Dates: DatesWeek, Project: Nothing, States: "any"}))
	assert.Equal(t, Look{Log: "time", Show: "hours", Dates: DatesMonth}, was.Merge(Look{Log: "time", Show: "hours"}))
	assert.Equal(t, "/portal/work?columns=epic&dates=month&log=work_items&project=prj_1&rows=state&saved=rep_1&show=count&states=open#reports", was.Path("rep_1"))
}
