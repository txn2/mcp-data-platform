package apinumbers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/platform/promread"
)

var now = time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)

// sentSeries are what the metrics server measured in every hour.
type sentSeries struct {
	labels map[string]string
	n      int
}

var measured = []sentSeries{
	{map[string]string{"connection": "store", "http_status_class": "2xx", "persona": "analyst", "operation_id": "getOrder", "method": "GET", "identity": "oidc"}, 90},
	{map[string]string{"connection": "store", "http_status_class": "4xx", "persona": "analyst", "operation_id": "getOrder", "method": "GET", "identity": "nightly"}, 6},
	{map[string]string{"connection": "store", "http_status_class": "5xx", "persona": "unknown", "operation_id": "unknown", "method": "POST", "identity": "script"}, 4},
	{map[string]string{"connection": "old", "http_status_class": "none", "persona": "analyst", "identity": "unknown"}, 2},
}

// answer adds up the series a question names, by the labels it asks for.
func answer(q string) map[string]int {
	out := map[string]int{}
	by := strings.Split(q[strings.Index(q, "(")+1:strings.Index(q, ")")], ", ")
	for _, s := range measured {
		if i := strings.Index(q, "{"); i >= 0 {
			fits := true
			for m := range strings.SplitSeq(q[i+1:strings.Index(q, "}")], ",") {
				label, value, _ := strings.Cut(m, "=")
				want, _ := strconv.Unquote(value)
				fits = fits && s.labels[label] == want
			}
			if !fits {
				continue
			}
		}
		key := map[string]string{}
		for _, l := range by {
			if l != "" {
				key[l] = s.labels[l]
			}
		}
		text, _ := json.Marshal(key)
		out[string(text)] += s.n
	}
	return out
}

func reader(t *testing.T) *Reader {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, r.ParseForm())
		q := r.Form.Get("query")
		var rows []string
		add := func(metric, value string) {
			if start := r.Form.Get("start"); start != "" {
				rows = append(rows, fmt.Sprintf(`{"metric":%s,"values":[[%s,%q]]}`, metric, start, value))
				return
			}
			rows = append(rows, fmt.Sprintf(`{"metric":%s,"value":[%s,%q]}`, metric, r.Form.Get("time"), value))
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "runtimeinfo"):
			_, _ = w.Write([]byte(`{"status":"success","data":{"storageRetention":"30d"}}`))
			return
		case strings.Contains(q, alive):
			add(`{}`, "2")
		case strings.HasPrefix(q, "histogram_quantile"):
			add(`{}`, "0.165")
		case strings.Contains(q, received):
			add(`{}`, "33")
		default:
			for metric, n := range answer(q) {
				add(metric, strconv.Itoa(n))
			}
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"result":[` + strings.Join(rows, ",") + `]}}`))
	}))
	t.Cleanup(srv.Close)
	return &Reader{
		Server: &promread.Server{URL: srv.URL, Client: srv.Client()},
		Connections: func(context.Context) []Connection {
			return []Connection{{Name: "quiet", Kind: "api"}, {Name: "store", Kind: "api", Description: "Orders"}}
		},
		Operations: func(name string) []Operation {
			if name != "store" {
				return nil
			}
			return []Operation{{ID: "getOrder", Method: "GET", Path: "/v1/orders/{id}"}}
		},
		Deleted: func(_ context.Context, names []string) (map[string]time.Time, error) {
			out := map[string]time.Time{}
			if slices.Contains(names, "old") {
				out["old"] = now.Add(-time.Hour)
			}
			return out, nil
		},
	}
}

func numbers(t *testing.T, of Of) *Numbers {
	t.Helper()
	p, err := period.Of("1h", time.UTC, now)
	require.NoError(t, err)
	got, err := reader(t).Numbers(context.Background(), p, of)
	require.NoError(t, err)
	return got
}

func TestNumbers_AllConnections(t *testing.T) {
	got := numbers(t, Of{})
	assert.Equal(t, Answers{Requests: 102, Answered: 90, Refused: 6, FailedThere: 4, NoAnswer: 2}, got.Now.Answers)
	assert.Equal(t, int64(33), *got.Now.CameIn)
	assert.Nil(t, got.Now.HalfMS, "times are given for one connection")
	require.NotNil(t, got.Before)
	assert.Equal(t, int64(102), got.Before.Requests)
	require.Len(t, got.Steps, 12)
	assert.True(t, got.Steps[0].Measured)
	assert.False(t, got.Steps[1].Measured)
	assert.Equal(t, int64(102), got.Steps[0].Requests)

	require.Len(t, got.Connections, 3)
	assert.Equal(t, "store", got.Connections[0].Name)
	assert.Equal(t, "Orders", got.Connections[0].Description)
	assert.Equal(t, int64(100), got.Connections[0].Requests)
	assert.True(t, got.Connections[1].Gone)
	assert.Equal(t, now.Add(-time.Hour), *got.Connections[1].GoneAt)
	assert.Equal(t, "quiet", got.Connections[2].Name, "one without requests is listed")
	assert.Equal(t, []string{"analyst", ""}, []string{got.Personas[0].Name, got.Personas[1].Name})
	assert.Equal(t, 30, *got.KeptDays)
}

func TestNumbers_OneConnection(t *testing.T) {
	got := numbers(t, Of{Connection: "store"})
	assert.Equal(t, int64(100), got.Now.Requests)
	assert.InDelta(t, 165, *got.Now.NineteenMS, 0.01)
	assert.InDelta(t, 165, *got.Before.HalfMS, 0.01)
	assert.Nil(t, got.Now.CameIn)
	assert.Equal(t, "Orders", got.Connection.Description)
	require.Len(t, got.Endpoints, 2)
	assert.Equal(t, Endpoint{Key: "GET /v1/orders/{id}", Method: "GET", Path: "/v1/orders/{id}", Operation: "getOrder", Requests: 96, Answered: 90, Refused: 6}, got.Endpoints[0])
	assert.Equal(t, Other, got.Endpoints[1].Key)

	old := numbers(t, Of{Connection: "old"})
	assert.True(t, old.Connection.Gone)
	assert.Equal(t, NotMeasured, old.Endpoints[0].Key)
	assert.True(t, numbers(t, Of{Connection: "nobody"}).Connection.Gone)
}

func TestNumbers_OneEndpoint(t *testing.T) {
	got := numbers(t, Of{Connection: "store", Endpoint: "GET /v1/orders/{id}"})
	assert.Equal(t, int64(96), got.Now.Requests)
	assert.Equal(t, "getOrder", got.Endpoint.Operation)
	assert.Equal(t, int64(96), got.Endpoint.Requests)
	assert.Equal(t, []Caller{
		{Kind: "people", Requests: 90, Answered: 90}, {Kind: "key", Name: "nightly", Requests: 6, Refused: 6},
	}, got.Callers)
	other := numbers(t, Of{Connection: "store", Endpoint: Other})
	assert.Equal(t, "script", other.Callers[0].Kind)
	assert.Equal(t, int64(2), numbers(t, Of{Connection: "old", Endpoint: NotMeasured}).Now.Requests)
	assert.Zero(t, numbers(t, Of{Connection: "store", Endpoint: "GET deleted"}).Now.Requests)
}

func TestCameIn(t *testing.T) {
	got, err := reader(t).CameIn(context.Background(), period.Week(time.UTC, now))
	require.NoError(t, err)
	require.Len(t, got, 168)
	assert.Equal(t, int64(33), got[0])
}

func TestTooMany(t *testing.T) {
	of := func(good, bad int64) Answers { return Answers{Requests: good + bad, Answered: good, FailedThere: bad} }
	assert.True(t, tooMany(of(80, 20), of(990, 10)))
	assert.True(t, tooMany(of(80, 20), Answers{}), "one that had no requests before")
	assert.False(t, tooMany(of(0, 9), of(990, 10)), "too few to say")
	assert.False(t, tooMany(of(970, 30), of(9990, 10)), "3 in 100")
	assert.False(t, tooMany(of(80, 20), of(80, 20)), "it always fails as often")
}

func TestBegan(t *testing.T) {
	starts := make([]time.Time, 6)
	for i := range starts {
		starts[i] = now.Add(time.Duration(i) * 15 * time.Minute)
	}
	good, bad := Answers{Requests: 100, Answered: 99, FailedThere: 1}, Answers{Requests: 100, Answered: 80, FailedThere: 20}
	assert.Equal(t, &starts[2], began(starts, []Answers{bad, good, bad, {}, bad, bad}, 0.01), "a step without requests says nothing")
	assert.Nil(t, began(starts, []Answers{bad, bad, bad, bad, bad, bad}, 0.01), "it began before")
	assert.Nil(t, began(starts, []Answers{bad, bad, bad, bad, bad, good}, 0.01))
}
