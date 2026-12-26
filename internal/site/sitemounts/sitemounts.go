// Package sitemounts says how the folders of Resources that a site serves
// stand (#3390), and changes one of them at a time.
package sitemounts

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// The states of a folder.
const (
	// StateOpen is a folder the reader can open.
	StateOpen = "open"
	// StateGone is a folder that is no longer in Resources.
	StateGone = "gone"
	// StateClosed is a folder in a library the reader cannot open. Nothing
	// else is said of it.
	StateClosed = "closed"
)

// parallel is how many folders are looked at together.
const parallel = 8

// Seen is what a reader finds in a folder.
type Seen struct {
	State string `json:"state" enums:"open,gone,closed" example:"open"`
	// Files is how many files it has, with those of its subfolders.
	Files int `json:"files" example:"240"`
	// Examples are the names of its first files.
	Examples []string `json:"examples,omitempty"`
}

// Library reads Resources as the caller of ctx.
type Library interface {
	Look(ctx context.Context, m site.Mount) (Seen, error)
	// Files are the ids of a folder's files, by their path in it.
	Files(ctx context.Context, m site.Mount) (map[string]string, error)
}

// Pages is what makes pages from folders.
type Pages interface {
	// Behind reports whether the folders changed since the pages were made.
	Behind(ctx context.Context, siteID, env string) (bool, error)
}

// Service reads and changes a site's folders. Pages is nil where no pages are
// made.
type Service struct {
	Ops     siteenv.Ops
	Library Library
	Pages   Pages
	// Changed is who last changed the folders.
	Changed func(ctx context.Context, siteID string) (by string, at time.Time)
}

// Folder is a folder served at an address of the site.
type Folder struct {
	Prefix  string `json:"prefix" example:"/photos/"`
	Scope   string `json:"scope" enums:"global,persona,project,user" example:"global"`
	ScopeID string `json:"scope_id,omitempty"`
	Folder  string `json:"folder" example:"photos of stores"`
	Content bool   `json:"content" example:"false"`
	Seen
	AddedBy string    `json:"added_by,omitempty" example:"dana@example.com"`
	AddedAt time.Time `json:"added_at"`
	// Own are the environments that serve another folder at this address.
	Own []Own `json:"own"`
}

// Own is the folder one environment serves in place of the site's.
type Own struct {
	Environment string `json:"environment" example:"prod"`
	Scope       string `json:"scope" example:"global"`
	ScopeID     string `json:"scope_id,omitempty"`
	Folder      string `json:"folder" example:"news/approved"`
	Content     bool   `json:"content" example:"true"`
	Seen
}

// Failure is a file with a mistake, and which file of Resources it is.
type Failure struct {
	site.ContentFailure
	// Resource is the file's id in Resources, absent when the reader cannot
	// open it.
	Resource string `json:"resource,omitempty" example:"res_4b1c"`
}

// Made are the pages an environment makes from its folders.
type Made struct {
	Environment string `json:"environment" example:"dev"`
	Files       int    `json:"files" example:"12"`
	Pages       int    `json:"pages" example:"15"`
	// MadeAt is absent while the pages have never been made.
	MadeAt *time.Time `json:"made_at,omitempty"`
	// Updating is true while files changed and the pages are not made again
	// yet: visitors see the pages from made_at.
	Updating bool      `json:"updating"`
	Failures []Failure `json:"failures"`
}

// List are the folders of a site.
type List struct {
	Items []Folder `json:"items"`
	// Pages has each environment that makes pages from a folder.
	Pages []Made `json:"pages"`
	// Version goes into If-Match with a change.
	Version string `json:"version" example:"5f0c1c2a9b3d4e6f"`
	// Most is how many folders a site can have.
	Most int `json:"most" example:"20"`
}

// Version names the folders as they are.
func Version(st *site.Site) string {
	type one struct {
		Prefix, Library string
		Content         bool
	}
	all := make([]one, len(st.Media))
	for i, m := range st.Media {
		all[i] = one{m.Prefix, m.Library(), m.Content}
	}
	raw, _ := json.Marshal(all) // plain values always encode
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// Read is every folder of a site, for somebody who manages it.
func (s *Service) Read(ctx context.Context, st *site.Site) (*List, error) {
	out := &List{Items: make([]Folder, len(st.Media)), Pages: []Made{}, Version: Version(st), Most: site.MaxMounts}
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallel)
	look := func(m site.Mount, into *Seen) {
		g.Go(func() (err error) {
			*into, err = s.Library.Look(gctx, m)
			return err
		})
	}
	for i, m := range st.Media {
		f := &out.Items[i]
		*f = Folder{Prefix: m.Prefix, Scope: m.Scope, ScopeID: m.ScopeID, Folder: m.Folder, Content: m.Content, AddedBy: m.CreatedBy, AddedAt: m.CreatedAt, Own: ownOf(st, m.Prefix)}
		look(m, &f.Seen)
		for j := range f.Own {
			o := &f.Own[j]
			look(site.Mount{Prefix: m.Prefix, Scope: o.Scope, ScopeID: o.ScopeID, Folder: o.Folder}, &o.Seen)
		}
	}
	made := make([]*Made, len(st.Environments))
	for i := range st.Environments {
		if e := &st.Environments[i]; st.HasContent(e.Name) {
			g.Go(func() (err error) {
				made[i], err = s.made(gctx, st, e)
				return err
			})
		}
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the folders of %s: %w", st.Name, err)
	}
	for _, m := range made {
		if m != nil {
			out.Pages = append(out.Pages, *m)
		}
	}
	return out, nil
}

func ownOf(st *site.Site, prefix string) []Own {
	out := []Own{}
	for i := range st.Environments {
		e := &st.Environments[i]
		for _, m := range e.Media {
			if m.Prefix == prefix {
				out = append(out, Own{Environment: e.Name, Scope: m.Scope, ScopeID: m.ScopeID, Folder: m.Folder, Content: m.Content})
			}
		}
	}
	return out
}

func (s *Service) made(ctx context.Context, st *site.Site, e *site.Environment) (*Made, error) {
	out := &Made{Environment: e.Name, Failures: []Failure{}}
	if c := e.Content; c != nil {
		out.Files, out.Pages, out.MadeAt = c.Records, c.Pages, c.RenderedAt
		for _, f := range c.Failures {
			out.Failures = append(out.Failures, Failure{ContentFailure: f})
		}
	}
	if s.Pages != nil && e.Release != 0 {
		var err error
		if out.Updating, err = s.Pages.Behind(ctx, st.ID, e.Name); err != nil {
			return nil, err
		}
	}
	return out, s.findFiles(ctx, st, e.Name, out.Failures)
}

// findFiles names the file of Resources behind each mistake.
func (s *Service) findFiles(ctx context.Context, st *site.Site, env string, failures []Failure) error {
	if len(failures) == 0 {
		return nil
	}
	for _, f := range st.FoldersOf(env) {
		if !f.Content {
			continue
		}
		ids, err := s.Library.Files(ctx, site.Mount{Prefix: f.Prefix, Scope: f.Scope, ScopeID: f.ScopeID, Folder: f.Folder})
		if err != nil {
			return err
		}
		for i := range failures {
			failures[i].Resource = cmp.Or(failures[i].Resource, ids[failures[i].Record])
		}
	}
	return nil
}

// Change is a folder to serve at an address.
type Change struct {
	Prefix  string `json:"prefix" example:"/photos/"`
	Scope   string `json:"scope" enums:"global,persona,project,user" example:"global"`
	ScopeID string `json:"scope_id,omitempty"`
	Folder  string `json:"folder" example:"photos of stores"`
	Content bool   `json:"content" example:"false"`
}

func refused(format string, args ...any) error {
	return &sitesvc.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// Set serves a folder at a new address, or with there at one the site has.
func (s *Service) Set(ctx context.Context, actor sitesvc.Actor, st *site.Site, in Change, there bool) error {
	prefix, err := site.CleanPrefix(in.Prefix)
	if err != nil {
		return refused("%s", err.Error())
	}
	if err := s.unchanged(ctx, st); err != nil {
		return err
	}
	want := site.Mount{Prefix: prefix, Scope: in.Scope, ScopeID: in.ScopeID, Folder: in.Folder, Content: in.Content}
	i := slices.IndexFunc(st.Media, func(m site.Mount) bool { return m.Prefix == prefix })
	mounts := slices.Clone(st.Media)
	switch {
	case i < 0 && there:
		return refused("The folder at %s no longer exists. No changes were made.", prefix)
	case i < 0 && len(mounts) >= site.MaxMounts:
		return refused("A site can have up to %d folders. Remove one first.", site.MaxMounts)
	case i < 0:
		mounts = append(mounts, want)
	case !there:
		return refused("The site already has a folder at %s. Enter another address or edit the existing folder.", prefix)
	default:
		mounts[i] = want
	}
	return s.save(ctx, actor, st, mounts)
}

// Remove stops serving the folder at an address, in every environment.
func (s *Service) Remove(ctx context.Context, actor sitesvc.Actor, st *site.Site, prefix string) error {
	if err := s.unchanged(ctx, st); err != nil {
		return err
	}
	mounts := slices.DeleteFunc(slices.Clone(st.Media), func(m site.Mount) bool { return m.Prefix == strings.TrimSpace(prefix) })
	if len(mounts) == len(st.Media) {
		return refused("The folder at %s no longer exists. No changes were made.", prefix)
	}
	return s.save(ctx, actor, st, mounts)
}

// save stores the folders. The store refuses when they are not as st says any
// more, and somebody who sent the version they began from is told who was first.
func (s *Service) save(ctx context.Context, actor sitesvc.Actor, st *site.Site, mounts []site.Mount) error {
	_, err := s.Ops.Update(ctx, actor, st.ID, sitesvc.UpdateRequest{Media: &mounts, MediaWas: append([]site.Mount{}, st.Media...)})
	if !errors.Is(err, site.ErrFoldersMoved) {
		return err
	}
	now, readErr := s.Ops.Find(ctx, st.ID)
	if readErr != nil {
		return readErr
	}
	if changed := s.unchanged(ctx, now); changed != nil {
		return changed
	}
	return err
}

// unchanged refuses somebody who began from older folders, before a change is
// judged by the folders there are now.
func (s *Service) unchanged(ctx context.Context, st *site.Site) error {
	if _, sent := basedon.Version(ctx); !sent {
		return nil
	}
	by, at := s.Changed(ctx, st.ID)
	return basedon.Check(ctx, Version(st), by, at)
}
