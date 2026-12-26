// Package assetshare decides who may share an asset and what sharing it does:
// its owner, and, unless the owner turns it off, its editors, who add people
// and groups that can view it (#2940). A recipient holds one share, and taking
// one away says what still lets them in (#2947).
package assetshare //nolint:revive // max-public-structs: the exported types are one sharing service and its answers, not a heap of unrelated types.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// Role is what a caller may do about an asset's sharing.
type Role string

// The roles. An editor adds people and groups that can view the asset, and
// takes those away again.
const (
	RoleNone   Role = "none"
	RoleEditor Role = "editor"
	RoleOwner  Role = "owner"
)

// Settings holds whether an asset's editors may share it.
type Settings interface {
	EditorsShare(ctx context.Context, assetID string) (bool, error)
	SetEditorsShare(ctx context.Context, assetID string, on bool, by string) error
}

// Config is what the service reads.
type Config struct {
	Shares      portaldomain.ShareStore
	Assets      portaldomain.AssetStore
	Collections portaldomain.CollectionStore
	Access      *access.Checker
	// Settings is whether editors share an asset; nil leaves it to owners.
	Settings Settings
	// Person finds someone by id or address and the personas they hold; nil
	// knows nobody's.
	Person func(ctx context.Context, userID, email string) (*access.User, string)
}

// Service answers for an asset's sharing.
type Service struct{ cfg Config }

// New returns a Service over cfg.
func New(cfg Config) *Service { return &Service{cfg: cfg} }

// What a refusal says.
const (
	errAuth     = "authentication required"
	errNotFound = "asset not found"
	errStore    = "the asset's sharing could not be read or changed"
	// ErrNotSharer refuses a caller who may not share the asset.
	ErrNotSharer = "only the owner can share this asset, and the people they let edit it when they allow that"
)

// ErrEditorGrant refuses an editor anything but a person or group who can view.
var ErrEditorGrant = errors.New("an editor can add people and groups who can view this; the owner decides who can edit it and whether it has a link")

// Role is what user may do about the asset's sharing. What cannot be decided
// is none.
func (s *Service) Role(ctx context.Context, asset *portaldomain.Asset, user *access.User) Role {
	if asset == nil || user == nil || asset.DeletedAt != nil {
		return RoleNone
	}
	if s.cfg.Access.CanManageAsset(asset, user) {
		return RoleOwner
	}
	if !s.cfg.Access.EditsAsset(ctx, asset, user) || !s.editorsShare(ctx, asset.ID) {
		return RoleNone
	}
	return RoleEditor
}

func (s *Service) editorsShare(ctx context.Context, assetID string) bool {
	if s.cfg.Settings == nil {
		return false
	}
	on, err := s.cfg.Settings.EditorsShare(ctx, assetID)
	if err != nil {
		slog.WarnContext(ctx, "sharing: reading whether editors share failed", "error", logsan.SanitizeForLog(err.Error()))
		return false
	}
	return on
}

// Grant gives share as a caller of the role may (see the package's Grant).
func (s *Service) Grant(ctx context.Context, role Role, share *portaldomain.Share, stated bool) (Result, error) {
	switch role {
	case RoleOwner:
		return Grant(ctx, s.cfg.Shares, share, stated)
	case RoleEditor:
		if !named(*share) || share.Permission != portaldomain.PermissionViewer ||
			share.AccessMode != portaldomain.AccessModeRestricted || share.ExpiresAt != nil {
			return Result{}, ErrEditorGrant
		}
		share.Origin = portaldomain.OriginEditor
		return s.add(ctx, share)
	case RoleNone:
	}
	return Result{}, errors.New(ErrNotSharer)
}

// add gives an editor's share to a recipient who was given none. One who was
// keeps what they hold: nothing is written, and neither that share's token nor
// its id is given to the editor.
func (s *Service) add(ctx context.Context, share *portaldomain.Share) (Result, error) {
	if sameAddress(share.SharedWithEmail, share.CreatedBy) {
		return Result{}, ErrEditorGrant
	}
	all, err := heldBy(ctx, s.cfg.Shares, *share)
	if err != nil {
		return Result{}, err
	}
	held, _ := given(all)
	if len(held) == 0 {
		return Result{Outcome: Created}, insert(ctx, s.cfg.Shares, share)
	}
	was := highest(held)
	share.ID, share.Token, share.Permission = "", "", was
	return Result{Outcome: Unchanged, Was: was}, nil
}

// MayRevoke reports whether user may take an asset's share away: its owner any
// of them, an editor one they added that still only views.
func (s *Service) MayRevoke(ctx context.Context, asset *portaldomain.Asset, share portaldomain.Share, user *access.User) bool {
	switch s.Role(ctx, asset, user) {
	case RoleOwner:
		return true
	case RoleEditor:
		return added(share, user)
	case RoleNone:
	}
	return false
}

func added(share portaldomain.Share, user *access.User) bool {
	return named(share) && share.Origin == portaldomain.OriginEditor &&
		share.Permission == portaldomain.PermissionViewer && sameAddress(share.CreatedBy, user.Email)
}

// State is an asset's sharing as the caller may change it.
type State struct {
	// Role is owner, editor or none.
	Role Role `json:"role" example:"editor"`
	// EditorsShare is the owner's setting.
	EditorsShare bool `json:"editors_share" example:"true"`
	// OwnerEmail is who to ask when the role is none.
	OwnerEmail string `json:"owner_email,omitempty" example:"dana@example.com"`
}

// Change is the owner's setting as it is changed.
type Change struct {
	EditorsShare *bool `json:"editors_share" example:"false" validate:"required"`
}

// SharedWith is one share as the Share dialog lists it.
type SharedWith struct {
	portaldomain.Share
	// Mine says the caller may take it away.
	Mine bool `json:"mine" example:"true"`
}

// Register mounts the routes on mux.
func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/portal/assets/{id}/shares", s.list)
	mux.HandleFunc("GET /api/v1/portal/assets/{id}/sharing", s.state)
	mux.HandleFunc("PUT /api/v1/portal/assets/{id}/sharing", s.change)
}

// list handles GET /api/v1/portal/assets/{id}/shares.
//
// @Summary      List asset shares
// @Description  Returns the asset's shares. The owner or an administrator sees all of them, links included. An editor who may share it (#2940) sees the people and groups it is shared with, without any link, and which of them they added.
// @Tags         Shares
// @Produce      json
// @Param        id  path  string  true  "Asset ID"
// @Success      200  {array}   SharedWith
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/shares [get]
func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	asset, user, ok := s.asset(w, r)
	if !ok {
		return
	}
	role := s.Role(r.Context(), asset, user)
	if role == RoleNone {
		httpjson.WriteError(w, http.StatusForbidden, ErrNotSharer)
		return
	}
	all, err := s.cfg.Shares.ListByAsset(r.Context(), asset.ID)
	if err != nil {
		reqlog.Failed(r, "sharing: listing the shares failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, errStore)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, seenBy(role, all, user))
}

// seenBy is the shares a caller of the role is shown. A share's token opens
// the asset, so an editor, who may lose their access, is given none.
func seenBy(role Role, all []portaldomain.Share, user *access.User) []SharedWith {
	out := make([]SharedWith, 0, len(all))
	for _, sh := range all {
		if role == RoleOwner {
			out = append(out, SharedWith{Share: sh, Mine: true})
			continue
		}
		if !named(sh) || !access.IsShareActive(sh) || sh.AccessMode != portaldomain.AccessModeRestricted {
			continue
		}
		sh.Token = ""
		out = append(out, SharedWith{Share: sh, Mine: added(sh, user)})
	}
	return out
}

// state handles GET /api/v1/portal/assets/{id}/sharing.
//
// @Summary      Read who may share an asset
// @Description  Returns what the caller may do about the asset's sharing (#2940): owner, editor (adds people and groups who can view it) or none, and whether the owner lets editors share. The owner, an administrator or an editor.
// @Tags         Shares
// @Produce      json
// @Param        id  path  string  true  "Asset ID"
// @Success      200  {object}  State
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/sharing [get]
func (s *Service) state(w http.ResponseWriter, r *http.Request) {
	asset, user, ok := s.asset(w, r)
	if !ok {
		return
	}
	if !s.cfg.Access.EditsAsset(r.Context(), asset, user) {
		httpjson.WriteError(w, http.StatusNotFound, errNotFound)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, State{
		Role: s.Role(r.Context(), asset, user), EditorsShare: s.editorsShare(r.Context(), asset.ID), OwnerEmail: asset.OwnerEmail,
	})
}

// change handles PUT /api/v1/portal/assets/{id}/sharing.
//
// @Summary      Set whether an asset's editors may share it
// @Description  On, which it is until the owner turns it off, people who can edit the asset can add others, who can view it (#2940). The owner or an administrator.
// @Tags         Shares
// @Accept       json
// @Produce      json
// @Param        id    path  string  true  "Asset ID"
// @Param        body  body  Change  true  "The setting"
// @Success      200  {object}  State
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/sharing [put]
func (s *Service) change(w http.ResponseWriter, r *http.Request) {
	asset, user, ok := s.asset(w, r)
	if !ok {
		return
	}
	if s.cfg.Settings == nil || s.Role(r.Context(), asset, user) != RoleOwner {
		httpjson.WriteError(w, http.StatusForbidden, "only the owner can change who may share this asset")
		return
	}
	var in Change
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&in); err != nil || in.EditorsShare == nil {
		httpjson.WriteError(w, http.StatusBadRequest, "send editors_share, true or false")
		return
	}
	if err := s.cfg.Settings.SetEditorsShare(r.Context(), asset.ID, *in.EditorsShare, user.Email); err != nil {
		reqlog.Failed(r, "sharing: changing whether editors share failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, errStore)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, State{Role: RoleOwner, EditorsShare: *in.EditorsShare, OwnerEmail: asset.OwnerEmail})
}

func (s *Service) asset(w http.ResponseWriter, r *http.Request) (*portaldomain.Asset, *access.User, bool) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuth)
		return nil, nil, false
	}
	asset, err := s.cfg.Assets.Get(r.Context(), r.PathValue("id"))
	if err != nil || asset == nil || asset.DeletedAt != nil {
		httpjson.WriteError(w, http.StatusNotFound, errNotFound)
		return nil, nil, false
	}
	return asset, user, true
}

// PostgresSettings keeps the setting in portal_asset_sharing.
type PostgresSettings struct{ DB *sql.DB }

// EditorsShare reports the setting, on for an asset that has none.
func (p PostgresSettings) EditorsShare(ctx context.Context, assetID string) (bool, error) {
	var on bool
	err := p.DB.QueryRowContext(ctx, `SELECT editors_share FROM portal_asset_sharing WHERE asset_id = $1`, assetID).Scan(&on)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading whether editors share: %w", err)
	}
	return on, nil
}

// SetEditorsShare stores the setting.
func (p PostgresSettings) SetEditorsShare(ctx context.Context, assetID string, on bool, by string) error {
	if _, err := p.DB.ExecContext(ctx, `INSERT INTO portal_asset_sharing (asset_id, editors_share, set_by) VALUES ($1, $2, $3)
		ON CONFLICT (asset_id) DO UPDATE SET editors_share = EXCLUDED.editors_share, set_by = EXCLUDED.set_by, set_at = NOW()`,
		assetID, on, by); err != nil {
		return fmt.Errorf("storing whether editors share: %w", err)
	}
	return nil
}
