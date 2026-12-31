package projectwire

import (
	"context"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// portalPermissions is what a person's persona lets them do in the portal, as
// the portal resolves it: an asset's earlier versions are read by it. Someone
// whose roles name no persona has what a persona that sets nothing has, which
// is not those versions.
func portalPermissions(reg *persona.Registry) func(roles []string) persona.PortalAccess {
	return func(roles []string) persona.PortalAccess {
		per, _ := reg.GetForRoles(roles)
		return per.PortalPermissions(nil)
	}
}

// Histories is how far each item's history is shown to actor, who opens all of
// them (#3159): as far as the item's own history page shows it. Whoever opens an
// application, an automation, a knowledge page or a Resources file reads every
// release, run or version of it.
func (i *items) Histories(ctx context.Context, actor project.Actor, kind string, ids []string) (map[string]timeline.Reach, error) {
	switch kind {
	case project.KindSite:
		return eachHistory(ids, func(id string) (timeline.Reach, bool) { return i.siteHistory(ctx, actor, id) }), nil
	case project.KindPrompt:
		return eachHistory(ids, func(id string) (timeline.Reach, bool) { return i.promptHistory(ctx, actor, id) }), nil
	case project.KindAsset:
		return i.assetHistories(ctx, actor, ids)
	}
	out := make(map[string]timeline.Reach, len(ids))
	for _, id := range ids {
		out[id] = timeline.Reach{Key: id, Whole: true}
	}
	return out, nil
}

// discusses is who reads the comments of a timeline (#3735), by the rule a
// discussion is opened by: who has Feedback in the portal, and of them a person
// of an external persona only what is shared. portal is what a person's roles
// open.
func discusses(portal func(roles []string) persona.PortalAccess) func(actor project.Actor) (reads, sharedOnly bool) {
	if portal == nil {
		return nil
	}
	return func(actor project.Actor) (reads, sharedOnly bool) {
		opens := portal(actor.Roles)
		return portalperm.ReadsThreads(opens, actor.Admin), opens.External
	}
}

func eachHistory(ids []string, one func(id string) (timeline.Reach, bool)) map[string]timeline.Reach {
	out := map[string]timeline.Reach{}
	judge(out, len(ids), func(n int) (string, timeline.Reach, bool) {
		r, ok := one(ids[n])
		return ids[n], r, ok
	})
	return out
}

// siteHistory: whoever manages a site reads all of it, and anyone else the
// environments they open.
func (i *items) siteHistory(ctx context.Context, actor project.Actor, name string) (timeline.Reach, bool) {
	st := i.siteByName(ctx, name)
	if st == nil {
		return timeline.Reach{}, false
	}
	who := siteActor(ctx, actor)
	may, err := i.siteRule.PermissionsOf(ctx, who, st)
	if err != nil {
		return timeline.Reach{}, false
	}
	out := timeline.Reach{Key: st.Name, Whole: may.Manage, Environments: []string{}}
	if may.Manage {
		return out, true
	}
	envs, err := i.siteRule.OpenableEnvironments(ctx, who, st)
	if err != nil {
		return timeline.Reach{}, false
	}
	for _, e := range envs {
		out.Environments = append(out.Environments, e.Name)
	}
	return out, true
}

// promptHistory: an administrator and a personal prompt's owner read every
// version, anyone else a shared prompt's versions in use. A personal prompt
// shared with one person shows them what it says now and not its history.
func (i *items) promptHistory(ctx context.Context, actor project.Actor, id string) (timeline.Reach, bool) {
	if i.prompts == nil {
		return timeline.Reach{}, false
	}
	pr := i.promptOf(ctx, id)
	if pr == nil {
		return timeline.Reach{}, false
	}
	personal := pr.Scope == prompt.ScopePersonal
	whole := actor.Admin || (personal && pr.OwnedBy(actor.Email))
	return timeline.Reach{Key: pr.ID, Whole: whole}, whole || !personal
}

// assetHistories: an asset's versions by the portal's own rule, and its marks
// for whoever opens it.
func (i *items) assetHistories(ctx context.Context, actor project.Actor, ids []string) (map[string]timeline.Reach, error) {
	out := map[string]timeline.Reach{}
	if i.batch.assets == nil {
		return out, nil
	}
	for _, chunk := range chunks(ids) {
		list, _, err := i.batch.assets.List(ctx, portaldomain.AssetFilter{IDs: chunk, Limit: len(chunk)})
		if err != nil {
			return nil, err
		}
		judge(out, len(list), func(n int) (string, timeline.Reach, bool) {
			a := &list[n]
			if actor.Admin {
				return a.ID, timeline.Reach{Key: a.ID, Whole: true, Versions: true}, true
			}
			newest, history := i.checker.VersionReach(ctx, a, user(actor))
			return a.ID, timeline.Reach{Key: a.ID, Versions: history, Newest: newest}, true
		})
	}
	return out, nil
}

// siteActor is actor as the site rules read them.
func siteActor(ctx context.Context, actor project.Actor) sitesvc.Actor {
	return sitesvc.Actor{
		Email: actor.Email, Admin: actor.Admin, EmailUnverified: emailUnverified(ctx),
		Persona: strings.Join(actor.Personas, personaname.Separator),
	}
}
