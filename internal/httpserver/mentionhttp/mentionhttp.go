// Package mentionhttp serves the people surfaces of the portal API: the
// known-users directory behind the share picker (#614), the audience-scoped
// candidate list behind the @-mention picker, and the caller's mentions inbox
// (#627).
//
// It lives beside pkg/portal rather than inside it, like the prompt version
// REST surface, so the portal package stays within its size budget (#594). The
// composition root mounts these routes on the top-level mux wrapped in the
// portal's own authentication middleware and injects the identity accessor, so
// this package never imports pkg/portal.
package mentionhttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/portal/mention"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	userdir "github.com/txn2/mcp-data-platform/pkg/user"
)

// Identity is the authenticated portal caller resolved by the injected
// accessor.
type Identity struct {
	UserID  string
	Email   string
	IsAdmin bool
}

// DirectoryReader lists the known-users directory. The picker only reads it,
// so this is the whole surface it takes; pkg/user.Store implements it.
type DirectoryReader interface {
	List(ctx context.Context, filter userdir.Filter) ([]userdir.User, int, error)
}

// AudienceReader answers who may be mentioned on a thread target: the page the
// picker shows, and whether one person belongs to it. pkg/portal/mention.Audience
// implements it.
type AudienceReader interface {
	List(ctx context.Context, t mention.Target, opts mention.ListOptions) ([]mention.Person, error)
	Eligible(ctx context.Context, t mention.Target, emails []string) ([]string, error)
}

// Deps carries the collaborators the handlers need. Each is optional: a
// deployment without a database leaves them nil and the routes they back are
// not registered.
type Deps struct {
	// Directory is the known-users store behind the share picker.
	Directory DirectoryReader
	// Names gives the names behind addresses, for lists that hold only those.
	Names NameReader
	// Audience answers who may be mentioned on a thread target.
	Audience AudienceReader
	// Threads reads the caller's mentions inbox.
	Threads threads.ThreadStore
	// Caller resolves the authenticated portal user, returning nil when the
	// request carries none.
	Caller func(*http.Request) *Identity
	// External reports whether a person's recorded roles resolve to a
	// persona for people outside the organization (#2290); nil marks no one.
	External func(roles []string) bool
	// Reach decides who can open a thread target (#2512). With it and the
	// directory set, the mention picker also offers directory people the
	// target is open to by a route the audience SQL does not list (a persona
	// share), decided by the rule a mention is delivered by.
	Reach Reach
}

// Reach is the subset of internal/portal/threadreach the picker reads.
type Reach interface {
	Filter(ctx context.Context, targetType, targetID string, emails []string) []string
	// CallerOpens decides for the signed-in caller on ctx.
	CallerOpens(ctx context.Context, targetType, targetID string) (bool, error)
}

// Handler serves the people and mention routes.
type Handler struct {
	deps Deps
}

// New builds the handler.
func New(deps Deps) *Handler {
	return &Handler{deps: deps}
}

// Query parameters and page bounds. The limit defaults and ceilings match the
// portal's own list endpoints so a client can page these the same way.
const (
	paramQuery      = "q"
	paramLimit      = "limit"
	paramOffset     = "offset"
	paramTargetType = "target_type"
	paramTargetID   = "target_id"
	paramConfirmed  = "confirmed"

	defaultLimit = 50
)

// Register mounts the routes each wired dependency supports, wrapping every
// one in the portal's authentication middleware. Routes whose dependency is
// missing are left unregistered rather than serving an error, matching how the
// portal itself registers optional surfaces.
func (h *Handler) Register(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	if h.deps.Caller == nil {
		return
	}
	if h.deps.Directory != nil {
		mux.Handle("GET /api/v1/portal/users", wrap(http.HandlerFunc(h.listDirectoryUsers)))
	}
	if h.deps.Names != nil {
		mux.Handle("POST /api/v1/portal/users/names", wrap(http.HandlerFunc(h.names)))
	}
	if h.deps.Audience != nil {
		mux.Handle("GET /api/v1/portal/mention-candidates", wrap(http.HandlerFunc(h.listMentionCandidates)))
	}
	if h.deps.Threads != nil {
		mux.Handle("GET /api/v1/portal/worklist/mentions", wrap(http.HandlerFunc(h.mentionWorklist)))
	}
}

// directoryUser is the minimal known-user representation exposed to the share
// picker. It deliberately omits bookkeeping fields (source, added_by, seen-at)
// -- the picker only needs to show and resolve a name.
type directoryUser struct {
	Email     string `json:"email" example:"marcus.johnson@example.com"`
	FirstName string `json:"first_name,omitempty" example:"Marcus"`
	LastName  string `json:"last_name,omitempty" example:"Johnson"`
	Confirmed bool   `json:"confirmed" example:"true"`
	// External marks a person outside the organization (#2290), which the
	// share picker shows beside their name.
	External bool `json:"external,omitempty" example:"false"`
}

// directoryUsersResponse wraps a page of directory users for the picker.
type directoryUsersResponse struct {
	Users []directoryUser `json:"users"`
	Total int             `json:"total" example:"42"`
}

// listDirectoryUsers handles GET /api/v1/portal/users.
//
// @Summary      List known users for the share picker
// @Description  Returns the known-users directory so a user can pick a teammate to share with. Includes admin-added people who have not logged in yet (confirmed=false), and marks each person outside the organization (external, #2290). Any authenticated user may call this; a person of an external persona is refused.
// @Tags         User
// @Produce      json
// @Param        q          query  string   false  "Case-insensitive match on email or name"
// @Param        confirmed  query  boolean  false  "Return only people who have signed in at least once"
// @Param        limit      query  integer  false  "Results per page (default: 50, max: 100)"
// @Param        offset     query  integer  false  "Offset for pagination (default: 0)"
// @Success      200  {object}  directoryUsersResponse
// @Failure      401  {object}  errorBody
// @Failure      500  {object}  errorBody
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/users [get]
func (h *Handler) listDirectoryUsers(w http.ResponseWriter, r *http.Request) {
	if h.caller(w, r) == nil {
		return
	}
	users, total, err := h.deps.Directory.List(r.Context(), userdir.Filter{
		Query: r.URL.Query().Get(paramQuery),
		// A caller asking for the confirmed people is handing something over to
		// one of them (#1407), so the narrowing is the store's rather than the
		// page's: filtering the returned rows would let the row cap fill with
		// people who have never signed in and report the rest as nobody.
		ConfirmedOnly: r.URL.Query().Get(paramConfirmed) == "true",
		Limit:         intParam(r, paramLimit, defaultLimit),
		Offset:        intParam(r, paramOffset, 0),
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list users")
		return
	}
	out := make([]directoryUser, 0, len(users))
	for i := range users {
		out = append(out, directoryUser{
			Email:     users[i].Email,
			FirstName: users[i].FirstName,
			LastName:  users[i].LastName,
			Confirmed: users[i].Confirmed,
			External:  h.deps.External != nil && h.deps.External(users[i].Roles),
		})
	}
	writeJSON(w, http.StatusOK, directoryUsersResponse{Users: out, Total: total})
}

// mentionCandidatesResponse wraps the people who may be @-mentioned on a
// target.
type mentionCandidatesResponse struct {
	Candidates []mention.Person `json:"candidates"`
}

// listMentionCandidates handles GET /api/v1/portal/mention-candidates.
//
// @Summary      List who can be @-mentioned on a thread target
// @Description  Returns the people who can open the given asset, collection, prompt, knowledge page, or project, so the comment composer only offers teammates a mention would actually reach. The caller must be able to open the target themselves.
// @Tags         Feedback
// @Produce      json
// @Param        target_type  query  string   true   "asset, collection, prompt, knowledge_page, project (for a topic of its Discussions), or standalone"
// @Param        target_id    query  string   false  "Target id (omitted for standalone)"
// @Param        q            query  string   false  "Case-insensitive match on email or name"
// @Param        limit        query  integer  false  "Results per page (default: 20, max: 100)"
// @Success      200  {object}  mentionCandidatesResponse
// @Failure      400  {object}  errorBody
// @Failure      401  {object}  errorBody
// @Failure      403  {object}  errorBody
// @Failure      500  {object}  errorBody
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/mention-candidates [get]
func (h *Handler) listMentionCandidates(w http.ResponseWriter, r *http.Request) {
	caller := h.caller(w, r)
	if caller == nil {
		return
	}
	target := mention.Target{
		Type: r.URL.Query().Get(paramTargetType),
		ID:   r.URL.Query().Get(paramTargetID),
	}
	allowed, err := h.callerMaySeeAudience(r, caller, target)
	if err != nil {
		writeAudienceError(w, err, "failed to check access to this item")
		return
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "you do not have access to this item")
		return
	}
	opts := mention.ListOptions{
		Query:   r.URL.Query().Get(paramQuery),
		Exclude: caller.Email,
		Limit:   intParam(r, paramLimit, 0),
	}
	people, err := h.audience(r.Context(), target, opts)
	if err != nil {
		writeAudienceError(w, err, "failed to list mention candidates")
		return
	}
	writeJSON(w, http.StatusOK, mentionCandidatesResponse{Candidates: h.withReached(r.Context(), target, opts, people)})
}

// judged reports whether a target's audience is the directory's people who can
// open it, one by one, and not what the audience SQL lists.
func judged(t mention.Target) bool {
	return t.Type == mention.TargetKnowledgePage || t.Type == mention.TargetProject
}

// audience is the people a target's picker offers. A knowledge page's audience,
// and that of a project's topics, is the directory's people who can open it, so
// the directory's matches are judged a page at a time until the picker is full.
func (h *Handler) audience(ctx context.Context, t mention.Target, opts mention.ListOptions) ([]mention.Person, error) {
	if !judged(t) || h.deps.Reach == nil {
		people, err := h.deps.Audience.List(ctx, t, opts)
		if err != nil {
			return nil, fmt.Errorf("listing the audience: %w", err)
		}
		return people, nil
	}
	limit := candidatePage(opts.Limit)
	opts.Limit = reachScan
	scanned, err := h.deps.Audience.List(ctx, t, opts)
	if err != nil {
		return nil, fmt.Errorf("listing the audience: %w", err)
	}
	out := make([]mention.Person, 0, limit)
	for _, p := range scanned {
		if len(out) == limit {
			break
		}
		if len(h.deps.Reach.Filter(ctx, t.Type, t.ID, []string{p.Email})) == 1 {
			out = append(out, p)
		}
	}
	return out, nil
}

// reachScan bounds how many directory matches the picker checks against the
// reach for one keystroke; it is also the largest candidate page.
const reachScan = 100

// defaultCandidatePage is the page size a request that names none gets, the
// audience's own default.
const defaultCandidatePage = 20

// candidatePage is the candidate page size a request asks for, clamped the
// way the audience clamps it.
func candidatePage(limit int) int {
	switch {
	case limit <= 0:
		return defaultCandidatePage
	case limit > reachScan:
		return reachScan
	}
	return limit
}

// withReached adds to an asset's or collection's audience the directory
// people the target is open to by a route the audience SQL does not list,
// a persona share above all (#2512), as decided by the reach a mention is
// delivered by. The result stays ordered by address and capped at the page
// size. Any failure leaves the audience as it was.
func (h *Handler) withReached(ctx context.Context, t mention.Target, opts mention.ListOptions, people []mention.Person) []mention.Person {
	limit := candidatePage(opts.Limit)
	if h.deps.Reach == nil || h.deps.Directory == nil || len(people) >= limit ||
		(t.Type != mention.TargetAsset && t.Type != mention.TargetCollection) {
		return people
	}
	users, _, err := h.deps.Directory.List(ctx, userdir.Filter{Query: opts.Query, ConfirmedOnly: true, Limit: reachScan})
	if err != nil {
		return people
	}
	byEmail := unlisted(users, people, opts.Exclude)
	emails := make([]string, 0, len(byEmail))
	for _, u := range byEmail {
		emails = append(emails, u.Email)
	}
	for _, email := range h.deps.Reach.Filter(ctx, t.Type, t.ID, emails) {
		u := byEmail[strings.ToLower(email)]
		people = append(people, mention.Person{Email: u.Email, FirstName: u.FirstName, LastName: u.LastName, Confirmed: true})
	}
	sort.SliceStable(people, func(i, j int) bool { return strings.ToLower(people[i].Email) < strings.ToLower(people[j].Email) })
	if len(people) > limit {
		people = people[:limit]
	}
	return people
}

// unlisted returns the directory users not already among people and not the
// caller, keyed by lower-cased address.
func unlisted(users []userdir.User, people []mention.Person, exclude string) map[string]userdir.User {
	seen := make(map[string]bool, len(people))
	seen[strings.ToLower(exclude)] = true
	for _, p := range people {
		seen[strings.ToLower(p.Email)] = true
	}
	out := map[string]userdir.User{}
	for _, u := range users {
		if key := strings.ToLower(u.Email); !seen[key] {
			out[key] = u
		}
	}
	return out
}

// writeAudienceError maps an audience lookup failure to a status. An
// unrecognized target is the caller's mistake (400); anything else is ours
// (500). Neither is reported as a denial: answering "you do not have access"
// to a lookup that failed tells the caller something untrue and hides a broken
// target id behind a permissions message.
func writeAudienceError(w http.ResponseWriter, err error, detail string) {
	if errors.Is(err, mention.ErrUnknownTarget) {
		writeError(w, http.StatusBadRequest, "unknown target_type")
		return
	}
	writeError(w, http.StatusInternalServerError, detail)
}

// callerMaySeeAudience reports whether the caller may read a target's audience.
// Listing who can see an item is as sensitive as its share list, so for an
// owned item the caller must belong to the audience themselves; an administrator
// always may. A knowledge page's audience, and that of a project's topics, is
// for whoever can open it. The
// standalone channel is open to any authenticated user, so its audience -- the
// known-users directory, already readable at /api/v1/portal/users -- needs no
// membership test. Neither refuses a caller whose own directory row has not
// been written yet.
//
// A lookup failure is returned as an error rather than folded into a denial:
// the two have different causes and different answers.
func (h *Handler) callerMaySeeAudience(r *http.Request, caller *Identity, target mention.Target) (bool, error) {
	if caller.IsAdmin || target.Type == mention.TargetStandalone {
		return true, nil
	}
	if judged(target) {
		return h.callerOpens(r.Context(), target)
	}
	member, err := h.deps.Audience.Eligible(r.Context(), target, []string{caller.Email})
	if err != nil {
		return false, fmt.Errorf("resolving audience membership: %w", err)
	}
	if len(member) == 1 {
		return true, nil
	}
	// A caller the audience SQL does not list may still open the target by
	// a persona share, which the reach decides (#2512).
	return h.deps.Reach != nil && len(h.deps.Reach.Filter(r.Context(), target.Type, target.ID, []string{caller.Email})) == 1, nil
}

// callerOpens reports whether the caller can open a knowledge page or a project.
// Without the rule to ask, every page is open and no project is.
func (h *Handler) callerOpens(ctx context.Context, target mention.Target) (bool, error) {
	if h.deps.Reach == nil {
		return target.Type != mention.TargetProject, nil
	}
	opens, err := h.deps.Reach.CallerOpens(ctx, target.Type, target.ID)
	if err != nil {
		return false, fmt.Errorf("checking who opens it: %w", err)
	}
	return opens, nil
}

// paginatedResponse mirrors the portal's list envelope so these routes page
// like the rest of the API.
type paginatedResponse struct {
	Data   any `json:"data"`
	Total  int `json:"total" example:"42"`
	Limit  int `json:"limit" example:"50"`
	Offset int `json:"offset" example:"0"`
}

// mentionWorklist handles GET /api/v1/portal/worklist/mentions.
//
// @Summary      Mentions worklist
// @Description  Feedback threads where a comment @-mentioned the caller, most recently active first.
// @Tags         Feedback
// @Produce      json
// @Param        limit   query  integer  false  "Results per page"
// @Param        offset  query  integer  false  "Offset for pagination"
// @Success      200  {object}  paginatedResponse
// @Failure      401  {object}  errorBody
// @Failure      500  {object}  errorBody
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/worklist/mentions [get]
//
// The filter is the caller's own address, so the list starts self-scoped: a
// mention is recorded only where the write path found that person in the
// target's audience. The rows are then re-checked against present-day access,
// because a mention is a durable record while a share is not: once a share is
// revoked or the item is deleted, its threads must leave the inbox rather than
// keep surfacing the item's title. Rows the caller can no longer reach are
// dropped from the page and from its total.
func (h *Handler) mentionWorklist(w http.ResponseWriter, r *http.Request) {
	caller := h.caller(w, r)
	if caller == nil {
		return
	}
	filter := threads.ThreadFilter{
		MentionedEmail: caller.Email,
		Limit:          intParam(r, paramLimit, 0),
		Offset:         intParam(r, paramOffset, 0),
	}
	found, total, err := h.deps.Threads.ListThreads(r.Context(), filter)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load your mentions")
		return
	}
	reachable := h.stillReachable(r, caller, found)
	if reachable == nil {
		reachable = []threads.ThreadWithMeta{}
	}
	writeJSON(w, http.StatusOK, paginatedResponse{
		Data:   reachable,
		Total:  total - (len(found) - len(reachable)),
		Limit:  filter.EffectiveLimit(),
		Offset: filter.Offset,
	})
}

// stillReachable drops the threads whose target the caller can no longer open.
// Access is resolved once per distinct target, so a page of mentions on one
// asset costs one lookup. Targets with no audience concept (the standalone
// channel) and an admin caller are always reachable; a lookup failure keeps the
// row rather than hiding a thread over a transient database error. Without an
// audience resolver wired there is nothing to re-check against, so the page is
// returned as the store produced it.
func (h *Handler) stillReachable(r *http.Request, caller *Identity, found []threads.ThreadWithMeta) []threads.ThreadWithMeta {
	if h.deps.Audience == nil {
		return found
	}
	reachable := make([]threads.ThreadWithMeta, 0, len(found))
	verdicts := make(map[mention.Target]bool, len(found))
	for _, thread := range found {
		target := mention.Target{Type: thread.TargetType, ID: thread.TargetID()}
		allowed, seen := verdicts[target]
		if !seen {
			var err error
			allowed, err = h.callerMaySeeAudience(r, caller, target)
			if err != nil {
				allowed = true
			}
			verdicts[target] = allowed
		}
		if allowed {
			reachable = append(reachable, thread)
		}
	}
	return reachable
}

// caller resolves the authenticated user, writing a 401 when there is none.
func (h *Handler) caller(w http.ResponseWriter, r *http.Request) *Identity {
	id := h.deps.Caller(r)
	if id == nil || id.Email == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return nil
	}
	return id
}

// errorBody is the RFC 9457 problem shape the portal API answers errors with.
type errorBody struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = wirejson.Encode(w, v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = wirejson.Encode(w, errorBody{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: status,
		Detail: msg,
	})
}

// intParam reads a non-negative integer query parameter, falling back on an
// absent or malformed value. Page sizes are clamped by the store each route
// calls (mention.ListOptions, threads.ThreadFilter, userdir.Filter), so this
// stays a plain parse.
func intParam(r *http.Request, name string, fallback int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n < 0 {
		return fallback
	}
	return n
}
