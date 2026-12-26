package dashboardapi

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/opsobs"
	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/platform/copies"
	"github.com/txn2/mcp-data-platform/internal/platform/promread"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
)

func logged(r *http.Request, what string, err error) {
	slog.WarnContext(r.Context(), "dashboard: reading failed", "what", what, "error", logsan.SanitizeForLog(err.Error()))
}

// System is something the platform depends on.
type System struct {
	// Name is database, query, object_storage, idp or renderer.
	Name string `json:"name" example:"object_storage" enums:"database,query,object_storage,idp,renderer"`
	// State is answers, not_answering, or not_set_up.
	State string `json:"state" example:"answers" enums:"answers,not_answering,not_set_up"`
	// Since is when the copy that answers this request found it to answer, or
	// not to. It is at the earliest when that copy started.
	Since *time.Time `json:"since,omitempty"`
}

const (
	answers      = "answers"
	notAnswering = "not_answering"
	notSetUp     = "not_set_up"
)

// systems are what a platform can depend on, in the order they are shown.
var systems = []string{opsobs.DependencyDatabase, opsobs.DependencyQuery, opsobs.DependencyObjectStorage, opsobs.DependencyIDP, opsobs.DependencyRenderer}

func (c *Config) systems(ctx context.Context) []System {
	found := map[string]System{}
	for _, d := range c.Depends(ctx) {
		s := System{Name: d.Name, State: answers, Since: &d.Since}
		if !d.Up {
			s.State = notAnswering
		}
		found[d.Name] = s
	}
	out := make([]System, 0, len(systems))
	for _, name := range systems {
		s, ok := found[name]
		if !ok {
			s = System{Name: name, State: notSetUp}
		}
		out = append(out, s)
	}
	return out
}

// CopyTraffic is the requests to sites that a copy answered.
type CopyTraffic struct {
	// Name is the name of the copy, as in copies where it runs alone on its
	// machine, and otherwise the machine and the port it listens on.
	Name         string  `json:"name" example:"platform-7d9f8b6c54-x2k9p"`
	Requests     int64   `json:"requests" example:"3066"`
	ServerErrors int64   `json:"server_errors" example:"2"`
	HalfMS       float64 `json:"half_ms" example:"41"`
	NineteenMS   float64 `json:"p95_ms" example:"190"`
	NinetyNineMS float64 `json:"p99_ms" example:"640"`
	// Slow marks the slowest copy when 19 of 20 of its answers take at least
	// twice as long as those of the others.
	Slow bool `json:"slow"`
}

// Sites is the requests to sites in a time.
type Sites struct {
	// Recording is false where they are not counted.
	Recording bool          `json:"recording"`
	Copies    []CopyTraffic `json:"copies"`
	// Earlier is what copies answered that no longer run, missing when there
	// was none.
	Earlier *CopyTraffic `json:"earlier,omitempty"`
}

// Health is the running copies and what they depend on.
type Health struct {
	period.Period
	Systems []System `json:"systems"`
	// Metrics is off where the platform has no metrics server, and no_answer
	// when it did not answer. Then nothing is known about the copies.
	Metrics string        `json:"metrics" example:"on" enums:"on,off,no_answer"`
	Copies  []copies.Copy `json:"copies"`
	Sites   Sites         `json:"sites"`
}

const noAnswer = "no_answer"

// health handles GET /api/v1/admin/dashboard/health.
//
// @Summary      Read how the running copies of the platform are
// @Description  What the platform depends on and whether it answers, every running copy with what it uses and may use, those that need attention first, and the requests to sites each copy answered in a time. at counts for the sites only.
// @Tags         System
// @Produce      json
// @Param        at  query  string  false  "1h, 6h, 24h, 7d (default), 30d, 90d or days such as 2026-12-01..2026-12-05"
// @Param        tz  query  string  false  "Time zone of the days"
// @Success      200  {object}  Health
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/dashboard/health [get]
func (c *Config) health(w http.ResponseWriter, r *http.Request) {
	const what = "the health of the platform"
	now := time.Now()
	p, err := period.Read(r, usual, now, times...)
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	out := Health{Period: p, Metrics: on}
	var traffic siteTraffic
	g, ctx := errgroup.WithContext(r.Context())
	g.Go(func() error { out.Systems = c.systems(ctx); return nil })
	g.Go(func() error {
		out.Metrics, out.Copies = c.copies(r, now)
		return nil
	})
	g.Go(func() (err error) { traffic, err = c.traffic(ctx, p, now); return err })
	if err := g.Wait(); err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	out.Sites.Recording = traffic.recording
	out.Sites.Copies, out.Sites.Earlier = byCopy(traffic.by, running(out.Metrics, out.Copies, traffic.ran))
	httpjson.WriteJSON(w, http.StatusOK, out)
}

func (c *Config) copies(r *http.Request, now time.Time) (string, []copies.Copy) {
	got, err := c.Copies.Now(r.Context(), now)
	switch {
	case errors.Is(err, promread.ErrNone):
		return off, []copies.Copy{}
	case err != nil:
		logged(r, "the running copies", err)
		return noAnswer, []copies.Copy{}
	}
	return on, got
}

// siteTraffic is the requests to sites by the name each copy counts them
// under, and the names that counted in this hour.
type siteTraffic struct {
	recording bool
	by        map[string]sitetraffic.Counts
	ran       []string
}

// traffic reads the requests to sites. An hour is counted by the minute, and
// anything longer than a day by the hour.
func (c *Config) traffic(ctx context.Context, p period.Period, now time.Time) (siteTraffic, error) {
	if c.Traffic == nil {
		return siteTraffic{}, nil
	}
	grain := sitetraffic.GrainHour
	if p.Step != "hour" && p.Step != "day" {
		grain = sitetraffic.GrainMinute
	}
	by, _, err := c.Traffic.ReplicasWithin(ctx, grain, p.From, p.To)
	if err != nil {
		return siteTraffic{}, fmt.Errorf("reading the requests to sites: %w", err)
	}
	ran, err := c.Traffic.Ran(ctx, now)
	if err != nil {
		return siteTraffic{}, fmt.Errorf("reading which copies ran: %w", err)
	}
	return siteTraffic{recording: c.Counting(), by: by, ran: ran}, nil
}

// running maps the name a copy counts its traffic under to the one it has on
// the page. Without the metrics server a copy is one that marked this hour, and
// so is one of several on a machine: only the machine is known of both names,
// so each keeps the name it counts under.
func running(metrics string, all []copies.Copy, ran []string) func(instance string) (string, bool) {
	own := func(instance string) (string, bool) { return instance, slices.Contains(ran, instance) }
	if metrics != on {
		return own
	}
	names, copiesOf := map[string]string{}, map[string]int{}
	for _, c := range all {
		host := cmp.Or(c.Host, c.Name)
		names[host] = c.Name
		copiesOf[host]++
	}
	return func(instance string) (string, bool) {
		host, _, err := net.SplitHostPort(instance)
		if err != nil {
			host = instance
		}
		if copiesOf[host] > 1 {
			return own(instance)
		}
		name, ok := names[host]
		return name, ok
	}
}

func trafficOf(name string, counts sitetraffic.Counts) CopyTraffic {
	t := sitetraffic.TotalsOf(counts)
	return CopyTraffic{Name: name, Requests: t.Requests, ServerErrors: t.Classes["5xx"], HalfMS: t.P50, NineteenMS: t.P95, NinetyNineMS: t.P99}
}

func byCopy(traffic map[string]sitetraffic.Counts, named func(string) (string, bool)) (present []CopyTraffic, earlier *CopyTraffic) {
	out := []CopyTraffic{}
	var gone sitetraffic.Counts
	for instance, counts := range traffic {
		if counts.Total() == 0 {
			continue
		}
		name, runs := named(instance)
		if !runs {
			gone.Add(counts)
			continue
		}
		out = append(out, trafficOf(name, counts))
	}
	slices.SortFunc(out, func(a, b CopyTraffic) int {
		return cmp.Or(cmp.Compare(b.Requests, a.Requests), cmp.Compare(a.Name, b.Name))
	})
	markSlow(out)
	if gone.Total() == 0 {
		return out, nil
	}
	stopped := trafficOf("", gone)
	return out, &stopped
}

// markSlow marks the slowest copy when it takes twice as long as the others.
func markSlow(all []CopyTraffic) {
	const (
		twice = 2
		// few requests say nothing about a copy.
		enough = 20
	)
	if len(all) < twice {
		return
	}
	slowest := 0
	for i := range all {
		if all[i].NineteenMS > all[slowest].NineteenMS {
			slowest = i
		}
	}
	others := make([]float64, 0, len(all))
	for i := range all {
		if i != slowest {
			others = append(others, all[i].NineteenMS)
		}
	}
	slices.Sort(others)
	middle := others[len(others)/twice]
	all[slowest].Slow = all[slowest].Requests >= enough && middle > 0 && all[slowest].NineteenMS >= twice*middle
}

// CopyHistory is what a copy used in a time.
type CopyHistory struct {
	period.Period
	Name  string        `json:"name" example:"platform-7d9f8b6c54-x2k9p"`
	Steps []copies.Step `json:"steps"`
}

// copyHistory handles GET /api/v1/admin/dashboard/health/copies/{name}.
//
// @Summary      Read how a copy of the platform changed
// @Description  The memory and the processors one copy used in each step of a time. A step without numbers is one in which it did not run, or was not measured.
// @Tags         System
// @Produce      json
// @Param        name  path   string  true   "Name of the copy"
// @Param        at    query  string  false  "1h, 6h, 24h, 7d (default), 30d, 90d or days such as 2026-12-01..2026-12-05"
// @Param        tz    query  string  false  "Time zone of the days"
// @Success      200  {object}  CopyHistory
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/dashboard/health/copies/{name} [get]
func (c *Config) copyHistory(w http.ResponseWriter, r *http.Request) {
	const what = "how the copy changed"
	p, err := period.Read(r, usual, time.Now(), times...)
	if err != nil {
		listanswer.Failed(w, r, what, err)
		return
	}
	out := CopyHistory{Period: p, Name: r.PathValue("name")}
	out.Steps, err = c.Copies.History(r.Context(), p, out.Name)
	switch {
	case errors.Is(err, promread.ErrNone):
		httpjson.WriteError(w, http.StatusNotFound, "This platform has no metrics server, so nothing is known about its copies.")
	case err != nil:
		silent(w, r, what, err)
	case !slices.ContainsFunc(out.Steps, func(s copies.Step) bool { return s.Memory != nil || s.CPU != nil }):
		httpjson.WriteError(w, http.StatusNotFound, "Nothing was measured of this copy in this time.")
	default:
		httpjson.WriteJSON(w, http.StatusOK, out)
	}
}
