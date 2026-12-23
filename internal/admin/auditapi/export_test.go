package auditapi

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// exportStore holds n events, one a second back from at.
type exportStore struct {
	mockAuditQuerier
	n        int
	at       time.Time
	eachErr  error
	eachStop int
	countUp  int
	filters  []audit.QueryFilter
}

func (s *exportStore) event(i int) audit.Event {
	return audit.Event{
		ID: "ev-" + strconv.Itoa(i), Timestamp: s.at.Add(-time.Duration(i) * time.Second), UserID: "dana@example.com", ToolName: "trino_query",
		ErrorMessage: `=HYPERLINK("http://x"), "quoted"`, DurationMS: 12, Purpose: "month end\nclose", Success: true,
	}
}

func (s *exportStore) Query(_ context.Context, f audit.QueryFilter) ([]audit.Event, error) {
	s.filters = append(s.filters, f)
	if s.queryErr != nil {
		return nil, s.queryErr
	}
	out := []audit.Event{}
	for i := f.Offset; i < min(s.n, f.Offset+f.Limit); i++ {
		out = append(out, s.event(i))
	}
	return out, nil
}

func (s *exportStore) Count(_ context.Context, f audit.QueryFilter) (int, error) {
	s.filters = append(s.filters, f)
	return s.n, s.countErr
}

// streamed is an exportStore that hands events over one at a time, and counts
// up to a limit, as the platform's store does.
type streamed struct{ *exportStore }

func (s streamed) Each(ctx context.Context, f audit.QueryFilter, fn func(*audit.Event) error) error {
	events, _ := s.Query(ctx, f)
	for i := range events {
		if s.eachErr != nil && i == s.eachStop {
			return s.eachErr
		}
		if err := fn(&events[i]); err != nil {
			return err
		}
	}
	return nil
}

func (s streamed) CountUpTo(_ context.Context, _ audit.QueryFilter, limit int) (int, error) {
	if s.countUp < 0 {
		return 0, errors.New("down")
	}
	return min(s.n, limit), nil
}

type auditRows struct {
	rows []middleware.AuditEvent
	err  error
}

func (a *auditRows) Log(_ context.Context, ev middleware.AuditEvent) error {
	a.rows = append(a.rows, ev)
	return a.err
}

func export(t *testing.T, q EventQuerier, log *auditRows, query string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	cfg := Config{Events: q, Author: func(*http.Request) string { return "admin@example.com" }}
	if log != nil {
		cfg.Audit = log
	}
	testMux(cfg).ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/admin/audit/events/export"+query, http.NoBody))
	return w
}

func readCSV(t *testing.T, w *httptest.ResponseRecorder) [][]string {
	t.Helper()
	rows, err := csv.NewReader(w.Body).ReadAll()
	require.NoError(t, err)
	return rows
}

func TestExportSavesEveryMatch(t *testing.T) {
	st := &exportStore{n: 831, at: time.Date(2026, 12, 14, 23, 58, 0, 0, time.UTC)}
	log := &auditRows{}
	for name, q := range map[string]EventQuerier{"one at a time": streamed{st}, "all at once": st} {
		st.filters = nil
		w := export(t, q, log, "?format=csv&user_id=dana@example.com&success=true&start_time=2026-12-01T00:00:00Z")
		require.Equal(t, http.StatusOK, w.Code, name)
		assert.Equal(t, "text/csv; charset=utf-8", w.Header().Get("Content-Type"))
		assert.Equal(t, `attachment; filename="audit-events.csv"`, w.Header().Get("Content-Disposition"))
		assert.Equal(t, "831", w.Header().Get("X-Matching-Events"))
		assert.Equal(t, "831", w.Header().Get("X-Saved-Events"))
		assert.Empty(t, w.Header().Get("X-Oldest-Event"))
		rows := readCSV(t, w)
		require.Len(t, rows, 832, "a header and every event, with nothing to say at the end")
		assert.Equal(t, csvColumns, rows[0])
		assert.Equal(t, []string{
			"2026-12-14T23:58:00Z", "dana@example.com", "trino_query", "", "", "", "12", "true", "false",
			"month end\nclose", `'=HYPERLINK("http://x"), "quoted"`,
		}, rows[1])
		for _, f := range st.filters {
			assert.Equal(t, "dana@example.com", f.UserID)
			require.NotNil(t, f.Success)
			require.NotNil(t, f.StartTime)
			require.NotNil(t, f.EndTime, "the period ends when the export starts")
		}
	}
	require.Len(t, log.rows, 2)
	ev := log.rows[0]
	assert.Equal(t, exportTool, ev.ToolName)
	assert.Equal(t, "admin@example.com", ev.UserEmail)
	assert.True(t, ev.Success)
	assert.Equal(t, map[string]any{
		"format": "csv", "saved": 831, "matching": 831, "user_id": "dana@example.com", "success": "true", "start_time": "2026-12-01T00:00:00Z",
	}, ev.Parameters)
}

func TestExportSaysWhatItLeavesOut(t *testing.T) {
	st := &exportStore{n: 24_790, at: time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)}
	const back = "2026-12-14T09:13:21Z" // 9,999 seconds before the newest
	const note = "The newest 10,000 of 24,790 matching events, back to " + back + "."

	w := export(t, streamed{st}, nil, "")
	rows := readCSV(t, w)
	require.Len(t, rows, 10_002)
	assert.Equal(t, note, rows[10_001][0])
	assert.Equal(t, back, rows[10_000][0], "the note names the last event saved")
	assert.Equal(t, back, w.Header().Get("X-Oldest-Event"))
	assert.Equal(t, "10000", w.Header().Get("X-Saved-Events"))

	var file auditExport
	w = export(t, streamed{st}, nil, "?format=json")
	assert.Equal(t, "application/json", w.Header().Get("Content-Type"))
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &file))
	assert.Len(t, file.Events, 10_000)
	assert.Equal(t, [2]int{10_000, 24_790}, [2]int{file.Saved, file.Matching})
	assert.Equal(t, note, file.Note)

	// A count that cannot finish says "more than".
	st.countErr = context.DeadlineExceeded
	w = export(t, streamed{st}, nil, "?format=json")
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &file))
	assert.True(t, file.MatchingCapped)
	assert.Equal(t, "The newest 10,000 of more than 10,000 matching events, back to "+back+".", file.Note)
	assert.Equal(t, "true", w.Header().Get("X-Matching-Events-Capped"))
}

func TestExportOfNothing(t *testing.T) {
	st := &exportStore{}
	assert.Len(t, readCSV(t, export(t, streamed{st}, nil, "")), 1)
	assert.JSONEq(t, `{"events":[],"saved":0,"matching":0}`, export(t, streamed{st}, nil, "?format=json").Body.String())
}

func TestExportRefuses(t *testing.T) {
	st := &exportStore{n: 3}
	for query, want := range map[string]string{
		"?format=xlsx":          "format is csv or json",
		"?start_time=last-week": "start_time is an RFC 3339 time",
		"?end_time=2026-12-01":  "end_time is an RFC 3339 time",
		"?success=maybe":        "success is true or false",
		"?page=2":               `does not read the query parameter "page"`,
		"?sort_by=user_id":      `does not read the query parameter "sort_by"`,
	} {
		w := export(t, streamed{st}, nil, query)
		assert.Equal(t, http.StatusBadRequest, w.Code, query)
		assert.Contains(t, decodeProblem(w.Body.Bytes()).Detail, want)
	}
	assert.Empty(t, st.filters, "a refused export reads nothing")
}

func TestExportFailures(t *testing.T) {
	log := &auditRows{err: errors.New("audit down")}
	// The count fails both ways.
	st := &exportStore{n: 3, countUp: -1}
	st.countErr = errors.New("password=hunter2")
	w := export(t, streamed{st}, log, "")
	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), "hunter2")
	require.Len(t, log.rows, 1)
	assert.False(t, log.rows[0].Success)
	assert.NotContains(t, log.rows[0].ErrorMessage, "hunter2")

	// The oldest event cannot be read.
	st = &exportStore{n: 10_001}
	st.queryErr = errors.New("down")
	assert.Equal(t, http.StatusInternalServerError, export(t, streamed{st}, nil, "").Code)
	st.n = 3
	assert.Equal(t, http.StatusInternalServerError, export(t, st, nil, "").Code, "read all at once")

	// The first read fails: nothing was sent, so it is an error.
	st = &exportStore{n: 3, eachErr: errors.New("down")}
	assert.Equal(t, http.StatusInternalServerError, export(t, streamed{st}, nil, "").Code)

	// A read that fails part way ends the connection: half a file never
	// arrives as a whole one.
	st.eachStop = 2
	assert.PanicsWithValue(t, http.ErrAbortHandler, func() { export(t, streamed{st}, log, "?format=json") })
	last := log.rows[len(log.rows)-1]
	assert.False(t, last.Success)
	assert.Equal(t, 2, last.Parameters["saved"])
}

// brokenWriter fails once it has taken n bytes.
type brokenWriter struct {
	http.ResponseWriter
	n int
}

func (b *brokenWriter) Write(p []byte) (int, error) {
	if b.n -= len(p); b.n < 0 {
		return 0, errors.New("the reader left")
	}
	return len(p), nil
}

func TestExportToAReaderWhoLeft(t *testing.T) {
	for _, format := range []string{formatCSV, formatJSON} {
		for _, n := range []int{0, 5000} {
			h := &handler{cfg: Config{Events: streamed{&exportStore{n: 400}}}}
			w := &brokenWriter{ResponseWriter: httptest.NewRecorder(), n: n}
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x?format="+format, http.NoBody)
			assert.PanicsWithValue(t, http.ErrAbortHandler, func() { h.exportAuditEvents(w, r) })
		}
		// They leave as a file with no events is written, and as the note
		// under a cut one is.
		for _, ext := range []extent{{}, {matching: 20_000, saved: 10_000}} {
			f := &exportFile{w: &brokenWriter{ResponseWriter: httptest.NewRecorder()}, format: format, ext: ext}
			assert.ErrorContains(t, f.finish(), "the reader left")
		}
	}
}

func TestNoLater(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	before, after := now.Add(-time.Hour), now.Add(time.Hour)
	assert.Equal(t, now, *noLater(nil, now))
	assert.Equal(t, now, *noLater(&after, now))
	assert.Equal(t, before, *noLater(&before, now))
}

func TestThousands(t *testing.T) {
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1,000", 24_790: "24,790", 1_234_567: "1,234,567"} {
		assert.Equal(t, want, thousands(n))
	}
	assert.False(t, strings.HasPrefix(thousands(100_000), ","))
}
