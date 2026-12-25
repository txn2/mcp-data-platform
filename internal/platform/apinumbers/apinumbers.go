// Package apinumbers counts the requests the platform sends to connected APIs
// (#3436): for all connections, one connection, or one endpoint of it. The
// numbers come from the metrics server.
package apinumbers

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/platform/promread"
	"github.com/txn2/mcp-data-platform/internal/platform/promread/promexpr"
)

const (
	sent     = "apigateway_outbound_total"
	took     = "apigateway_outbound_duration_seconds_bucket"
	received = "apigateway_inbound_requests_total"
	// alive is measured by every running copy of the platform.
	alive = "mcp_platform_config_info"

	labelConnection = "connection"
	labelAnswer     = "http_status_class"
	labelOperation  = "operation_id"
	labelMethod     = "method"
	labelPersona    = "persona"
	labelIdentity   = "identity"

	unknown = "unknown"
	// questions bounds how many are asked at once.
	questions = 6
)

// Answers is how requests ended.
type Answers struct {
	Requests int64 `json:"requests" example:"5120"`
	// Answered had an answer from 200 to 399, Refused one from 400 to 499 and
	// FailedThere one from 500 to 599. NoAnswer had none in time, or there was
	// no connection.
	Answered    int64 `json:"answered" example:"5061"`
	Refused     int64 `json:"refused" example:"21"`
	FailedThere int64 `json:"failed_there" example:"30"`
	NoAnswer    int64 `json:"no_answer" example:"8"`
}

func (a *Answers) add(class string, n int64) {
	a.Requests += n
	switch class {
	case "4xx":
		a.Refused += n
	case "5xx":
		a.FailedThere += n
	case "1xx", "2xx", "3xx":
		a.Answered += n
	default:
		a.NoAnswer += n
	}
}

// Times are what half, 19 of 20 and 99 of 100 answers took less than, missing
// when there was nothing to time.
type Times struct {
	HalfMS     *float64 `json:"half_ms,omitempty" example:"165"`
	NineteenMS *float64 `json:"p95_ms,omitempty" example:"760"`
	NinetyNine *float64 `json:"p99_ms,omitempty" example:"1820"`
}

// The shares of the answers that Times tells about.
const (
	shareHalf       = 0.5
	shareNineteen   = 0.95
	shareNinetyNine = 0.99
)

// timed are the shares with where each is kept.
var timed = []struct {
	share float64
	of    func(*Times) **float64
}{
	{shareHalf, func(t *Times) **float64 { return &t.HalfMS }},
	{shareNineteen, func(t *Times) **float64 { return &t.NineteenMS }},
	{shareNinetyNine, func(t *Times) **float64 { return &t.NinetyNine }},
}

// Figures are the numbers of a time.
type Figures struct {
	Answers
	Times
	// CameIn are the requests of programs that use the platform to reach an
	// API, missing for one connection.
	CameIn *int64 `json:"came_in,omitempty" example:"3310"`
}

// Step is one step of the time.
type Step struct {
	At time.Time `json:"at"`
	// Measured is false for a step the metrics server knows nothing about.
	Measured bool `json:"measured"`
	Answers
	Times
}

// Connection is a connection to an API.
type Connection struct {
	Name        string `json:"name" example:"store-system"`
	Kind        string `json:"kind,omitempty" example:"api"`
	Description string `json:"description,omitempty" example:"Orders and stock of all stores"`
	// Gone is a connection that is no longer set up, and GoneAt when it was
	// deleted, where the Change log knows it.
	Gone   bool       `json:"gone"`
	GoneAt *time.Time `json:"gone_at,omitempty"`
	Answers
}

// Endpoint is an operation of a connection.
type Endpoint struct {
	// Key names the endpoint in an address: "GET /v1/orders/{id}". It is
	// "other" for requests the API catalog has no operation for, and
	// "not-measured" for those sent before the platform counted by endpoint.
	Key       string `json:"key" example:"GET /v1/orders/{id}"`
	Method    string `json:"method,omitempty" example:"GET"`
	Path      string `json:"path,omitempty" example:"/v1/orders/{id}"`
	Operation string `json:"operation,omitempty" example:"getOrder"`
	Answers
}

// Endpoints that are none of the API catalog.
const (
	Other       = "other"
	NotMeasured = "not-measured"
)

// Caller is who caused requests.
type Caller struct {
	// Kind is key for an API key, people for everyone who signed in, script,
	// or unknown.
	Kind string `json:"kind" example:"key" enums:"key,people,script,unknown"`
	// Name is the name of the key.
	Name string `json:"name,omitempty" example:"nightly-export"`
	Answers
}

// Persona is a persona requests were sent under, empty when it is not known.
type Persona struct {
	Name string `json:"name" example:"analyst"`
	Answers
}

// Numbers is everything about the requests of a time.
type Numbers struct {
	period.Period
	Now Figures `json:"now"`
	// Before is the same length of time before, missing when nothing was
	// measured then.
	Before *Figures `json:"before,omitempty"`
	Steps  []Step   `json:"steps"`
	// Connections are all that are set up, and deleted ones that had requests.
	// They are left out for one connection.
	Connections []Connection `json:"connections,omitempty"`
	// Connection is the one that was asked for, and Endpoint the one endpoint.
	Connection *Connection `json:"connection,omitempty"`
	Endpoint   *Endpoint   `json:"endpoint,omitempty"`
	// Endpoints are those of one connection that had requests, and Callers who
	// used one endpoint.
	Endpoints []Endpoint `json:"endpoints,omitempty"`
	Callers   []Caller   `json:"callers,omitempty"`
	Personas  []Persona  `json:"personas"`
	// KeptDays is how far back the metrics server goes, missing when it does
	// not say.
	KeptDays *int `json:"kept_days,omitempty" example:"30"`
}

// Operation is an operation of a connection, as its API catalog has it.
type Operation struct{ ID, Method, Path string }

// Reader reads the numbers.
type Reader struct {
	Server *promread.Server
	// Connections are the connections to APIs that are set up.
	Connections func(ctx context.Context) []Connection
	// Operations are those of a connection.
	Operations func(connection string) []Operation
	// Deleted is when connections were deleted, by name.
	Deleted func(ctx context.Context, names []string) (map[string]time.Time, error)
}

// Of is what is counted: everything, one connection, or an endpoint of it.
type Of struct{ Connection, Endpoint string }

// Numbers reads the numbers of a time.
func (r *Reader) Numbers(ctx context.Context, p period.Period, of Of) (*Numbers, error) {
	q := &question{Reader: r, p: p, of: of, out: &Numbers{Period: p, Personas: []Persona{}}}
	q.prepare()
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(questions)
	for _, read := range q.reads() {
		g.Go(func() error { return read(gctx) })
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the numbers of the APIs: %w", err)
	}
	return q.out, q.connections(ctx)
}

// question is one reading. Its parts write to fields of their own.
type question struct {
	*Reader
	p       period.Period
	of      Of
	matches []promread.Match
	ops     []Operation
	rows    []promread.Sample
	mu      sync.Mutex
	out     *Numbers
}

func (q *question) prepare() {
	if q.of.Connection == "" {
		return
	}
	q.matches = []promread.Match{{Label: labelConnection, Value: q.of.Connection}}
	if q.Operations != nil {
		q.ops = q.Operations(q.of.Connection)
	}
	if q.of.Endpoint == "" {
		return
	}
	e, matches := q.endpoint(q.of.Endpoint)
	q.out.Endpoint, q.matches = &e, append(q.matches, matches...)
}

// endpoint finds the operation a key names. The key of an operation that is no
// longer in the API catalog holds its id.
func (q *question) endpoint(key string) (Endpoint, []promread.Match) {
	switch key {
	case Other:
		return Endpoint{Key: key}, []promread.Match{{Label: labelOperation, Value: unknown}}
	case NotMeasured:
		return Endpoint{Key: key}, []promread.Match{{Label: labelOperation, Value: ""}}
	}
	method, path, _ := strings.Cut(key, " ")
	e := Endpoint{Key: key, Method: method, Operation: path}
	for _, op := range q.ops {
		if op.Method == method && op.Path == path {
			e.Operation, e.Path = op.ID, op.Path
			break
		}
	}
	return e, []promread.Match{{Label: labelOperation, Value: e.Operation}, {Label: labelMethod, Value: method}}
}

func (q *question) reads() []func(context.Context) error {
	out := []func(context.Context) error{
		q.steps, q.measured, q.parts, q.personas, q.before,
		func(ctx context.Context) error {
			if days, ok := q.Server.KeptDays(ctx); ok {
				q.out.KeptDays = &days
			}
			return nil
		},
	}
	if q.of.Connection == "" {
		return append(out, q.cameIn)
	}
	for _, t := range timed {
		out = append(out, func(ctx context.Context) error { return q.times(ctx, t.share, t.of) })
	}
	return out
}

func (q *question) selector(metric string) string { return promread.Named(metric, q.matches...) }

// whole asks for a number of the whole time, or of the time before.
func (q *question) whole(ctx context.Context, before bool, ask func(over time.Duration) string) ([]promread.Sample, error) {
	from, to := q.p.From, q.p.To
	if before {
		from, to = q.p.BeforeFrom, q.p.BeforeTo
	}
	return q.Server.At(ctx, ask(to.Sub(from)), to)
}

func (q *question) steps(ctx context.Context) error {
	lines, err := q.Server.Steps(ctx, q.p, func(step time.Duration) string {
		return promexpr.Counted(q.selector(sent), step, labelAnswer)
	})
	if err != nil {
		return err
	}
	answers := make([]Answers, len(q.p.Starts))
	for _, line := range lines {
		for i, at := range line.Points {
			answers[i].add(line.Labels[labelAnswer], whole(at.Value))
		}
	}
	q.step(func(i int, s *Step) { s.Answers = answers[i] })
	return nil
}

// measured finds the steps in which no copy of the platform was measured.
func (q *question) measured(ctx context.Context) error {
	lines, err := q.Server.Steps(ctx, q.p, func(step time.Duration) string { return promexpr.Seen(alive, step) })
	if err != nil {
		return err
	}
	seen := make([]bool, len(q.p.Starts))
	for _, line := range lines {
		for i, at := range line.Points {
			seen[i] = seen[i] || at.Value > 0
		}
	}
	q.step(func(i int, s *Step) { s.Measured = seen[i] })
	return nil
}

func (q *question) times(ctx context.Context, share float64, of func(*Times) **float64) error {
	lines, err := q.Server.Steps(ctx, q.p, func(step time.Duration) string {
		return promexpr.Quantile(share, q.selector(took), step)
	})
	if err != nil {
		return err
	}
	for _, line := range lines {
		q.step(func(i int, s *Step) { *of(&s.Times) = ms(line.Points[i].Value) })
	}
	got, err := q.whole(ctx, false, func(over time.Duration) string { return promexpr.Quantile(share, q.selector(took), over) })
	if err != nil {
		return err
	}
	for _, one := range got {
		q.now(func(f *Figures) { *of(&f.Times) = ms(one.Value) })
	}
	return nil
}

// parts counts the requests by connection, by endpoint or by who asked. The
// numbers of the whole are their sum, so that a list always adds up to it.
func (q *question) parts(ctx context.Context) error {
	by := []string{labelConnection, labelAnswer}
	switch {
	case q.of.Endpoint != "":
		by = []string{labelIdentity, labelAnswer}
	case q.of.Connection != "":
		by = []string{labelOperation, labelMethod, labelAnswer}
	}
	got, err := q.whole(ctx, false, func(over time.Duration) string { return promexpr.Counted(q.selector(sent), over, by...) })
	if err != nil {
		return err
	}
	var all Answers
	for _, one := range got {
		all.add(one.Labels[labelAnswer], whole(one.Value))
	}
	q.now(func(f *Figures) { f.Answers = all })
	switch {
	case q.of.Endpoint != "":
		q.out.Endpoint.Answers, q.out.Callers = all, callers(got)
	case q.of.Connection != "":
		q.out.Endpoints = q.endpoints(got)
	default:
		q.rows = got
	}
	return nil
}

func (q *question) personas(ctx context.Context) error {
	got, err := q.whole(ctx, false, func(over time.Duration) string {
		return promexpr.Counted(q.selector(sent), over, labelPersona, labelAnswer)
	})
	if err != nil {
		return err
	}
	q.out.Personas = grouped(got, func(l promread.Labels) string { return known(l[labelPersona]) }, func(name string, a Answers) Persona {
		return Persona{Name: name, Answers: a}
	}, func(p Persona) int64 { return p.Requests })
	return nil
}

func (q *question) cameIn(ctx context.Context) error {
	n, err := q.received(ctx, false)
	if err != nil {
		return err
	}
	q.now(func(f *Figures) { f.CameIn = n })
	return nil
}

// received counts the requests of programs in the time, or in the time before.
func (q *question) received(ctx context.Context, before bool) (*int64, error) {
	got, err := q.whole(ctx, before, func(over time.Duration) string { return promexpr.Counted(received, over) })
	if err != nil {
		return nil, err
	}
	var n int64
	for _, one := range got {
		n += whole(one.Value)
	}
	return &n, nil
}

// ms is seconds as milliseconds, nil for nothing.
func ms(v float64) *float64 {
	if math.IsNaN(v) {
		return nil
	}
	v *= float64(time.Second / time.Millisecond)
	return &v
}

func whole(v float64) int64 {
	if math.IsNaN(v) || v < 0 {
		return 0
	}
	return int64(math.Round(v))
}

func known(label string) string {
	if label == unknown {
		return ""
	}
	return label
}

// grouped adds up the answers of each group, the largest first.
func grouped[T any](from []promread.Sample, key func(promread.Labels) string, item func(string, Answers) T, size func(T) int64) []T {
	sums := map[string]*Answers{}
	for _, one := range from {
		k := key(one.Labels)
		if sums[k] == nil {
			sums[k] = &Answers{}
		}
		sums[k].add(one.Labels[labelAnswer], whole(one.Value))
	}
	names := make([]string, 0, len(sums))
	for name, a := range sums {
		if a.Requests > 0 {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	out := make([]T, 0, len(names))
	for _, name := range names {
		out = append(out, item(name, *sums[name]))
	}
	slices.SortStableFunc(out, func(a, b T) int { return cmp.Compare(size(b), size(a)) })
	return out
}
