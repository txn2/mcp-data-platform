package promread

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/platform/promread/promexpr"
)

func server(t *testing.T, status int, body string) (*Server, *http.Request) {
	t.Helper()
	var seen http.Request
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		seen = *r
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return &Server{URL: srv.URL + "/", User: "reader", Password: "pw", Client: srv.Client(), Timeout: 5 * time.Second}, &seen
}

func TestAt(t *testing.T) {
	s, seen := server(t, 200, `{"status":"success","data":{"result":[{"metric":{"a":"1"},"value":[1.5,"3"]},{"metric":{"a":"2"},"value":[1.5,"NaN"]}]}}`)
	got, err := s.At(context.Background(), `up{a="1"}`, time.Unix(100, 0))
	require.NoError(t, err)
	assert.Equal(t, []Sample{{Labels: Labels{"a": "1"}, Value: 3}}, got, "what is no number is left out")
	assert.Equal(t, "/api/v1/query", seen.URL.Path)
	assert.Equal(t, `up{a="1"}`, seen.Form.Get("query"))
	assert.Equal(t, "100.000", seen.Form.Get("time"))
	user, pass, _ := seen.BasicAuth()
	assert.Equal(t, "reader/pw", user+"/"+pass)
}

func TestSteps_GapsAreNoNumber(t *testing.T) {
	p, err := period.Of("1h", time.UTC, time.Unix(7200, 0))
	require.NoError(t, err)
	s, seen := server(t, 200, `{"status":"success","data":{"result":[{"metric":{},"values":[[4200,"5"],[4800,"7"]]}]}}`)
	got, err := s.Steps(context.Background(), p, func(step time.Duration) string { return promexpr.Seen("m", step) })
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Len(t, got[0].Points, 12)
	assert.Equal(t, "count(present_over_time(m[300s]))", seen.Form.Get("query"))
	// A value at the end of a step is of that step.
	assert.InDelta(t, 5, got[0].Points[0].Value, 0)
	assert.True(t, math.IsNaN(got[0].Points[1].Value))
	assert.InDelta(t, 7, got[0].Points[2].Value, 0)
}

func TestSteps_DaysWhenTheClocksChange(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	require.NoError(t, err)
	p, err := period.Of("2026-10-23..2026-10-27", berlin, time.Date(2026, 11, 20, 12, 0, 0, 0, berlin))
	require.NoError(t, err)
	got := runs(p)
	require.Len(t, got, 3)
	assert.Equal(t, 25*time.Hour, got[1].step, "the day the clocks go back is an hour longer")
	assert.Equal(t, 2, got[0].count)
	assert.Equal(t, 2, got[2].count)
}

func TestNoServer(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	none := &Server{Client: &http.Client{Transport: failing{}}}
	_, err := none.At(context.Background(), "up", time.Now())
	require.ErrorIs(t, err, ErrNone, "nothing is configured and nothing is there")
	_, known := none.KeptDays(context.Background())
	assert.False(t, known)

	set := &Server{URL: gone.URL, Client: gone.Client()}
	_, err = set.At(context.Background(), "up", time.Now())
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrNone, "one that is configured did not answer")
}

type failing struct{}

func (failing) RoundTrip(*http.Request) (*http.Response, error) { return nil, assert.AnError }

func TestRefusedAndUnreadable(t *testing.T) {
	for body, status := range map[string]int{`{"status":"error","error":"bad query"}`: 400, `<html>`: 200, `{"status":"error"}`: 200} {
		s, _ := server(t, status, body)
		_, err := s.Over(context.Background(), "x", time.Unix(0, 0), time.Unix(60, 0), time.Minute)
		require.Error(t, err, body)
	}
}

func TestKeptDays(t *testing.T) {
	for text, want := range map[string]int{"15d": 15, "2w": 14, "360h": 15, "15d or 50GB": 15, "50GB": 0, "": 0, "90d": 90, "1h": 1} {
		s, _ := server(t, 200, `{"status":"success","data":{"storageRetention":"`+text+`"}}`)
		got, known := s.KeptDays(context.Background())
		assert.Equal(t, want, got, text)
		assert.Equal(t, want > 0, known, text)
	}
}

func TestNamed(t *testing.T) {
	assert.Equal(t, "m", Named("m"))
	assert.Equal(t, `m{a="x\"y",b=""}`, Named("m", Match{"a", `x"y`}, Match{"b", ""}))
	assert.Equal(t, "histogram_quantile(0.95, sum by (le) (rate(m[3600s])))", promexpr.Quantile(0.95, "m", time.Hour))
}
