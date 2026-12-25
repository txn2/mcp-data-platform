package dashboardapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/deliveryapi"
	"github.com/txn2/mcp-data-platform/internal/platform/apinumbers"
	"github.com/txn2/mcp-data-platform/internal/platform/copies"
	"github.com/txn2/mcp-data-platform/internal/platform/platformstate"
	"github.com/txn2/mcp-data-platform/internal/platform/promread"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
)

// metrics is a metrics server that measured one copy, full of memory, and one
// connection that began to fail.
func metrics(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, r.ParseForm())
		q, at := r.Form.Get("query"), r.Form.Get("time")
		const pod = `"job":"p","instance":"10.0.0.1:9090","pod":"platform-a"`
		var rows []string
		one := func(labels, v string) {
			if end := r.Form.Get("end"); end != "" {
				rows = append(rows, fmt.Sprintf(`{"metric":{%s},"values":[[%s,%q]]}`, labels, end, v))
				return
			}
			rows = append(rows, fmt.Sprintf(`{"metric":{%s},"value":[%s,%q]}`, labels, at, v))
		}
		switch {
		case strings.Contains(q, "__name__"):
			one(pod+`,"__name__":"process_resident_memory_bytes"`, "950")
			one(pod+`,"__name__":"mcp_process_memory_limit_bytes"`, "1000")
			one(pod+`,"__name__":"process_start_time_seconds"`, "1000")
		case strings.HasPrefix(q, "target_info"):
			one(pod+`,"service_version":"v1","service_instance_id":"platform-a"`, "1")
		case strings.Contains(q, "apigateway_inbound"):
			one("", "7")
		case strings.Contains(q, "apigateway_outbound_total"):
			// The last hour is asked first, and the day before with a longer window.
			failed := "20"
			if strings.Contains(q, "[86400s]") {
				failed = "1"
			}
			one(`"connection":"store","http_status_class":"2xx"`, "100")
			one(`"connection":"store","http_status_class":"5xx"`, failed)
		case strings.Contains(q, `pod="platform-a"`):
			one("", "900")
		}
		_, _ = w.Write([]byte(`{"status":"success","data":{"result":[` + strings.Join(rows, ",") + `]}}`))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

type dead struct{}

func (dead) RoundTrip(*http.Request) (*http.Response, error) { return nil, assert.AnError }

func config(address string, client *http.Client) *Config {
	s := &promread.Server{URL: address, Client: client}
	return &Config{
		Tools: func(context.Context) int { return 61 }, Copies: &copies.Reader{Server: s},
		APIs: &apinumbers.Reader{Server: s, Connections: func(context.Context) []apinumbers.Connection {
			return []apinumbers.Connection{{Name: "store", Kind: "api"}, {Name: "quiet", Kind: "api"}}
		}},
		Depends: func(context.Context) []platformstate.Dependency {
			return []platformstate.Dependency{{Name: "database", Up: true}, {Name: "object_storage", Since: time.Unix(5000, 0)}}
		},
	}
}

func ask(t *testing.T, c *Config, path string, into any) (code int, body string) {
	t.Helper()
	mux := http.NewServeMux()
	Register(mux, func(h http.Handler) http.Handler { return h }, c)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/dashboard/"+path, http.NoBody))
	if into != nil {
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), into))
	}
	return w.Code, w.Body.String()
}

func TestAttention(t *testing.T) {
	c := config(metrics(t), http.DefaultClient)
	var got Checked
	ask(t, c, "attention", &got)
	kinds := map[string]Attention{}
	for _, i := range got.Items {
		kinds[i.Kind] = i
	}
	require.Len(t, got.Items, 3)
	assert.Equal(t, "store", kinds[apiFailing].Name)
	assert.Equal(t, int64(20), kinds[apiFailing].Connection.Failed)
	assert.Equal(t, "platform-a", kinds[copyMemory].Name)
	assert.Nil(t, kinds[copyMemory].At)
	assert.Equal(t, int64(5000), kinds[systemDown].At.Unix())
	assert.Equal(t, []Unchecked{{What: "calls", Why: "not_recorded"}}, got.NotChecked)

	c.Depends = func(context.Context) []platformstate.Dependency { return nil }
	var again Checked
	ask(t, c, "attention", &again)
	assert.Equal(t, got.CheckedAt, again.CheckedAt, "an answer stands for a minute")
	ask(t, c, "attention?fresh=true", &again)
	assert.Len(t, again.Items, 2)
}

func TestAttention_WithoutMetrics(t *testing.T) {
	var got Checked
	ask(t, config("", &http.Client{Transport: dead{}}), "attention", &got)
	assert.Contains(t, got.NotChecked, Unchecked{What: "connections", Why: "no_metrics"})
	assert.Contains(t, got.NotChecked, Unchecked{What: "copies", Why: "no_metrics"})
	assert.Len(t, got.Items, 1, "a system that does not answer is known without it")
	ask(t, config("http://metrics.example", &http.Client{Transport: dead{}}), "attention", &got)
	assert.Contains(t, got.NotChecked, Unchecked{What: "copies", Why: "no_answer"})
}

func TestOfCopies(t *testing.T) {
	at := time.Unix(9000, 0)
	got := ofCopies([]copies.Copy{
		{Name: "a", State: copies.Restarted, StartedAt: at.Add(-time.Minute)}, {Name: "b", State: copies.Restarted, StartedAt: at}, {Name: "c", State: copies.Running},
	})
	assert.Equal(t, []Attention{{Kind: copyRestarted, Tab: "health", Count: 2, Name: "b", At: &at, Others: 1}}, got)
}

func TestOfMail(t *testing.T) {
	early, late := time.Unix(1, 0), time.Unix(2, 0)
	failed := []deliveryapi.ReasonCount{{Value: "no_answer", Name: "x", Count: 50, NewestAt: early}, {Count: 2, NewestAt: late}}
	assert.Empty(t, ofMail(deliveryapi.Trouble{MailServer: "ready", Waiting: 3}))
	assert.Empty(t, ofMail(deliveryapi.Trouble{MailServer: "none"}), "nothing waits for it")
	for _, server := range []string{"off", "none"} {
		assert.Equal(t, []Attention{{Kind: mailNone, Tab: "deliveries", Count: 3, KeptDays: 7, MailServer: server}}, ofMail(deliveryapi.Trouble{MailServer: server, Waiting: 3}))
	}
	got := ofMail(deliveryapi.Trouble{MailServer: "not_answering", Waiting: 58, MostTries: 5, Emails: failed, Channels: failed[1:]})
	require.Len(t, got, 3)
	assert.Equal(t, Attention{Kind: emailsFailed, Tab: "deliveries", Count: 52, At: &late, Reason: "no_answer", ReasonName: "x"}, got[1])
	assert.Equal(t, 2, got[2].Count)
}

func TestHealth(t *testing.T) {
	var got Health
	ask(t, config(metrics(t), http.DefaultClient), "health?at=24h", &got)
	assert.Equal(t, "on", got.Metrics)
	require.Len(t, got.Copies, 1)
	assert.Equal(t, copies.Full, got.Copies[0].State)
	states := map[string]string{}
	for _, s := range got.Systems {
		states[s.Name] = s.State
	}
	assert.Equal(t, map[string]string{"database": answers, "query": notSetUp, "object_storage": notAnswering, "idp": notSetUp, "renderer": notSetUp}, states)
	assert.False(t, got.Sites.Recording)
	assert.Empty(t, got.Sites.Copies)

	ask(t, config("", &http.Client{Transport: dead{}}), "health", &got)
	assert.Equal(t, "off", got.Metrics)
	ask(t, config("http://metrics.example", &http.Client{Transport: dead{}}), "health", &got)
	assert.Equal(t, "no_answer", got.Metrics)
	code, _ := ask(t, config("", nil), "health?at=2h", nil)
	assert.Equal(t, http.StatusBadRequest, code)
}

func TestCopyHistory(t *testing.T) {
	c := config(metrics(t), http.DefaultClient)
	var got CopyHistory
	ask(t, c, "health/copies/platform-a?at=1h", &got)
	assert.Len(t, got.Steps, 12)
	for path, want := range map[string]int{"health/copies/nobody": 404, "health/copies/platform-a?at=x": 400} {
		code, _ := ask(t, c, path, nil)
		assert.Equal(t, want, code, path)
	}
	code, _ := ask(t, config("", &http.Client{Transport: dead{}}), "health/copies/a", nil)
	assert.Equal(t, 404, code)
	code, body := ask(t, config("http://metrics.example", &http.Client{Transport: dead{}}), "health/copies/a", nil)
	assert.Equal(t, 503, code)
	assert.NotContains(t, body, "metrics.example", "the address of the metrics server is not told")
}

func TestAPI(t *testing.T) {
	c := config(metrics(t), http.DefaultClient)
	var got Requests
	ask(t, c, "api?at=1h", &got)
	assert.Equal(t, int64(120), got.Now.Requests)
	assert.Len(t, got.Connections, 2)
	ask(t, c, "api?connection=store&endpoint="+url.QueryEscape("GET /v1"), &got)
	assert.Equal(t, "GET /v1", got.Endpoint.Key)
	code, _ := ask(t, c, "api?endpoint=x", nil)
	assert.Equal(t, 400, code)
	code, _ = ask(t, c, "api?at=2h", nil)
	assert.Equal(t, 400, code)

	var none map[string]any
	ask(t, config("", &http.Client{Transport: dead{}}), "api", &none)
	assert.Equal(t, map[string]any{"metrics": "off"}, none)
	code, _ = ask(t, config("http://metrics.example", &http.Client{Transport: dead{}}), "api", nil)
	assert.Equal(t, 503, code)
}

func TestUnknownConnection(t *testing.T) {
	at := time.Now()
	n := func(c apinumbers.Connection) *apinumbers.Numbers { return &apinumbers.Numbers{Connection: &c} }
	assert.True(t, unknown(n(apinumbers.Connection{Gone: true})))
	assert.False(t, unknown(n(apinumbers.Connection{})), "one without requests")
	assert.False(t, unknown(n(apinumbers.Connection{Gone: true, GoneAt: &at})))
	assert.False(t, unknown(&apinumbers.Numbers{}))
}

func TestRhythm(t *testing.T) {
	c := config(metrics(t), http.DefaultClient)
	var got Rhythm
	ask(t, c, "rhythm?of=came_in&tz=Europe/Berlin", &got)
	assert.Equal(t, "on", got.Metrics)
	assert.Len(t, got.Hours, 168)
	ask(t, c, "rhythm", &got)
	assert.Equal(t, "off", got.Metrics, "calls are not recorded")
	assert.Empty(t, got.Hours)
	for path, want := range map[string]int{"rhythm?of=x": 400, "rhythm?tz=Nowhere": 400} {
		code, _ := ask(t, c, path, nil)
		assert.Equal(t, want, code, path)
	}
	ask(t, config("", &http.Client{Transport: dead{}}), "rhythm?of=came_in", &got)
	assert.Equal(t, "off", got.Metrics)
	code, _ := ask(t, config("http://metrics.example", &http.Client{Transport: dead{}}), "rhythm?of=came_in", nil)
	assert.Equal(t, 503, code)
}

func counts(n int64, bucket int) sitetraffic.Counts {
	var c sitetraffic.Counts
	c.Classes[0], c.Classes[3], c.Buckets[bucket] = n-1, 1, n
	return c
}

func TestByCopy(t *testing.T) {
	traffic := map[string]sitetraffic.Counts{"a:8080": counts(300, 3), "b:8080": counts(200, 3), "c:8080": counts(100, 8), "gone:8080": counts(40, 3), "idle:8080": {}}
	all := []copies.Copy{{Name: "pod-a", Host: "a"}, {Name: "b"}, {Name: "c", Host: "c"}, {Name: "idle"}}
	got, earlier := byCopy(traffic, running(on, all, nil))
	require.Len(t, got, 3)
	assert.Equal(t, "pod-a", got[0].Name)
	assert.Equal(t, int64(1), got[0].ServerErrors)
	assert.Equal(t, []bool{false, false, true}, []bool{got[0].Slow, got[1].Slow, got[2].Slow})
	assert.Equal(t, int64(40), earlier.Requests)

	got, earlier = byCopy(traffic, running(off, nil, []string{"a:8080", "b:8080"}))
	assert.Len(t, got, 2)
	assert.Equal(t, int64(140), earlier.Requests)
	_, earlier = byCopy(map[string]sitetraffic.Counts{}, running(on, nil, nil))
	assert.Nil(t, earlier)
}

// Two copies on one machine are told apart by the name each counts under.
func TestByCopy_SeveralOnOneMachine(t *testing.T) {
	traffic := map[string]sitetraffic.Counts{"a:8080": counts(300, 3), "a:8081": counts(200, 3), "a:8082": counts(40, 3), "b:8080": counts(100, 3)}
	all := []copies.Copy{{Name: "metrics:9464", Host: "a"}, {Name: "metrics:9465", Host: "a"}, {Name: "pod-b", Host: "b"}}
	got, earlier := byCopy(traffic, running(on, all, []string{"a:8080", "a:8081"}))
	requests := map[string]int64{}
	for _, c := range got {
		requests[c.Name] = c.Requests
	}
	assert.Equal(t, map[string]int64{"a:8080": 300, "a:8081": 200, "pod-b": 100}, requests)
	require.NotNil(t, earlier)
	assert.Equal(t, int64(40), earlier.Requests)
}

func TestMCP_NothingRecorded(t *testing.T) {
	var got Activity
	ask(t, config("", nil), "mcp", &got)
	assert.False(t, got.Recording)
	assert.Equal(t, 61, got.Tools)
	code, _ := ask(t, config("", nil), "mcp?at=2025-01-01..", nil)
	assert.Equal(t, 400, code)
}
