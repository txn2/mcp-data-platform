// Package knowledgewire assembles what the portal's Knowledge pages read and
// change beside the routes the portal handler has (#3333 to #3341).
package knowledgewire

import (
	"context"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/agentinstructions"
	"github.com/txn2/mcp-data-platform/internal/httpserver/changesethttp"
	"github.com/txn2/mcp-data-platform/internal/platform/knowledgebuiltin"
	"github.com/txn2/mcp-data-platform/internal/platform/knowledgelayer"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/retention"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/changesets"
	"github.com/txn2/mcp-data-platform/internal/portal/graph"
	"github.com/txn2/mcp-data-platform/internal/portal/insights"
	"github.com/txn2/mcp-data-platform/internal/portal/knowsearch"
	"github.com/txn2/mcp-data-platform/internal/portal/memories"
	"github.com/txn2/mcp-data-platform/internal/portal/pages"
	"github.com/txn2/mcp-data-platform/internal/portal/records"
	"github.com/txn2/mcp-data-platform/internal/tableavail"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/catalog"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	knowledgekit "github.com/txn2/mcp-data-platform/pkg/toolkits/knowledge"
)

const day = 24 * time.Hour

// Shared is what the pages use of the portal around them.
type Shared struct {
	Undo *undo.Steps
	// Lists serves every list of the portal.
	Lists *http.ServeMux
	// Claims says what the caller of a request may do with files.
	Claims func(*http.Request) (*resource.Claims, error)
}

// opensOf is the libraries of files the caller of a request opens.
func (s Shared) opensOf(r *http.Request) knowsearch.Opens {
	claims, err := s.Claims(r)
	if err != nil || claims == nil {
		return nil
	}
	return func(scope, id string) bool {
		return resource.CanSeeLibrary(*claims, resource.ScopeFilter{Scope: resource.Scope(scope), ScopeID: id})
	}
}

// Wire adds the routes to deps. A deployment with no database has none.
func Wire(deps *portal.Deps, p *platform.Platform, with Shared, notify *notifydelivery.Handle) {
	steps, mux := with.Undo, with.Lists
	if p == nil || p.DB() == nil {
		return
	}
	if router := p.KnowledgeRouter(); router != nil {
		deps.Mounts = append(deps.Mounts, knowsearch.Mount(&knowsearch.Service{Router: router, DB: p.DB(), OpensOf: with.opensOf}, mux))
	}
	own := records.Own(p.DB(), steps)
	forgotten := time.Duration(retention.Days(p.Config().Memory.ArchivedRetentionDays, retention.DefaultArchivedRetentionDays)) * day
	deps.Mounts = append(deps.Mounts, memories.Mount(&memories.Store{DB: p.DB(), Own: own, Kept: forgotten}))
	if p.KnowledgeInsightStore() != nil {
		deps.Mounts = append(deps.Mounts, insights.Mount(insightRoutes(deps, p, own, notify)))
	}
	if p.KnowledgeInsightStore() != nil && p.KnowledgeChangesetStore() != nil {
		deps.Mounts = append(deps.Mounts, changesets.Mount(changesets.Config{
			Store: &changesets.Store{DB: p.DB()}, Changesets: p.KnowledgeChangesetStore(), Revert: revert(p), Reaches: reach(deps),
		}))
	}
	if store := p.PortalKnowledgePageStore(); store != nil {
		kept := time.Duration(retention.Days(p.Config().Portal.DeletedRetentionDays, retention.DefaultDeletedRetentionDays)) * day
		deps.Mounts = append(deps.Mounts, pages.Mount(pages.Config{
			Store: &pages.Store{DB: p.DB(), Pages: store, Retention: kept},
			Steps: steps,
			Refresh: func(ctx context.Context) error {
				return knowledgebuiltin.Reconcile(ctx, store, knowledgebuiltin.MapsOf(p.DB()))
			},
		}), graph.Mount(graph.Config{Store: &graph.Store{DB: p.DB()}, Lists: mux}))
	}
}

// reach answers whether a table is on a connection that a person reaches: every
// one for an administrator, and what names no connection for someone without a
// persona, as everywhere in the portal. The personas are read when it is asked:
// they are put into deps after this.
func reach(deps *portal.Deps) func(*access.User) func(string) bool {
	return func(u *access.User) func(string) bool {
		if deps.AdminRule != nil && deps.AdminRule(u.Roles) || deps.PersonaResolver == nil {
			return func(string) bool { return true }
		}
		info := deps.PersonaResolver(u.Roles)
		if info == nil {
			return func(reference string) bool {
				ref, err := catalog.ParseRef(reference)
				return err != nil || ref.Connection == ""
			}
		}
		if info.ReachesCatalogRef == nil {
			return func(string) bool { return true }
		}
		return info.ReachesCatalogRef
	}
}

// ShownChanges answers which changes to shared knowledge a person may open, for
// the older routes of the changesets.
func ShownChanges(deps *portal.Deps, p *platform.Platform) changesethttp.Shown {
	store, reaches := &changesets.Store{DB: p.DB()}, reach(deps)
	return func(ctx context.Context, u *access.User, id string) ([]string, error) {
		return store.Shown(ctx, changesets.Reader{Email: u.Email, Reaches: reaches(u)}, id)
	}
}

// toolkit is what the pages of insights use of the tool that reviews them.
type toolkit interface {
	InsightPages(ctx context.Context, id string) (*knowledgekit.CandidateReview, error)
	SetDecided(tell func(ctx context.Context, d knowledgekit.DecidedInsight))
}

// insightRoutes puts together the pages of insights, and has the person who
// found one told what was decided about it, on a page or with the tool.
func insightRoutes(deps *portal.Deps, p *platform.Platform, own *records.Changer, notify *notifydelivery.Handle) insights.Config {
	c := insights.Config{Reaches: reach(deps), Changer: &insights.Changer{
		Store: &insights.Store{DB: p.DB()}, Own: own, Insights: p.KnowledgeInsightStore(),
		Decisions: &records.Changer{DB: p.DB(), Steps: own.Steps, Kind: records.KindDecision},
	}}
	if store := p.PortalKnowledgePageStore(); store != nil {
		c.Pages = store
	}
	if provider := p.QueryProvider(); provider != nil {
		c.Counted = counted(tableavail.New(provider))
	}
	tool := reviewTool(p)
	if tool != nil {
		c.Related = tool.InsightPages
	}
	bridge := notify.PortalNotifier(notifydelivery.PortalStores{}, p.Config().Portal.PublicBaseURL)
	if bridge == nil {
		return c
	}
	c.Withdraw = bridge.WithdrawThreadStatus
	c.Tell = func(ctx context.Context, n insights.Notice) {
		bridge.NotifyInsightDecision(ctx, notifydelivery.InsightDecision{
			To: n.To, By: n.By, ID: n.ID, Name: n.Name, Status: n.Status, Note: n.Note, EventID: n.Event, At: n.At,
		})
	}
	if tool != nil {
		tool.SetDecided(func(ctx context.Context, d knowledgekit.DecidedInsight) {
			if told := insights.NoticeOf(d); told != nil {
				c.Tell(ctx, *told)
			}
		})
	}
	return c
}

// counted answers how many rows the tables have, for those whose number is
// known.
func counted(tables *tableavail.Cache) func(context.Context, []string) map[string]int64 {
	return func(ctx context.Context, refs []string) map[string]int64 {
		rows := map[string]int64{}
		for ref, found := range tables.Resolve(ctx, refs) {
			if found.EstimatedRows != nil && *found.EstimatedRows >= 0 {
				rows[ref] = *found.EstimatedRows
			}
		}
		return rows
	}
}

// reviewTool is the tool that reviews insights, nil without one.
func reviewTool(p *platform.Platform) toolkit {
	reg := p.ToolkitRegistry()
	if reg == nil {
		return nil
	}
	var tool toolkit
	for _, tk := range reg.GetByKind("knowledge") {
		if found, ok := tk.(toolkit); ok {
			tool = found
		}
	}
	return tool
}

// revert undoes a change with the stores that the tool undoes it with.
func revert(p *platform.Platform) changesets.Revert {
	with := knowledgekit.RollbackDeps{
		Catalog: p.KnowledgeCatalog(), Changesets: p.KnowledgeChangesetStore(), Insights: p.KnowledgeInsightStore(),
		Instructions: agentinstructions.New(p.ConfigStore(), p.FileDefaults(), platform.ConfigKeyServerAgentInstructions),
		Transactions: knowledgelayer.Transactions(p.DB()),
	}
	if store := p.PortalKnowledgePageStore(); store != nil {
		with.Pages = store
	}
	return func(ctx context.Context, cs *knowledgekit.Changeset, by string) (*knowledgekit.RollbackResult, error) {
		return knowledgekit.RevertChangeset(ctx, with, cs, by)
	}
}
