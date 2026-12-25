package site

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// The kinds of change a site's History lists beside its releases (#3398).
const (
	ChangeAccess   = "access"
	ChangeDomains  = "domains"
	ChangeSettings = "settings"
)

// The actions of a change. A changed setting is named by the setting, with
// what it was changed to as its detail.
const (
	ActionShared        = "shared"
	ActionUnshared      = "unshared"
	ActionOwner         = "owner"
	ActionInternalView  = "internal_view"
	ActionDomainAdd     = "domain_added"
	ActionDomainRemove  = "domain_removed"
	ActionDomainMove    = "domain_moved"
	ActionDomainPublic  = "domain_public"
	ActionDomainSignIn  = "domain_sign_in"
	ActionDomainMain    = "domain_main"
	ActionDomainMode    = "domain_mode"
	ActionDescription   = "description"
	ActionEnvAdded      = "environment_added"
	ActionEnvRemoved    = "environment_removed"
	ActionMainAddress   = "main_address"
	ActionFolders       = "folders"
	ActionKeepReleases  = "keep_releases"
	ActionWhoMayRelease = "who_may_release"
	ActionApprovalRule  = "requires_approval"
	ActionSharedCache   = "shared_cache_seconds"
	ActionSignIn        = "access"
	ActionPlace         = "place"
)

// What the subject of a change is.
const (
	SubjectPerson  = "person"
	SubjectPersona = "persona"
	SubjectTeam    = "team"
	SubjectDomain  = "domain"
)

// Change is one change to a site's domains, access or settings.
type Change struct {
	SiteID, Kind, Action string
	// Environments are the ones it is about, none for the whole site.
	Environments []string
	// Subject is the person, persona, project or domain it is about, named by
	// SubjectKind.
	Subject, SubjectKind string
	// Detail is what it was changed to.
	Detail           string
	Actor, DecidedBy string
}

// RecordChange writes a change into a site's History; nil writes none. The
// change is made by then, so it answers no error.
type RecordChange func(ctx context.Context, c Change)

// EnvironmentChanges are the settings of the environment name that differ
// between two reads of its site.
func EnvironmentChanges(before, after *Site, name string) []Change {
	was, is := before.Environment(name), after.Environment(name)
	if is == nil {
		return nil
	}
	envs := []string{name}
	var out []Change
	if was == nil {
		out = append(out, Change{Kind: ChangeSettings, Action: ActionEnvAdded, Environments: envs})
		if is.InternalView {
			out = append(out, Change{Kind: ChangeAccess, Action: ActionInternalView, Environments: envs, Detail: "true"})
		}
		return out
	}
	if was.InternalView != is.InternalView {
		out = append(out, Change{Kind: ChangeAccess, Action: ActionInternalView, Environments: envs, Detail: strconv.FormatBool(is.InternalView)})
	}
	for _, f := range []struct{ action, was, is string }{
		{ActionSignIn, was.Access, is.Access},
		{ActionWhoMayRelease, was.WhoMayRelease, is.WhoMayRelease},
		{ActionApprovalRule, strconv.FormatBool(was.RequiresApproval), strconv.FormatBool(is.RequiresApproval)},
		{ActionSharedCache, strconv.Itoa(was.SharedCacheSeconds), strconv.Itoa(is.SharedCacheSeconds)},
		{ActionKeepReleases, keepText(was), keepText(is)},
		{ActionPlace, beforeOf(before, name), beforeOf(after, name)},
	} {
		if f.was != f.is {
			out = append(out, Change{Kind: ChangeSettings, Action: f.action, Environments: envs, Detail: f.is})
		}
	}
	return out
}

// keepText is an environment's release limit as the History writes it.
func keepText(e *Environment) string {
	if e.KeepDefault {
		return keepDefault
	}
	return strconv.Itoa(e.Keep)
}

// keepDefault stands for the deployment's own release limit.
const keepDefault = "default"

// beforeOf is the environment name comes after in the site's order.
func beforeOf(st *Site, name string) string {
	order := st.Order()
	if i := slices.Index(order, name); i > 0 {
		return order[i-1]
	}
	return ""
}

// DomainChanges are what differs between two sets of a site's domains.
func DomainChanges(before, after []Domain) []Change {
	var out []Change
	add := func(d *Domain, action, detail string, envs ...string) {
		out = append(out, Change{Kind: ChangeDomains, Action: action, Environments: envs, Subject: d.Hostname, SubjectKind: SubjectDomain, Detail: detail})
	}
	for i := range before {
		if d := &before[i]; domainNamed(after, d.Hostname) == nil {
			add(d, ActionDomainRemove, "", d.Environment)
		}
	}
	for i := range after {
		is := &after[i]
		was := domainNamed(before, is.Hostname)
		if was == nil {
			was = &Domain{Hostname: is.Hostname, Environment: is.Environment, Mode: DomainServe}
			add(is, ActionDomainAdd, "", is.Environment)
		}
		if was.Environment != is.Environment {
			add(is, ActionDomainMove, was.Environment, was.Environment, is.Environment)
		}
		if was.Public != is.Public {
			add(is, accessAction(is.Public), "", is.Environment)
		}
		if is.Primary && !was.Primary {
			add(is, ActionDomainMain, "", is.Environment)
		}
		if modeOf(was) != modeOf(is) {
			add(is, ActionDomainMode, modeOf(is), is.Environment)
		}
	}
	return out
}

func accessAction(public bool) string {
	if public {
		return ActionDomainPublic
	}
	return ActionDomainSignIn
}

func modeOf(d *Domain) string {
	if d.Mode == "" {
		return DomainServe
	}
	return d.Mode
}

func domainNamed(list []Domain, host string) *Domain {
	i := slices.IndexFunc(list, func(d Domain) bool { return strings.EqualFold(d.Hostname, host) })
	if i < 0 {
		return nil
	}
	return &list[i]
}

// UpdateChanges are what an update of the site itself changed.
func UpdateChanges(before, after *Site, media bool) []Change {
	var out []Change
	if before.Description != after.Description {
		out = append(out, Change{Kind: ChangeSettings, Action: ActionDescription})
	}
	if before.OwnerEmail != after.OwnerEmail {
		out = append(out, Change{Kind: ChangeAccess, Action: ActionOwner, Subject: after.OwnerEmail, SubjectKind: SubjectPerson, Detail: before.OwnerEmail})
	}
	if media {
		out = append(out, Change{Kind: ChangeSettings, Action: ActionFolders})
	}
	return out
}

// ShareChange is access given to, or with action ActionUnshared taken
// from, a person or a persona.
func ShareChange(action string, g *Grant) Change {
	c := Change{Kind: ChangeAccess, Action: action, Environments: g.Environments, Subject: g.Email, SubjectKind: SubjectPerson, Detail: g.Level}
	if g.Persona != "" {
		c.Subject, c.SubjectKind = g.Persona, SubjectPersona
	}
	return c
}

// Version names the settings of an environment as they are: it changes with
// each of them, and not with a release.
func (e *Environment) Version() string {
	return digest(e.RequiresApproval, e.InternalView, e.Access, e.WhoMayRelease, e.KeepReleases, e.SharedCacheSeconds, e.Status,
		e.StatusMessage, e.BackAt, e.RedirectTo, e.RedirectKeepPath, e.FoldersChangedAt)
}

// Version names a site's own settings as they are.
func (st *Site) Version() string {
	return digest(st.Description, st.OwnerEmail, st.MainEnvironment)
}

func digest(parts ...any) string {
	raw, _ := json.Marshal(parts) // plain values always encode
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// What the version a change began from is of.
const (
	OfSite        = "site"
	OfEnvironment = "environment"
)

type versionOf struct{}

// Comparing has the store compare the version ctx carries with what the change
// is made to, while it keeps other changes out (basedon.Check).
func Comparing(ctx context.Context, of string) context.Context {
	return context.WithValue(ctx, versionOf{}, of)
}

// Compares reports whether a change compares the version of such a thing.
func Compares(ctx context.Context, of string) bool {
	_, sent := basedon.Version(ctx)
	return sent && ctx.Value(versionOf{}) == of
}
