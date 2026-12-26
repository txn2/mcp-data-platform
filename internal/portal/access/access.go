// Package access holds the portal's authorization core: one checker that
// answers every "may this user see or change this thing" question the portal
// asks, over assets, collections, prompts, knowledge pages and threads.
//
// Before this package the answers were methods scattered across the handler
// files, reachable only from *Handler. Splitting the handler layer into seams
// made that untenable: a seam would have had to receive each check as an
// injected func, which is not a seam but a second copy of the handler's
// dependency graph. The checks are also the portal's security boundary, so a
// single implementation both the parent and the seams call is what keeps a
// permission from quietly meaning two things in two places.
//
// Every method is pure with respect to HTTP: it answers the question and never
// writes a response. Callers that must deny with a specific status keep their
// own thin wrapper, so the status and message wording stay with the route.
package access

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/personaname"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
)

// Config carries the stores and identity settings the checks read. Every field
// is optional in the sense that a nil store disables the checks that need it
// (they deny rather than panic), which is what a portal deployed without
// collections or prompts requires.
type Config struct {
	Assets      portaldomain.AssetStore
	Collections portaldomain.CollectionStore
	Shares      portaldomain.ShareStore
	Prompts     prompt.Store
	// AdminRoles are the roles that grant admin access in the portal, read
	// only when AdminRule is nil.
	AdminRoles []string
	// AdminRule is the platform's one administrator rule (#2228): the
	// persona the roles resolve to is the admin persona. The platform wires
	// it; a nil rule falls back to holding one of AdminRoles.
	AdminRule func(roles []string) bool
	// PersonaTools resolves a user's roles to the tool names their persona
	// grants. nil means no persona resolution is wired, in which case only
	// the admin arm of the capability checks can grant.
	PersonaTools func(roles []string) []string
	// PortalPermissions resolves a user's roles to their persona's portal
	// permissions (#2225). nil resolves every area from PersonaTools as a
	// persona with no portal block does.
	PortalPermissions func(roles []string) persona.PortalAccess
}

// Checker answers the portal's authorization questions.
type Checker struct {
	cfg Config
}

// New returns a Checker over cfg.
func New(cfg Config) *Checker { return &Checker{cfg: cfg} }

// IsAdmin reports whether the user administers the platform: by the
// platform's admin rule when one is wired, otherwise by holding one of the
// portal's admin roles.
func (c *Checker) IsAdmin(user *User) bool {
	if user == nil {
		return false
	}
	if c.cfg.AdminRule != nil {
		return c.cfg.AdminRule(user.Roles)
	}
	return HasAnyRole(user.Roles, c.cfg.AdminRoles)
}

// CanManage reports whether the user holds owner authority over a thing owned
// by ownerID: the owner, or an admin.
//
// It is the single seam behind every "only the owner can ..." gate the portal
// applies to assets and collections, so admin reach is decided once instead of
// being re-derived at each route. Admin only ever widens here, and never grants
// more than the admin already has: an admin reads, edits and deletes any asset
// through the admin API, so refusing them the weaker rights to share it, list
// its shares, or revoke one was an artifact of the gate being written as a bare
// ID comparison rather than a decision (#1293).
//
// Assets use CanManageAsset instead: their ownership is recorded as an id and
// an address, and only the pair identifies the person a managed script's output
// was produced for (#1551).
func (c *Checker) CanManage(ownerID string, user *User) bool {
	if user == nil {
		return false
	}
	return ownerID == user.UserID || c.IsAdmin(user)
}

// CanManageEmail is CanManage for the entities whose ownership is recorded as
// an email address rather than a user ID (prompts). The address comparison is
// case-insensitive, matching OwnsPersonalPrompt and the share-recipient match,
// because addresses reach the platform from several identity providers.
func (c *Checker) CanManageEmail(ownerEmail string, user *User) bool {
	if user == nil {
		return false
	}
	if ownerEmail != "" && strings.EqualFold(ownerEmail, user.Email) {
		return true
	}
	return c.IsAdmin(user)
}

// AssetOwnerOf is the ownership identity a portal user is judged by: the id
// they authenticated with and their address.
//
// The address is a second key, not a fallback. A managed script's output is
// stamped with the script principal as its owner id and the script owner's
// address as owner_email, so a check on the id alone leaves the person the
// output was produced for unable to see it (#1551). It is a no-op on an asset a
// person saved themselves, whose two identifiers name the same person.
func AssetOwnerOf(user *User) portaldomain.AssetOwner {
	if user == nil {
		return portaldomain.AssetOwner{}
	}
	return portaldomain.NewAssetOwner(user.UserID, user.Email)
}

// OwnsAsset reports whether the asset belongs to the user, on either of the two
// identifiers it records. It is the one judgment of "this asset is this
// person's" the portal makes, so an owner-only affordance and an owner-scoped
// listing cannot come to different answers about the same row.
func OwnsAsset(asset *portaldomain.Asset, user *User) bool {
	if user == nil || asset == nil {
		return false
	}
	return AssetOwnerOf(user).OwnsAsset(asset)
}

// CanManageAsset reports whether the user holds owner authority over the asset:
// its owner, or an admin. It is CanManage for assets, which record ownership as
// an id and an address rather than as an id alone.
func (c *Checker) CanManageAsset(asset *portaldomain.Asset, user *User) bool {
	if user == nil {
		return false
	}
	return OwnsAsset(asset, user) || c.IsAdmin(user)
}

// HasTool reports whether the user's resolved persona grants the named tool,
// or the user is an admin. It is the shared capability check behind the
// apply_knowledge and catalog write authorizations; the admin arm only widens
// access.
func (c *Checker) HasTool(user *User, tool string) bool {
	if user == nil {
		return false
	}
	if c.cfg.PersonaTools != nil && slices.Contains(c.cfg.PersonaTools(user.Roles), tool) {
		return true
	}
	return c.IsAdmin(user)
}

// Portal is the user's portal permissions (#2225): every area at its highest
// level for an administrator, otherwise what their persona sets.
func (c *Checker) Portal(user *User) persona.PortalAccess {
	if user == nil {
		return persona.PortalAccess{}
	}
	if c.IsAdmin(user) {
		return persona.FullPortalAccess()
	}
	if c.cfg.PortalPermissions == nil {
		var tools []string
		if c.cfg.PersonaTools != nil {
			tools = c.cfg.PersonaTools(user.Roles)
		}
		var unset *persona.Persona
		return unset.PortalPermissions(tools)
	}
	return c.cfg.PortalPermissions(user.Roles)
}

// CanWriteKnowledge reports whether the user may create, edit and delete
// knowledge pages: their portal permissions give knowledge the write level.
// Before #2225 it was the apply_knowledge tool, which is still what a persona
// with no knowledge setting resolves its level from.
func (c *Checker) CanWriteKnowledge(user *User) bool {
	return c.Portal(user).Knowledge == persona.PortalWrite
}

// ApplyKnowledgeTool is the persona tool whose access gates insight review and
// canonical-knowledge writes. It is the single capability the REST path checks,
// matching the MCP path's persona tool-visibility gate so both agree on who may
// promote knowledge.
const ApplyKnowledgeTool = "apply_knowledge"

// HasApplyKnowledge reports whether the user holds the apply_knowledge
// capability. It grants when the user's resolved persona lists the tool (the
// same Tools the frontend reads from GET /me and the MCP path gates on, so a
// non-admin persona granted apply_knowledge can review and promote), OR when
// the user is an admin.
//
// Admins are always treated as holding the capability for two reasons: their
// persona normally grants every registered tool, and the tool may not be
// registered at all on a given deployment (apply_knowledge is absent when
// Knowledge.Apply.Enabled is false, its default), in which case the resolved
// Tools list can never contain it. Without the admin arm, enabling capability
// gating would lock admins out of knowledge writes wherever apply is disabled,
// a regression from the prior admin-role gate. The admin arm only widens access;
// the capability still grants non-admins, which is the behavior #661 requires.
func (c *Checker) HasApplyKnowledge(user *User) bool {
	return c.HasTool(user, ApplyKnowledgeTool)
}

// HasAnyRole returns true if any role in userRoles is also in targetRoles. It
// is exported for the few callers that hold a role list rather than a Checker
// (the prompt mutation gate takes its admin roles as an argument).
func HasAnyRole(userRoles, targetRoles []string) bool {
	for _, r := range userRoles {
		if slices.Contains(targetRoles, r) {
			return true
		}
	}
	return false
}

// IsShareActive returns true if the share is not revoked and not expired.
func IsShareActive(s portaldomain.Share) bool {
	if s.Revoked {
		return false
	}
	return s.ExpiresAt == nil || !s.ExpiresAt.Before(time.Now())
}

// GrantsEdit reports whether a resolved share permission carries edit rights.
// It is the one place the Editor level is compared, so a caller that already
// holds a resolved permission — getCollection reports one alongside the record
// it is answering with — applies the same rule CanEditCollection applies,
// without repeating the comparison or paying for a second lookup.
func GrantsEdit(perm portaldomain.SharePermission) bool {
	return perm == portaldomain.PermissionEditor
}

// permissionRank orders share permissions so the highest grant wins when a user
// holds access through more than one path (editor > viewer > none).
func permissionRank(p portaldomain.SharePermission) int {
	switch p {
	case portaldomain.PermissionEditor:
		return 2
	case portaldomain.PermissionViewer:
		return 1
	default:
		return 0
	}
}

// AssetSharePermission returns the highest permission level a user has for a
// shared asset. It returns the empty permission if the asset is not shared with
// this user.
func (c *Checker) AssetSharePermission(ctx context.Context, assetID string, user *User) (portaldomain.SharePermission, error) {
	perm, err := c.directSharePermission(ctx, assetID, user)
	return c.capExternal(perm, user), err
}

// capExternal holds a person of an external persona to viewer, whatever a
// share grants (#2092).
func (c *Checker) capExternal(perm portaldomain.SharePermission, user *User) portaldomain.SharePermission {
	if perm == portaldomain.PermissionEditor && c.Portal(user).External {
		return portaldomain.PermissionViewer
	}
	return perm
}

// shareAddresses reports whether the share is addressed to the user: by id,
// by email, or to the persona the caller resolved to (#2089).
func shareAddresses(ctx context.Context, s *portaldomain.Share, user *User) bool {
	return s.SharedWithUserID == user.UserID ||
		(user.Email != "" && strings.EqualFold(s.SharedWithEmail, user.Email)) ||
		personaname.Holds(portaldomain.CallerPersona(ctx), s.SharedWithPersona)
}

// directSharePermission is the highest permission a share addressed to the
// user grants on the asset itself, before the external cap.
func (c *Checker) directSharePermission(ctx context.Context, assetID string, user *User) (portaldomain.SharePermission, error) {
	shares, err := c.cfg.Shares.ListByAsset(ctx, assetID)
	if err != nil {
		return "", fmt.Errorf("checking share permission: %w", err)
	}
	var best portaldomain.SharePermission
	for _, s := range shares {
		if !IsShareActive(s) {
			continue
		}
		if !shareAddresses(ctx, &s, user) {
			continue
		}
		if s.Permission == portaldomain.PermissionEditor {
			return portaldomain.PermissionEditor, nil // highest possible, short-circuit
		}
		if best == "" {
			best = s.Permission
		}
	}
	return best, nil
}

// ResolveAssetPermission returns the highest permission a non-owner user holds
// for an asset, combining a direct share (AssetSharePermission) with a
// collection share (GetUserAssetPermissionViaCollection). A direct editor
// short-circuits the collection lookup because editor is the ceiling. The
// returned error is the direct-share store error (nil on success); a
// collection-lookup error is treated as no collection access, matching the
// best-effort cascade the view checks use. Owner access must be checked by the
// caller, which treats a non-nil error as 500.
//
// This is for callers that need the effective permission value (getAsset
// reports it as SharePermission; the edit check compares it to editor). The
// bool view checks (CanViewAsset) deliberately do not use it: they only need
// "any grant" and short-circuit on a direct share to avoid a collection query
// per asset.
func (c *Checker) ResolveAssetPermission(ctx context.Context, assetID string, user *User) (portaldomain.SharePermission, error) {
	direct, err := c.AssetSharePermission(ctx, assetID, user)
	if err == nil && direct == portaldomain.PermissionEditor {
		return direct, nil // editor is the ceiling; no need to consult the cascade
	}
	collPerm, _ := c.cfg.Shares.GetUserAssetPermissionViaCollection(ctx, assetID, user.UserID, user.Email)
	best := direct
	if permissionRank(collPerm) > permissionRank(best) {
		best = collPerm
	}
	return c.capExternal(best, user), err
}

// SeesAssetHistory reports whether the user may read an asset's earlier
// versions (#2226, #2290): its owner, an administrator, and an editor, by a
// direct share or a collection's, always; a viewer only when their persona's
// Earlier versions setting is on. A person of an external persona is held to
// viewer (capExternal), so the setting alone decides for them. Viewer access
// otherwise reads only the current version, so sharing an asset does not hand
// out every draft before the one the owner meant to share. A store error
// answers false: history is withheld rather than shown on an access check that
// did not complete.
func (c *Checker) SeesAssetHistory(ctx context.Context, asset *portaldomain.Asset, user *User) bool {
	if asset == nil || user == nil {
		return false
	}
	if c.CanManageAsset(asset, user) {
		return true
	}
	perm, err := c.ResolveAssetPermission(ctx, asset.ID, user)
	if err != nil || perm == "" {
		return false
	}
	return GrantsEdit(perm) || persona.On(c.Portal(user).History)
}

// EditsAsset reports a caller who works on the asset (#2510): its owner, an
// administrator, or an editor by a direct share or a collection's. Such a
// caller is served the newest version; everyone else is a reader, served the
// version the asset publishes. A store error answers false, so a check that
// did not complete serves the published version rather than the newest.
func (c *Checker) EditsAsset(ctx context.Context, asset *portaldomain.Asset, user *User) bool {
	if asset == nil || user == nil {
		return false
	}
	if c.CanManageAsset(asset, user) {
		return true
	}
	perm, err := c.ResolveAssetPermission(ctx, asset.ID, user)
	return err == nil && GrantsEdit(perm)
}

// VersionReach is what one caller may read of an asset's versions (#2226,
// #2510): the newest version they may read, and whether they may read and
// list the earlier ones. A caller who edits the asset reads every version. A
// reader whose persona's Earlier versions setting is on reads history, but
// never a version saved after the asset's published version: that is what
// publishing holds back from readers.
func (c *Checker) VersionReach(ctx context.Context, asset *portaldomain.Asset, user *User) (newest int, history bool) {
	if asset == nil || user == nil {
		return 0, false
	}
	if c.EditsAsset(ctx, asset, user) {
		return asset.CurrentVersion, true
	}
	newest = asset.CurrentVersion
	if asset.NewerThanPublished() {
		newest = asset.PublishedVersion
	}
	return newest, c.SeesAssetHistory(ctx, asset, user)
}

// MayReadVersion reports whether the caller may read one version of the
// asset by number. The version served to readers is readable by anyone who
// can open the asset. Any other version needs history, and a reader's history
// stops at the published version. A version past the newest that exists is
// left to the version store to answer as missing for a caller with history.
func (c *Checker) MayReadVersion(ctx context.Context, asset *portaldomain.Asset, user *User, version int) bool {
	if asset == nil || version <= 0 {
		return false
	}
	if version == asset.ServedVersion() {
		return true
	}
	newest, history := c.VersionReach(ctx, asset, user)
	return history && (version <= newest || newest == asset.CurrentVersion)
}

// CanViewAsset reports whether the user may view the asset: whoever manages it
// (its owner and an administrator, #3626), a direct share, or a collection
// share. A direct-share store error is tolerated: a collection grant still
// allows access. It short-circuits on a direct grant to avoid a collection
// query on the hot path, where callers resolve many assets in a loop.
func (c *Checker) CanViewAsset(ctx context.Context, assetID string, asset *portaldomain.Asset, user *User) bool {
	if c.CanManageAsset(asset, user) {
		return true
	}
	if direct, _ := c.DirectViewGrant(ctx, assetID, asset, user); direct {
		return true
	}
	return c.viewsThroughACollection(ctx, assetID, user)
}

func (c *Checker) viewsThroughACollection(ctx context.Context, assetID string, user *User) bool {
	perm, _ := c.cfg.Shares.GetUserAssetPermissionViaCollection(ctx, assetID, user.UserID, user.Email)
	return perm != ""
}

// DirectViewGrant reports whether the user may view the asset without a
// collection share: by owning it, or by a share of the asset itself. It is
// the half of AssetGiven that reads no collection, which the collection item
// sweep (#2752) judges an item by before it follows a collection share to the
// item that share holds. A non-nil error means the direct-share lookup failed.
func (c *Checker) DirectViewGrant(ctx context.Context, assetID string, asset *portaldomain.Asset, user *User) (bool, error) {
	if OwnsAsset(asset, user) {
		return true, nil
	}
	perm, err := c.AssetSharePermission(ctx, assetID, user)
	return err == nil && perm != "", err
}

// AssetGiven reports whether the asset is the user's own or shared with them,
// directly or through a collection. An administrator's rights are no part of
// it: it is what "shared with them" means where somebody else names a person,
// to share the asset with or to tell of it (#3100). A non-nil error means the
// direct-share lookup failed.
func (c *Checker) AssetGiven(ctx context.Context, assetID string, asset *portaldomain.Asset, user *User) (bool, error) {
	direct, err := c.DirectViewGrant(ctx, assetID, asset, user)
	if err != nil {
		return false, err
	}
	return direct || c.viewsThroughACollection(ctx, assetID, user), nil
}

// AssetViewGrant is CanViewAsset telling a denial from a failure to determine
// one. A non-nil error means the direct-share lookup failed, which callers
// surface as 500 rather than 403.
func (c *Checker) AssetViewGrant(ctx context.Context, assetID string, asset *portaldomain.Asset, user *User) (bool, error) {
	if c.CanManageAsset(asset, user) {
		return true, nil
	}
	return c.AssetGiven(ctx, assetID, asset, user)
}

// CanEditAssetSilent reports owner-or-admin-or-editor access to an asset. A
// missing or soft-deleted asset denies.
func (c *Checker) CanEditAssetSilent(ctx context.Context, assetID string, user *User) bool {
	asset, err := c.cfg.Assets.Get(ctx, assetID)
	if err != nil || asset.DeletedAt != nil {
		return false
	}
	if c.CanManageAsset(asset, user) {
		return true
	}
	perm, _ := c.AssetSharePermission(ctx, assetID, user)
	return GrantsEdit(perm)
}

// CollectionSharePermission returns the highest share permission for a user on
// a collection. A store error, or no share store at all, yields the empty
// permission: a deployment without shares grants none rather than panicking on
// the write gates that now consult it.
func (c *Checker) CollectionSharePermission(ctx context.Context, collectionID string, user *User) portaldomain.SharePermission {
	if c.cfg.Shares == nil || user == nil {
		return ""
	}
	perm, err := c.cfg.Shares.GetUserCollectionPermission(ctx, collectionID, user.UserID, user.Email)
	if err != nil {
		return ""
	}
	return c.capExternal(perm, user)
}

// CanViewCollection reports whether the user may view the collection (owner or
// any share).
func (c *Checker) CanViewCollection(ctx context.Context, coll *portaldomain.Collection, user *User) bool {
	if coll.OwnerID == user.UserID {
		return true
	}
	return c.CollectionSharePermission(ctx, coll.ID, user) != ""
}

// OpensCollection reports whether the user may read the collection's page and
// record: whoever may view it, and an administrator, who holds an owner's
// rights over every collection as over every asset (#3361). CanViewCollection
// says how a person got it shared, which an administrator's rights do not.
func (c *Checker) OpensCollection(ctx context.Context, coll *portaldomain.Collection, user *User) bool {
	return user != nil && (c.CanManage(coll.OwnerID, user) || c.CanViewCollection(ctx, coll, user))
}

// CanEditCollection reports whether the user may change the collection itself:
// its name, description, settings, sections and thumbnail. It grants to the
// owner, an admin, and the holder of an Editor share on the collection.
//
// The Editor arm is what makes an Editor share on a collection mean anything
// about the collection rather than only about the assets inside it (#1294): a
// person trusted to rewrite the contents of every asset in a collection is not
// a plausible person to refuse a fix to the collection's own title. Deleting a
// collection, sharing it, and reading its share list stay on CanManage —
// destruction and re-granting access are owner rights, not editing rights, so
// an Editor deliberately holds neither.
func (c *Checker) CanEditCollection(ctx context.Context, coll *portaldomain.Collection, user *User) bool {
	if user == nil {
		return false
	}
	if c.CanManage(coll.OwnerID, user) {
		return true
	}
	return GrantsEdit(c.CollectionSharePermission(ctx, coll.ID, user))
}

// CanEditCollectionSilent is CanEditCollection for callers that hold only an
// ID. A missing or soft-deleted collection denies.
func (c *Checker) CanEditCollectionSilent(ctx context.Context, collectionID string, user *User) bool {
	if c.cfg.Collections == nil {
		return false
	}
	coll, err := c.cfg.Collections.Get(ctx, collectionID)
	if err != nil || coll.DeletedAt != nil {
		return false
	}
	return c.CanEditCollection(ctx, coll, user)
}

// CanViewPrompt reports whether the user can see the prompt: global prompts
// are visible to all; personal prompts to their owner, admins, or share grantees.
func (c *Checker) CanViewPrompt(ctx context.Context, user *User, pr *prompt.Prompt) bool {
	if pr.Scope != prompt.ScopePersonal {
		return true
	}
	if c.IsAdmin(user) || pr.OwnedBy(user.Email) {
		return true
	}
	refs, err := c.cfg.Shares.ListSharedPromptsWithUser(ctx, user.UserID, user.Email)
	if err != nil {
		return false
	}
	for _, ref := range refs {
		if ref.PromptID == pr.ID {
			return true
		}
	}
	return false
}

// OwnsPersonalPrompt reports whether the user owns the given personal prompt.
func (c *Checker) OwnsPersonalPrompt(ctx context.Context, promptID string, user *User) bool {
	if c.cfg.Prompts == nil {
		return false
	}
	pr, err := c.cfg.Prompts.GetByID(ctx, promptID)
	return err == nil && pr != nil && pr.Scope == prompt.ScopePersonal &&
		pr.OwnedBy(user.Email)
}

// OwnedAssetIDs filters ids down to the live assets the user owns.
func (c *Checker) OwnedAssetIDs(ctx context.Context, ids []string, user *User) []string {
	if c.cfg.Assets == nil {
		return nil
	}
	assets, err := c.cfg.Assets.GetByIDs(ctx, ids)
	if err != nil {
		return nil
	}
	owner := AssetOwnerOf(user)
	owned := make([]string, 0, len(ids))
	for _, id := range ids {
		if a, ok := assets[id]; ok && a != nil && a.DeletedAt == nil && owner.OwnsAsset(a) {
			owned = append(owned, id)
		}
	}
	return owned
}

// OwnedCollectionIDs filters ids down to the live collections the user owns.
func (c *Checker) OwnedCollectionIDs(ctx context.Context, ids []string, user *User) []string {
	if c.cfg.Collections == nil {
		return nil
	}
	owned := make([]string, 0, len(ids))
	for _, id := range ids {
		coll, err := c.cfg.Collections.Get(ctx, id)
		if err == nil && coll.DeletedAt == nil && coll.OwnerID == user.UserID {
			owned = append(owned, id)
		}
	}
	return owned
}

// OwnedTargetIDs filters ids down to the targets of the given type the user
// owns. An unsupported target type owns nothing.
func (c *Checker) OwnedTargetIDs(ctx context.Context, targetType string, ids []string, user *User) []string {
	switch targetType {
	case portaldomain.TargetTypeAsset:
		return c.OwnedAssetIDs(ctx, ids, user)
	case portaldomain.TargetTypeCollection:
		return c.OwnedCollectionIDs(ctx, ids, user)
	default:
		return nil
	}
}

// CanModerateThread reports whether the user may change a thread's status or
// delete it: the thread author, an admin, or an owner/editor of the target.
// Standalone threads are moderated only by their author or an admin.
func (c *Checker) CanModerateThread(ctx context.Context, user *User, thread *threads.Thread) bool {
	if c.IsAdmin(user) || thread.AuthorID == user.UserID {
		return true
	}
	switch thread.TargetType {
	case portaldomain.TargetTypeAsset:
		return c.CanEditAssetSilent(ctx, thread.AssetID, user)
	case portaldomain.TargetTypeCollection:
		return c.CanEditCollectionSilent(ctx, thread.CollectionID, user)
	case portaldomain.TargetTypePrompt:
		return c.OwnsPersonalPrompt(ctx, thread.PromptID, user)
	case portaldomain.TargetTypeKnowledgePage:
		// The people who may write pages also moderate page feedback
		// (author/admin already handled above).
		return c.CanWriteKnowledge(user)
	default:
		return false // standalone: only author/admin (handled above)
	}
}

// ErrSharingNotAllowed is the refusal a caller whose persona withholds
// sharing gets from every share-creating route and tool action (#2241).
const ErrSharingNotAllowed = "sharing is not available to your persona"

// ErrHistoryNotShared is the refusal a viewer gets for an asset's earlier
// versions when their persona withholds them (#2226, #2290).
const ErrHistoryNotShared = "this asset is shared with you to view its current version; its earlier versions are its owner's and editors'"

// Told is the address of somebody who works here, as a person may read it. One
// of an external persona reads only an address they know from the item itself:
// known holds its owner, who shared it with them, and their own. What an answer
// adds to that, such as who changed or ended something, comes through here.
func Told(external bool, address string, known ...string) string {
	same := func(k string) bool { return strings.EqualFold(k, address) }
	if external && !slices.ContainsFunc(known, same) {
		return ""
	}
	return address
}
