// Package siteshare gives, changes and takes away access to a site (#3387,
// #3396): to many at once, each with its own result, by the rules of one grant.
package siteshare

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteopeners"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
)

const (
	// MaxAtOnce is how many people and personas one request shares with.
	MaxAtOnce = 50
	// MaxMessage is the longest message in the email.
	MaxMessage = 500
)

// Sites is what of the sites service this needs.
type Sites interface {
	Find(ctx context.Context, ref string) (*site.Site, error)
	Grant(ctx context.Context, actor sitesvc.Actor, ref string, req sitesvc.GrantRequest) (*site.Grant, error)
	Revoke(ctx context.Context, actor sitesvc.Actor, ref, email, persona string) error
	SetEnvironment(ctx context.Context, actor sitesvc.Actor, ref, name string, c sitesvc.EnvironmentChange) (*sitesvc.EnvironmentResult, error)
}

// Teams is what of the team grants this needs.
type Teams interface {
	Grant(ctx context.Context, actor sitesvc.Actor, ref string, req siteteam.GrantRequest) (*siteteam.Grant, error)
	Revoke(ctx context.Context, actor sitesvc.Actor, ref, projectID string) error
}

// Service changes access.
type Service struct {
	Sites Sites
	Teams Teams
	// Openers reads who has access already.
	Openers *siteopeners.Service
	// Tell emails a person the address; nil sends nothing.
	Tell func(ctx context.Context, actor sitesvc.Actor, st *site.Site, g *site.Grant, message string) error
}

// Request shares a site with people and personas, or with the team of a
// project. What they have already they keep.
type Request struct {
	Emails       []string `json:"emails,omitempty" example:"sam@example.com"`
	Personas     []string `json:"personas,omitempty"`
	Project      string   `json:"project,omitempty"`
	Level        string   `json:"level" enums:"view,manage" example:"view"`
	Environments []string `json:"environments,omitempty" example:"dev"`
	// Notify emails each person the address, with Message.
	Notify  bool   `json:"notify,omitempty"`
	Message string `json:"message,omitempty" example:"Please have a look at the new map."`
}

// Result is what became of one of them.
type Result struct {
	Kind string `json:"kind" enums:"person,persona,team" example:"person"`
	ID   string `json:"id" example:"sam@example.com"`
	OK   bool   `json:"ok" example:"true"`
	// Error is why it was not shared.
	Error        string   `json:"error,omitempty"`
	Level        string   `json:"level,omitempty" example:"view"`
	Environments []string `json:"environments,omitempty" example:"dev"`
	// NotSignedIn is a person who gets access at their first sign-in.
	NotSignedIn bool `json:"not_signed_in,omitempty"`
	// Told is whether an email was sent to them.
	Told bool `json:"told,omitempty"`
}

func refused(format string, args ...any) error {
	return &sitesvc.RefusedError{Msg: fmt.Sprintf(format, args...)}
}

func (r *Request) check() error {
	n := len(r.Emails) + len(r.Personas)
	switch {
	case (n > 0) == (r.Project != ""):
		if n == 0 {
			return refused("Select who to share with.")
		}
		return refused("Share with people and personas, or with the team of a project, not both at once.")
	case n > MaxAtOnce:
		return refused("You selected %d people and personas. One request can have at most %d.", n, MaxAtOnce)
	}
	if n := utf8.RuneCountInString(r.Message); n > MaxMessage {
		return refused("The message has %d characters. It can have at most %d.", n, MaxMessage)
	}
	if r.Level != site.LevelManage && len(r.Environments) == 0 {
		return refused("Select an environment.")
	}
	if r.Level == site.LevelManage && len(r.Personas) > 0 {
		return refused("A persona cannot manage a site, because everyone who gets the persona later could then publish. Select people, or “Can view”.")
	}
	return nil
}

// Share gives access to everyone in the request. Whoever it cannot be given to
// is named in the results, and the others have it.
func (s *Service) Share(ctx context.Context, actor sitesvc.Actor, st *site.Site, r Request) ([]Result, error) {
	if err := r.check(); err != nil {
		return nil, err
	}
	now, err := s.Openers.Of(ctx, actor, st)
	if err != nil {
		return nil, err
	}
	have := map[string]siteopeners.Entry{}
	for _, e := range now.Entries() {
		have[e.Kind+e.Email+e.Persona+e.ProjectID] = e
	}
	out := []Result{}
	give := func(kind, id string) {
		level, envs := added(st, have[kind+id], r)
		res := Result{Kind: kind, ID: id, Level: level, Environments: envs}
		g, err := s.give(ctx, actor, st.ID, res)
		if err != nil {
			out = append(out, Result{Kind: kind, ID: id, Error: words(ctx, err)})
			return
		}
		res.OK = true
		if kind == siteopeners.Someone {
			res.NotSignedIn = now.Person(id).NotSignedIn
			res.Told = r.Notify && s.tell(ctx, actor, st, g, r.Message)
		}
		out = append(out, res)
	}
	for _, email := range once(r.Emails, site.NormalizeEmail) {
		give(siteopeners.Someone, email)
	}
	for _, persona := range once(r.Personas, strings.TrimSpace) {
		give(siteopeners.Persona, persona)
	}
	if r.Project != "" {
		give(siteopeners.Team, r.Project)
	}
	return out, nil
}

func once(in []string, clean func(string) string) []string {
	out := []string{}
	for _, v := range in {
		if v = clean(v); !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// added is what somebody has with the request added to what they had.
func added(st *site.Site, had siteopeners.Entry, r Request) (level string, envs []string) {
	if r.Level == site.LevelManage || had.Level == site.LevelManage {
		return site.LevelManage, nil
	}
	envs = slices.Clone(r.Environments)
	for i := range st.Environments {
		if name := st.Environments[i].Name; slices.Contains(had.Environments, name) && !slices.Contains(envs, name) {
			envs = append(envs, name)
		}
	}
	return site.LevelView, envs
}

func (s *Service) give(ctx context.Context, actor sitesvc.Actor, siteID string, r Result) (*site.Grant, error) {
	switch r.Kind {
	case siteopeners.Team:
		_, err := s.Teams.Grant(ctx, actor, siteID, siteteam.GrantRequest{Project: r.ID, Level: r.Level, Environments: r.Environments})
		return nil, err
	case siteopeners.Persona:
		return s.Sites.Grant(ctx, actor, siteID, sitesvc.GrantRequest{Persona: r.ID, Level: r.Level, Environments: r.Environments})
	}
	return s.Sites.Grant(ctx, actor, siteID, sitesvc.GrantRequest{Email: r.ID, Level: r.Level, Environments: r.Environments})
}

func (s *Service) tell(ctx context.Context, actor sitesvc.Actor, st *site.Site, g *site.Grant, message string) bool {
	if s.Tell == nil {
		return false
	}
	if err := s.Tell(ctx, actor, st, g, strings.TrimSpace(message)); err != nil {
		slog.WarnContext(ctx, "sites: emailing a shared site failed", "error", logsan.SanitizeForLog(err.Error()))
		return false
	}
	return true
}

// words is why one grant failed, for the person who asked.
func words(ctx context.Context, err error) string {
	if r, ok := errors.AsType[*sitesvc.RefusedError](err); ok {
		return r.Msg
	}
	if errors.Is(err, site.ErrNotAllowed) {
		return "Only the owner and administrators change people who manage the site."
	}
	slog.ErrorContext(ctx, "sites: sharing failed", "error", logsan.SanitizeForLog(err.Error()))
	return "This could not be saved. Try again."
}

// Change is access as it is to be: a person, a persona, the team of a project,
// or everyone in the organization.
type Change struct {
	Email        string   `json:"email,omitempty" example:"sam@example.com"`
	Persona      string   `json:"persona,omitempty"`
	Project      string   `json:"project,omitempty"`
	Organization bool     `json:"organization,omitempty"`
	Level        string   `json:"level,omitempty" enums:"view,manage" example:"view"`
	Environments []string `json:"environments,omitempty" example:"dev"`
}

func (c *Change) named() error {
	n := 0
	for _, is := range []bool{c.Email != "", c.Persona != "", c.Project != "", c.Organization} {
		if is {
			n++
		}
	}
	if n != 1 {
		return refused("Name one: email, persona, project or organization.")
	}
	return nil
}

// Set makes somebody's access what c says, more or less than it was.
func (s *Service) Set(ctx context.Context, actor sitesvc.Actor, st *site.Site, c Change) error {
	if err := c.named(); err != nil {
		return err
	}
	if c.Level != site.LevelManage && len(c.Environments) == 0 {
		return refused("Select an environment.")
	}
	if c.Organization {
		return s.organization(ctx, actor, st, c.Environments)
	}
	_, err := s.give(ctx, actor, st.ID, Result{Kind: c.kind(), ID: c.Email + c.Persona + c.Project, Level: c.Level, Environments: c.Environments})
	return err
}

func (c *Change) kind() string {
	switch {
	case c.Persona != "":
		return siteopeners.Persona
	case c.Project != "":
		return siteopeners.Team
	}
	return siteopeners.Someone
}

// Remove takes access away; from the organization, in every environment.
func (s *Service) Remove(ctx context.Context, actor sitesvc.Actor, st *site.Site, c Change) error {
	if err := c.named(); err != nil {
		return err
	}
	switch {
	case c.Organization:
		return s.organization(ctx, actor, st, nil)
	case c.Project != "":
		return s.Teams.Revoke(ctx, actor, st.ID, c.Project)
	}
	return s.Sites.Revoke(ctx, actor, st.ID, c.Email, c.Persona)
}

// organization opens the environments in open to everyone in the organization
// and closes the others.
func (s *Service) organization(ctx context.Context, actor sitesvc.Actor, st *site.Site, open []string) error {
	for _, name := range open {
		if st.Environment(name) == nil {
			return refused("This site has no environment %q.", name)
		}
	}
	for i := range st.Environments {
		e := &st.Environments[i]
		want := slices.Contains(open, e.Name)
		if e.InternalView == want {
			continue
		}
		if _, err := s.Sites.SetEnvironment(ctx, actor, st.ID, e.Name, sitesvc.EnvironmentChange{InternalView: &want}); err != nil {
			return err
		}
	}
	return nil
}
