// Package sitefacts is what the pages of a site say about its environments
// beside the site itself (#3381, #3382): which release each serves, how far it
// is behind the one before it, and how many can open it.
package sitefacts

import (
	"context"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

// Release is the release an environment serves.
type Release struct {
	Number    int       `json:"number" example:"19"`
	Note      string    `json:"note"`
	CreatedBy string    `json:"created_by" example:"jane@example.com"`
	CreatedAt time.Time `json:"created_at"`
	Files     int       `json:"files" example:"48"`
}

// Behind compares an environment with the one before it.
type Behind struct {
	// Of is the one before it, Releases how many releases it has more, and
	// Files how many files are different, absent when a release was deleted.
	Of       string `json:"of" example:"dev"`
	Releases int    `json:"releases" example:"1"`
	Files    *int   `json:"files,omitempty" example:"3"`
}

// Openers is how many an environment is open to beside the whole
// organization: people named, the owner and those who manage the site among
// them, teams of projects, and personas.
type Openers struct {
	People   int `json:"people" example:"4"`
	Teams    int `json:"teams" example:"1"`
	Personas int `json:"personas" example:"0"`
}

// Environment is the facts of one environment.
type Environment struct {
	Name string `json:"name" example:"prod"`
	// Version goes into If-Match when a setting is saved.
	Version   string    `json:"version" example:"5f1c3b0a9e7d2c44"`
	ChangedBy string    `json:"changed_by,omitempty"`
	ChangedAt time.Time `json:"changed_at"`
	Release   *Release  `json:"release,omitempty"`
	// Behind is absent on the first environment, and where the reader cannot
	// open the one before it.
	Behind *Behind `json:"behind,omitempty"`
	// Openers is told to the people who manage the site.
	Openers *Openers `json:"openers,omitempty"`
}

// Facts are the facts of a site.
type Facts struct {
	// Version goes into If-Match when the description or the owner is saved.
	Version      string        `json:"version"`
	Environments []Environment `json:"environments"`
	// MaxEnvironments is how many a site can have.
	MaxEnvironments int `json:"max_environments" example:"10"`
	// Releases is how many the site has, deleted ones not counted.
	Releases int `json:"releases" example:"19"`
	// InternalPeople is how many people of the organization can sign in, for
	// the people who manage the site.
	InternalPeople *int `json:"internal_people,omitempty" example:"212"`
}

// Store reads what facts need.
type Store interface {
	Releases(ctx context.Context, siteID string) ([]site.Release, error)
	Grants(ctx context.Context, siteID string) ([]site.Grant, error)
	TeamGrants(ctx context.Context, siteID string) ([]teamgrant.Grant, error)
}

// Service reads facts.
type Service struct {
	Sites *sitesvc.Service
	Store Store
	// Internal counts the people of the organization who can sign in.
	Internal func(ctx context.Context) (int, error)
}

// Of is the facts of st for someone who can open the environments open, and
// manages it or not.
func (s *Service) Of(ctx context.Context, st *site.Site, manage bool, open func(env string) bool) (*Facts, error) {
	out := &Facts{Version: st.Version(), MaxEnvironments: site.MaxEnvironments, Environments: []Environment{}}
	var releases []site.Release
	var grants []site.Grant
	var teams []teamgrant.Grant
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		releases, err = s.Store.Releases(gctx, st.ID)
		return err
	})
	if manage {
		g.Go(func() (err error) {
			grants, err = s.Store.Grants(gctx, st.ID)
			return err
		})
		g.Go(func() (err error) {
			teams, err = s.Store.TeamGrants(gctx, st.ID)
			return err
		})
		g.Go(func() error {
			n, err := s.Internal(gctx)
			out.InternalPeople = &n
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the facts of a site: %w", err)
	}
	by, kept := numbered(releases)
	out.Releases = kept
	for i := range st.Environments {
		e := &st.Environments[i]
		if !open(e.Name) {
			continue
		}
		f := Environment{Name: e.Name, Version: e.Version(), ChangedBy: e.UpdatedBy, ChangedAt: e.UpdatedAt, Release: releaseOf(by[e.Release])}
		if prev := st.Previous(e.Name); prev != nil && open(prev.Name) {
			f.Behind = &Behind{Of: prev.Name, Releases: max(prev.Release-e.Release, 0)}
		}
		if manage {
			f.Openers = openers(st, e.Name, grants, teams)
		} else {
			f.ChangedBy = ""
		}
		out.Environments = append(out.Environments, f)
	}
	return out, s.files(ctx, st, by, out.Environments)
}

// numbered is the releases by their numbers, and how many are not deleted.
func numbered(releases []site.Release) (by map[int]*site.Release, kept int) {
	by = make(map[int]*site.Release, len(releases))
	for i := range releases {
		by[releases[i].Number] = &releases[i]
		if !releases[i].Pruned {
			kept++
		}
	}
	return by, kept
}

// files counts the files that differ between each environment and the one
// before it.
func (s *Service) files(ctx context.Context, st *site.Site, by map[int]*site.Release, envs []Environment) error {
	g, gctx := errgroup.WithContext(ctx)
	for i := range envs {
		b := envs[i].Behind
		if b == nil {
			continue
		}
		from, to := st.Environment(envs[i].Name).Release, st.Environment(b.Of).Release
		switch {
		case from == to:
			b.Files = new(int)
		case readable(by, from) && readable(by, to):
			g.Go(func() error {
				n, err := s.different(gctx, st, from, to)
				b.Files = &n
				return err
			})
		}
	}
	if err := g.Wait(); err != nil {
		return fmt.Errorf("comparing the environments of a site: %w", err)
	}
	return nil
}

func readable(by map[int]*site.Release, number int) bool {
	return by[number] != nil && !by[number].Pruned
}

func (s *Service) different(ctx context.Context, st *site.Site, from, to int) (int, error) {
	c, err := s.Sites.Compared(ctx, st, from, to)
	if err != nil {
		return 0, err
	}
	return len(c.Added) + len(c.Changed) + len(c.Removed), nil
}

func releaseOf(r *site.Release) *Release {
	if r == nil {
		return nil
	}
	return &Release{Number: r.Number, Note: r.Note, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, Files: r.FileCount}
}

func openers(st *site.Site, env string, grants []site.Grant, teams []teamgrant.Grant) *Openers {
	out := &Openers{People: 1} // the owner
	for i := range grants {
		g := &grants[i]
		switch {
		case !g.Opens(env) || g.Email == site.NormalizeEmail(st.OwnerEmail):
		case g.Persona != "":
			out.Personas++
		default:
			out.People++
		}
	}
	for i := range teams {
		if teams[i].Opens(env) {
			out.Teams++
		}
	}
	return out
}
