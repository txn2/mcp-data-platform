// Package siteteam is site access for a project's team (#2910): a grant on a
// site whose recipient is the team of a project the site is linked to. It is
// the one place a project's team opens a linked item, and it is the site's
// grant: made by someone who manages the site and sees the project, listed
// on the site's access, removed with the link.
//
// The access check reads the team as it stands on every request
// (internal/site/sitestore SiteAccess and HeldLevel, through the reader the
// projects layer installs with teamgrant.Install); this package makes, lists and
// removes the grants.
package siteteam

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
)

// Store keeps the grants.
type Store interface {
	TeamGrants(ctx context.Context, siteID string) ([]teamgrant.Grant, error)
	SetTeamGrant(ctx context.Context, siteID string, g *teamgrant.Grant) error
	RemoveTeamGrant(ctx context.Context, siteID, projectID string) error
}

// Sites is what of the sites service this needs.
type Sites interface {
	Find(ctx context.Context, ref string) (*site.Site, error)
	PermissionsOf(ctx context.Context, actor sitesvc.Actor, st *site.Site) (sitesvc.Permissions, error)
	MayEdit(ctx context.Context, actor sitesvc.Actor, st *site.Site) error
}

// Projects is what of projects this needs, as the caller sees them.
type Projects interface {
	// Linked is the name of a project the actor sees that links the site,
	// false when they do not see it or it does not link the site.
	Linked(ctx context.Context, actor sitesvc.Actor, projectID, siteName string) (string, bool)
	// Reach is who a project's team names, false for a project the actor
	// does not see; Count how many people and personas, for anyone.
	Reach(ctx context.Context, actor sitesvc.Actor, projectID string) (people, personas []string, ok bool)
	Count(ctx context.Context, projectID string) (people, personas int)
	// Stands is how people stand on a project's team, read once for many.
	Stands(ctx context.Context, projectID string) (func(email string, personas []string, external bool) teamgrant.Standing, error)
	// Note records a change in the project's audit trail.
	Note(ctx context.Context, actor sitesvc.Actor, action, projectID string, detail map[string]any)
	// Linking is the projects the actor sees that link the site: the ones a
	// grant may name.
	Linking(ctx context.Context, actor sitesvc.Actor, siteName string) []ProjectRef
}

// ProjectRef is a project a grant may name.
type ProjectRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// installed is the projects layer as it installed itself (Install): sites
// are assembled before projects, and a deployment without projects has none.
var installed atomic.Pointer[Projects]

// Install makes the projects layer what every Service reads.
func Install(p Projects) { installed.Store(&p) }

// errNoProjects refuses a team grant where the deployment runs no projects.
var errNoProjects = refused("this deployment has no projects to grant a team from")

// Service makes, lists and removes team grants.
type Service struct {
	Sites Sites
	Store Store
	// Projects is the projects layer; nil reads the installed one.
	Projects Projects
	// SiteAudit records a removal no site surface made (an unlink, a deleted
	// project) as the manage_site revoke it stands for; nil records none.
	SiteAudit func(ctx context.Context, actor sitesvc.Actor, siteName string, params map[string]any)
	// Changes writes a grant into the site's History (#3398); nil writes none.
	Changes site.RecordChange
}

// changed writes a team's access given or, with site.ActionUnshared, taken.
func (s *Service) changed(ctx context.Context, actor sitesvc.Actor, action, siteID string, g teamgrant.Grant) {
	if s.Changes == nil {
		return
	}
	s.Changes(ctx, site.Change{
		SiteID: siteID, Kind: site.ChangeAccess, Action: action, Environments: g.Environments, Subject: g.ProjectID, SubjectKind: site.SubjectTeam,
		Detail: g.Level, Actor: actor.Email, DecidedBy: actor.DecidedBy,
	})
}

// The project audit actions.
const (
	ActionGrant  = "site_access_grant"
	ActionRevoke = "site_access_revoke"
)

// The details a project's note names a grant's site and level under.
const (
	keySite  = "site"
	keyLevel = "level"
)

// Grant is a team grant as one manager of the site sees it: the project's
// name and who it names when they see the project; only how many when not.
type Grant struct {
	teamgrant.Grant
	// ProjectName is "" for a project the reader does not see; the portal
	// says "A project's team".
	ProjectName string   `json:"project_name"`
	People      []string `json:"people"`
	Personas    []string `json:"personas"`
	// PeopleCount and PersonaCount are how many people and personas the
	// team names, for every reader.
	PeopleCount  int `json:"people_count"`
	PersonaCount int `json:"persona_count"`
}

// projects is the projects layer this reads, nil for none.
func (s *Service) projects() Projects {
	if s.Projects != nil {
		return s.Projects
	}
	if p := installed.Load(); p != nil {
		return *p
	}
	return nil
}

// Candidates is the projects linking a site whose team the actor may give
// access: none to someone who does not manage the site.
func (s *Service) Candidates(ctx context.Context, actor sitesvc.Actor, ref string) ([]ProjectRef, error) {
	st, _, err := s.permissions(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	projects := s.projects()
	if projects == nil {
		return []ProjectRef{}, nil
	}
	return projects.Linking(ctx, actor, st.Name), nil
}

func refused(format string, args ...any) error {
	return &sitesvc.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

// permissions reads what actor may do to a site, refusing anyone who does
// not manage it.
func (s *Service) permissions(ctx context.Context, actor sitesvc.Actor, ref string) (*site.Site, sitesvc.Permissions, error) {
	st, err := s.Sites.Find(ctx, ref)
	if err != nil {
		return nil, sitesvc.Permissions{}, err
	}
	p, err := s.Sites.PermissionsOf(ctx, actor, st)
	if err != nil {
		return nil, sitesvc.Permissions{}, err
	}
	if !p.Manage {
		return nil, p, s.Sites.MayEdit(ctx, actor, st)
	}
	return st, p, nil
}

// List is the team grants on a site, for someone who manages it.
func (s *Service) List(ctx context.Context, actor sitesvc.Actor, ref string) ([]Grant, error) {
	st, _, err := s.permissions(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	grants, err := s.Store.TeamGrants(ctx, st.ID)
	if err != nil {
		return nil, err
	}
	out := make([]Grant, 0, len(grants))
	projects := s.projects()
	for _, g := range grants {
		out = append(out, view(ctx, projects, actor, st, g))
	}
	return out, nil
}

// Stands is how people stand on the team of a project.
func (s *Service) Stands(ctx context.Context, projectID string) (func(email string, personas []string, external bool) teamgrant.Standing, error) {
	if p := s.projects(); p != nil {
		return p.Stands(ctx, projectID)
	}
	return func(string, []string, bool) teamgrant.Standing { return teamgrant.Standing{} }, nil
}

// Names is the teams a site is shared with, for someone who manages it: each
// by its project's name, or as a project's team to a reader who does not see
// the project (#3256).
func (s *Service) Names(ctx context.Context, actor sitesvc.Actor, ref string) ([]string, error) {
	grants, err := s.List(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(grants))
	for _, g := range grants {
		if g.ProjectName == "" {
			out = append(out, "a project's team")
			continue
		}
		out = append(out, "the "+g.ProjectName+" team")
	}
	return out, nil
}

func view(ctx context.Context, projects Projects, actor sitesvc.Actor, st *site.Site, g teamgrant.Grant) Grant {
	v := Grant{Grant: g, People: []string{}, Personas: []string{}}
	if projects == nil {
		return v
	}
	v.PeopleCount, v.PersonaCount = projects.Count(ctx, g.ProjectID)
	if name, ok := projects.Linked(ctx, actor, g.ProjectID, st.Name); ok {
		v.ProjectName = name
		if people, personas, ok := projects.Reach(ctx, actor, g.ProjectID); ok {
			v.People, v.Personas = people, personas
		}
	}
	return v
}

// GrantRequest names the project whose team is given access, the level, and
// for a view grant the private environments it opens (none is every one).
type GrantRequest struct {
	Project      string
	Level        string
	Environments []string
}

// Grant gives a project's team access to a site. The caller manages the
// site and sees a project the site is linked to; a manage grant, like any
// manage grant, needs owner authority.
func (s *Service) Grant(ctx context.Context, actor sitesvc.Actor, ref string, req GrantRequest) (*Grant, error) {
	st, perms, err := s.permissions(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	projects := s.projects()
	if projects == nil {
		return nil, errNoProjects
	}
	g, err := grantOf(st, perms, actor, req)
	if err != nil {
		return nil, err
	}
	name, ok := projects.Linked(ctx, actor, g.ProjectID, st.Name)
	if !ok {
		return nil, refused("no project %q that you can see links site %q; link the site to the project first", g.ProjectID, st.Name)
	}
	current, had, err := s.current(ctx, st.ID, g.ProjectID)
	if err != nil {
		return nil, err
	}
	if had && current.Level == site.LevelManage && !perms.Own {
		return nil, fmt.Errorf("only the owner of site %q or an administrator changes a team's manage grant: %w", st.Name, site.ErrNotAllowed)
	}
	if err := s.Store.SetTeamGrant(ctx, st.ID, &g); err != nil {
		return nil, err
	}
	s.changed(ctx, actor, site.ActionShared, st.ID, g)
	projects.Note(ctx, actor, ActionGrant, g.ProjectID, map[string]any{
		keySite: st.Name, keyLevel: g.Level, "environments": g.Environments, "project_name": name, "changed": had,
	})
	v := view(ctx, projects, actor, st, g)
	return &v, nil
}

// grantOf is the grant req asks for, its level and environments checked: a
// manage grant, like any manage grant, needs owner authority.
func grantOf(st *site.Site, perms sitesvc.Permissions, actor sitesvc.Actor, req GrantRequest) (teamgrant.Grant, error) {
	g := teamgrant.Grant{ProjectID: strings.TrimSpace(req.Project), Level: req.Level, GrantedBy: actor.Email}
	if g.Level == "" {
		g.Level = site.LevelView
	}
	if !site.ValidLevel(g.Level) {
		return g, refused("level: %s or %s", site.LevelManage, site.LevelView)
	}
	if g.Level == site.LevelManage && !perms.Own {
		return g, fmt.Errorf("only the owner of site %q or an administrator gives a team manage: %w", st.Name, site.ErrNotAllowed)
	}
	var err error
	g.Environments, err = environments(st, g.Level, req.Environments)
	return g, err
}

// current is the team's grant on a site, false for none.
func (s *Service) current(ctx context.Context, siteID, projectID string) (teamgrant.Grant, bool, error) {
	grants, err := s.Store.TeamGrants(ctx, siteID)
	if err != nil {
		return teamgrant.Grant{}, false, err
	}
	for _, g := range grants {
		if g.ProjectID == projectID {
			return g, true, nil
		}
	}
	return teamgrant.Grant{}, false, nil
}

// Revoke removes a team's grant from a site. Anyone who manages the site
// removes a view grant, whether or not they see the project; a manage grant
// is the owner's to remove.
func (s *Service) Revoke(ctx context.Context, actor sitesvc.Actor, ref, projectID string) error {
	st, perms, err := s.permissions(ctx, actor, ref)
	if err != nil {
		return err
	}
	g, had, err := s.current(ctx, st.ID, strings.TrimSpace(projectID))
	if err != nil {
		return err
	}
	if !had {
		return refused("site %q has no grant to that project's team", st.Name)
	}
	if g.Level == site.LevelManage && !perms.Own {
		return fmt.Errorf("only the owner of site %q or an administrator removes a team's manage grant: %w", st.Name, site.ErrNotAllowed)
	}
	if err := s.Store.RemoveTeamGrant(ctx, st.ID, g.ProjectID); err != nil {
		return err
	}
	s.changed(ctx, actor, site.ActionUnshared, st.ID, g)
	if projects := s.projects(); projects != nil {
		projects.Note(ctx, actor, ActionRevoke, g.ProjectID, map[string]any{keySite: st.Name, keyLevel: g.Level})
	}
	return nil
}

// Unlinked removes the grant a project's team holds on a site the project
// no longer links: the project layer authorized the unlink or the delete,
// and the grant lasts as long as the link.
func (s *Service) Unlinked(ctx context.Context, actor sitesvc.Actor, projectID, siteName string) {
	st, err := s.Sites.Find(ctx, siteName)
	if err != nil {
		return
	}
	g, had, err := s.current(ctx, st.ID, projectID)
	if err != nil || !had {
		return
	}
	if err := s.Store.RemoveTeamGrant(ctx, st.ID, projectID); err != nil && !errors.Is(err, site.ErrNoGrant) {
		return
	}
	s.changed(ctx, actor, site.ActionUnshared, st.ID, g)
	if projects := s.projects(); projects != nil {
		projects.Note(ctx, actor, ActionRevoke, projectID, map[string]any{keySite: st.Name, keyLevel: g.Level, "reason": "unlinked"})
	}
	if s.SiteAudit != nil {
		s.SiteAudit(ctx, actor, st.Name, map[string]any{keySite: st.Name, "project": projectID, "reason": "unlinked"})
	}
}

// Kept is what a project's team may do with a site, with whose site it is: what
// is kept of a site taken out of a project, to give back.
type Kept struct {
	teamgrant.Grant
	SiteID string `json:"site_id"`
	Owner  string `json:"owner"`
}

// Held is what a project's team may do with a site, nil for nothing.
func (s *Service) Held(ctx context.Context, projectID, siteName string) *Kept {
	st, err := s.Sites.Find(ctx, siteName)
	if err != nil {
		return nil
	}
	g, had, err := s.current(ctx, st.ID, projectID)
	if err != nil || !had {
		return nil
	}
	return &Kept{Grant: g, SiteID: st.ID, Owner: st.OwnerEmail}
}

// StillTheirs reports whether k is still the site's to give: a site made again under
// the same name, or one with a new owner, gives nothing of before.
func (s *Service) StillTheirs(ctx context.Context, siteName string, k Kept) (bool, error) {
	st, err := s.Sites.Find(ctx, siteName)
	if errors.Is(err, site.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading the site: %w", err)
	}
	return st.ID == k.SiteID && strings.EqualFold(st.OwnerEmail, k.Owner), nil
}

// Relinked gives a team back what Unlinked took from it a moment ago, when the
// site goes back into the project (#3317). A site that is gone has nothing to
// give, and what the team was given since stays.
func (s *Service) Relinked(ctx context.Context, actor sitesvc.Actor, siteName string, g teamgrant.Grant) error {
	st, err := s.Sites.Find(ctx, siteName)
	if errors.Is(err, site.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("reading the site: %w", err)
	}
	if _, had, err := s.current(ctx, st.ID, g.ProjectID); err != nil || had {
		return err
	}
	if err := s.Store.SetTeamGrant(ctx, st.ID, &g); err != nil {
		return err
	}
	s.changed(ctx, actor, site.ActionShared, st.ID, g)
	if projects := s.projects(); projects != nil {
		projects.Note(ctx, actor, ActionGrant, g.ProjectID, map[string]any{keySite: st.Name, keyLevel: g.Level, "reason": "undo"})
	}
	return nil
}

// environments is the private environments a view grant names, each one
// the site has. A manage grant is site-wide.
func environments(st *site.Site, level string, names []string) ([]string, error) {
	out := []string{}
	if len(names) == 0 {
		return out, nil
	}
	if level == site.LevelManage {
		return nil, refused("a manage grant is for the whole site; environments narrow a view grant")
	}
	for _, n := range names {
		n, _ = site.CanonicalEnvironment(strings.TrimSpace(n))
		if st.Environment(n) == nil {
			return nil, fmt.Errorf("environment %q: %w", n, site.ErrNoEnvironment)
		}
		if !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// ProjectName is the name of a project linked to a site, "" for a reader who
// does not see it.
func (s *Service) ProjectName(ctx context.Context, actor sitesvc.Actor, projectID, siteName string) string {
	if s == nil || s.projects() == nil {
		return ""
	}
	name, _ := s.projects().Linked(ctx, actor, projectID, siteName)
	return name
}
