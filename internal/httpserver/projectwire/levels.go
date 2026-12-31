package projectwire

import (
	"context"
	"database/sql"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/httpserver/attributewire"
	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// rules is who reads and who manages an item of each kind a project links, for
// its attributes (#3157): each kind's own rule, read from the store its page
// reads. Whoever manages an item sets and reads every attribute on it, and
// whoever opens it reads the ones readers see.
func (i *items) rules() map[string]attributewire.Rule {
	each := func(one func(ctx context.Context, actor project.Actor, id string) attribute.Level) attributewire.Rule {
		return func(ctx context.Context, actor project.Actor, ids []string) (map[string]attribute.Level, error) {
			return judgeLevels(ids, func(id string) attribute.Level { return one(ctx, actor, id) }), nil
		}
	}
	return map[string]attributewire.Rule{
		project.KindAsset:          i.assetLevels,
		project.KindCollection:     i.collectionLevels,
		project.KindResource:       i.resourceLevels,
		project.KindAutomation:     i.automationLevels,
		project.KindSite:           i.siteLevels,
		project.KindApplication:    i.applicationLevels,
		project.KindPrompt:         each(i.promptLevel),
		project.KindKnowledgePage:  each(i.pageLevel),
		project.KindResourceFolder: each(folderLevel),
		project.KindConnection:     each(i.connectionLevel),
		project.KindWebhookSource:  each(i.webhookLevel),
	}
}

// judgeLevels is the level of each id, judged perItemReads at once: an item's
// check reads its shares.
func judgeLevels(ids []string, one func(id string) attribute.Level) map[string]attribute.Level {
	out := map[string]attribute.Level{}
	judge(out, len(ids), func(n int) (string, attribute.Level, bool) {
		level := one(ids[n])
		return ids[n], level, level != attribute.None
	})
	return out
}

// levelOf is Manage for whoever manages an item, Read for whoever opens it.
func levelOf(opens, manages bool) attribute.Level {
	switch {
	case manages:
		return attribute.Manage
	case opens:
		return attribute.Read
	}
	return attribute.None
}

// assetLevels: an asset's owner, editors and administrators manage it, and the
// people it is shared with read it.
func (i *items) assetLevels(ctx context.Context, actor project.Actor, ids []string) (map[string]attribute.Level, error) {
	if i.batch.assets == nil {
		return map[string]attribute.Level{}, nil
	}
	return editedLevels(ids, func(chunk []string) ([]portaldomain.Asset, error) {
		list, _, err := i.batch.assets.List(ctx, portaldomain.AssetFilter{IDs: chunk, Limit: len(chunk)})
		return list, err
	}, func(a *portaldomain.Asset) (id string, opens, edits bool) {
		_, opens = i.assetItem(ctx, actor, a)
		return a.ID, opens, opens && (actor.Admin || i.checker.EditsAsset(ctx, a, user(actor)))
	})
}

// editedLevels is the level on each of ids, read a chunk at a time, of items
// whoever edits one manages.
func editedLevels[T any](ids []string, read func(chunk []string) ([]T, error), one func(it *T) (id string, opens, edits bool)) (map[string]attribute.Level, error) {
	out := map[string]attribute.Level{}
	for _, chunk := range chunks(ids) {
		list, err := read(chunk)
		if err != nil {
			return nil, err
		}
		judge(out, len(list), func(n int) (string, attribute.Level, bool) {
			id, opens, edits := one(&list[n])
			level := levelOf(opens, edits)
			return id, level, level != attribute.None
		})
	}
	return out, nil
}

// collectionLevels: as an asset's.
func (i *items) collectionLevels(ctx context.Context, actor project.Actor, ids []string) (map[string]attribute.Level, error) {
	if i.batch.collections == nil {
		return map[string]attribute.Level{}, nil
	}
	return editedLevels(ids, func(chunk []string) ([]portaldomain.Collection, error) {
		list, _, err := i.batch.collections.List(ctx, portaldomain.CollectionFilter{IDs: chunk, Limit: len(chunk)})
		return list, err
	}, func(c *portaldomain.Collection) (id string, opens, edits bool) {
		_, opens = i.collectionItem(ctx, actor, c)
		return c.ID, opens, opens && (actor.Admin || i.checker.CanEditCollection(ctx, c, user(actor)))
	})
}

// resourceLevels: whoever edits a file manages it, and whoever opens it reads
// it, by a library, a folder grant or a share.
func (i *items) resourceLevels(ctx context.Context, actor project.Actor, ids []string) (map[string]attribute.Level, error) {
	out := map[string]attribute.Level{}
	if i.batch.resources == nil {
		return out, nil
	}
	held, err := i.batch.resources.GetByIDs(ctx, ids)
	if err != nil {
		return nil, err
	}
	claims := claimsOf(ctx, actor)
	for id, r := range held {
		opens := resource.CanAccessResource(claims, r)
		if level := levelOf(opens, opens && resource.CanEditResource(claims, r)); level != attribute.None {
			out[id] = level
		}
	}
	return out, nil
}

// claimsOf is actor as the resource rules read them, with the folders and the
// files shared with them.
func claimsOf(ctx context.Context, actor project.Actor) resource.Claims {
	claims := resource.Claims{Email: actor.Email, Roles: actor.Roles, IsAdmin: actor.Admin, Sub: actor.Subject}
	claims.SetPersonas(actor.Personas)
	return claims.WithFolderGrants(ctx).WithShares(ctx)
}

// folderLevel: whoever adds to a folder manages it, and whoever sees its
// library reads it.
func folderLevel(ctx context.Context, actor project.Actor, id string) attribute.Level {
	lib, path := folderOf(id)
	if path == "" || resource.ValidateScope(lib.Scope, lib.ScopeID) != nil {
		return attribute.None
	}
	claims := claimsOf(ctx, actor)
	return levelOf(resource.CanSeeLibrary(claims, lib), claims.CanWriteFolder(lib.Scope, lib.ScopeID, path))
}

// automationLevels: everyone signed in opens a script, and its owner and
// administrators change it.
func (i *items) automationLevels(ctx context.Context, actor project.Actor, ids []string) (map[string]attribute.Level, error) {
	out := map[string]attribute.Level{}
	if i.scriptList == nil {
		return out, nil
	}
	for _, chunk := range chunks(ids) {
		list, err := i.scriptList.List(ctx, script.ListFilter{IDs: chunk, Limit: len(chunk)})
		if err != nil {
			return nil, err
		}
		for n := range list {
			out[list[n].ID] = levelOf(true, actor.Admin || list[n].OwnedBy(actor.Email))
		}
	}
	return out, nil
}

// applicationLevels: everyone signed in opens an application, and its owner and
// administrators change it.
func (i *items) applicationLevels(ctx context.Context, actor project.Actor, names []string) (map[string]attribute.Level, error) {
	owners, err := i.apps.Owners(ctx, names)
	if err != nil {
		return nil, err
	}
	out := make(map[string]attribute.Level, len(owners))
	for name, owner := range owners {
		a := application.Application{OwnerEmail: owner}
		out[name] = levelOf(true, a.MayEdit(application.Actor{Email: actor.Email, Admin: actor.Admin}))
	}
	return out, nil
}

// siteLevels: the people who manage a site manage it, and the people, personas
// and project teams it is granted to read it. A public environment alone opens
// the site to anyone and its attributes to nobody. An address the identity
// provider says it has not verified matches nobody. A list asks for all of its
// sites, so what opens them is read once for all.
func (i *items) siteLevels(ctx context.Context, actor project.Actor, names []string) (map[string]attribute.Level, error) {
	who := sitesvc.Actor{Email: actor.Email, Admin: actor.Admin, EmailUnverified: emailUnverified(ctx)}
	email := who.Email
	if who.EmailUnverified {
		email = ""
	}
	reaches, err := i.sites.Reaches(ctx, email, strings.Join(actor.Personas, personaname.Separator))
	if err != nil {
		return nil, err
	}
	out, sites := map[string]attribute.Level{}, []site.Site{}
	for id, r := range reaches {
		if !slices.Contains(names, r.Name) {
			continue
		}
		sites = append(sites, site.Site{ID: id, Name: r.Name, OwnerEmail: r.OwnerEmail})
		for _, a := range r.Access {
			if sitesvc.GrantOpens(who, a) {
				out[r.Name] = attribute.Read
			}
		}
	}
	// A site without its environments is visible to whoever manages it.
	managed, err := i.siteRule.Visible(ctx, who, sites, reaches)
	if err != nil {
		return nil, err
	}
	for n := range managed {
		out[managed[n].Site.Name] = levelOf(true, managed[n].Perms.Manage)
	}
	return out, nil
}

// emailUnverified reports whether the caller's identity provider said it has
// not verified their address.
func emailUnverified(ctx context.Context) bool {
	var claims map[string]any
	if pc := middleware.GetPlatformContext(ctx); pc != nil {
		claims = pc.UserClaims
	} else if u := access.GetUser(ctx); u != nil {
		claims = u.Claims
	}
	verified, stated := claims[browsersession.ClaimEmailVerified].(bool)
	return stated && !verified
}

// promptLevel: an administrator changes every prompt and an owner their own
// personal one, and whoever sees a prompt reads it.
func (i *items) promptLevel(ctx context.Context, actor project.Actor, id string) attribute.Level {
	if i.prompts == nil {
		return attribute.None
	}
	pr, err := i.prompts.GetByID(ctx, id)
	if err != nil || pr == nil {
		return attribute.None
	}
	owns := pr.Scope == prompt.ScopePersonal && pr.OwnedBy(actor.Email)
	return levelOf(i.checker.CanViewPrompt(ctx, user(actor), pr), actor.Admin || owns)
}

// pageLevel: whoever reads a page opens it, and whoever may edit it manages
// it: never one the platform or a vendor wrote, a project's page by those who
// change the project, and any other by someone whose persona writes knowledge.
func (i *items) pageLevel(ctx context.Context, actor project.Actor, id string) attribute.Level {
	if i.pages == nil {
		return attribute.None
	}
	pg, err := i.pages.Get(ctx, id)
	if err != nil || pg == nil {
		return attribute.None
	}
	return levelOf(true, !pg.Builtin && pg.VendorCatalog == "" && i.editsPage(ctx, actor, pg))
}

func (i *items) editsPage(ctx context.Context, actor project.Actor, pg *knowledgepage.Page) bool {
	if pg.ProjectID != "" {
		return i.changesProject != nil && i.changesProject(ctx, actor, pg.ProjectID)
	}
	return actor.Admin || (i.writesKnowledge != nil && i.writesKnowledge(actor.Roles))
}

// connectionLevel and webhookLevel: administrators alone, and nothing of the
// item's configuration is read.
func (i *items) connectionLevel(ctx context.Context, actor project.Actor, id string) attribute.Level {
	if !actor.Admin {
		return attribute.None
	}
	kind, _ := project.SplitConnectionID(id)
	_, exists := i.connection(ctx, actor, id)
	return levelOf(false, exists && kind != "")
}

func (i *items) webhookLevel(ctx context.Context, actor project.Actor, name string) attribute.Level {
	if !actor.Admin {
		return attribute.None
	}
	_, exists := i.webhookSource(ctx, actor, name)
	return levelOf(false, exists)
}

// workRules adds who reads and who manages the attributes of epics and work
// items (#3711): whoever changes a project's work fills them in, its Leads read
// the ones for Leads only, and whoever opens it reads the rest. The page
// beneath one is read as a knowledge page and changed as work alone, so a group
// for knowledge pages is added to none.
func workRules(rules map[string]attributewire.Rule, db *sql.DB, ofProjects attributewire.Rule) {
	work := ruleOfWork(db, ofProjects)
	rules[attribute.KindEpic], rules[attribute.KindWorkItem] = work, work
	rules[project.KindKnowledgePage] = ruleOfPages(db, rules[project.KindKnowledgePage])
}

// ruleOfWork gives an epic or a work item the level of its project.
func ruleOfWork(db *sql.DB, ofProjects attributewire.Rule) attributewire.Rule {
	return func(ctx context.Context, actor project.Actor, ids []string) (map[string]attribute.Level, error) {
		projects, err := projectsOfWork(ctx, db, ids)
		if err != nil || len(projects) == 0 {
			return map[string]attribute.Level{}, err
		}
		levels, err := ofProjects(ctx, actor, slices.Compact(slices.Sorted(maps.Values(projects))))
		out := map[string]attribute.Level{}
		for page, id := range projects {
			if level := levels[id]; level != attribute.None {
				out[page] = level
			}
		}
		return out, err
	}
}

// ruleOfPages is the rule of knowledge pages, by which one beneath an epic or a
// work item is only read.
func ruleOfPages(db *sql.DB, pages attributewire.Rule) attributewire.Rule {
	return func(ctx context.Context, actor project.Actor, ids []string) (map[string]attribute.Level, error) {
		levels, err := pages(ctx, actor, ids)
		if err != nil {
			return nil, err
		}
		projects, err := projectsOfWork(ctx, db, ids)
		for page := range projects {
			if levels[page] > attribute.Read {
				levels[page] = attribute.Read
			}
		}
		return levels, err
	}
}

// projectsOfWork is the project of each of the pages that is an epic or a work
// item, by page.
func projectsOfWork(ctx context.Context, db *sql.DB, pages []string) (map[string]string, error) {
	out := map[string]string{}
	rows, err := db.QueryContext(ctx, `SELECT page_id, project_id FROM project_work WHERE page_id = ANY($1)`, pq.Array(pages))
	if err != nil {
		return nil, fmt.Errorf("read the projects of work: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var page, id string
		if err := rows.Scan(&page, &id); err != nil {
			return nil, fmt.Errorf("read the projects of work: %w", err)
		}
		out[page] = id
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the projects of work: %w", err)
	}
	return out, nil
}
