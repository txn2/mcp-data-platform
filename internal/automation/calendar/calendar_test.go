package calendar

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/automation/schedlist"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
)

func asked(t *testing.T, s string) (*query, error) {
	t.Helper()
	v, err := url.ParseQuery(s)
	require.NoError(t, err)
	return read(v)
}

func TestReadAsksForAtMostSixWeeks(t *testing.T) {
	q, err := asked(t, "from=2026-11-30&to=2027-01-10&tz=Pacific/Auckland&late=true")
	require.NoError(t, err)
	assert.Equal(t, []string{KindWork, KindEpic}, q.kinds)
	assert.True(t, q.late)
	assert.Equal(t, "Pacific/Auckland", q.from.Location().String())
	for _, bad := range []string{
		"to=2026-12-01", "from=2026-12-01", "from=2026-12-02&to=2026-12-01", "from=2026-11-30&to=2027-01-11", "from=1999-12-31&to=2000-01-02",
		"from=2026-12-01&to=2026-12-02&kind=date", "from=2026-12-01&to=2026-12-02&tz=Mars/Base",
	} {
		_, err := asked(t, bad)
		assert.Error(t, err, bad)
	}
}

func TestADueDateNeverMovesAndARunIsOnTheDayOfTheZone(t *testing.T) {
	due := &worklist.Due{Mine: []worklist.Dated{{ID: "a", Day: "2026-12-28"}}, Epics: []worklist.Dated{{ID: "e", Day: "2026-12-27"}}}
	runs := []schedlist.Run{{At: time.Date(2026, 12, 28, 7, 0, 0, 0, time.UTC), Automation: "s"}} // 11 PM the day before in Los Angeles
	for zone, want := range map[string][]string{
		"America/Los_Angeles": {"epic 2026-12-27", "run 2026-12-27", "work 2026-12-28"},
		"Pacific/Auckland":    {"epic 2026-12-27", "work 2026-12-28", "run 2026-12-28"},
	} {
		loc, err := time.LoadLocation(zone)
		require.NoError(t, err)
		c := &Calendar{}
		c.add(due, runs, loc)
		got := make([]string, 0, len(c.Items))
		for _, it := range c.Items {
			got = append(got, it.Kind+" "+it.Day)
		}
		assert.Equal(t, want, got, zone)
	}
}

func TestTheCalendarNeedsSomebody(t *testing.T) {
	mux := http.NewServeMux()
	who := false
	Mount(mux, func(h http.Handler) http.Handler { return h }, Deps{Actor: func(*http.Request) (project.Actor, bool) { return project.Actor{}, who }})
	ask := func() int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/calendar", http.NoBody))
		return w.Code
	}
	assert.Equal(t, http.StatusUnauthorized, ask())
	who = true
	assert.Equal(t, http.StatusBadRequest, ask())
}
