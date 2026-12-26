package embedhosts

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// Section is the stored administrator list as the resolver reads and writes
// it. settingsjson.Section satisfies it through an adapter in the wiring.
type Section interface {
	// Read returns the stored settings and whether an administrator has
	// written them.
	Read(ctx context.Context) (Settings, bool, error)
	Write(ctx context.Context, s Settings, author string) error
}

// cacheFor is how long one replica serves a list before reading it again: a
// share page answers from it on every view, and another replica's write is
// in force here within this.
const cacheFor = 15 * time.Second

// Resolver answers the list in force: the administrator's, else the
// configuration file's, else Default.
type Resolver struct {
	section    Section
	configured []string
	now        func() time.Time

	mu      sync.Mutex
	hosts   []string
	fetched time.Time
}

// NewResolver builds a resolver over the stored section (nil reads none) and
// the configuration file's section.
func NewResolver(section Section, cfg Config) *Resolver {
	return &Resolver{section: section, configured: cfg.Configured(), now: time.Now}
}

// Hosts returns the list in force. A failed read keeps the list that was read
// before, or the configured one when none was: a reader who closes the page
// while it is read must not change it for everybody. An invalid stored list
// serves the configured one.
func (r *Resolver) Hosts(ctx context.Context) []string {
	if r == nil {
		return Defaults()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.hosts != nil && r.now().Sub(r.fetched) < cacheFor {
		return append([]string(nil), r.hosts...)
	}
	hosts, err := r.read(ctx)
	if err == nil || r.hosts == nil {
		r.hosts = hosts
	}
	r.fetched = r.now()
	return append([]string(nil), r.hosts...)
}

// Current is the list as it is stored now, which the settings page shows: a
// save another replica took is in it at once. A failed read answers what Hosts
// does.
func (r *Resolver) Current(ctx context.Context) []string {
	hosts, err := r.read(ctx)
	if err != nil {
		return r.Hosts(ctx)
	}
	return append([]string{}, hosts...)
}

// read is the stored list, or the configured one: beside the error of a read
// that failed, too.
func (r *Resolver) read(ctx context.Context) ([]string, error) {
	if r.section == nil {
		return r.configured, nil
	}
	stored, written, err := r.section.Read(ctx)
	if err != nil {
		return r.configured, fmt.Errorf("reading the embed hosts: %w", err)
	}
	if !written {
		return r.configured, nil
	}
	if hosts, invalid := Normalize(stored.Hosts); invalid == nil {
		return hosts, nil
	}
	return r.configured, nil
}

// Configured is the list the configuration file gives, which an
// administrator's list replaces.
func (r *Resolver) Configured() []string {
	return append([]string(nil), r.configured...)
}

// Write stores an administrator's list, normalized, and serves it on this
// replica at once.
func (r *Resolver) Write(ctx context.Context, hosts []string, author string) ([]string, error) {
	clean, err := Normalize(hosts)
	if err != nil {
		return nil, err
	}
	if err := r.section.Write(ctx, Settings{Hosts: clean}, author); err != nil {
		return nil, err
	}
	r.mu.Lock()
	r.hosts, r.fetched = clean, r.now()
	r.mu.Unlock()
	return append([]string(nil), clean...), nil
}
