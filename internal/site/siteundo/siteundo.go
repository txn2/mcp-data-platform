// Package siteundo takes back a change of a site (#3380, #3384, #3387, #3396):
// what the site was before and after is kept with the change, and only what
// the change touched is put back, by the rules any change has.
package siteundo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteenv"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/siteteam"
	"github.com/txn2/mcp-data-platform/internal/site/teamgrant"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// Kind names a change of a site among the changes that can be taken back.
const Kind = "site"

// Teams changes and lists the grants to the teams of projects.
type Teams interface {
	Grant(ctx context.Context, actor sitesvc.Actor, ref string, req siteteam.GrantRequest) (*siteteam.Grant, error)
	Revoke(ctx context.Context, actor sitesvc.Actor, ref, projectID string) error
}

// Store reads what a change touches.
type Store interface {
	Get(ctx context.Context, id string) (*site.Site, error)
	Grants(ctx context.Context, siteID string) ([]site.Grant, error)
	TeamGrants(ctx context.Context, siteID string) ([]teamgrant.Grant, error)
}

// Service keeps changes and takes them back.
type Service struct {
	Ops   siteenv.Ops
	Store Store
	Teams Teams
	// Keep stores a step; nil keeps nothing.
	Keep func(ctx context.Context, step undo.Step) (*undo.Ticket, error)
}

// status is what an environment answers.
type status struct {
	Status     string     `json:"status"`
	Message    string     `json:"message,omitempty"`
	BackAt     *time.Time `json:"back_at,omitempty"`
	RedirectTo string     `json:"redirect_to,omitempty"`
	KeepPath   bool       `json:"keep_path,omitempty"`
}

// access is one grant: who it is to is its key in State.
type access struct {
	Level        string   `json:"level"`
	Environments []string `json:"environments,omitempty"`
}

// State is what of a site can be put back.
type State struct {
	// About is the site's own description and owner, by those two names.
	About    map[string]string `json:"about,omitempty"`
	Releases map[string]int    `json:"releases,omitempty"`
	Statuses map[string]status `json:"statuses,omitempty"`
	Internal map[string]bool   `json:"internal,omitempty"`
	People   map[string]access `json:"people,omitempty"`
	Personas map[string]access `json:"personas,omitempty"`
	Teams    map[string]access `json:"teams,omitempty"`
	// Folders are the site's by their address, and Own those of an environment
	// by its name and the address: "prod/news/".
	Folders map[string]folder `json:"folders,omitempty"`
	Own     map[string]folder `json:"own,omitempty"`
}

// What of the site itself comes back.
const (
	Description = "description"
	Owner       = "owner"
)

// folder is a folder of Resources the site shows.
type folder struct {
	Scope   string `json:"scope"`
	ScopeID string `json:"scope_id,omitempty"`
	Folder  string `json:"folder"`
	Content bool   `json:"content"`
}

// Touched is what a change was about, by the keys of State. What others changed
// at the same moment is no part of it.
type Touched struct {
	// About are Description and Owner.
	About []string
	// Releases and Environments are environments: by the release they serve,
	// and by their settings, their status and the folders of their own.
	Releases, Environments []string
	// Internal are environments by whether the organization opens them.
	Internal                []string
	People, Personas, Teams []string
	// Folders are addresses, of the site and in every environment.
	Folders []string
}

func folderOf(m site.Mount) folder { return folder{m.Scope, m.ScopeID, m.Folder, m.Content} }

func (f folder) mount(at string) site.Mount {
	return site.Mount{Prefix: at, Scope: f.Scope, ScopeID: f.ScopeID, Folder: f.Folder, Content: f.Content}
}

// kept is one step.
type kept struct {
	Before State `json:"before"`
	After  State `json:"after"`
}

// Read is the site as it is now, zero when it cannot be read: a change is then
// made without a way back.
func (s *Service) Read(ctx context.Context, siteID string) *State {
	st, err := s.state(ctx, siteID)
	if err != nil {
		slog.WarnContext(ctx, "sites: a change will have no undo", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return st
}

func (s *Service) state(ctx context.Context, siteID string) (*State, error) {
	st, err := s.Store.Get(ctx, siteID)
	if err != nil {
		return nil, err
	}
	out := &State{
		About:    map[string]string{Description: st.Description, Owner: site.NormalizeEmail(st.OwnerEmail)},
		Releases: map[string]int{}, Statuses: map[string]status{}, Internal: map[string]bool{},
		People: map[string]access{}, Personas: map[string]access{}, Teams: map[string]access{},
		Folders: map[string]folder{}, Own: map[string]folder{},
	}
	for _, m := range st.Media {
		out.Folders[m.Prefix] = folderOf(m)
	}
	for i := range st.Environments {
		e := &st.Environments[i]
		out.Releases[e.Name], out.Internal[e.Name] = e.Release, e.InternalView
		out.Statuses[e.Name] = status{Status: e.Status, Message: e.StatusMessage, BackAt: e.BackAt, RedirectTo: e.RedirectTo, KeepPath: e.RedirectKeepPath}
		for _, m := range e.Media {
			out.Own[e.Name+m.Prefix] = folderOf(m)
		}
	}
	grants, err := s.Store.Grants(ctx, siteID)
	if err != nil {
		return nil, err
	}
	for _, g := range grants {
		if g.Persona != "" {
			out.Personas[g.Persona] = access{g.Level, g.Environments}
			continue
		}
		out.People[g.Email] = access{g.Level, g.Environments}
	}
	teams, err := s.Store.TeamGrants(ctx, siteID)
	if err != nil {
		return nil, err
	}
	for i := range teams {
		out.Teams[teams[i].ProjectID] = access{teams[i].Level, teams[i].Environments}
	}
	return out, nil
}

// Changed keeps what a change replaced and is the way back, nil when there is
// none: nothing changed, or the opposite change is not the caller's to make.
func (s *Service) Changed(ctx context.Context, actor sitesvc.Actor, siteID string, before *State, about Touched) *undo.Ticket {
	if before == nil || s.Keep == nil || actor.Agent {
		return nil
	}
	after := s.Read(ctx, siteID)
	if after == nil {
		return nil
	}
	k := kept{Before: *before, After: *after}
	k.about(about)
	k.narrow()
	if k.empty() || !s.may(ctx, actor, siteID, k) {
		return nil
	}
	t, err := s.Keep(ctx, undo.Step{Kind: Kind, Subject: siteID, By: actor.Email, Before: k})
	if err != nil {
		slog.ErrorContext(ctx, "sites: keeping a change", "error", logsan.SanitizeForLog(err.Error()))
		return nil
	}
	return t
}

// about leaves only what a change was about.
func (k *kept) about(t Touched) {
	for _, st := range []*State{&k.Before, &k.After} {
		only(st.About, in(t.About))
		only(st.Releases, in(t.Releases))
		only(st.Statuses, in(t.Environments))
		only(st.Internal, in(t.Environments, t.Internal))
		only(st.People, in(t.People))
		only(st.Personas, in(t.Personas))
		only(st.Teams, in(t.Teams))
		only(st.Folders, in(t.Folders))
		only(st.Own, func(at string) bool {
			env, prefix := ownAt(at)
			return slices.Contains(t.Environments, env) || slices.Contains(t.Folders, prefix)
		})
	}
}

func in(lists ...[]string) func(string) bool {
	return func(key string) bool {
		return slices.ContainsFunc(lists, func(l []string) bool { return slices.Contains(l, key) })
	}
}

func only[V any](m map[string]V, wanted func(string) bool) {
	maps.DeleteFunc(m, func(key string, _ V) bool { return !wanted(key) })
}

// narrow leaves only what differs.
func (k *kept) narrow() {
	differ(k.Before.About, k.After.About)
	differ(k.Before.Releases, k.After.Releases)
	differ(k.Before.Statuses, k.After.Statuses)
	differ(k.Before.Internal, k.After.Internal)
	differ(k.Before.People, k.After.People)
	differ(k.Before.Personas, k.After.Personas)
	differ(k.Before.Teams, k.After.Teams)
	differ(k.Before.Folders, k.After.Folders)
	differ(k.Before.Own, k.After.Own)
}

func (k *kept) empty() bool {
	n := 0
	for _, st := range []State{k.Before, k.After} {
		n += len(st.About) + len(st.Releases) + len(st.Statuses) + len(st.Internal) + len(st.People) + len(st.Personas) + len(st.Teams) + len(st.Folders) + len(st.Own)
	}
	return n == 0
}

// differ removes from both what they hold alike.
func differ[V any](a, b map[string]V) {
	for k, v := range maps.Clone(a) {
		if w, ok := b[k]; ok && same(v, w) {
			delete(a, k)
			delete(b, k)
		}
	}
}

func same(a, b any) bool {
	x, okX := a.(access)
	y, okY := b.(access)
	if okX && okY {
		return x.Level == y.Level && slices.Equal(x.Environments, y.Environments)
	}
	return reflect.DeepEqual(a, b)
}

// may reports whether the caller could make the opposite change at once: a
// first release cannot be taken off an environment, an environment that is new
// or gone is not put back, who manages a site is its owner's to say, and a
// redirect where approvals are required waits for one.
func (s *Service) may(ctx context.Context, actor sitesvc.Actor, siteID string, k kept) bool {
	st, err := s.Store.Get(ctx, siteID)
	if err != nil {
		return false
	}
	perms, err := s.Ops.PermissionsOf(ctx, actor, st)
	if err != nil || !perms.Manage || !perms.Own && k.owners() {
		return false
	}
	return backAlone(actor, st, k) && s.opens(ctx, k)
}

// opens reports whether the caller may show every folder a step brings back,
// the site's and those of its environments, so that none is written when
// another cannot be.
func (s *Service) opens(ctx context.Context, k kept) bool {
	mounts := foldersBefore(nil, k)
	for at, f := range k.Before.Own {
		_, prefix := ownAt(at)
		mounts = append(mounts, f.mount(prefix))
	}
	for _, m := range mounts {
		if s.Ops.MediaFolders == nil || s.Ops.MediaFolders.CheckFolder(ctx, m) != nil {
			return false
		}
	}
	return true
}

// backAlone reports whether every environment a step is about is there, and
// can go back without an approval.
func backAlone(actor sitesvc.Actor, st *site.Site, k kept) bool {
	if len(k.Before.Statuses) != len(k.After.Statuses) || slices.Contains(slices.Collect(maps.Values(k.Before.Releases)), 0) {
		return false
	}
	for name, was := range k.Before.Statuses {
		if !free(actor, st, name, was.Status == site.StatusRedirect) {
			return false
		}
	}
	for _, m := range []map[string]folder{k.Before.Own, k.After.Own} {
		for at := range m {
			if name, _ := ownAt(at); !free(actor, st, name, true) {
				return false
			}
		}
	}
	return true
}

// free reports whether an environment is there and, for a change that approval
// is asked for, lets actor make it without one.
func free(actor sitesvc.Actor, st *site.Site, env string, asks bool) bool {
	e := st.Environment(env)
	return e != nil && (!asks || !e.RequiresApproval || actor.Admin)
}

// owners reports whether a step is the owner's and administrators' alone: the
// description, the owner, and who manages the site.
func (k *kept) owners() bool {
	for _, st := range []State{k.Before, k.After} {
		if len(st.About) > 0 {
			return true
		}
		for _, m := range []map[string]access{st.People, st.Teams} {
			for _, a := range m {
				if a.Level == site.LevelManage {
					return true
				}
			}
		}
	}
	return false
}

// MayRestore refuses an actor who does not manage the site now, or who changed
// who manages it and does not own it.
func (s *Service) MayRestore(ctx context.Context, actor sitesvc.Actor, siteID string, before json.RawMessage) error {
	var k kept
	if err := json.Unmarshal(before, &k); err != nil {
		return fmt.Errorf("reading what the site was: %w", err)
	}
	st, err := s.Store.Get(ctx, siteID)
	if errors.Is(err, site.ErrNotFound) {
		return undo.ErrChanged
	}
	if err != nil {
		return fmt.Errorf("reading the site: %w", err)
	}
	perms, err := s.Ops.PermissionsOf(ctx, actor, st)
	if err != nil {
		return fmt.Errorf("reading who manages the site: %w", err)
	}
	if !perms.Manage || !perms.Own && k.owners() {
		return undo.ErrNotAllowed
	}
	return nil
}

// Restore takes a change back for actor. A site that changed since stays as it
// is.
func (s *Service) Restore(ctx context.Context, actor sitesvc.Actor, siteID string, before json.RawMessage) error {
	var k kept
	if err := json.Unmarshal(before, &k); err != nil {
		return fmt.Errorf("reading what the site was: %w", err)
	}
	now, err := s.state(ctx, siteID)
	if errors.Is(err, site.ErrNotFound) {
		return undo.ErrChanged
	}
	if err != nil {
		return err
	}
	if !now.holds(k.After, k.Before) {
		return undo.ErrChanged
	}
	if !s.may(ctx, actor, siteID, k) {
		return undo.ErrNotThere
	}
	return refusal(s.put(ctx, actor, siteID, k))
}

// refusal is a rule's no to somebody taking a change back, which they can read
// no more of than that it can no longer be undone.
func refusal(err error) error {
	_, refused := errors.AsType[*sitesvc.RefusedError](err)
	_, waits := siteenv.IsPersonDecision(err)
	switch {
	case errors.Is(err, site.ErrStale):
		return undo.ErrChanged
	case refused, waits, errors.Is(err, site.ErrNotAllowed):
		return undo.ErrNotThere
	}
	return err
}

// holds reports whether the site is still as the change left it, in all that
// the change touched.
func (st *State) holds(after, before State) bool {
	return still(st.About, after.About, before.About) && still(st.Releases, after.Releases, before.Releases) && still(st.Statuses, after.Statuses, before.Statuses) &&
		still(st.Internal, after.Internal, before.Internal) && still(st.People, after.People, before.People) &&
		still(st.Personas, after.Personas, before.Personas) && still(st.Teams, after.Teams, before.Teams) &&
		still(st.Folders, after.Folders, before.Folders) && still(st.Own, after.Own, before.Own)
}

func still[V any](now, after, before map[string]V) bool {
	for k, v := range after {
		if w, ok := now[k]; !ok || !same(v, w) {
			return false
		}
	}
	for k := range before {
		_, was := after[k]
		if _, is := now[k]; is && !was {
			return false
		}
	}
	return true
}

func (s *Service) put(ctx context.Context, actor sitesvc.Actor, siteID string, k kept) error {
	if err := s.putEnvironments(ctx, actor, siteID, k); err != nil {
		return err
	}
	if err := s.putFolders(ctx, actor, siteID, k); err != nil {
		return err
	}
	for _, err := range []error{
		each(k.Before.People, k.After.People, func(who string, a *access) error {
			return s.share(ctx, actor, siteID, sitesvc.GrantRequest{Email: who}, a)
		}),
		each(k.Before.Personas, k.After.Personas, func(who string, a *access) error {
			return s.share(ctx, actor, siteID, sitesvc.GrantRequest{Persona: who}, a)
		}),
		each(k.Before.Teams, k.After.Teams, func(id string, a *access) error {
			if a == nil {
				return s.Teams.Revoke(ctx, actor, siteID, id)
			}
			_, err := s.Teams.Grant(ctx, actor, siteID, siteteam.GrantRequest{Project: id, Level: a.Level, Environments: a.Environments})
			return err
		}),
	} {
		if err != nil {
			return err
		}
	}
	return s.putAbout(ctx, actor, siteID, k.Before.About)
}

// putEnvironments puts back what each environment serves, its status and
// whether the organization sees it.
func (s *Service) putEnvironments(ctx context.Context, actor sitesvc.Actor, siteID string, k kept) error {
	for env, n := range k.Before.Releases {
		if _, err := s.Ops.Rollback(ctx, actor, siteID, env, n); err != nil {
			return err
		}
	}
	for env, was := range k.Before.Statuses {
		c := siteenv.StatusChange{Status: was.Status, Message: was.Message, BackAt: was.BackAt, RedirectTo: was.RedirectTo, KeepPath: was.KeepPath}
		if _, err := s.Ops.SetStatus(ctx, actor, siteID, env, c); err != nil {
			return err
		}
	}
	for env, open := range k.Before.Internal {
		if _, err := s.Ops.SetEnvironment(ctx, actor, siteID, env, sitesvc.EnvironmentChange{InternalView: &open}); err != nil {
			return err
		}
	}
	return nil
}

// putAbout puts back the description and the owner.
func (s *Service) putAbout(ctx context.Context, actor sitesvc.Actor, siteID string, was map[string]string) error {
	if len(was) == 0 {
		return nil
	}
	var u sitesvc.UpdateRequest
	if text, ok := was[Description]; ok {
		u.Description = &text
	}
	if owner, ok := was[Owner]; ok {
		u.Owner = &owner
	}
	_, err := s.Ops.Update(ctx, actor, siteID, u)
	return err
}

// putFolders puts back the site's folders, then those of its environments.
func (s *Service) putFolders(ctx context.Context, actor sitesvc.Actor, siteID string, k kept) error {
	st, err := s.Store.Get(ctx, siteID)
	if err != nil {
		return err
	}
	if len(k.Before.Folders)+len(k.After.Folders) > 0 {
		all := foldersBefore(st.Media, k)
		if st, err = s.Ops.Update(ctx, actor, siteID, sitesvc.UpdateRequest{Media: &all}); err != nil {
			return err
		}
	}
	changes := ownBefore(st, k)
	for _, env := range slices.Sorted(maps.Keys(changes)) {
		if _, err := s.Ops.SetEnvironment(ctx, actor, siteID, env, sitesvc.EnvironmentChange{Folders: changes[env]}); err != nil {
			return err
		}
	}
	return nil
}

// foldersBefore are the site's folders with those that changed as they were.
func foldersBefore(now []site.Mount, k kept) []site.Mount {
	all := slices.DeleteFunc(slices.Clone(now), func(m site.Mount) bool {
		_, was := k.Before.Folders[m.Prefix]
		_, is := k.After.Folders[m.Prefix]
		return was || is
	})
	for at, f := range k.Before.Folders {
		all = append(all, f.mount(at))
	}
	return all
}

// ownAt is the environment and the prefix that State.Own names together.
func ownAt(at string) (env, prefix string) {
	env, prefix, _ = strings.Cut(at, "/")
	return env, "/" + prefix
}

// ownBefore are the changes that give each environment its own folders back.
func ownBefore(st *site.Site, k kept) map[string][]site.FolderChange {
	changes := map[string][]site.FolderChange{}
	for at := range k.After.Own {
		env, prefix := ownAt(at)
		served := slices.ContainsFunc(st.Media, func(m site.Mount) bool { return m.Prefix == prefix })
		if _, was := k.Before.Own[at]; !was && served {
			changes[env] = append(changes[env], site.FolderChange{Prefix: prefix})
		}
	}
	for at, f := range k.Before.Own {
		env, prefix := ownAt(at)
		changes[env] = append(changes[env], site.FolderChange{Prefix: prefix, Scope: f.Scope, ScopeID: f.ScopeID, Folder: f.Folder, Content: &f.Content})
	}
	return changes
}

// each puts back every grant that changed, nil for one that was not there.
func each(before, after map[string]access, put func(string, *access) error) error {
	for _, k := range slices.Sorted(maps.Keys(before)) {
		a := before[k]
		if err := put(k, &a); err != nil {
			return err
		}
	}
	for _, k := range slices.Sorted(maps.Keys(after)) {
		if _, was := before[k]; was {
			continue
		}
		if err := put(k, nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) share(ctx context.Context, actor sitesvc.Actor, siteID string, who sitesvc.GrantRequest, a *access) error {
	if a == nil {
		return s.Ops.Revoke(ctx, actor, siteID, who.Email, who.Persona)
	}
	who.Level, who.Environments = a.Level, a.Environments
	_, err := s.Ops.Grant(ctx, actor, siteID, who)
	return err
}
