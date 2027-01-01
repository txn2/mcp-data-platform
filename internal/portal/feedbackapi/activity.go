package feedbackapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/txn2/mcp-data-platform/pkg/prompt"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// Feedback activity feed (#617). A single self-scoped, cross-artifact view of
// every feedback thread on items the caller can view (owned or shared assets,
// collections, and prompts, every knowledge page the caller reads, #2908, and
// the topics of the projects they open, #3597), most recent activity first. It
// doubles as a lightweight notification surface: with no push notifications, this
// is how a user discovers that something they can access has new feedback. Global-prompt
// chatter is intentionally excluded so the feed stays personal to the caller.

// threadActivityItem is an activity-feed row: a thread enriched with a
// human-readable label for the target it lives on, so the client can render a
// link back to the item without a per-row lookup.
type threadActivityItem struct {
	threads.ThreadWithMeta
	TargetLabel string `json:"target_label"`
}

// feedbackActivity handles GET /api/v1/portal/feedback/activity.
//
// @Summary      Feedback activity feed
// @Description  Lists feedback threads across every asset, collection, and prompt the caller can view (owned or shared), every knowledge page the caller reads and the topics of every project the caller can open, most recent activity first. Each row carries the target's display label so the client can link back to it. Scoped server-side to the caller's accessible items, so it never discloses feedback on items the caller cannot see.
// @Tags         Feedback
// @Produce      json
// @Param        limit   query  int  false  "Page size"
// @Param        offset  query  int  false  "Page offset"
// @Success      200  {object}  pagedResponse
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/feedback/activity [get]
func (h *Handler) feedbackActivity(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}

	targets, err := h.viewableActivityTargets(r.Context(), user)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to resolve your artifacts")
		return
	}
	// No accessible artifacts: nothing to show. Do not fall through to an
	// unscoped ListThreads, which would disclose feedback on items the caller
	// cannot see.
	// A knowledge page's threads are listed for a persona that opens
	// knowledge pages, by the check the pages use (#2908).
	pages := h.cfg.KnowledgePages != nil && portalperm.Admits(r.Context(), http.MethodGet, knowledgePagesRoute)
	topics := portalperm.Admits(r.Context(), http.MethodGet, topicsRoute)
	if targets.empty() && !pages && !topics {
		httpjson.WriteJSON(w, http.StatusOK, pagedResponse{Data: []threadActivityItem{}, Limit: threads.DefaultThreadLimit})
		return
	}

	filter := threads.ThreadFilter{
		TargetAssetIDs:      targets.assetIDs,
		TargetCollectionIDs: targets.collIDs,
		TargetPromptIDs:     targets.promptIDs,
		// The pages' threads are theirs too, for a persona that opens
		// knowledge pages (#2908); the store leaves out the threads on a page
		// they do not read.
		IncludeKnowledgePages: pages,
		IncludeProjects:       topics,
		Limit:                 intParam(r, paramLimit, threads.DefaultThreadLimit),
		Offset:                intParam(r, paramOffset, 0),
		SharedOnly:            h.external(user),
	}
	found, total, err := h.cfg.Threads.ListThreads(r.Context(), filter)
	if err != nil {
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to load feedback activity")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, pagedResponse{
		Data:   h.labelActivityThreads(r.Context(), found),
		Total:  total,
		Limit:  filter.EffectiveLimit(),
		Offset: filter.Offset,
	})
}

// activityTargets bundles the target ids whose feedback belongs in a caller's
// activity feed, one slice per target type.
type activityTargets struct {
	assetIDs  []string
	collIDs   []string
	promptIDs []string
}

// empty reports whether the caller can reach no feedback targets at all, so the
// handler can return an empty feed without an unscoped query.
func (t activityTargets) empty() bool {
	return len(t.assetIDs) == 0 && len(t.collIDs) == 0 && len(t.promptIDs) == 0
}

// viewableActivityTargets returns the assets, collections, and prompts whose
// feedback belongs in the caller's personal feed: items they own plus items
// shared with them at any permission (assets/collections via the shared
// gatherAssetIDs/gatherCollectionIDs with keepAnyShare), and their personal or
// shared prompts. This is deliberately a personal scope, NOT the full per-thread
// access set: an admin (who could open every thread) and global prompts (visible
// to everyone) are excluded so the feed does not become a platform-wide
// firehose. Gathered up front so the feed query is scoped to the caller's
// reachable set and never discloses feedback on unreachable items.
func (h *Handler) viewableActivityTargets(ctx context.Context, user *access.User) (activityTargets, error) {
	var t activityTargets
	var err error
	g := h.targetGatherer(user)
	if t.assetIDs, err = g.AssetIDs(ctx, KeepAnyShare); err != nil {
		return activityTargets{}, err
	}
	if t.collIDs, err = g.CollectionIDs(ctx, KeepAnyShare); err != nil {
		return activityTargets{}, err
	}
	if t.promptIDs, err = h.viewablePromptIDs(ctx, user); err != nil {
		return activityTargets{}, err
	}
	return t, nil
}

// viewablePromptIDs gathers the prompts the user can view by ownership or share:
// their personal prompts plus prompts shared with them. Global prompts are
// visible to everyone and excluded on purpose, so the feed is not flooded with
// feedback on shared-library prompts the user never authored.
func (h *Handler) viewablePromptIDs(ctx context.Context, user *access.User) ([]string, error) {
	if h.cfg.Prompts == nil {
		return nil, nil
	}
	owned, err := h.cfg.Prompts.List(ctx, prompt.ListFilter{Scope: prompt.ScopePersonal, OwnerEmail: user.Email})
	if err != nil {
		return nil, fmt.Errorf("listing owned prompts: %w", err)
	}
	var ids []string
	for _, p := range owned {
		ids = append(ids, p.ID)
	}
	if h.cfg.Shares != nil {
		refs, err := h.cfg.Shares.ListSharedPromptsWithUser(ctx, user.UserID, user.Email)
		if err != nil {
			return nil, fmt.Errorf("listing shared prompts: %w", err)
		}
		for _, ref := range refs {
			ids = append(ids, ref.PromptID)
		}
	}
	return ids, nil
}

// labelActivityThreads enriches each thread with its target's display label,
// resolving names in batches keyed by target type to avoid a per-row fan-out.
func (h *Handler) labelActivityThreads(ctx context.Context, rows []threads.ThreadWithMeta) []threadActivityItem {
	ids := partitionTargetIDs(rows)
	names := targetNames{
		assets:  h.assetNames(ctx, ids.assets),
		colls:   h.collectionNames(ctx, ids.colls),
		prompts: h.promptNames(ctx, ids.prompts),
		pages:   h.pageNames(ctx, ids.pages),
	}
	items := make([]threadActivityItem, 0, len(rows))
	for _, t := range rows {
		items = append(items, threadActivityItem{
			ThreadWithMeta: t,
			TargetLabel:    targetActivityLabel(t, names),
		})
	}
	return items
}

// targetIDs is the unique ids of each target type a page of threads names.
type targetIDs struct {
	assets, colls, prompts, pages []string
}

// targetNames is each target type's display names by id.
type targetNames struct {
	assets, colls, prompts, pages map[string]string
}

// pageNames resolves knowledge page ids to their titles.
func (h *Handler) pageNames(ctx context.Context, ids []string) map[string]string {
	if h.cfg.KnowledgePages == nil || len(ids) == 0 {
		return nil
	}
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		if p, err := h.cfg.KnowledgePages.Get(ctx, id); err == nil && p != nil {
			out[id] = p.Title
		}
	}
	return out
}

// partitionTargetIDs returns the unique asset, collection, and prompt ids
// referenced by the given threads, so each target type is resolved in one batch.
// Dedup is per target type (a separate seen set each) so an id that happens to
// collide across id spaces is not dropped from one of them.
func partitionTargetIDs(rows []threads.ThreadWithMeta) targetIDs {
	var ids targetIDs
	seenA, seenC, seenP, seenK := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
	add := func(dst *[]string, seen map[string]bool, id string) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		*dst = append(*dst, id)
	}
	for i := range rows {
		switch rows[i].TargetType {
		case portaldomain.TargetTypeAsset:
			add(&ids.assets, seenA, rows[i].AssetID)
		case portaldomain.TargetTypeCollection:
			add(&ids.colls, seenC, rows[i].CollectionID)
		case portaldomain.TargetTypePrompt:
			add(&ids.prompts, seenP, rows[i].PromptID)
		case portaldomain.TargetTypeKnowledgePage:
			add(&ids.pages, seenK, rows[i].KnowledgePageID)
		}
	}
	return ids
}

// assetNames resolves asset ids to display names in one batch.
func (h *Handler) assetNames(ctx context.Context, ids []string) map[string]string {
	if h.cfg.Assets == nil || len(ids) == 0 {
		return nil
	}
	assets, err := h.cfg.Assets.GetByIDs(ctx, ids)
	if err != nil {
		return nil
	}
	out := make(map[string]string, len(assets))
	for id, a := range assets {
		if a != nil {
			out[id] = a.Name
		}
	}
	return out
}

// collectionNames resolves collection ids to display names.
func (h *Handler) collectionNames(ctx context.Context, ids []string) map[string]string {
	if h.cfg.Collections == nil || len(ids) == 0 {
		return nil
	}
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		if c, err := h.cfg.Collections.Get(ctx, id); err == nil && c != nil {
			out[id] = c.Name
		}
	}
	return out
}

// promptNames resolves prompt ids to display names.
func (h *Handler) promptNames(ctx context.Context, ids []string) map[string]string {
	if h.cfg.Prompts == nil || len(ids) == 0 {
		return nil
	}
	out := make(map[string]string, len(ids))
	for _, id := range ids {
		if p, err := h.cfg.Prompts.GetByID(ctx, id); err == nil && p != nil {
			out[id] = promptDisplayName(p)
		}
	}
	return out
}

// promptDisplayName prefers a prompt's display name, falling back to its name.
func promptDisplayName(p *prompt.Prompt) string {
	if p.DisplayName != "" {
		return p.DisplayName
	}
	return p.Name
}

// targetActivityLabel picks the display label for a thread's target, falling
// back to the target type when the name could not be resolved (e.g. a
// since-deleted item the caller still has a thread on).
func targetActivityLabel(t threads.ThreadWithMeta, n targetNames) string {
	switch t.TargetType {
	case portaldomain.TargetTypeAsset:
		return labelOrFallback(n.assets[t.AssetID], "Asset")
	case portaldomain.TargetTypeCollection:
		return labelOrFallback(n.colls[t.CollectionID], "Collection")
	case portaldomain.TargetTypePrompt:
		return labelOrFallback(n.prompts[t.PromptID], "Prompt")
	case portaldomain.TargetTypeKnowledgePage:
		return labelOrFallback(n.pages[t.KnowledgePageID], "Knowledge page")
	case portaldomain.TargetTypeProject:
		return labelOrFallback(t.Title, "Topic")
	default:
		return "General feedback"
	}
}

// labelOrFallback returns name when set, otherwise the fallback label.
func labelOrFallback(name, fallback string) string {
	if name != "" {
		return name
	}
	return fallback
}
