package sitedomain

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// UndoKind names a change of a site's domains among the changes that can be
// taken back.
const UndoKind = "site-domains"

// Rows changes a site's domains together.
type Rows interface {
	SwapDomains(ctx context.Context, siteID string, had, want []site.Domain) error
}

// Service changes domains as siteenv does, says who has a domain that is
// taken, moves one between environments, and keeps each change to take back.
type Service struct {
	Ops  siteenv.Ops
	Rows Rows
	// Keep stores what a change replaced; nil keeps nothing.
	Keep func(ctx context.Context, step undo.Step) (*undo.Ticket, error)
	// Target and Addresses are where domains point, as administrators saved
	// them.
	Target    func() string
	Addresses func() []string
}

// Result is a changed domain, the records it needs, and the way back.
type Result struct {
	*siteenv.DomainResult
	Records []Record     `json:"records"`
	Undo    *undo.Ticket `json:"undo,omitempty"`
}

// Changed is the answer to a change that leaves no domain to show.
type Changed struct {
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// Records are the DNS records host needs here.
func (s *Service) Records(host string) []Record { return Records(host, s.Target(), s.Addresses()) }

// TakenError refuses a domain that is in use. Site and Owner are set only for
// a caller who may know of the site.
type TakenError struct {
	Site, Owner, Application string
	Here                     bool
}

func (e *TakenError) Error() string {
	switch {
	case e.Here:
		return "This site already has this domain."
	case e.Site != "":
		return fmt.Sprintf("The site “%s” uses this domain. Its owner, %s, must remove it there first.", e.Site, e.Owner)
	case e.Application != "":
		return fmt.Sprintf("The application “%s” uses this domain. Remove it there first.", e.Application)
	}
	return "Something else on this portal already uses this domain. Ask an administrator who has it, or choose another domain."
}

// Unwrap is the error it stands for.
func (*TakenError) Unwrap() error { return site.ErrDomainTaken }

// Check refuses a domain that could not be added, as adding it would.
func (s *Service) Check(ctx context.Context, actor sitesvc.Actor, siteID, host string) error {
	return s.known(ctx, actor, siteID, host, s.Ops.CheckDomain(ctx, host))
}

// known is err, with who has the domain when it is taken.
func (s *Service) known(ctx context.Context, actor sitesvc.Actor, siteID, host string, err error) error {
	if !errors.Is(err, site.ErrDomainTaken) {
		return err
	}
	d, readErr := s.Ops.Store.Domain(ctx, host)
	if readErr != nil {
		return &TakenError{}
	}
	if d.SiteID == "" {
		if actor.Admin {
			return &TakenError{Application: d.Application}
		}
		return &TakenError{}
	}
	if d.SiteID == siteID {
		return &TakenError{Here: true}
	}
	st, readErr := s.Ops.Store.Get(ctx, d.SiteID)
	if readErr != nil || !s.sees(ctx, actor, st) {
		return &TakenError{}
	}
	return &TakenError{Site: st.Name, Owner: st.OwnerEmail}
}

// sees reports whether the caller may know of a site: they manage it, or can
// open some of it.
func (s *Service) sees(ctx context.Context, actor sitesvc.Actor, st *site.Site) bool {
	if p, err := s.Ops.PermissionsOf(ctx, actor, st); err == nil && p.Manage {
		return true
	}
	envs, err := s.Ops.OpenableEnvironments(ctx, actor, st)
	return err == nil && len(envs) > 0
}

// Add adds a domain, which may be a pasted web address, with its role.
func (s *Service) Add(ctx context.Context, actor sitesvc.Actor, req sitesvc.DomainRequest, role siteenv.DomainRole) (*Result, error) {
	req.Hostname = HostOf(req.Hostname)
	if req.Application != "" {
		res, err := s.Ops.AddDomainWithRole(ctx, actor, req, role)
		if err != nil {
			return nil, s.known(ctx, actor, "", req.Hostname, err)
		}
		return &Result{DomainResult: res, Records: s.Records(req.Hostname)}, nil
	}
	st, err := s.Ops.Find(ctx, req.Site)
	if err != nil {
		return nil, err
	}
	out, err := s.change(ctx, actor, st, func() (*siteenv.DomainResult, error) { return s.Ops.AddDomainWithRole(ctx, actor, req, role) })
	if err != nil {
		return nil, s.known(ctx, actor, st.ID, req.Hostname, err)
	}
	return out, nil
}

// Set changes who can open a domain and its role.
func (s *Service) Set(ctx context.Context, actor sitesvc.Actor, host string, c siteenv.DomainChange) (*Result, error) {
	st, err := s.siteOf(ctx, actor, host)
	if err != nil {
		return nil, err
	}
	return s.change(ctx, actor, st, func() (*siteenv.DomainResult, error) { return s.Ops.SetDomain(ctx, actor, host, c) })
}

// Remove removes a domain; the ones that redirect to it open the site
// themselves.
func (s *Service) Remove(ctx context.Context, actor sitesvc.Actor, host string) (*Changed, error) {
	d, err := s.Ops.Store.Domain(ctx, site.NormalizeHost(host))
	if err != nil {
		return nil, err
	}
	if d.SiteID == "" {
		return s.removeApplication(ctx, actor, d)
	}
	st, err := s.siteOf(ctx, actor, host)
	if err != nil {
		return nil, err
	}
	res, err := s.change(ctx, actor, st, func() (*siteenv.DomainResult, error) { return nil, s.Ops.RemoveDomain(ctx, actor, host) })
	if err != nil {
		return nil, err
	}
	return &Changed{Undo: res.Undo}, nil
}

// Move has a domain open another environment. It becomes the main domain of
// one that has none.
func (s *Service) Move(ctx context.Context, actor sitesvc.Actor, host, to string) (*Result, error) {
	st, err := s.siteOf(ctx, actor, host)
	if err != nil {
		return nil, err
	}
	had, err := s.Ops.Store.SiteDomains(ctx, st.ID)
	if err != nil {
		return nil, err
	}
	want, err := moved(st, had, site.NormalizeHost(host), to)
	if err != nil {
		return nil, err
	}
	if err := s.may(ctx, actor, st, had, want); err != nil {
		return nil, err
	}
	return s.change(ctx, actor, st, func() (*siteenv.DomainResult, error) {
		if err := s.swap(ctx, actor, st, had, want); err != nil {
			return nil, err
		}
		d, err := s.Ops.Store.Domain(ctx, site.NormalizeHost(host))
		return &siteenv.DomainResult{DomainResult: &sitesvc.DomainResult{Status: siteenv.StatusDone, Domain: d}}, err
	})
}

// moved is the site's domains once host opens the environment to.
func moved(st *site.Site, had []site.Domain, host, to string) ([]site.Domain, error) {
	to, _ = site.CanonicalEnvironment(to)
	if st.Environment(to) == nil {
		return nil, fmt.Errorf("environment %q: %w", to, site.ErrNoEnvironment)
	}
	if to == site.EnvDev {
		return nil, &sitesvc.RefusedError{Msg: "dev cannot have a domain, because people change the website there. Choose another environment."}
	}
	want, main := slices.Clone(had), false
	var d *site.Domain
	for i := range want {
		if want[i].Hostname == host {
			d = &want[i]
			continue
		}
		main = main || want[i].Environment == to && want[i].Primary
	}
	if d == nil {
		return nil, site.ErrNoDomain
	}
	if d.Primary && slices.ContainsFunc(had, func(o site.Domain) bool { return o.RedirectsTo == host }) {
		return nil, &sitesvc.RefusedError{Msg: "Other domains redirect to " + host + ". Make another one the main domain first, or have them open the website themselves."}
	}
	d.Environment, d.Primary, d.Mode = to, !main, site.DomainServe
	return want, nil
}

// siteOf is the site of a domain, for someone who manages it.
func (s *Service) siteOf(ctx context.Context, actor sitesvc.Actor, host string) (*site.Site, error) {
	d, err := s.Ops.Store.Domain(ctx, site.NormalizeHost(host))
	if err != nil {
		return nil, err
	}
	if d.SiteID == "" {
		return nil, &sitesvc.RefusedError{Msg: "An application uses this domain. It opens by the application's own rules."}
	}
	return s.Ops.DomainSite(ctx, actor, d)
}

// swap puts the site's domains from had to want, has every replica route them,
// and writes the History.
func (s *Service) swap(ctx context.Context, actor sitesvc.Actor, st *site.Site, had, want []site.Domain) error {
	if err := s.Rows.SwapDomains(ctx, st.ID, had, want); err != nil {
		return err
	}
	if s.Ops.Invalidate != nil {
		for _, d := range slices.Concat(had, want) {
			s.Ops.Invalidate(d.Hostname)
		}
	}
	s.Ops.Changed(ctx, actor, st.ID, site.DomainChanges(had, want)...)
	return nil
}

// snapshot is a site's domains before and after a change.
type snapshot struct {
	Before []row `json:"before"`
	After  []row `json:"after"`
}

type row struct {
	Hostname    string    `json:"hostname"`
	Environment string    `json:"environment"`
	Public      bool      `json:"public"`
	Primary     bool      `json:"primary"`
	Mode        string    `json:"mode"`
	CreatedBy   string    `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
}

func rowsOf(list []site.Domain) []row {
	out := make([]row, 0, len(list))
	for _, d := range list {
		out = append(out, row{d.Hostname, d.Environment, d.Public, d.Primary, d.Mode, d.CreatedBy, d.CreatedAt})
	}
	return out
}

func domainsOf(list []row) []site.Domain {
	out := make([]site.Domain, 0, len(list))
	for _, r := range list {
		out = append(out, site.Domain{Hostname: r.Hostname, Environment: r.Environment, Public: r.Public, Primary: r.Primary, Mode: r.Mode, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt})
	}
	return out
}

// change makes a change and keeps the way back, when the caller could also
// make the opposite change now.
func (s *Service) change(ctx context.Context, actor sitesvc.Actor, st *site.Site, do func() (*siteenv.DomainResult, error)) (*Result, error) {
	before, err := s.Ops.Store.SiteDomains(ctx, st.ID)
	if err != nil {
		return nil, err
	}
	res, err := do()
	if err != nil {
		return nil, err
	}
	out := &Result{DomainResult: res, Records: []Record{}}
	if res != nil && res.DomainResult != nil && res.Domain != nil {
		out.Records = s.Records(res.Hostname)
	}
	out.Undo = s.wayBack(ctx, actor, st, before)
	return out, nil
}

// wayBack keeps what a change replaced, nil when nothing changed or the caller
// could not make the opposite change now. The change is made by then, so a
// failure leaves only the way back out.
func (s *Service) wayBack(ctx context.Context, actor sitesvc.Actor, st *site.Site, before []site.Domain) *undo.Ticket {
	after, err := s.Ops.Store.SiteDomains(ctx, st.ID)
	if err != nil || s.Keep == nil || site.SameDomains(before, after) || s.may(ctx, actor, st, after, before) != nil {
		return nil
	}
	t, err := s.Keep(ctx, undo.Step{Kind: UndoKind, Subject: st.ID, By: actor.Email, Before: snapshot{rowsOf(before), rowsOf(after)}})
	if err != nil {
		slog.ErrorContext(ctx, "sites: keeping a change of domains", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return t
}

// may refuses to put a site's domains from had to want for someone who could
// not make each change one by one: opening an environment to anyone is the
// owner's, and an administrator's where the environment requires approval, and
// so is taking a domain off such an environment. An assistant opens nothing.
func (s *Service) may(ctx context.Context, actor sitesvc.Actor, st *site.Site, had, want []site.Domain) error {
	perms, err := s.Ops.PermissionsOf(ctx, actor, st)
	if err != nil {
		return err
	}
	if !perms.Manage {
		return s.Ops.Denied(ctx, actor, st, site.ErrNotAllowed)
	}
	for _, d := range want {
		if err := mayOpen(actor, st, perms, had, d); err != nil {
			return err
		}
	}
	for _, d := range had {
		if gated(actor, st, d.Environment) && !slices.ContainsFunc(want, func(w site.Domain) bool { return w.Hostname == d.Hostname && w.Environment == d.Environment }) {
			return &sitesvc.RefusedError{Err: site.ErrNotAllowed, Msg: d.Environment + " needs approvals, so only an administrator can take a domain off it."}
		}
	}
	return nil
}

// mayOpen refuses a domain that would open its environment to anyone, and did
// not before, for someone who could not do that alone.
func mayOpen(actor sitesvc.Actor, st *site.Site, perms sitesvc.Permissions, had []site.Domain, d site.Domain) error {
	switch {
	case !d.Public || opened(had, d):
		return nil
	case !perms.Own || actor.Agent:
		return &sitesvc.RefusedError{Err: site.ErrNotAllowed, Msg: "This opens " + d.Environment + " to everyone at " + d.Hostname + ". Only the owner of the site or an administrator can do that."}
	case gated(actor, st, d.Environment):
		return &sitesvc.RefusedError{Msg: d.Environment + " needs an approval before it opens to everyone at " + d.Hostname + ". Require sign-in at the domain first, then ask for it to be public."}
	}
	return nil
}

// gated reports whether an environment requires approval of what actor does.
func gated(actor sitesvc.Actor, st *site.Site, env string) bool {
	e := st.Environment(env)
	return e != nil && e.RequiresApproval && !actor.Admin
}

// opened reports whether d already opens its environment to anyone in list.
func opened(list []site.Domain, d site.Domain) bool {
	return slices.ContainsFunc(list, func(o site.Domain) bool {
		return o.Hostname == d.Hostname && o.Environment == d.Environment && o.Public
	})
}

// MayRestore refuses an actor who could not make the opposite change now.
func (s *Service) MayRestore(ctx context.Context, actor sitesvc.Actor, siteID string, before json.RawMessage) error {
	var snap snapshot
	if err := json.Unmarshal(before, &snap); err != nil {
		return fmt.Errorf("reading what the domains were: %w", err)
	}
	st, err := s.Ops.Store.Get(ctx, siteID)
	if errors.Is(err, site.ErrNotFound) {
		return undo.ErrChanged
	}
	if err != nil {
		return fmt.Errorf("reading the site: %w", err)
	}
	err = s.may(ctx, actor, st, domainsOf(snap.After), domainsOf(snap.Before))
	if _, refused := errors.AsType[*sitesvc.RefusedError](err); refused || errors.Is(err, site.ErrNotAllowed) || errors.Is(err, site.ErrNotFound) {
		return undo.ErrNotAllowed
	}
	return err
}

// Restore takes a change back for actor, by the rules of the change itself.
func (s *Service) Restore(ctx context.Context, actor sitesvc.Actor, siteID string, before json.RawMessage) error {
	var snap snapshot
	if err := json.Unmarshal(before, &snap); err != nil {
		return fmt.Errorf("reading what the domains were: %w", err)
	}
	st, err := s.Ops.Store.Get(ctx, siteID)
	if err != nil {
		return undo.ErrChanged
	}
	had, want := domainsOf(snap.After), domainsOf(snap.Before)
	if err := s.may(ctx, actor, st, had, want); err != nil {
		return undo.ErrChanged
	}
	err = s.swap(ctx, actor, st, had, want)
	if _, refused := errors.AsType[*sitesvc.RefusedError](err); refused || errors.Is(err, site.ErrDomainsChanged) || errors.Is(err, site.ErrDomainTaken) || errors.Is(err, site.ErrNoEnvironment) {
		return undo.ErrChanged
	}
	return err
}
