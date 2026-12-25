package siteenv

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// An environment's folders (#2956). A site names each prefix it serves and the
// folder behind it; an environment may put a folder of its own there. That
// changes what the environment's visitors see, so it is decided as a release
// into the environment is.

// folderPlan is a change to an environment's own folders that may go ahead.
type folderPlan struct {
	st     *site.Site
	env    string
	mounts []site.Mount
	since  *time.Time
	// waiting is the request it waits on instead, nil for none.
	waiting *approval.Request
}

// SetEnvironment is the service's, with who may release (#2938) and the
// environment's own folders (#2956): anyone who manages the site restricts an
// environment to people, and an administrator acting themselves opens it to
// agents. dev takes every publish, so it has no such setting. The approval
// rule it replaced is turned off here, never on.
func (o Ops) SetEnvironment(ctx context.Context, actor sitesvc.Actor, ref, name string, c sitesvc.EnvironmentChange) (*sitesvc.EnvironmentResult, error) {
	if err := o.checkRelease(ctx, actor, ref, name, c); err != nil {
		return nil, err
	}
	plan, err := o.planFolders(ctx, actor, ref, name, c)
	if err != nil {
		return nil, err
	}
	if plan != nil && plan.waiting != nil {
		return &sitesvc.EnvironmentResult{Site: plan.st, Status: StatusAwaitingApproval, Approval: plan.waiting}, nil
	}
	res, err := o.Service.SetEnvironment(ctx, actor, ref, name, c)
	if err != nil || plan == nil || res.Status != StatusDone {
		return res, err
	}
	return o.saveFolders(basedon.Without(ctx), actor, plan, res) // the settings are a newer version
}

// saveFolders makes a change to an environment's folders that may go ahead.
func (o Ops) saveFolders(ctx context.Context, actor sitesvc.Actor, plan *folderPlan, res *sitesvc.EnvironmentResult) (*sitesvc.EnvironmentResult, error) {
	if err := o.MediaStore.SetEnvironmentMedia(ctx, site.EnvironmentRef{SiteID: plan.st.ID, Name: plan.env}, plan.mounts, plan.since, actor.Email); err != nil {
		if errors.Is(err, site.ErrFoldersMoved) {
			return nil, refusedBy(err)
		}
		return nil, err
	}
	o.invalidate(plan.st.Name)
	o.Changed(ctx, actor, plan.st.ID, site.Change{Kind: site.ChangeSettings, Action: site.ActionFolders, Environments: []string{plan.env}})
	var err error
	if res.Site, err = o.Store.Get(ctx, plan.st.ID); err != nil {
		return nil, err
	}
	return res, nil
}

// planFolders checks a change to an environment's folders and whose decision
// it takes; nil when the call changes none.
func (o Ops) planFolders(ctx context.Context, actor sitesvc.Actor, ref, name string, c sitesvc.EnvironmentChange) (*folderPlan, error) {
	if len(c.Folders) == 0 {
		return nil, nil //nolint:nilnil // nothing changes, so no request waits on anyone
	}
	if o.MediaFolders == nil || o.MediaStore == nil {
		return nil, refused("this deployment cannot mount media: it has no managed-resource library")
	}
	st, err := o.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	if err := o.MayEdit(ctx, actor, st); err != nil {
		return nil, err
	}
	name, _ = site.CanonicalEnvironment(name)
	env := st.Environment(name)
	plan := &folderPlan{st: st, env: name}
	var had []site.Mount
	if env != nil {
		had, plan.since = env.Media, env.FoldersChangedAt
	}
	changes, err := o.foldersAfter(ctx, st, had, c.Folders, plan)
	if err != nil {
		return nil, err
	}
	if len(changes) == 0 {
		return nil, nil //nolint:nilnil // what it asks for is how it stands
	}
	if env == nil {
		return plan, nil // an environment being made has no visitors
	}
	plan.waiting, err = o.foldersDecision(ctx, actor, env, AgentMove{
		Kind: MoveFolder, SiteID: st.ID, Site: st.Name, Target: name, Reason: c.Reason,
		Folders: changes, Stamp: FoldersStamp(env.FoldersChangedAt, changes),
	})
	return plan, err
}

// foldersAfter sets plan's folders to had with each change made, checking a
// folder newly named against the caller, and says what changes.
func (o Ops) foldersAfter(ctx context.Context, st *site.Site, had []site.Mount, changes []site.FolderChange, plan *folderPlan) ([]string, error) {
	plan.mounts = slices.Clone(had)
	var said []string
	for _, c := range changes {
		one, err := o.folderAfter(ctx, st, c, plan)
		if err != nil {
			return nil, err
		}
		if one != "" {
			said = append(said, one)
		}
	}
	slices.SortFunc(plan.mounts, func(a, b site.Mount) int { return strings.Compare(a.Prefix, b.Prefix) })
	return said, nil
}

// folderAfter makes one change to plan's folders and says what it changes, ""
// for nothing.
func (o Ops) folderAfter(ctx context.Context, st *site.Site, c site.FolderChange, plan *folderPlan) (string, error) {
	prefix, err := site.CleanPrefix(c.Prefix)
	if err != nil {
		return "", refusedBy(err)
	}
	at := func(m site.Mount) bool { return m.Prefix == prefix }
	i := slices.IndexFunc(st.Media, at)
	if i < 0 {
		return "", refused("media: the site serves no folder at %s; add it to the site first (manage_site update with media)", prefix)
	}
	from, owned := st.Media[i], false
	if j := slices.IndexFunc(plan.mounts, at); j >= 0 {
		from, owned = plan.mounts[j], true
	}
	want, own, err := folderWanted(st.Media[i], from, c)
	if err != nil {
		return "", err
	}
	if from.Same(want) && (owned == own || c.Folder == "" && own) {
		return "", nil
	}
	plan.mounts = slices.DeleteFunc(plan.mounts, at)
	said := fmt.Sprintf("%s from %s to %s", prefix, from.Library(), changedTo(from, want))
	if !own {
		return said, nil // the site's own folder is already published at the prefix
	}
	plan.mounts = append(plan.mounts, want)
	return said, o.mayServe(ctx, want, plan.env)
}

// mayServe refuses a folder the caller can neither read nor start.
func (o Ops) mayServe(ctx context.Context, want site.Mount, env string) error {
	if err := o.MediaFolders.CheckFolder(ctx, want); err != nil {
		return &sitesvc.RefusedError{Err: sitesvc.ErrNoFolder, Msg: fmt.Sprintf(
			"media: there is no folder %q in the %s library that you can read, and you cannot write there to start one, so %s cannot serve it at %s",
			want.Folder, want.Scope, env, want.Prefix)}
	}
	return nil
}

// changedTo is the folder a change goes to, and how it is served when that
// changes too: "global:news/live as pages".
func changedTo(from, want site.Mount) string {
	if from.Content == want.Content {
		return want.Library()
	}
	return want.Library() + " as " + want.ServedAs()
}

// folderWanted is the folder a change asks for where the environment serves
// from, and whether it is the environment's own: the one it names, the one
// served now with its records as pages or files, or the site's. A change that
// does not say whether the records are pages leaves that as it is.
func folderWanted(shared, from site.Mount, c site.FolderChange) (want site.Mount, own bool, err error) {
	switch {
	case c.Folder != "":
		if want, err = site.ValidateMount(c.Mount()); err != nil {
			return want, true, refusedBy(err)
		}
		want.Content = from.Content
	case c.Content != nil:
		want = from
	default:
		return shared, false, nil
	}
	if c.Content != nil {
		want.Content = *c.Content
	}
	return want, true, nil
}

// foldersDecision is the request the change waits on, nil when it may go
// ahead: an agent's waits on the person outside dev, and one into an
// environment that requires approval on an administrator.
func (o Ops) foldersDecision(ctx context.Context, actor sitesvc.Actor, env *site.Environment, m AgentMove) (*approval.Request, error) {
	if _, err := o.decision(ctx, actor, env, m); err != nil {
		return nil, err
	}
	if !env.RequiresApproval || actor.Admin || o.moveApproved(ctx, m) {
		return nil, nil //nolint:nilnil // a nil request means the change goes ahead
	}
	return o.RequestMove(ctx, actor, m)
}

// FoldersStamp fixes a decision to the folders it was asked against and for.
func FoldersStamp(changedAt *time.Time, changes []string) string {
	at := ""
	if changedAt != nil {
		at = changedAt.UTC().Format(time.RFC3339Nano)
	}
	sum := sha256.Sum256([]byte(at + "\n" + strings.Join(changes, "\n")))
	return approval.PurposeSiteFolder + ":" + hex.EncodeToString(sum[:])
}

// Update is the service's, an agent's change of a folder the site already
// serves waiting on a person: it changes what every environment with no folder
// of its own shows there.
func (o Ops) Update(ctx context.Context, actor sitesvc.Actor, ref string, u sitesvc.UpdateRequest) (*site.Site, error) {
	if actor.Agent && u.Media != nil {
		if err := o.updateDecision(ctx, actor, ref, *u.Media); err != nil {
			return nil, err
		}
	}
	return o.Service.Update(ctx, actor, ref, u)
}

func (o Ops) updateDecision(ctx context.Context, actor sitesvc.Actor, ref string, mounts []site.Mount) error {
	st, err := o.Managed(ctx, actor, ref)
	if err != nil {
		return err
	}
	clean, err := site.ValidateMounts(mounts)
	if err != nil {
		return refusedBy(err)
	}
	var changes, affected []string
	for _, old := range st.Media {
		to, kept, changed := replaced(old, clean)
		if !changed {
			continue
		}
		envs := shownBy(st, old.Prefix, !kept)
		if len(envs) == 0 {
			continue
		}
		affected = append(affected, envs...)
		changes = append(changes, fmt.Sprintf("%s from %s to %s", old.Prefix, old.Library(), to))
	}
	if len(changes) == 0 {
		return nil
	}
	slices.Sort(affected)
	m := AgentMove{
		Kind: MoveFolder, SiteID: st.ID, Site: st.Name, Target: strings.Join(slices.Compact(affected), ", "),
		Folders: changes, Stamp: FoldersStamp(&st.UpdatedAt, changes),
	}
	_, err = o.decision(ctx, actor, &site.Environment{Name: m.Target, WhoMayRelease: releasepolicy.People}, m)
	return err
}

// replaced is what clean serves in place of old, whether it keeps the prefix,
// and whether that is a change.
func replaced(old site.Mount, clean []site.Mount) (to string, kept, changed bool) {
	i := slices.IndexFunc(clean, func(m site.Mount) bool { return m.Prefix == old.Prefix })
	if i < 0 {
		return "nothing", false, true
	}
	return changedTo(old, clean[i]), true, !clean[i].Same(old)
}

// shownBy are the environments an agent may not release into that show the
// site's folder at prefix; removing the prefix also takes away their own.
func shownBy(st *site.Site, prefix string, removed bool) []string {
	var out []string
	for _, e := range st.Environments {
		own := slices.ContainsFunc(e.Media, func(m site.Mount) bool { return m.Prefix == prefix })
		if e.Name != site.EnvDev && e.WhoMayRelease != releasepolicy.Anyone && (!own || removed) {
			out = append(out, e.Name)
		}
	}
	return out
}
