// Package promread asks the metrics server (Prometheus) for the numbers of the
// Dashboard: requests to connected APIs (#3436) and the running copies of the
// platform (#3437).
package promread

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultURL is where the metrics server of the project's own deployment is.
const DefaultURL = "http://mcp-data-platform-prometheus:9090"

const (
	timeout = 20 * time.Second
	// maxAnswer bounds one answer. A chart asks for at most a few hundred
	// series.
	maxAnswer = 32 << 20
	floatBits = 64
	// secondDigits is how many digits a time has after its seconds.
	secondDigits = 3
	hoursPerDay  = 24.0
	daysPerWeek  = 7
	daysPerYear  = 365
)

// ErrNone is a platform without a metrics server: none is named in its
// configuration, and there is none at the usual address.
var ErrNone = errors.New("this platform has no metrics server")

// Server is a metrics server.
type Server struct {
	// URL is empty where the configuration names none.
	URL            string
	User, Password string
	Client         *http.Client
	// Timeout bounds one question, zero for the usual.
	Timeout time.Duration
}

// Labels are the labels of a series.
type Labels map[string]string

// Sample is the value of a series at one time.
type Sample struct {
	Labels Labels
	Value  float64
}

// Point is a value and when it was.
type Point struct {
	At    time.Time
	Value float64
}

// Series is the values of a series over a time.
type Series struct {
	Labels Labels
	Points []Point
}

type answer struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Data   struct {
		Result           []result `json:"result"`
		StorageRetention string   `json:"storageRetention"`
	} `json:"data"`
}

type result struct {
	Metric Labels     `json:"metric"`
	Value  rawPoint   `json:"value"`
	Values []rawPoint `json:"values"`
}

// rawPoint is [seconds, "value"].
type rawPoint [2]any

func (p rawPoint) point() (Point, bool) {
	at, ok := p[0].(float64)
	text, isText := p[1].(string)
	if !ok || !isText {
		return Point{}, false
	}
	v, err := strconv.ParseFloat(text, floatBits)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return Point{}, false
	}
	return Point{At: time.UnixMilli(int64(at * 1000)).UTC(), Value: v}, true
}

// At asks for the value of every series at one time.
func (s *Server) At(ctx context.Context, query string, at time.Time) ([]Sample, error) {
	got, err := s.ask(ctx, "/api/v1/query", url.Values{"query": {query}, "time": {seconds(at)}})
	if err != nil {
		return nil, err
	}
	out := make([]Sample, 0, len(got.Data.Result))
	for _, r := range got.Data.Result {
		if p, ok := r.Value.point(); ok {
			out = append(out, Sample{Labels: r.Metric, Value: p.Value})
		}
	}
	return out, nil
}

// Over asks for the values of every series from a time to another.
func (s *Server) Over(ctx context.Context, query string, from, to time.Time, step time.Duration) ([]Series, error) {
	got, err := s.ask(ctx, "/api/v1/query_range", url.Values{
		"query": {query}, "start": {seconds(from)}, "end": {seconds(to)}, "step": {strconv.FormatFloat(step.Seconds(), 'f', -1, floatBits)},
	})
	if err != nil {
		return nil, err
	}
	out := make([]Series, 0, len(got.Data.Result))
	for _, r := range got.Data.Result {
		line := Series{Labels: r.Metric}
		for _, raw := range r.Values {
			if p, ok := raw.point(); ok {
				line.Points = append(line.Points, p)
			}
		}
		out = append(out, line)
	}
	return out, nil
}

// KeptDays is how far back the server goes, and false when it does not say: not
// every server that answers these questions does.
func (s *Server) KeptDays(ctx context.Context) (int, bool) {
	got, err := s.ask(ctx, "/api/v1/status/runtimeinfo", nil)
	if err != nil {
		return 0, false
	}
	return days(got.Data.StorageRetention)
}

// days reads "15d", "2w", "360h" or "15d or 50GB".
func days(text string) (int, bool) {
	units := map[string]float64{"h": 1 / hoursPerDay, "d": 1, "w": daysPerWeek, "y": daysPerYear}
	for part := range strings.SplitSeq(text, " or ") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		perDay, known := units[part[len(part)-1:]]
		n, err := strconv.ParseFloat(part[:len(part)-1], floatBits)
		if known && err == nil && n > 0 {
			return max(1, int(n*perDay)), true
		}
	}
	return 0, false
}

func seconds(t time.Time) string {
	return strconv.FormatFloat(float64(t.UnixMilli())/1000, 'f', secondDigits, floatBits)
}

func (s *Server) ask(ctx context.Context, path string, params url.Values) (*answer, error) {
	limit := s.Timeout
	if limit <= 0 {
		limit = timeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	base := s.URL
	if base == "" {
		base = DefaultURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(base, "/")+path, strings.NewReader(params.Encode()))
	if params == nil {
		req, err = http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(base, "/")+path, http.NoBody)
	}
	if err != nil {
		return nil, fmt.Errorf("the address of the metrics server is not valid: %w", err)
	}
	if params != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if s.User != "" || s.Password != "" {
		req.SetBasicAuth(s.User, s.Password)
	}
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, s.unreachable(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	return read(resp)
}

// unreachable is why the server gave no answer. Where the configuration names
// no server, there is simply none.
func (s *Server) unreachable(ctx context.Context, err error) error {
	if s.URL == "" && ctx.Err() == nil {
		return ErrNone
	}
	return fmt.Errorf("the metrics server did not answer: %w", err)
}

func read(resp *http.Response) (*answer, error) {
	var got answer
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return nil, fmt.Errorf("the answer of the metrics server broke off: %w", err)
	}
	if err := json.Unmarshal(body, &got); err != nil {
		return nil, fmt.Errorf("the metrics server answered %d with something that is not its format: %w", resp.StatusCode, err)
	}
	if resp.StatusCode != http.StatusOK || got.Status != "success" {
		return nil, fmt.Errorf("the metrics server refused the question with %d: %s", resp.StatusCode, got.Error)
	}
	return &got, nil
}
