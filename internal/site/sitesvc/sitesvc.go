// Package sitesvc is what can be done to a site (#2518): the one service the
// manage_site tool and an application's release use. It decides who may do
// what, writes a release's files once under their own prefix, and moves an
// environment's pointer for a promote or a rollback, which copies nothing.
package sitesvc

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/releasefiles"
	"github.com/txn2/mcp-data-platform/internal/site/siteaccess"
	"github.com/txn2/mcp-data-platform/internal/site/sitebuild"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
)

// Objects stores a release's files.
type Objects interface {
	PutObject(ctx context.Context, bucket, key string, data []byte, contentType string) error
	GetObject(ctx context.Context, bucket, key string) ([]byte, string, error)
	DeleteObject(ctx context.Context, bucket, key string) error
}

// Applications finds the application a hostname maps to.
type Applications interface {
	GetByName(ctx context.Context, name string) (*application.Application, error)
}

// Approvals is the queue a promotion that requires approval goes through.
type Approvals interface {
	SubmitRelease(ctx context.Context, actor approval.Actor, in approval.SubmitRelease) (*approval.Request, error)
	ReleaseApproved(ctx context.Context, releaseID, target, digest string) bool
	RecordReleaseSelfApproval(ctx context.Context, actor approval.Actor, in approval.SubmitRelease) error
	// SettleRelease withdraws a request still waiting on a release that was
	// served in its target without it (#2873).
	SettleRelease(ctx context.Context, by string, in approval.SubmitRelease)
	// SubmitEnvironment files a request to make an environment public.
	SubmitEnvironment(ctx context.Context, actor approval.Actor, in approval.SubmitEnvironment) (*approval.Request, error)
	// EnvironmentApproved reports whether making an environment public is
	// approved for the access it was asked against.
	EnvironmentApproved(ctx context.Context, siteID, target, stamp string) bool
}

// Invalidate tells this replica's gateway a route changed; nil does nothing.
type Invalidate func(hostOrSite string)

// Service carries out the commands.
type Service struct {
	Store   site.Store
	Objects Objects
	Bucket  string
	Config  siteconfig.Config
	// Live, when set, is the configuration in force and Config only its seed.
	Live      *siteconfig.Live
	Apps      Applications
	Approvals Approvals
	// Lag is how far an application is behind in one environment (envfacts.LagOf, #3707); nil warns of nothing.
	Lag func(ctx context.Context, p application.EnvPlaces) (application.EnvLag, error)
	// IdentityOf is siteaccess.Checker's: the provider an application environment names (#2878).
	IdentityOf func(ctx context.Context, appID, env string) (issuer, client string, ok bool)
	// CheckPromote refuses a promotion of a release into an environment the
	// release cannot serve (sitecontract.Check, #2679); nil refuses none.
	CheckPromote func(ctx context.Context, st *site.Site, env string, rel *site.Release) error
	// External reports whether the person at an address is external; nil is
	// no one.
	External func(ctx context.Context, email string) bool
	// PersonaExists reports whether a persona a grant names exists; nil takes
	// any name.
	PersonaExists func(name string) bool
	// SignedIn reports whether someone has signed in at an address (#3139).
	SignedIn func(ctx context.Context, email string) bool
	// MediaFolders checks a folder a site mounts and MediaStore keeps the
	// mounts (#2591); either nil refuses every mount.
	MediaFolders MediaFolders
	MediaStore   MediaStore
	// PortalHost is the portal's hostname, which no domain may claim.
	PortalHost string
	// ReservedHosts are the other hostnames the platform answers on itself.
	ReservedHosts []string
	// CookieDomain is the session cookie's Domain, under which no served
	// origin may sit.
	CookieDomain string
	// PublicScheme and PublicPort are what an address is written with.
	PublicScheme, PublicPort string
	Invalidate               Invalidate
	AfterPublish             site.PublishHook // queues the release's type check (#2793)
	// Fetch reads the URL modules a release bundles at publish (#2774); nil
	// refuses such a release.
	Fetch sitebuild.Fetcher
	// Stylesheets builds the Tailwind compiler a release asks for (#2780);
	// nil refuses such a release.
	Stylesheets func(ctx context.Context, cfg *sitebuild.Config, src fs.FS) (sitebuild.StylesheetCompiler, error)
	// Content renders a release with an environment's content (#2955); nil
	// where the deployment has no managed-resource library.
	Content ContentRenderer
	// Changes writes a change of domains, access or settings into the site's
	// History (#3398); nil writes none.
	Changes site.RecordChange
	// rendering lets one render run at a time on a replica, which is what
	// bounds the memory they can hold.
	rendering sync.Mutex
}

// Actor is who is acting.
type Actor struct {
	Email   string
	Persona string
	Admin   bool
	// EmailUnverified is true when the identity provider said in so many words
	// that it has not verified Email, which then matches no owner or grant.
	EmailUnverified bool
	// Agent, Decided and DecidedBy: an agent's moves wait on a person (#2643, siteenv).
	Agent     bool
	Decided   string
	DecidedBy string
}

// RefusedError is a command refused for a reason the caller can act on.
type RefusedError = releasefiles.RefusedError

func refused(format string, args ...any) error {
	return &RefusedError{Msg: fmt.Sprintf(format, args...)}
}

var errNeedsAdmin = fmt.Errorf("this needs an administrator: %w", site.ErrNotAllowed)

// cfg is the configuration in force.
func (s *Service) cfg() siteconfig.Config {
	if s.Live != nil {
		return s.Live.Get()
	}
	return s.Config
}

// noEnvironment is the error for an environment the site does not have.
func noEnvironment(name string) error {
	return fmt.Errorf("environment %q: %w", name, site.ErrNoEnvironment)
}

// Find reads a site by name or id.
func (s *Service) Find(ctx context.Context, ref string) (*site.Site, error) {
	if strings.HasPrefix(ref, "site_") {
		return s.Store.Get(ctx, ref)
	}
	return s.Store.GetByName(ctx, ref)
}

// Create makes a site with dev, where changes are made, and prod, holding the main
// address (#2617); its creator is its owner. A site and an application share
// the name space of the pages domain, so a name one of them holds is refused,
// and so is a site whose dev or prod address could not be one DNS label.
func (s *Service) Create(ctx context.Context, actor Actor, name, description string) (*site.Site, error) {
	if actor.Email == "" {
		return nil, refused("a site needs an owner with an email")
	}
	name = site.NameFrom(name) // what a person typed becomes the name its addresses use (#2636)
	st := &site.Site{
		ID: sitestore.NewSiteID(), Name: name, Description: description, OwnerEmail: actor.Email, CreatedBy: actor.Email,
		Environments: []site.Environment{{Name: site.EnvDev}, {Name: site.EnvProd}}, MainEnvironment: site.EnvProd,
	}
	if err := st.Validate(); err != nil {
		return nil, refusedBy(err)
	}
	if err := s.notAnApplication(ctx, name); err != nil {
		return nil, err
	}
	for _, env := range []string{site.EnvDev, site.EnvProd} {
		if err := site.ValidateLabel(name, env); err != nil {
			return nil, refusedBy(err)
		}
		if err := s.notAnApplication(ctx, site.EnvLabel(name, env)); err != nil {
			return nil, err
		}
	}
	if err := s.Store.Create(ctx, st); err != nil {
		return nil, err
	}
	return s.Store.Get(ctx, st.ID)
}

// notAnApplication refuses a pages-domain label an application holds.
func (s *Service) notAnApplication(ctx context.Context, label string) error {
	if s.Apps == nil {
		return nil
	}
	if _, err := s.Apps.GetByName(ctx, label); err == nil {
		return refused("%q is the name of an application, and a site address and an application cannot share a name", label)
	}
	return nil
}

// UpdateRequest is a change to a site's record; a nil field is left alone.
type UpdateRequest struct {
	Description *string
	Owner       *string
	// KeepOwner leaves the person who owned the site a person who manages it
	// (#3380).
	KeepOwner bool
	// Media, when set, makes the site's mounts exactly these (#2591). MediaWas
	// is the list they were decided on, nil for the one there is.
	Media    *[]site.Mount
	MediaWas []site.Mount
}

// Update changes a site's record: the description and the owner, which are
// the owner's and administrators'.
func (s *Service) Update(ctx context.Context, actor Actor, ref string, u UpdateRequest) (*site.Site, error) {
	st, err := s.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	before := *st
	if err := s.applyUpdate(ctx, actor, st, u); err != nil {
		return nil, err
	}
	if u.Media != nil {
		if u.MediaWas != nil {
			st.Media = u.MediaWas
		}
		if err := s.setMedia(ctx, actor, st, *u.Media); err != nil {
			return nil, err
		}
	}
	if u.Description != nil || u.Owner != nil {
		if err := s.keepOwner(ctx, actor, &before, st, u.KeepOwner); err != nil {
			return nil, err
		}
		if err := s.Store.Update(ctx, st); err != nil {
			return nil, err
		}
	}
	s.Changed(ctx, actor, st.ID, site.UpdateChanges(&before, st, u.Media != nil)...)
	return s.Store.Get(ctx, st.ID)
}

// keepOwner lets the owner before a move manage the site after it. It is
// written before the move, when it changes nothing for them yet.
func (s *Service) keepOwner(ctx context.Context, actor Actor, before, after *site.Site, keep bool) error {
	was := site.NormalizeEmail(before.OwnerEmail)
	if !keep || was == "" || was == site.NormalizeEmail(after.OwnerEmail) {
		return nil
	}
	return s.Store.SetGrant(ctx, before.ID, &site.Grant{Email: was, Level: site.LevelManage, GrantedBy: actor.Email})
}

func (s *Service) applyUpdate(ctx context.Context, actor Actor, st *site.Site, u UpdateRequest) error {
	if u.Description != nil || u.Owner != nil {
		if err := s.mayOwn(ctx, actor, st); err != nil {
			return err
		}
	}
	if u.Description != nil {
		if n := utf8.RuneCountInString(*u.Description); n > site.MaxDescription && *u.Description != st.Description {
			return refused("The description has %d characters. The limit is %d.", n, site.MaxDescription)
		}
		st.Description = *u.Description
	}
	if u.Owner != nil {
		return s.moveOwner(ctx, st, *u.Owner)
	}
	return nil
}

func (s *Service) moveOwner(ctx context.Context, st *site.Site, owner string) error {
	email := site.NormalizeEmail(owner)
	if !strings.Contains(email, "@") {
		return refused("owner: an email address")
	}
	if s.External != nil && s.External(ctx, email) {
		return refused("%s is external, and only internal people can own a site", email)
	}
	st.OwnerEmail = email
	return nil
}

// Delete removes a site. Administrators only: a site can hold live domains.
func (s *Service) Delete(ctx context.Context, actor Actor, ref string) error {
	st, err := s.Find(ctx, ref)
	if err != nil {
		return err
	}
	if !actor.Admin {
		return s.Denied(ctx, actor, st, errNeedsAdmin)
	}
	keys := s.objectKeys(ctx, st.ID)
	if err := s.Store.Delete(ctx, st.ID); err != nil {
		return err
	}
	s.removeObjects(ctx, keys)
	if s.Content != nil {
		s.Content.Forget(ctx, st.ID)
	}
	return nil
}

// objectKeys lists every object the site holds, read before the rows that name
// them go.
func (s *Service) objectKeys(ctx context.Context, siteID string) []string {
	files, err := s.Store.StoredFiles(ctx, siteID)
	if err != nil {
		slog.WarnContext(ctx, "sites: listing a deleted site's objects failed", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	keys := make([]string, 0, len(files))
	for _, f := range files {
		keys = append(keys, ObjectKey(siteID, f, ""))
		if f.GzipSize > 0 {
			keys = append(keys, ObjectKey(siteID, f, "gz"))
		}
		if f.BrotliSize > 0 {
			keys = append(keys, ObjectKey(siteID, f, "br"))
		}
	}
	return keys
}

// removeObjects deletes a deleted site's objects, a few at a time. A failure
// leaves an object behind and is logged: the site is already gone.
func (s *Service) removeObjects(ctx context.Context, keys []string) {
	if s.Objects == nil {
		return
	}
	var g errgroup.Group
	g.SetLimit(parallelUploads)
	for _, key := range keys {
		g.Go(func() error {
			if err := s.Objects.DeleteObject(context.WithoutCancel(ctx), s.Bucket, key); err != nil {
				slog.WarnContext(ctx, "sites: removing a deleted site's object failed", "error", logsan.SanitizeForLog(err.Error()))
			}
			return nil
		})
	}
	_ = g.Wait()
}

// EnvironmentChange creates an environment or changes it; a nil field is left
// alone.
type EnvironmentChange struct {
	RequiresApproval *bool
	// Public is refused (#2619): public is a setting of a domain. It is read
	// only so the refusal can say so.
	Public       *bool
	InternalView *bool
	// SharedCacheSeconds is how long a CDN or proxy may hold its public files (#2965).
	SharedCacheSeconds *int
	// Folders changes what it serves behind its site's prefixes (#2956), by
	// siteenv: a folder of its own, its records pages or files (#3162), or the
	// site's again. Reason goes with a change that waits on a person.
	Folders []site.FolderChange
	Reason  string
	// Access is who signs in at its private addresses (#2878): platform or application.
	Access *string
	// WhoMayRelease is #2938's setting, checked by siteenv.
	WhoMayRelease *string
	// Keep sets how many releases the environment keeps (0 keeps every one),
	// and KeepDefault returns it to the deployment's default (#2602).
	Keep        *int
	KeepDefault bool
	// Place is where a new environment goes, or where an existing one moves
	// to (#2617).
	Place *site.Place
}

// EnvironmentResult is what setting an environment did.
type EnvironmentResult struct {
	Site *site.Site `json:"site"`
	// Status is StatusDone, or StatusAwaitingApproval for an access change (#2878).
	Status string `json:"status"`
	// Approval is the request an access change waits on.
	Approval *approval.Request `json:"approval,omitempty"`
	// Note says the old environment name was read as dev.
	Note string `json:"note,omitempty"`
}

// ApprovalRequest is the request a change waits on in Approvals, named here so
// the layers above read it through the service.
type ApprovalRequest = approval.Request

// StatusDone is a change that took effect.
const StatusDone = "done"

// SetEnvironment adds an environment or changes its settings or its place. A
// new environment is placed between dev and prod: where the caller says, or,
// when there is only one such place, there. dev never requires approval, and
// dev and prod never move. Taking the approval rule off is an administrator's,
// and so is moving an environment forward past one that requires approval.
func (s *Service) SetEnvironment(ctx context.Context, actor Actor, ref, name string, c EnvironmentChange) (*EnvironmentResult, error) {
	st, err := s.Managed(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	name, aliased := site.CanonicalEnvironment(name)
	t := envTarget{st: st, name: name, env: st.Environment(name)}
	if err := s.checkEnvironmentChange(ctx, actor, t, c); err != nil {
		return nil, err
	}
	place, err := placeFor(actor, t, c.Place)
	if err != nil {
		return nil, err
	}
	checker := siteaccess.Checker{Routes: s.Store, Approvals: s.Approvals, IdentityOf: s.IdentityOf}
	waiting, err := checker.Decide(ctx, approval.Actor{Email: actor.Email, Persona: actor.Persona, Admin: actor.Admin, Agent: actor.Agent}, siteaccess.Change{Site: t.st, Name: t.name, Env: t.env, Access: c.Access})
	var refusal *siteaccess.RefusedError
	switch {
	case errors.As(err, &refusal):
		return nil, refusedBy(err)
	case err != nil:
		return nil, fmt.Errorf("access: %w", err)
	case waiting != nil:
		return &EnvironmentResult{Site: st, Status: StatusAwaitingApproval, Approval: waiting}, nil
	}
	set := site.EnvironmentSettings{RequiresApproval: c.RequiresApproval, InternalView: c.InternalView, SharedCacheSeconds: c.SharedCacheSeconds, Access: c.Access, WhoMayRelease: c.WhoMayRelease, Keep: c.Keep, KeepDefault: c.KeepDefault, Place: place}
	if err := s.Store.SetEnvironment(ctx, st.ID, name, set, actor.Email); err != nil {
		return nil, err
	}
	if s.Invalidate != nil {
		s.Invalidate(st.Name)
	}
	out := &EnvironmentResult{Status: StatusDone}
	if aliased {
		out.Note = site.AliasNote
	}
	if out.Site, err = s.Store.Get(ctx, st.ID); err != nil {
		return nil, err
	}
	s.Changed(ctx, actor, st.ID, site.EnvironmentChanges(st, out.Site, name)...)
	return out, nil
}

// publicOnEnvironment is the refusal of public on an environment (#2619).
func publicOnEnvironment(env string) error {
	return refused("public is a setting of a domain, not of an environment: every address of %s on the pages domain asks for a sign-in. "+
		"Add a domain to %s and set public on it (add_domain with public, or set_domain).", env, env)
}

func (s *Service) checkEnvironmentChange(ctx context.Context, actor Actor, t envTarget, c EnvironmentChange) error {
	if c.Public != nil {
		return publicOnEnvironment(t.name)
	}
	if n := c.SharedCacheSeconds; n != nil && (*n < 0 || *n > site.MaxSharedCacheSeconds) {
		return refused("shared_cache_seconds: 0 for no shared caching, or up to %d", site.MaxSharedCacheSeconds)
	}
	if t.env == nil {
		if err := s.CheckNewEnvironment(ctx, t.st, t.name); err != nil {
			return err
		}
	}
	if t.name == site.EnvDev && isTrue(c.RequiresApproval) {
		return refused("dev takes every publish and edit directly, so it never requires approval")
	}
	if err := s.checkKeep(ctx, actor, t.st, c); err != nil {
		return err
	}
	if t.env != nil && t.env.TakesApprovalOff(c.RequiresApproval) && !actor.Admin {
		return fmt.Errorf("an administrator removes an environment's approval rule: %w", site.ErrNotAllowed)
	}
	return nil
}

// placeFor is the place an environment is written with: for a new one, the
// place asked for or the one place there is; for an existing one, the place
// it moves to, nil when it stays.
func placeFor(actor Actor, t envTarget, p *site.Place) (*site.Place, error) {
	order := t.st.Order()
	if t.env == nil {
		place, err := site.PlaceNew(order, t.name, p)
		if err != nil {
			return nil, refusedBy(err)
		}
		return place, nil
	}
	if p == nil {
		return nil, nil //nolint:nilnil // nil place: the environment stays where it is
	}
	switch t.name {
	case site.EnvDev:
		return nil, refused("dev is always first, so it cannot be moved. Move an environment between dev and prod instead.")
	case site.EnvProd:
		return nil, refused("prod is always last, so it cannot be moved. Move an environment between dev and prod instead.")
	}
	placed, err := site.Placed(order, t.name, p)
	if err != nil {
		return nil, refusedBy(err)
	}
	if gated := t.st.PassedGated(order, placed, t.name); gated != "" && !actor.Admin {
		return nil, fmt.Errorf("an administrator moves %s past %s, which requires approval: the environment after %s would take a release %s never approved: %w",
			t.name, gated, gated, gated, site.ErrNotAllowed)
	}
	return p, nil
}

// CheckNewEnvironment refuses a name that is not one, whose address could not
// be one DNS label, or whose address an application holds.
func (s *Service) CheckNewEnvironment(ctx context.Context, st *site.Site, name string) error {
	if len(st.Environments) >= site.MaxEnvironments {
		return refused("This site has %d environments, which is the limit. Remove one first.", len(st.Environments))
	}
	if err := site.ValidateEnvironment(name); err != nil {
		return refusedBy(err)
	}
	if err := site.ValidateLabel(st.Name, name); err != nil {
		return refusedBy(err)
	}
	return s.notAnApplication(ctx, site.EnvLabel(st.Name, name))
}

// isTrue reports whether an optional setting is set to true.
func isTrue(b *bool) bool { return b != nil && *b }

// refusedBy is a refusal whose reason is err's.
func refusedBy(err error) error { return &RefusedError{Msg: err.Error()} }

// envTarget is one environment of a site, which may not exist yet.
type envTarget struct {
	st   *site.Site
	name string
	env  *site.Environment
}

// SetMainEnvironment gives the site's main address to an environment, or to
// none with env "". It changes what people reach at the site's main address,
// so it is the owner's or an administrator's.
func (s *Service) SetMainEnvironment(ctx context.Context, actor Actor, ref, env string) (*site.Site, error) {
	st, err := s.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if err := s.mayOwn(ctx, actor, st); err != nil {
		return nil, err
	}
	env, _ = site.CanonicalEnvironment(strings.TrimSpace(env))
	if env != "" && st.Environment(env) == nil {
		return nil, noEnvironment(env)
	}
	if err := s.Store.SetMainEnvironment(ctx, st.ID, env); err != nil {
		return nil, err
	}
	if env != st.MainEnvironment {
		s.Changed(ctx, actor, st.ID, site.Change{Kind: site.ChangeSettings, Action: site.ActionMainAddress, Detail: env})
	}
	if s.Invalidate != nil {
		s.Invalidate(st.Name)
	}
	return s.Store.Get(ctx, st.ID)
}

// repoint is one decided move of an environment's pointer.
type repoint struct {
	st     *site.Site
	env    *site.Environment
	to     int
	looked int // the release a promotion names, 0 for none
	action string
}

func (s *Service) move(ctx context.Context, actor Actor, m repoint) error {
	if err := undecided(actor, m.env.Name); err != nil {
		return err
	}
	rendered, err := s.moveContent(ctx, m)
	if err != nil {
		return err
	}
	err = s.Store.Point(ctx, site.Pointer{
		SiteID: m.st.ID, Environment: m.env.Name, After: m.env.Release, From: m.st.Before(m.env.Name), Looked: m.looked, To: m.to, Action: m.action, Actor: actor.Email, DecidedBy: actor.DecidedBy, Render: rendered,
	})
	if errors.Is(err, site.ErrPruned) {
		// A sweep pruned the release after it was checked (#2602).
		return prunedRefusal(m.st, m.to)
	}
	if err != nil {
		return holdRefusal(err)
	}
	if s.Invalidate != nil {
		s.Invalidate(m.st.Name)
	}
	return nil
}

// Addressing is where the deployment's sites answer, as the configuration in
// force names it.
func (s *Service) Addressing() site.Addressing {
	return site.Addressing{PagesDomain: s.cfg().PagesDomain, Scheme: s.PublicScheme, Port: s.PublicPort}
}

// Address is where people reach an environment: the first of its domains,
// otherwise its address on the pages domain, "" for none.
func (s *Service) Address(ctx context.Context, st *site.Site, environment string) string {
	domains, err := s.Store.SiteDomains(ctx, st.ID)
	if err != nil {
		domains = nil
	}
	return s.Addressing().Address(st, environment, domains)
}

// EnvironmentOwner is the owner of the site holding the environment, for an
// application adding the environment as a part. A site without it has an owner
// too, who alone is told that it is not there.
func (s *Service) EnvironmentOwner(ctx context.Context, ref, environment string) (string, error) {
	st, err := s.Find(ctx, ref)
	if err != nil {
		return "", err
	}
	if st.Environment(environment) == nil {
		return st.OwnerEmail, noEnvironment(environment)
	}
	return st.OwnerEmail, nil
}

// SiteEnvironments is every environment of every site, for an application's
// search for parts to add, which chooses among them by its own rule (#2613).
func (s *Service) SiteEnvironments(ctx context.Context) ([]application.SiteEnvironment, error) {
	sites, err := s.Store.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing sites: %w", err)
	}
	out := []application.SiteEnvironment{}
	for _, st := range sites {
		for _, e := range st.Environments {
			out = append(out, application.SiteEnvironment{Site: st.Name, Environment: e.Name, Owner: st.OwnerEmail, UpdatedAt: cmp.Or(e.UpdatedAt, st.UpdatedAt)})
		}
	}
	return out, nil
}

// ReleaseExists reports whether a site has the numbered release.
func (s *Service) ReleaseExists(ctx context.Context, ref string, number int) bool {
	st, err := s.Find(ctx, ref)
	if err != nil {
		return false
	}
	_, err = s.Store.Release(ctx, st.ID, number)
	return err == nil
}

// ApplyPin points an environment at the release an application's release or
// rollback pins. An application release is an administrator's act, so it
// needs no separate approval.
func (s *Service) ApplyPin(ctx context.Context, actorEmail, siteRef, environment string, number int) error {
	st, err := s.Find(ctx, siteRef)
	if err != nil {
		return err
	}
	env := st.Environment(environment)
	if env == nil {
		return noEnvironment(environment)
	}
	if env.Release == number {
		return nil
	}
	if _, err := s.liveRelease(ctx, st, number); err != nil {
		return err
	}
	return s.move(ctx, Actor{Email: actorEmail, Admin: true}, repoint{st: st, env: env, to: number, action: site.ActionApplication})
}

// Media (#2591): a site serves managed-resource folders at URL prefixes on
// every environment. Mounting is a publishing act: whoever mounts must manage
// the site and be able to read the folder, and its files are then public on a
// public environment, as the grant references makes on an asset. An empty
// folder is mounted only by someone who may write to it (#3007).

// MediaFolders checks a folder a caller mounts, reading the caller from ctx.
type MediaFolders interface {
	CheckFolder(ctx context.Context, m site.Mount) error
}

// MediaStore keeps a site's mounts.
type MediaStore interface {
	SetMedia(ctx context.Context, siteID string, had, mounts []site.Mount, actor string) error
	// SetEnvironmentMedia makes an environment's own folders exactly mounts,
	// ErrFoldersMoved when they changed after since (#2956).
	SetEnvironmentMedia(ctx context.Context, env site.EnvironmentRef, mounts []site.Mount, since *time.Time, actor string) error
}

// ErrNoFolder is a folder the caller can neither read nor write to.
var ErrNoFolder = errors.New("no such folder")

// setMedia makes a site's mounts exactly mounts. A mount already in place
// unchanged is not checked again; each new or changed one is checked against
// the caller.
func (s *Service) setMedia(ctx context.Context, actor Actor, st *site.Site, mounts []site.Mount) error {
	if err := s.MayEdit(ctx, actor, st); err != nil {
		return err
	}
	if s.MediaFolders == nil || s.MediaStore == nil {
		return refused("this deployment cannot mount media: it has no managed-resource library")
	}
	clean, err := site.ValidateMounts(mounts)
	if err != nil {
		return refusedBy(err)
	}
	for _, m := range clean {
		if slices.ContainsFunc(st.Media, m.Same) {
			continue
		}
		if err := s.MediaFolders.CheckFolder(ctx, m); err != nil {
			return &RefusedError{Err: ErrNoFolder, Msg: fmt.Sprintf("media: there is no folder %q in the %s library that you can read, and you cannot write there to start one, so it cannot be mounted at %s", m.Folder, m.Scope, m.Prefix)}
		}
	}
	if err := s.MediaStore.SetMedia(ctx, st.ID, st.Media, clean, actor.Email); err != nil {
		return foldersMoved(err)
	}
	if s.Invalidate != nil {
		s.Invalidate(st.Name)
	}
	return nil
}

// foldersMoved is err in words for a person when somebody else was first.
func foldersMoved(err error) error {
	if errors.Is(err, site.ErrFoldersMoved) {
		return &RefusedError{Msg: err.Error(), Err: err}
	}
	return err
}

// Changed writes what actor changed on a site into its History (#3398). The
// domain of an application is of no site, and has none.
func (s *Service) Changed(ctx context.Context, actor Actor, siteID string, changes ...site.Change) {
	if s.Changes == nil || siteID == "" {
		return
	}
	for _, c := range changes {
		c.SiteID, c.Actor, c.DecidedBy = siteID, actor.Email, actor.DecidedBy
		s.Changes(ctx, c)
	}
}
