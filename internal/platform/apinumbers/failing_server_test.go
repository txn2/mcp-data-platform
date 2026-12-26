package apinumbers

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/platform/promread"
)

// counting is a metrics server whose connection "store" failed failed times in
// 100 requests of the last hour and usual times in 100 of the day before. It
// answers no steps when stepless.
func counting(t *testing.T, failed, usual string, stepless bool) *Reader {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, r.ParseForm())
		bad, at := failed, r.Form.Get("time")
		if start := r.Form.Get("start"); start != "" {
			if stepless {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte(`{"status":"success","data":{"result":[
				{"metric":{"connection":"store","http_status_class":"2xx"},"values":[[` + start + `,"40"]]},
				{"metric":{"connection":"store","http_status_class":"5xx"},"values":[[` + start + `,"60"]]}]}}`))
			return
		}
		// The day before ends an hour ago.
		if sec, err := strconv.ParseFloat(at, 64); err == nil && int64(sec) < now.Unix() {
			bad = usual
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"result":[
			{"metric":{"connection":"store","http_status_class":"2xx"},"value":[` + at + `,"100"]},
			{"metric":{"connection":"store","http_status_class":"5xx"},"value":[` + at + `,"` + bad + `"]}]}}`))
	}))
	t.Cleanup(srv.Close)
	return &Reader{Server: &promread.Server{URL: srv.URL, Client: srv.Client()}}
}

func TestFailing(t *testing.T) {
	got, err := counting(t, "60", "1", false).Failing(t.Context(), now)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "store", got[0].Connection)
	assert.Equal(t, []int64{160, 60}, []int64{got[0].Requests, got[0].Failed})
	assert.InDelta(t, 1.0/101, got[0].Usual, 0.0001)

	got, err = counting(t, "60", "60", false).Failing(t.Context(), now)
	require.NoError(t, err)
	assert.NotNil(t, got)
	assert.Empty(t, got, "one that always fails as often is not news")

	_, err = counting(t, "60", "1", true).Failing(t.Context(), now)
	require.Error(t, err, "since when it fails could not be read")
}

func TestAServerThatDoesNotAnswer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }))
	t.Cleanup(srv.Close)
	r := reader(t)
	r.Server = &promread.Server{URL: srv.URL, Client: srv.Client()}
	_, err := r.Failing(t.Context(), now)
	require.Error(t, err)
	_, err = r.CameIn(t.Context(), period.Week(time.UTC, now))
	require.Error(t, err)
	p, err := period.Of("1h", time.UTC, now)
	require.NoError(t, err)
	for _, of := range []Of{{}, {Connection: "store"}, {Connection: "store", Endpoint: "GET /v1/orders/{id}"}} {
		_, err = r.Numbers(t.Context(), p, of)
		assert.Error(t, err, "numbers that could not be read are not zeros")
	}
}
