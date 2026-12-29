// Package namesearch finds what people call by a name of its own: projects,
// sites, applications and collections (#3588). It reads them for the caller on
// every search, so there is no index to wait for.
package namesearch

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/knowledge"
)

// The search sources a Provider answers.
const (
	Projects     = "projects"
	Sites        = "sites"
	Applications = "applications"
	Collections  = "collections"
)

// Thing is one thing people call by a name: a project, a site, an application
// or a collection.
type Thing struct {
	// ID is what its reference and its page name it by.
	ID, Name, Description string
	// Also are its other names: a site's domains, a project's key. Within is
	// what else it is found by, such as the names of an application's parts.
	Also, Within []string
	Status       string
	// PortalURL is where a person opens it.
	PortalURL string
	UpdatedAt time.Time
	// Unlisted is one its own list leaves out, such as an archived project:
	// fetch reads it by its reference and a search does not find it.
	Unlisted bool
	// Record is what fetch answers of it.
	Record any
}

// Source is where the things of one kind come from.
type Source struct {
	// Name is the search source's name, and Kind the kind of its references.
	Name, Kind string
	// List is everything of the kind the caller can open now, by the rule its
	// own list uses. It is read on every search, so that a new name, a renamed
	// thing and a person taken off a team count at once.
	List func(ctx context.Context, caller knowledge.Caller) ([]Thing, error)
	// Admits reports whether the caller uses the kind at all. One who does not
	// is told nothing of it, a failure included.
	Admits func(caller knowledge.Caller) bool
	// Holds is the references of what a thing holds that the caller can open,
	// nil for a kind that holds nothing.
	Holds func(ctx context.Context, caller knowledge.Caller, id string) ([]knowledge.DocumentRef, error)
}

// Provider finds things by their names and descriptions, in what the
// caller can open at that moment, with no index to wait for (#3588).
type Provider struct{ from Source }

// New builds the provider of one kind.
func New(from Source) *Provider { return &Provider{from: from} }

// Name is the source's name.
func (p *Provider) Name() string { return p.from.Name }

// Scope is per person: what there is depends on what they can open.
func (*Provider) Scope() knowledge.Scope { return knowledge.ScopePerUser }

// Admits reports whether the caller uses the kind at all.
func (p *Provider) Admits(caller knowledge.Caller) bool {
	return p.from.Admits == nil || p.from.Admits(caller)
}

// Search is the things that hold every word of the query in their names, their
// description or what is in them, a word by its first letters too, and those
// whose whole name is in the query.
func (p *Provider) Search(ctx context.Context, q knowledge.Query) ([]knowledge.Hit, error) {
	if strings.TrimSpace(q.Intent) == "" {
		return nil, nil
	}
	all, err := p.from.List(ctx, q.Caller)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", p.from.Name, err)
	}
	type match struct {
		Thing
		score float64
	}
	found := []match{}
	for _, n := range all {
		if score := score(&q, &n); score > 0 && !n.Unlisted {
			found = append(found, match{n, score})
		}
	}
	slices.SortFunc(found, func(a, b match) int {
		return cmp.Or(cmp.Compare(b.score, a.score), b.UpdatedAt.Compare(a.UpdatedAt), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	if q.Limit > 0 && len(found) > q.Limit {
		found = found[:q.Limit]
	}
	hits := make([]knowledge.Hit, 0, len(found))
	for _, m := range found {
		hits = append(hits, p.hit(m.Thing, m.score))
	}
	return hits, nil
}

func (p *Provider) hit(n Thing, score float64) knowledge.Hit {
	return knowledge.Hit{
		Text: strings.TrimSpace(n.Name + "\n" + n.Description), Source: p.from.Name, Ref: n.ID, Score: score, Match: knowledge.MatchText,
		Names: append([]string{n.Name}, n.Also...), Status: n.Status, Reference: refscheme.Of(p.from.Kind, n.ID), PortalURL: n.PortalURL,
	}
}

func score(q *knowledge.Query, n *Thing) float64 {
	return knowledge.NameScore(q, append([]string{n.Name}, n.Also...), strings.Join(append([]string{n.Description}, n.Within...), "\n"))
}

// Fetch reads one thing by its reference. One the caller cannot open is not
// found, worded as one that does not exist.
func (p *Provider) Fetch(ctx context.Context, ref string, caller knowledge.Caller) (*knowledge.Document, bool, error) {
	id, ok := strings.CutPrefix(refscheme.Canon(ref), refscheme.Of(p.from.Kind, ""))
	if !ok || strings.Contains(id, "/") {
		return nil, false, nil
	}
	if !p.Admits(caller) {
		return nil, true, knowledge.ErrNotFound
	}
	all, err := p.from.List(ctx, caller)
	if err != nil {
		return nil, true, fmt.Errorf("reading %s: %w", p.from.Name, err)
	}
	at := slices.IndexFunc(all, func(n Thing) bool { return n.ID == id })
	if at < 0 {
		return nil, true, knowledge.ErrNotFound
	}
	n := &all[at]
	doc := &knowledge.Document{Reference: ref, Source: p.from.Name, Title: n.Name, Body: n.Description, Content: n.Record, PortalURL: n.PortalURL}
	if p.from.Holds != nil {
		if doc.References, err = p.from.Holds(ctx, caller, id); err != nil {
			return nil, true, fmt.Errorf("reading what %s holds: %w", ref, err)
		}
	}
	return doc, true, nil
}
