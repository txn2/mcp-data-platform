package copies

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

// pod is a copy as the metrics server measured it.
type pod struct {
	name, version string
	// started are its starts and seen the minutes it was measured in, counted
	// back from now.
	started     []time.Duration
	first, last int
	memory      float64
	limit       float64
}

type series struct {
	Metric map[string]string `json:"metric"`
	Value  []any             `json:"value,omitempty"`
	Values [][]any           `json:"values,omitempty"`
}

func point(at time.Time, v float64) []any {
	return []any{float64(at.Unix()), strconv.FormatFloat(v, 'f', -1, 64)}
}

// metrics is a metrics server that measured pods.
func metrics(t *testing.T, pods ...pod) *promread.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, r.ParseForm())
		q := r.Form.Get("query")
		out := make([]series, 0, len(pods))
		for _, p := range pods {
			out = append(out, p.answer(r.URL.Path, q)...)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"result": out}})
	}))
	t.Cleanup(srv.Close)
	return &promread.Server{URL: srv.URL, Client: srv.Client()}
}

func (p pod) answer(path, q string) []series {
	labels := func(name string, more ...string) map[string]string {
		l := map[string]string{"job": "platform", "instance": "10.0.0." + p.name + ":9090", "pod": "platform-" + p.name}
		if name != "" {
			l["__name__"] = name
		}
		for i := 0; i < len(more); i += 2 {
			l[more[i]] = more[i+1]
		}
		return l
	}
	if strings.HasSuffix(path, "/query") {
		if p.last > 0 {
			return nil
		}
		if strings.HasPrefix(q, "rate(") {
			return []series{{Metric: labels(""), Value: point(now, 0.4)}}
		}
		out := []series{
			{Metric: labels(used), Value: point(now, p.memory)},
			{Metric: labels(busy), Value: point(now, 3)},
			{Metric: labels(started), Value: point(now, float64(now.Add(-p.started[len(p.started)-1]).Unix()))},
		}
		if p.limit > 0 {
			out = append(out, series{Metric: labels(allowed), Value: point(now, p.limit)})
		}
		return out
	}
	line := func(m map[string]string, v func(at time.Time) float64) series {
		s := series{Metric: m}
		for i := p.first; i >= p.last; i-- {
			at := now.Add(-time.Duration(i) * time.Minute)
			s.Values = append(s.Values, point(at, v(at)))
		}
		return s
	}
	switch {
	case strings.HasPrefix(q, started):
		return []series{line(labels(started), func(at time.Time) float64 {
			began := now.Add(-p.started[0])
			for _, s := range p.started {
				if b := now.Add(-s); !b.After(at) {
					began = b
				}
			}
			return float64(began.Unix())
		})}
	case strings.HasPrefix(q, about):
		var out []series
		for v := range strings.SplitSeq(p.version, ",") {
			out = append(out, line(labels(about, "service_version", v, "service_instance_id", "platform-"+p.name), func(time.Time) float64 { return 1 }))
		}
		return out
	default:
		return []series{line(labels(alive), func(time.Time) float64 { return 1 })}
	}
}

func old(name, version string) pod {
	return pod{name: name, version: version, started: []time.Duration{50 * time.Hour}, first: 45, memory: 5e8, limit: 2e9}
}

func states(t *testing.T, pods ...pod) map[string]string {
	t.Helper()
	got, err := (&Reader{Server: metrics(t, pods...)}).Now(context.Background(), now)
	require.NoError(t, err)
	out := map[string]string{}
	for _, c := range got {
		out[c.Name] = c.State
	}
	return out
}

func TestNow_WhatNeedsAttention(t *testing.T) {
	gone := old("a", "v1")
	gone.last = 7
	fresh := pod{name: "b", version: "v1", started: []time.Duration{6 * time.Minute}, first: 5, memory: 1e8}
	again := pod{name: "c", version: "v1", started: []time.Duration{50 * time.Hour, 6 * time.Minute}, first: 45, memory: 1e8}
	inPlace := again
	inPlace.version = "v1,v2"
	updated := fresh
	updated.version = "v2"
	full := old("d", "v1")
	full.memory = 1.9e9

	for name, tc := range map[string]struct {
		pods []pod
		want map[string]string
	}{
		"another copy took its place": {[]pod{gone, fresh, old("e", "v1")}, map[string]string{"platform-b": Restarted, "platform-e": Running}},
		"the same copy began again":   {[]pod{again}, map[string]string{"platform-c": Restarted}},
		"an update":                   {[]pod{gone, updated}, map[string]string{"platform-b": Running}},
		"an update in place":          {[]pod{inPlace}, map[string]string{"platform-c": Running}},
		"one more copy":               {[]pod{old("e", "v1"), fresh}, map[string]string{"platform-e": Running, "platform-b": Running}},
		"memory almost full":          {[]pod{full}, map[string]string{"platform-d": Full}},
		"none reports":                {nil, map[string]string{}},
	} {
		t.Run(name, func(t *testing.T) { assert.Equal(t, tc.want, states(t, tc.pods...)) })
	}
}

func TestNow_OneCopy(t *testing.T) {
	full := old("z", "v1")
	full.memory = 1.9e9
	got, err := (&Reader{Server: metrics(t, old("a", "v1.199.0"), full)}).Now(context.Background(), now)
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "platform-z", got[0].Name, "the one that needs attention stands first")
	c := got[1]
	assert.Equal(t, "v1.199.0", c.Version)
	assert.Equal(t, "platform-a", c.Host)
	assert.Equal(t, int64(5e8), c.Memory)
	assert.Equal(t, int64(2e9), *c.MemoryLimit)
	assert.Nil(t, c.CPULimit)
	assert.InDelta(t, 0.4, c.CPU, 0.001)
	assert.Equal(t, 3, c.Busy)
	assert.Equal(t, now.Add(-50*time.Hour), c.StartedAt)
}

func TestHistory(t *testing.T) {
	p, err := period.Of("1h", time.UTC, now)
	require.NoError(t, err)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, r.ParseForm())
		q := r.Form.Get("query")
		assert.Contains(t, q, `{pod="a\"b"}`)
		v := 0.5
		if strings.Contains(q, used) {
			v = 7e8
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"result": []series{{
			Metric: map[string]string{}, Values: [][]any{point(p.Starts[3].Add(5*time.Minute), v)},
		}}}})
	}))
	defer srv.Close()
	got, err := (&Reader{Server: &promread.Server{URL: srv.URL, Client: srv.Client()}}).History(context.Background(), p, `a"b`)
	require.NoError(t, err)
	require.Len(t, got, 12)
	assert.Nil(t, got[2].Memory, "it did not run yet")
	assert.Equal(t, int64(7e8), *got[3].Memory)
	assert.InDelta(t, 0.5, *got[3].CPU, 0.001)
}

func TestNow_ServerDoesNotAnswer(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	r := &Reader{Server: &promread.Server{URL: srv.URL, Client: srv.Client()}}
	_, err := r.Now(context.Background(), now)
	require.Error(t, err)
	p, err := period.Of("1h", time.UTC, now)
	require.NoError(t, err)
	_, err = r.History(context.Background(), p, "a")
	require.Error(t, err)
}
