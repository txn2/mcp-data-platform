package activityview

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// TestTimeOf: the last seven days are seven, and the time before them ends at
// the same time of day, also when the clocks were changed among them, and just
// before and after midnight.
func TestTimeOf(t *testing.T) {
	const minute = "2006-01-02 15:04"
	for _, tt := range []struct {
		zone, now, value                  string
		from, to, beforeFrom, beforeUntil string
		step                              string
		parts                             int
		compared                          bool
	}{
		{"Europe/Berlin", "2026-03-31 00:30", "", "2026-03-25 00:00", "2026-03-31 00:30", "2026-03-18 00:00", "2026-03-24 00:30", "day", 7, true},
		{"Europe/Berlin", "2026-10-26 23:30", "7d", "2026-10-20 00:00", "2026-10-26 23:30", "2026-10-13 00:00", "2026-10-19 23:30", "day", 7, true},
		{"America/New_York", "2026-03-09 00:01", "7d", "2026-03-03 00:00", "2026-03-09 00:01", "2026-02-24 00:00", "2026-03-02 00:01", "day", 7, true},
		{"America/New_York", "2026-11-01 23:59", "30d", "2026-10-03 00:00", "2026-11-01 23:59", "2026-09-03 00:00", "2026-10-02 23:59", "day", 30, true},
		{"America/New_York", "2026-11-01 23:59", "90d", "2026-08-04 00:00", "2026-11-01 23:59", "2026-05-06 00:00", "2026-08-03 23:59", "day", 90, false},
		{"Asia/Kolkata", "2026-12-24 09:10", "24h", "2026-12-23 10:00", "2026-12-24 09:10", "2026-12-22 10:00", "2026-12-23 09:10", "hour", 24, true},
		{"Asia/Kolkata", "2026-12-24 09:12", "1h", "2026-12-24 08:15", "2026-12-24 09:12", "2026-12-24 07:15", "2026-12-24 08:12", "5m", 12, true},
		{"Europe/Berlin", "2026-12-24 09:10", "2026-12-24..2026-12-24", "2026-12-24 00:00", "2026-12-24 09:10", "2026-12-23 00:00", "2026-12-23 09:10", "hour", 10, true},
		{"Europe/Berlin", "2026-10-27 09:10", "2026-10-25..2026-10-25", "2026-10-25 00:00", "2026-10-26 00:00", "2026-10-24 00:00", "2026-10-25 00:00", "hour", 25, true},
		{"Europe/Berlin", "2026-12-24 09:10", "2026-12-23..", "2026-12-23 00:00", "2026-12-24 09:10", "2026-12-21 00:00", "2026-12-22 09:10", "day", 2, true},
		{"Europe/Berlin", "2026-12-24 09:10", "2026-12-20..2026-12-22", "2026-12-20 00:00", "2026-12-23 00:00", "2026-12-17 00:00", "2026-12-20 00:00", "day", 3, true},
		// The days that are not kept any more are left out.
		{"Europe/Berlin", "2026-12-24 09:10", "2026-01-01..2026-09-26", "2026-09-25 00:00", "2026-09-27 00:00", "2026-09-23 00:00", "2026-09-25 00:00", "day", 2, false},
	} {
		name := tt.value + " at " + tt.now
		zone, err := time.LoadLocation(tt.zone)
		require.NoError(t, err)
		now, err := time.ParseInLocation(minute, tt.now, zone)
		require.NoError(t, err)
		req := listquery.Request{Zone: zone, Filters: map[string][]string{}}
		if tt.value != "" {
			req.Filters["at"] = []string{tt.value}
		}
		p, err := timeOf(req, now.UTC(), 90)
		require.NoError(t, err, name)
		assert.Equal(t, []string{tt.from, tt.to, tt.beforeFrom, tt.beforeUntil},
			[]string{p.From.Format(minute), p.To.Format(minute), p.BeforeFrom.Format(minute), p.BeforeTo.Format(minute)}, name)
		assert.Equal(t, tt.step, p.Step, name)
		assert.Len(t, p.Starts, tt.parts, name)
		assert.True(t, p.Starts[0].Equal(p.From), "%s: every call that is counted is in a part", name)
		assert.Equal(t, tt.compared, p.Kept(90, now), name)
	}
	for _, value := range []string{"2020-01-01..2020-01-02", "2030-01-01..2030-01-02", "48h", "..", "..2026-12-01"} {
		_, err := timeOf(listquery.Request{Zone: time.UTC, Filters: map[string][]string{"at": {value}}}, time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC), 90)
		var refused *listquery.RefusedError
		assert.True(t, errors.As(err, &refused), value)
	}
}

func TestServe_RefusesWhatItCannotAnswer(t *testing.T) {
	mux := http.NewServeMux()
	Mount(mux, Deps{RetentionDays: 90, Wrap: func(h http.Handler) http.Handler { return h }, Caller: func(r *http.Request) string { return r.Header.Get("X-User") }})
	for _, tt := range []struct {
		user, query string
		want        int
	}{{"", "", 401}, {"ann", "?f.at=yesterday", 400}, {"ann", "?f.at=1h&f.at=7d", 400}, {"ann", "?tz=Nowhere", 400}, {"ann", "?f.person=ben", 400}} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/portal/activity/summary"+tt.query, http.NoBody)
		r.Header.Set("X-User", tt.user)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		assert.Equal(t, tt.want, w.Code, tt.query)
	}
}
