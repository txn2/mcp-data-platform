// Package catalogscan catalogs what the platform's own connections can see
// (#1918): every Trino table and view with its columns, every stored API
// operation and every GraphQL operation, written to the platform catalog so no
// external ingestion is needed. A scan never deletes: a dataset a connection no
// longer shows is marked removed and its curation stays readable.
package catalogscan

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
)

// Connection is one connection a source scans: the instance name a catalog
// reference carries and the name a call binds it by.
type Connection struct {
	Instance string
	Bound    string
	// Engine is the same for every connection that reaches one engine, and
	// empty for a connection that shares none. A table has an entry on each of
	// them, so what none of them shows is marked removed together.
	Engine string
}

// Outcome is what one connection's scan did.
type Outcome struct {
	ConnectionKind string    `json:"connection_kind"`
	Connection     string    `json:"connection"`
	StartedAt      time.Time `json:"started_at"`
	FinishedAt     time.Time `json:"finished_at"`
	Datasets       int       `json:"datasets"`
	Removed        int       `json:"removed"`
	// Error is why the scan of this connection stopped. A failed scan marks
	// nothing removed: what it did not read is not evidence of absence.
	Error string `json:"error,omitempty"`
	// Unread are the parts of the connection the scan could not read, such
	// as a Trino catalog whose connector is down. The rest is cataloged, and
	// nothing under an unread part is marked removed.
	Unread []Unread `json:"unread"`
}

// Scanner runs scans.
type Scanner struct {
	sources  []Source
	store    Writer
	settings SettingsReader
	outcomes Recorder
	now      func() time.Time
}

// New builds a scanner over the given sources.
func New(store Writer, settings SettingsReader, outcomes Recorder, sources ...Source) *Scanner {
	return &Scanner{sources: sources, store: store, settings: settings, outcomes: outcomes, now: time.Now}
}

// scanConcurrency is how many connections a scan reads at once. A connection
// whose upstream does not answer holds one slot until its client gives up,
// not the whole scan.
const scanConcurrency = 4

// job is one connection of one source, and what reading it found.
type job struct {
	src Source
	c   Connection

	outcome Outcome
	err     error
	keep    []string
	unread  []string
}

// group is the connections that share an engine and how many of them have not
// been read yet.
type group struct {
	jobs    []*job
	waiting atomic.Int64
}

// ConnectionName is a connection by its kind and its instance name.
type ConnectionName struct {
	Kind string `json:"connection_kind"`
	Name string `json:"connection"`
}

// Connections are the connections that can be scanned.
func (s *Scanner) Connections() []ConnectionName {
	out := make([]ConnectionName, 0)
	for _, src := range s.sources {
		for _, c := range src.Connections() {
			out = append(out, ConnectionName{Kind: src.Kind(), Name: c.Instance})
		}
	}
	return out
}

// Scan scans the connections only names, or every connection when only is
// nil, and returns what each did, in source and connection order. Connections
// are read concurrently, and one connection failing does not stop the others.
// One connection to an engine brings the others to it along.
//
// The connections to one engine mark what they no longer see once all of them
// have been read. Marked as each was read, a table dropped from the engine was
// removed on one connection and still live on another, and its live entry
// answers for a removed one (package catalogcopies, #3039).
func (s *Scanner) Scan(ctx context.Context, only []ConnectionName) ([]Outcome, error) {
	set, err := s.settings.Get(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading catalog settings: %w", err)
	}
	jobs, groups := s.jobs(only)
	var g errgroup.Group
	g.SetLimit(scanConcurrency)
	for i, j := range jobs {
		g.Go(func() error {
			s.read(ctx, j, set.ExclusionsFor(j.src.Kind(), j.c.Instance))
			if groups[i].waiting.Add(-1) == 0 {
				s.finish(ctx, groups[i].jobs)
			}
			return nil
		})
	}
	_ = g.Wait() // every job returns nil; failures are on each outcome
	out := make([]Outcome, len(jobs))
	for i, j := range jobs {
		out[i] = j.outcome
	}
	return out, nil
}

// jobs lists the connections to scan, and beside each the group it is
// finished with.
func (s *Scanner) jobs(only []ConnectionName) ([]*job, []*group) {
	jobs, groups := s.grouped()
	if only == nil {
		return jobs, groups
	}
	wanted := map[*group]bool{}
	for i, j := range jobs {
		wanted[groups[i]] = wanted[groups[i]] || slices.Contains(only, ConnectionName{Kind: j.src.Kind(), Name: j.c.Instance})
	}
	someJobs, someGroups := make([]*job, 0, len(only)), make([]*group, 0, len(only))
	for i, j := range jobs {
		if wanted[groups[i]] {
			someJobs, someGroups = append(someJobs, j), append(someGroups, groups[i])
		}
	}
	return someJobs, someGroups
}

// grouped lists every connection of every source with its group.
func (s *Scanner) grouped() ([]*job, []*group) {
	jobs, groups := make([]*job, 0), make([]*group, 0)
	engines := map[[2]string]*group{}
	for _, src := range s.sources {
		for _, c := range src.Connections() {
			j, key := &job{src: src, c: c}, [2]string{src.Kind(), c.Engine}
			g := engines[key]
			if g == nil || c.Engine == "" {
				g = &group{}
				engines[key] = g
			}
			g.jobs = append(g.jobs, j)
			g.waiting.Add(1)
			jobs, groups = append(jobs, j), append(groups, g)
		}
	}
	return jobs, groups
}

// read writes what one connection sees.
func (s *Scanner) read(ctx context.Context, j *job, skip Exclusions) {
	j.outcome = Outcome{ConnectionKind: j.src.Kind(), Connection: j.c.Instance, StartedAt: s.now(), Unread: make([]Unread, 0)}
	j.keep, j.unread = make([]string, 0), make([]string, 0)
	if err := s.outcomes.RecordStart(ctx, ConnectionName{Kind: j.src.Kind(), Name: j.c.Instance}); err != nil {
		slog.WarnContext(ctx, "catalog scan: recording a start failed", "connection", logsan.SanitizeForLog(j.c.Instance), "error", logsan.SanitizeForLog(err.Error()))
	}
	j.err = j.src.Datasets(ctx, j.c, skip, func(in catalog.DatasetInput) error {
		if _, err := s.store.PutDataset(ctx, in); err != nil {
			return fmt.Errorf("writing %s: %w", in.Ref, err)
		}
		j.keep = append(j.keep, in.Ref.String())
		j.outcome.Datasets++
		return nil
	})
	if partial, ok := errors.AsType[*UnreadError](j.err); ok {
		j.outcome.Unread = partial.Parts
		for _, p := range partial.Parts {
			j.unread = append(j.unread, p.Path)
		}
		slog.WarnContext(ctx, "catalog scan could not read part of a connection", "kind", j.src.Kind(),
			"connection", logsan.SanitizeForLog(j.c.Instance), "error", logsan.SanitizeForLog(partial.Error()))
		j.err = nil
	}
}

// finish marks what each connection of a group no longer sees, then records
// their outcomes, so a recorded scan is one whose whole engine is up to date.
func (s *Scanner) finish(ctx context.Context, jobs []*job) {
	for _, j := range jobs {
		if j.err == nil {
			j.outcome.Removed, j.err = s.store.MarkRemoved(ctx, catalog.Removal{
				ConnectionKind: j.src.Kind(), Connection: j.c.Instance, Types: j.src.Types(), Keep: j.keep, Unread: j.unread,
			})
		}
		if j.err != nil {
			j.outcome.Error = j.err.Error()
			slog.WarnContext(ctx, "catalog scan failed", "kind", j.src.Kind(), "connection", logsan.SanitizeForLog(j.c.Instance), "error", logsan.SanitizeForLog(j.outcome.Error))
		}
		j.outcome.FinishedAt = s.now()
	}
	for _, j := range jobs {
		if err := s.outcomes.RecordOutcome(ctx, j.outcome); err != nil {
			slog.WarnContext(ctx, "catalog scan: recording outcome failed", "connection", logsan.SanitizeForLog(j.c.Instance), "error", logsan.SanitizeForLog(err.Error()))
		}
	}
}

// Exclusions are the dataset paths an operator excluded on one connection,
// each a dotted prefix: "hive" excludes a Trino catalog, "hive.tmp" one
// schema in it, "mutation" every GraphQL mutation.
type Exclusions []string

// ParseExclusions reads dotted entries, ignoring blank ones.
func ParseExclusions(entries []string) Exclusions {
	out := make(Exclusions, 0, len(entries))
	for _, e := range entries {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, e)
		}
	}
	return out
}

// Excludes reports whether a dataset path starts with any excluded prefix. A
// prefix ends where a name does, and a name may itself have a dot, as an
// operation pets.list has (#3454).
func (x Exclusions) Excludes(path ...string) bool {
	for n := range path {
		if slices.Contains(x, strings.Join(path[:n+1], ".")) {
			return true
		}
	}
	return false
}
