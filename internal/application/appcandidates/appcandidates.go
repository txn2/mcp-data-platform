// Package appcandidates is the search for parts to add to an application
// (#2527, #2613): the scripts, assets, webhook sources and site environments
// a caller may add whose name holds a query, each marked with the
// application it already belongs to.
package appcandidates

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/scriptparts"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// SiteLister lists every site environment, for the site parts a search
// offers.
type SiteLister interface {
	SiteEnvironments(ctx context.Context) ([]application.SiteEnvironment, error)
}

// Finder searches for parts: Lister reads scripts, assets and webhook
// sources, Sites the site environments (nil where the deployment has no
// sites), and Apps every application, to mark a part already held.
type Finder struct {
	Lister CandidateLister
	Sites  SiteLister
	Apps   func(ctx context.Context) ([]application.Application, error)
}

// MaxCandidates bounds the candidates listed of each kind.
const MaxCandidates = 50

// Candidate is one script, asset, webhook source or site environment the
// actor may add.
type Candidate struct {
	Kind        string     `json:"kind" example:"script"`
	ID          string     `json:"id" example:"5b0c..."`
	Name        string     `json:"name" example:"Monthly revenue close"`
	OwnerEmail  string     `json:"owner_email,omitempty"`
	ContentType string     `json:"content_type,omitempty"`
	UpdatedAt   *time.Time `json:"updated_at,omitempty"`
	// Application is the application the part already belongs to, which
	// refuses it here; nil for none.
	Application *AppRef `json:"application,omitempty"`
}

// AppRef names an application.
type AppRef struct {
	ID   string `json:"id" example:"app_01J9..."`
	Name string `json:"name" example:"billing"`
}

// Candidates is a search for parts to add, with how many of each kind
// matched.
type Candidates struct {
	Candidates []Candidate    `json:"candidates"`
	Counts     map[string]int `json:"counts"`
}

// CandidateLister lists the scripts and assets a search reads.
type CandidateLister interface {
	ListScripts(ctx context.Context, filter script.ListFilter) ([]script.Script, error)
	ListAssets(ctx context.Context, filter portaldomain.AssetFilter) ([]portaldomain.Asset, int, error)
	// ListSources lists webhook source names matching query.
	ListSources(ctx context.Context, query string, limit int) ([]string, error)
}

// Find lists the parts the actor may add to an application whose
// name matches query, by the rules AddPart applies: their own scripts, assets
// and site environments (every one for an administrator) and, for an
// administrator, webhook sources. A part already in this application is left out; one in another
// application is listed with that application, which refuses it. kind
// narrows the list but not the counts.
func (f Finder) Find(ctx context.Context, actor application.Actor, appID, query, kind string) (*Candidates, error) {
	if f.Lister == nil {
		return &Candidates{Candidates: []Candidate{}, Counts: map[string]int{}}, nil
	}
	held, err := f.holders(ctx)
	if err != nil {
		return nil, err
	}
	query = strings.TrimSpace(query)
	all := []Candidate{}
	for _, read := range []func(context.Context, application.Actor, string) ([]Candidate, error){
		f.scriptCandidates, f.assetCandidates, f.sourceCandidates, f.siteCandidates,
	} {
		found, err := read(ctx, actor, query)
		if err != nil {
			return nil, err
		}
		all = append(all, found...)
	}
	return arrange(all, held, appID, kind), nil
}

// arrange leaves out this application's parts, marks another's, counts every
// kind and keeps the kind asked for.
func arrange(all []Candidate, held map[[2]string]AppRef, appID, kind string) *Candidates {
	out := &Candidates{Candidates: []Candidate{}, Counts: map[string]int{}}
	for _, c := range all {
		owner, inApp := held[[2]string{c.Kind, c.ID}]
		if inApp && owner.ID == appID {
			continue
		}
		if inApp {
			c.Application = &owner
		}
		out.Counts[c.Kind]++
		if kind == "" || kind == c.Kind {
			out.Candidates = append(out.Candidates, c)
		}
	}
	return out
}

// holders maps each part to the application it belongs to.
func (f Finder) holders(ctx context.Context) (map[[2]string]AppRef, error) {
	apps, err := f.Apps(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's errors are read by identity
	}
	held := map[[2]string]AppRef{}
	for _, a := range apps {
		for _, p := range a.Parts {
			held[[2]string{p.Kind, p.ID}] = AppRef{ID: a.ID, Name: a.Name}
		}
	}
	return held, nil
}

func (f Finder) scriptCandidates(ctx context.Context, actor application.Actor, query string) ([]Candidate, error) {
	filter := script.ListFilter{Search: query, Limit: MaxCandidates}
	if !actor.Admin {
		filter.OwnerEmail = actor.Email
	}
	scripts, err := f.Lister.ListScripts(ctx, filter)
	if err != nil {
		return nil, err //nolint:wrapcheck // a store failure is the request's failure
	}
	out := make([]Candidate, 0, len(scripts))
	for i := range scripts {
		sc := &scripts[i]
		updated := sc.UpdatedAt
		out = append(out, Candidate{Kind: application.KindScript, ID: sc.ID, Name: scriptparts.Name(sc), OwnerEmail: sc.OwnerEmail, UpdatedAt: &updated})
	}
	return out, nil
}

func (f Finder) assetCandidates(ctx context.Context, actor application.Actor, query string) ([]Candidate, error) {
	filter := portaldomain.AssetFilter{Search: query, Limit: MaxCandidates}
	if !actor.Admin {
		filter.Owners = []string{actor.Email}
	}
	assets, _, err := f.Lister.ListAssets(ctx, filter)
	if err != nil {
		return nil, err //nolint:wrapcheck // a store failure is the request's failure
	}
	out := make([]Candidate, 0, len(assets))
	for i := range assets {
		as := &assets[i]
		if as.DeletedAt != nil {
			continue
		}
		updated := as.UpdatedAt
		out = append(out, Candidate{
			Kind: application.KindAsset, ID: as.ID, Name: as.Name, OwnerEmail: as.OwnerEmail,
			ContentType: as.ContentType, UpdatedAt: &updated,
		})
	}
	return out, nil
}

func (f Finder) sourceCandidates(ctx context.Context, actor application.Actor, query string) ([]Candidate, error) {
	if !actor.Admin {
		return nil, nil
	}
	names, err := f.Lister.ListSources(ctx, query, MaxCandidates)
	if err != nil {
		return nil, err //nolint:wrapcheck // a store failure is the request's failure
	}
	slices.Sort(names)
	out := make([]Candidate, 0, len(names))
	for _, n := range names {
		out = append(out, Candidate{Kind: application.KindSource, ID: n, Name: n})
	}
	return out, nil
}

// siteCandidates lists, by site and then environment, the site environments
// whose "<site>/<environment>" holds query that the actor may add, by the rule
// mayAddSite applies: the environments of their own sites, every site's for an
// administrator, none where the deployment has no sites (#2613).
func (f Finder) siteCandidates(ctx context.Context, actor application.Actor, query string) ([]Candidate, error) {
	if f.Sites == nil {
		return nil, nil
	}
	envs, err := f.Sites.SiteEnvironments(ctx)
	if err != nil {
		return nil, err //nolint:wrapcheck // a store failure is the request's failure
	}
	slices.SortFunc(envs, func(a, b application.SiteEnvironment) int {
		return cmp.Or(strings.Compare(a.Site, b.Site), strings.Compare(a.Environment, b.Environment))
	})
	query = strings.ToLower(query)
	out := []Candidate{}
	for _, e := range envs {
		id := application.SitePartID(e.Site, e.Environment)
		if (!actor.Admin && !strings.EqualFold(e.Owner, actor.Email)) || !strings.Contains(strings.ToLower(id), query) {
			continue
		}
		c := Candidate{Kind: application.KindSite, ID: id, Name: id, OwnerEmail: e.Owner}
		if !e.UpdatedAt.IsZero() {
			at := e.UpdatedAt
			c.UpdatedAt = &at
		}
		if out = append(out, c); len(out) == MaxCandidates {
			break
		}
	}
	return out, nil
}
