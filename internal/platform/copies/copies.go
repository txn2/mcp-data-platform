// Package copies tells about the running copies of the platform (#3437): since
// when each runs, what it may use and uses, and how that changed. The numbers
// come from the metrics server.
package copies

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/period"
	"github.com/txn2/mcp-data-platform/internal/platform/promread"
)

const (
	// alive is measured by every copy, and by nothing else.
	alive   = "mcp_platform_config_info"
	about   = "target_info"
	started = "process_start_time_seconds"
	used    = "process_resident_memory_bytes"
	allowed = "mcp_process_memory_limit_bytes"
	heap    = "go_memstats_heap_alloc_bytes"
	parts   = "go_goroutines"
	busy    = "mcp_inflight_tool_calls"
	cores   = "mcp_process_cpu_limit_cores"
	worked  = "process_cpu_seconds_total"

	// recent is how long a new start is worth a mark, and lookBack how far
	// before it the earlier copies are looked for.
	recent   = 10 * time.Minute
	lookBack = 45 * time.Minute
	// settled is how long a version must have run before a new copy of it counts
	// as a restart. In an update every copy is new.
	settled = 20 * time.Minute
	// almostFull is the share of the memory from which a copy needs attention.
	almostFull = 0.9
)

// How a copy stands.
const (
	Running   = "running"
	Restarted = "restarted"
	Full      = "memory"
)

// Copy is a running copy of the platform.
type Copy struct {
	// Name is the name of the pod, else of the machine.
	Name string `json:"name" example:"platform-7d9f8b6c54-x2k9p"`
	// State is running, restarted within the last ten minutes with the version
	// that ran before, or memory when more than 90% of it is used.
	State   string `json:"state" example:"running" enums:"running,restarted,memory"`
	Version string `json:"version,omitempty" example:"v1.199.0"`
	// StartedAt is when it started.
	StartedAt time.Time `json:"started_at"`
	// CPU is how many processors it used over the last five minutes.
	CPU      float64  `json:"cpu" example:"0.4"`
	CPULimit *float64 `json:"cpu_limit,omitempty" example:"2"`
	Memory   int64    `json:"memory_bytes" example:"713031680"`
	// MemoryLimit is missing when none is set.
	MemoryLimit *int64 `json:"memory_limit_bytes,omitempty" example:"2147483648"`
	// Busy is how many calls it answers now.
	Busy int `json:"busy" example:"3"`
	// Heap and Goroutines are for support.
	Heap       int64 `json:"heap_bytes" example:"430000000"`
	Goroutines int   `json:"goroutines" example:"412"`

	// Host is the name of the machine, by which its site traffic is counted.
	Host string `json:"-"`
	key  string
}

// Step is what a copy used in one step of a time. A step without numbers is one
// in which it did not run or was not measured.
type Step struct {
	At     time.Time `json:"at"`
	CPU    *float64  `json:"cpu,omitempty" example:"0.4"`
	Memory *int64    `json:"memory_bytes,omitempty" example:"713031680"`
}

// Reader reads about the copies.
type Reader struct{ Server *promread.Server }

// key tells the series of one copy apart from those of another.
func key(l promread.Labels) string { return l["job"] + "\n" + l["instance"] + "\n" + l["pod"] }

func name(l promread.Labels) string { return cmp.Or(l["pod"], l["instance"]) }

// Now is every copy that runs, those that need attention first.
func (r *Reader) Now(ctx context.Context, now time.Time) ([]Copy, error) {
	var latest, load []promread.Sample
	var starts, versions, lives []promread.Series
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		latest, err = r.Server.At(gctx, `{__name__=~"`+strings.Join([]string{used, allowed, heap, parts, busy, cores, started}, "|")+`"} and on (job, instance, pod) (`+alive+` == 1)`, now)
		return err
	})
	g.Go(func() (err error) {
		load, err = r.Server.At(gctx, `rate(`+worked+`[5m]) and on (job, instance, pod) (`+alive+` == 1)`, now)
		return err
	})
	over := func(into *[]promread.Series, metric string) {
		g.Go(func() (err error) {
			*into, err = r.Server.Over(gctx, metric, now.Add(-lookBack), now, time.Minute)
			return err
		})
	}
	over(&starts, started+` and on (job, instance, pod) (`+alive+` == 1)`)
	over(&versions, about)
	over(&lives, alive+` == 1`)
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the running copies: %w", err)
	}
	copies := assemble(latest, load)
	history := past(starts, versions, lives)
	for i := range copies {
		history.judge(&copies[i], now)
	}
	slices.SortFunc(copies, func(a, b Copy) int {
		return cmp.Or(order(a.State)-order(b.State), cmp.Compare(a.Name, b.Name))
	})
	return copies, nil
}

func order(state string) int { return slices.Index([]string{Full, Restarted, Running}, state) }

func assemble(latest, load []promread.Sample) []Copy {
	found := map[string]*Copy{}
	of := func(l promread.Labels) *Copy {
		c := found[key(l)]
		if c == nil {
			c = &Copy{Name: name(l), key: key(l), State: Running}
			found[c.key] = c
		}
		return c
	}
	for _, s := range latest {
		of(s.Labels).set(s.Labels["__name__"], s.Value)
	}
	for _, s := range load {
		of(s.Labels).CPU = s.Value
	}
	out := make([]Copy, 0, len(found))
	for _, c := range found {
		out = append(out, *c)
	}
	return out
}

// set takes over what a metric says about a copy.
func (c *Copy) set(metric string, v float64) {
	switch metric {
	case used:
		c.Memory = int64(v)
	case allowed:
		c.MemoryLimit = new(int64(v))
	case heap:
		c.Heap = int64(v)
	case parts:
		c.Goroutines = int(v)
	case busy:
		c.Busy = max(0, int(v))
	case cores:
		c.CPULimit = new(v)
	case started:
		c.StartedAt = when(v)
	}
}

func when(seconds float64) time.Time { return time.UnixMilli(int64(seconds * 1000)).UTC() }

// history is what the last minutes say about every copy, also those that are gone.
type history struct {
	// version is the newest of a copy, and versions how many it had.
	version, host map[string]string
	versions      map[string]int
	starts        map[string][]time.Time
	first, last   map[string]time.Time
}

func past(starts, versions, lives []promread.Series) history {
	h := history{version: map[string]string{}, versions: map[string]int{}, host: map[string]string{}, starts: map[string][]time.Time{}, first: map[string]time.Time{}, last: map[string]time.Time{}}
	h.readVersions(versions)
	h.readStarts(starts)
	h.readLives(lives)
	return h
}

func (h history) readVersions(versions []promread.Series) {
	latest := map[string]time.Time{}
	for _, v := range versions {
		k := key(v.Labels)
		h.versions[k]++
		if len(v.Points) == 0 || v.Points[len(v.Points)-1].At.Before(latest[k]) {
			continue
		}
		latest[k] = v.Points[len(v.Points)-1].At
		h.version[k], h.host[k] = v.Labels["service_version"], v.Labels["service_instance_id"]
	}
}

func (h history) readStarts(starts []promread.Series) {
	for _, s := range starts {
		k := key(s.Labels)
		for _, p := range s.Points {
			at := when(p.Value)
			if !slices.ContainsFunc(h.starts[k], func(t time.Time) bool { return t.Sub(at).Abs() < time.Second }) {
				h.starts[k] = append(h.starts[k], at)
			}
		}
	}
}

func (h history) readLives(lives []promread.Series) {
	for _, l := range lives {
		k := key(l.Labels)
		if len(l.Points) == 0 {
			continue
		}
		if at := l.Points[0].At; h.first[k].IsZero() || at.Before(h.first[k]) {
			h.first[k] = at
		}
		if at := l.Points[len(l.Points)-1].At; at.After(h.last[k]) {
			h.last[k] = at
		}
	}
}

// judge says how a copy stands.
func (h history) judge(c *Copy, now time.Time) {
	c.Version, c.Host = h.version[c.key], h.host[c.key]
	switch {
	case c.MemoryLimit != nil && *c.MemoryLimit > 0 && float64(c.Memory) > almostFull*float64(*c.MemoryLimit):
		c.State = Full
	case !c.StartedAt.IsZero() && now.Sub(c.StartedAt) < recent && h.again(*c):
		c.State = Restarted
	}
}

// again reports whether a copy took the place of one with the same version: the
// same copy began again, or another one of a version that had run for a while
// ended.
func (h history) again(c Copy) bool {
	if len(h.starts[c.key]) > 1 {
		// Two versions under one name are an update.
		return h.versions[c.key] == 1
	}
	for k, last := range h.last {
		gone := k != c.key && last.Before(c.StartedAt.Add(recent)) && last.Before(h.last[c.key])
		if gone && h.version[k] == c.Version && last.Sub(h.first[k]) > settled {
			return true
		}
	}
	return false
}

// either asks for a copy by its pod, or by its address when it has none.
func either(copyName string, ask func(selector string) string) string {
	q := make([]string, 0, 2)
	for _, label := range []string{"pod", "instance"} {
		q = append(q, ask("{"+label+"="+strconv.Quote(copyName)+"}"))
	}
	return "max(" + strings.Join(q, " or ") + ")"
}

// fill puts what was measured into the steps.
func fill(steps []Step, lines []promread.Series, set func(*Step, float64)) {
	for _, line := range lines {
		for i, at := range line.Points {
			if !math.IsNaN(at.Value) {
				set(&steps[i], at.Value)
			}
		}
	}
}

// History is what one copy used in each step of a time, empty for a copy the
// metrics server does not know.
func (r *Reader) History(ctx context.Context, p period.Period, copyName string) ([]Step, error) {
	out := make([]Step, len(p.Starts))
	for i, at := range p.Starts {
		out[i].At = at
	}
	g, ctx := errgroup.WithContext(ctx)
	read := func(ask func(sel, step string) string, set func(*Step, float64)) {
		g.Go(func() error {
			lines, err := r.Server.Steps(ctx, p, func(step time.Duration) string {
				return either(copyName, func(sel string) string { return ask(sel, strconv.Itoa(int(step.Seconds()))+"s") })
			})
			if err != nil {
				return err
			}
			fill(out, lines, set)
			return nil
		})
	}
	read(func(sel, step string) string { return "max_over_time(" + used + sel + "[" + step + "])" }, func(s *Step, v float64) { s.Memory = new(int64(v)) })
	read(func(sel, step string) string { return "rate(" + worked + sel + "[" + step + "])" }, func(s *Step, v float64) { s.CPU = &v })
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading what a copy used: %w", err)
	}
	return out, nil
}
