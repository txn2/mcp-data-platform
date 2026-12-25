// Package assetbulk serves bulk actions on assets (#2507): one request that
// adds or removes tags, files assets into a collection section, sets or clears
// their status, shares them with a person or a persona, or deletes them, for up
// to MaxAssets assets at once.
//
// Each asset is acted on through the portal's own single-asset route, served
// in process with the caller's identity: the tag change through PUT
// /assets/{id}, the status through /assets/{id}/status, the share through
// /assets/{id}/shares, the filing through /collections/{id}/items and the
// delete through DELETE /assets/{id}. So every item is authorized by exactly
// the rule its single route applies, never by a second copy of it, and an
// asset the caller may not act on is left exactly as it was.
//
// An asset the route refuses is reported skipped. When the caller cannot open
// it, or it does not exist, the reason is the one sentence ReasonHidden for
// both, so a bulk request carrying ids the caller cannot open learns no more
// than a single request would. When the caller can open it, the reason is the
// route's own refusal ("only the owner can share this asset").
package assetbulk

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/itembulk"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// MaxAssets is the most assets one bulk request acts on.
const MaxAssets = bulkroute.MaxItems

// ReasonHidden is the reason an asset the caller cannot open, or that does not
// exist, is skipped for. One sentence for both, whichever is true.
const ReasonHidden = bulkroute.ReasonHidden

// The actions a bulk request names.
const (
	ActionAddTags         = "add_tags"
	ActionRemoveTags      = "remove_tags"
	ActionAddToCollection = "add_to_collection"
	ActionSetStatus       = "set_status"
	ActionClearStatus     = "clear_status"
	ActionShare           = "share"
	ActionDelete          = "delete"
	ActionAddToProject    = "add_to_project"
)

// Path is the bulk route.
const Path = "/api/v1/portal/assets/bulk"

// The routes of one asset and one collection.
const (
	assetsPath      = "/api/v1/portal/assets/"
	collectionsPath = "/api/v1/portal/collections/"
)

const kindAsset = "asset"

// maxBody bounds a bulk request body: 500 ids and the action's arguments.
const maxBody = 256 << 10

// Refusals the route answers with.
const (
	errAuthRequired = "authentication required"
	errBadBody      = "invalid request body"
	errNoAssets     = "asset_ids is required: name at least one asset"
)

// Request is a bulk action.
type Request struct {
	// Action is add_tags, remove_tags, add_to_collection, set_status,
	// clear_status, share, add_to_project or delete.
	Action string `json:"action" example:"add_tags" validate:"required"`
	// AssetIDs are the assets to act on, at most 500.
	AssetIDs []string `json:"asset_ids" validate:"required"`
	// Tags are added or removed (add_tags, remove_tags).
	Tags []string `json:"tags,omitempty" example:"finance"`
	// CollectionID and SectionID name where add_to_collection files the
	// assets; an empty section is the collection's last.
	CollectionID string `json:"collection_id,omitempty"`
	SectionID    string `json:"section_id,omitempty"`
	// Status and Note are what set_status sets.
	Status string `json:"status,omitempty" example:"deprecated"`
	Note   string `json:"note,omitempty"`
	// ReplacedBy is the id of the asset set_status deprecated names to use
	// instead (#3356).
	ReplacedBy string `json:"replaced_by,omitempty"`
	// Share is who share shares with. A bulk share sends no email.
	Share *ShareSpec `json:"share,omitempty"`
	// Shares are several recipients, at most 50, in place of share (#3354).
	Shares []ShareSpec `json:"shares,omitempty"`
	// ProjectIDs are where add_to_project puts the assets, at most 50.
	ProjectIDs []string `json:"project_ids,omitempty"`
}

// ShareSpec names one recipient: a person by address or id, or a persona.
type ShareSpec = itembulk.ShareSpec

// Skipped is one asset the action was not applied to, and why.
type Skipped struct {
	AssetID string `json:"asset_id"`
	Reason  string `json:"reason"`
}

// Result is what one bulk request did.
type Result struct {
	Action    string    `json:"action"`
	Requested int       `json:"requested"`
	Applied   []string  `json:"applied"`
	Skipped   []Skipped `json:"skipped"`
	// Undo takes the action back within ten minutes, through POST
	// /portal/undo/{id}. A delete has none: Trash gives the assets back.
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// Config is what the bulk route works with.
type Config struct {
	Assets portaldomain.AssetStore
	DB     *sql.DB
	// Steps keeps how an action is taken back.
	Steps *undo.Steps
	// Projects serves the routes of projects to the same callers.
	Projects http.Handler
}

// API serves the bulk route.
type API struct {
	cfg    Config
	routes http.Handler
	access *access.Checker
	// undo gives assets their tags and status back, and added takes back what
	// was added to them.
	undo, added bulkroute.Undoer
}

// Mount returns the hook pkg/portal registers the bulk route through. The
// route acts on each asset through the mux it is registered on.
func Mount(cfg Config) func(*http.ServeMux, *access.Checker) {
	return func(mux *http.ServeMux, checker *access.Checker) {
		mux.HandleFunc("POST "+Path, New(mux, cfg, checker).bulk)
	}
}

// New builds the API over routes, the handler single-asset requests are
// served by.
func New(routes http.Handler, cfg Config, checker *access.Checker) *API {
	a := &API{cfg: cfg, access: checker, routes: itembulk.Routes(routes, cfg.Projects)}
	a.undo = bulkroute.Undoer{Steps: cfg.Steps, DB: cfg.DB, Kind: "bulk.asset", Path: Path, Routes: a.routes, Now: a.now}
	a.undo.Register()
	a.added = itembulk.Added(kindAsset, Path, cfg.Steps, cfg.DB, a.routes)
	return a
}

// bulk handles POST /api/v1/portal/assets/bulk.
//
// @Summary      Act on several assets at once
// @Description  Applies one action to up to 500 assets in one request (#2507): add_tags or remove_tags (tags), add_to_collection (collection_id, optional section_id), set_status (status, optional note and replaced_by) or clear_status, share with one person or persona (share) or several (shares; a bulk share sends no email), add_to_project (project_ids), or delete (to the trash). Each asset is acted on through its own single-asset route with the caller's identity, so each is authorized by that route's rule, and nothing changes on an asset the caller may not act on. applied lists the assets acted on; skipped lists the rest with the reason, which is "not found or no access" for an asset that does not exist or the caller cannot open, and the single route's refusal otherwise. undo.id takes every action but a delete back for ten minutes (#3354).
// @Tags         Assets
// @Accept       json
// @Produce      json
// @Param        body  body  Request  true  "The action and the assets"
// @Success      200  {object}  Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/bulk [post]
func (a *API) bulk(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuthRequired)
		return
	}
	var req Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, errBadBody)
		return
	}
	req.AssetIDs = Distinct(req.AssetIDs)
	if err := req.Validate(); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, a.Apply(r, user, req))
}

// Distinct trims the ids and drops blanks and repeats, keeping the first
// occurrence's order.
func Distinct(ids []string) []string { return itembulk.Distinct(ids) }

// Validate checks the request names a known action, its arguments and between
// one and MaxAssets assets.
func (req Request) Validate() error {
	if len(req.AssetIDs) == 0 {
		return errors.New(errNoAssets)
	}
	if len(req.AssetIDs) > MaxAssets {
		return fmt.Errorf("at most %d assets per request; this one names %d", MaxAssets, len(req.AssetIDs))
	}
	check, ok := argChecks[req.Action]
	if !ok {
		return fmt.Errorf("unknown action %q: use add_tags, remove_tags, add_to_collection, set_status, clear_status, share, add_to_project or delete", req.Action)
	}
	return check(req)
}

// argChecks holds, per action, the check of the arguments it needs.
var argChecks = map[string]func(Request) error{
	ActionAddTags:         needTags,
	ActionRemoveTags:      needTags,
	ActionAddToCollection: needArg(func(r Request) string { return r.CollectionID }, "add_to_collection needs collection_id"),
	ActionSetStatus:       needArg(func(r Request) string { return r.Status }, "set_status needs status"),
	ActionShare:           needRecipient,
	ActionAddToProject:    func(r Request) error { return itembulk.CheckProjects(r.ProjectIDs) },
	ActionClearStatus:     func(Request) error { return nil },
	ActionDelete:          func(Request) error { return nil },
}

func needTags(r Request) error {
	if len(r.Tags) == 0 {
		return fmt.Errorf("action %s needs tags", r.Action)
	}
	return nil
}

func needArg(field func(Request) string, msg string) func(Request) error {
	return func(r Request) error {
		if strings.TrimSpace(field(r)) == "" {
			return errors.New(msg)
		}
		return nil
	}
}

func needRecipient(r Request) error { return itembulk.CheckShares(r.recipients()) }

// recipients are who share shares with.
func (req Request) recipients() []ShareSpec {
	if req.Share == nil {
		return req.Shares
	}
	return append([]ShareSpec{*req.Share}, req.Shares...)
}

// Apply acts as user on every asset the request names and reports each one.
func (a *API) Apply(r *http.Request, user *access.User, req Request) Result {
	// Every single-asset route reads the caller from the context it is served
	// with: this is the identity each item is authorized as.
	r = r.WithContext(access.ContextWithUser(r.Context(), user))
	ctx := r.Context()
	was, err := a.read(ctx, req)
	if err != nil {
		slog.WarnContext(ctx, "a bulk action cannot be undone", "error", logsan.SanitizeForLog(err.Error()))
	}
	reasons, backs := itembulk.Run(r, a.routes, req.AssetIDs,
		func(id string) []bulkroute.Call { return req.calls(id, was) },
		func(id string, done bulkroute.Call, answer []byte) []bulkroute.Call {
			return was.back(req, id, done, answer)
		})
	out := Result{Action: req.Action, Requested: len(req.AssetIDs), Applied: []string{}, Skipped: []Skipped{}}
	for i, id := range req.AssetIDs {
		if reasons[i] == "" {
			out.Applied = append(out.Applied, id)
			continue
		}
		out.Skipped = append(out.Skipped, Skipped{AssetID: id, Reason: a.reason(ctx, user, id, reasons[i])})
	}
	if err == nil {
		out.Undo = a.undoerOf(req.Action).Keep(ctx, user.Email, backs)
	}
	return out
}

func (a *API) undoerOf(action string) bulkroute.Undoer {
	switch action {
	case ActionShare, ActionAddToCollection, ActionAddToProject:
		return a.added
	default:
		return a.undo
	}
}

// calls are the single-asset requests that apply req to one asset: one for
// each recipient and each project, one otherwise, and none for
// an asset whose tags change and that is not there.
func (req Request) calls(id string, was *earlier) []bulkroute.Call {
	assetPath := assetsPath + url.PathEscape(id)
	switch req.Action {
	case ActionAddTags, ActionRemoveTags:
		tags, found := was.tags[id]
		if !found {
			return nil
		}
		return []bulkroute.Call{{
			Method: http.MethodPut, Path: assetPath,
			Body: map[string]any{"tags": Retagged(tags, req.Tags, req.Action == ActionAddTags)},
		}}
	case ActionAddToCollection:
		return []bulkroute.Call{{
			Method: http.MethodPost, Path: collectionsPath + url.PathEscape(req.CollectionID) + "/items",
			Body: map[string]string{"asset_id": id, "section_id": req.SectionID},
		}}
	case ActionAddToProject:
		return itembulk.Link(kindAsset, id, req.ProjectIDs)
	case ActionSetStatus:
		return []bulkroute.Call{{Method: http.MethodPut, Path: assetPath + "/status", Body: statusOf(req.Status, req.Note, req.ReplacedBy)}}
	case ActionClearStatus:
		return []bulkroute.Call{{Method: http.MethodDelete, Path: assetPath + "/status"}}
	case ActionShare:
		return itembulk.Share(assetPath, req.recipients())
	default: // ActionDelete; Validate admits nothing else
		return []bulkroute.Call{{Method: http.MethodDelete, Path: assetPath}}
	}
}

// reason is why a refused asset was skipped: ReasonHidden unless the caller
// can open the asset, the route's own refusal when they can.
func (a *API) reason(ctx context.Context, user *access.User, id, refusal string) string {
	if refusal == bulkroute.ReasonHidden || !a.canOpen(ctx, user, id) {
		return ReasonHidden
	}
	return refusal
}

// canOpen reports whether the caller can open a live asset: the rule every
// portal read applies.
func (a *API) canOpen(ctx context.Context, user *access.User, id string) bool {
	asset, err := a.cfg.Assets.Get(ctx, id)
	if err != nil || asset == nil || asset.DeletedAt != nil {
		return false
	}
	return a.access.CanManageAsset(asset, user) || a.access.CanViewAsset(ctx, id, asset, user)
}

// Retagged is current with tags added or removed. Tags compare without case:
// adding a tag the asset already carries in another case keeps the asset's
// spelling, and removing one removes every spelling of it.
func Retagged(current, tags []string, add bool) []string {
	out := make([]string, 0, len(current))
	has := func(list []string, t string) bool {
		return slices.ContainsFunc(list, func(c string) bool { return strings.EqualFold(c, t) })
	}
	for _, t := range current {
		if !add && has(tags, t) {
			continue
		}
		out = append(out, t)
	}
	if !add {
		return out
	}
	for _, t := range tags {
		t = strings.TrimSpace(t)
		if t != "" && !has(out, t) {
			out = append(out, t)
		}
	}
	return out
}
