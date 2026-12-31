// Package accessreqwire assembles requests for access (#2090) from the
// platform: the item lookups, the share an approval creates, the emails and
// the settings section.
package accessreqwire

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpserver/formpublishwire"
	"github.com/txn2/mcp-data-platform/internal/platform/iam"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/platform/reviewalert"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/portal/holder"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/resourceshare"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/prompt"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Deps is what the routes are mounted with: the portal's authentication
// (Wrap) and administrator rule, the notification handle the emails go
// through, and the admin API's authentication (AdminWrap, nil mounts no
// settings routes) with the author a settings write is recorded under.
type Deps struct {
	Wrap func(http.Handler) http.Handler
	// SignedIn is Wrap without the persona gate: a new account asks for
	// access before anybody gave it any (#3434).
	SignedIn  func(http.Handler) http.Handler
	IsAdmin   func([]string) bool
	Notify    *notifydelivery.Handle
	AdminWrap func(http.Handler) http.Handler
	Author    func(*http.Request) string
	// Waiting is the Inbox's Waiting on you (#2907); the requests waiting
	// on a person are added to it. nil adds nothing.
	Waiting *waiting.Service
	// Holder is where a request is taken, handed over and reminded of (#3710).
	// nil adds nothing.
	Holder *holder.Service
	// Portal is a person's portal access, has false for an account without a
	// persona.
	Portal func(*access.User) (a persona.PortalAccess, has bool)
	// Steps keeps how an answer is taken back (#3306).
	Steps *undo.Steps
}

// Mount registers requests for access: the page and the request a person who
// cannot open an item makes, the owner's answers, and the admin settings. A
// deployment without a database or a share store has none.
func Mount(mux *http.ServeMux, p *platform.Platform, d Deps) {
	if p.DB() == nil || p.PortalShareStore() == nil {
		return
	}
	register(mux, sourceOf(p, d.IsAdmin), d)
}

// Asking is what a page outside the portal asks for access through (#3531):
// the same store, limits and notices as the portal's own routes. ok is false
// on a deployment that has none.
func Asking(p *platform.Platform, notify *notifydelivery.Handle) (deps accessreq.Deps, ok bool) {
	if p == nil || p.DB() == nil || p.PortalShareStore() == nil {
		return accessreq.Deps{}, false
	}
	isAdmin := p.PersonaRegistry().AdminRule(p.Config().Admin.Persona)
	deps, _ = assemble(sourceOf(p, isAdmin), Deps{Notify: notify, IsAdmin: isAdmin})
	return deps, true
}

// source is what the requests are built over.
type source struct {
	db *sql.DB
	stores
	base string
	// left reports a person who no longer signs in, and admins who answers
	// when nobody else does.
	left   func(email string) bool
	admins func(ctx context.Context) []string
	// sites is nil on a deployment without them.
	sites *siteAccess
}

func sourceOf(p *platform.Platform, isAdmin func([]string) bool) source {
	return source{
		db: p.DB(), stores: storesOf(p), base: p.Config().Portal.PublicBaseURL,
		left: people.Left(p.BoundPrincipals()), admins: formpublishwire.Administrators(p, isAdmin), sites: sitesOf(p, isAdmin),
	}
}

func storesOf(p *platform.Platform) stores {
	return stores{
		roles:  rolesNow(people.Directory(user.NewPostgresStore(p.DB()), p.BoundPrincipals())),
		assets: p.PortalAssetStore(), collections: p.PortalCollectionStore(),
		prompts: p.PromptStore(), shares: p.PortalShareStore(), personas: p.PersonaRegistry(),
		resources: resourcesOf(p), resourceShares: resourceshare.NewStore(p.DB()),
	}
}

// resourcesOf is the platform's resource store, nil without one.
func resourcesOf(p *platform.Platform) resourceReader {
	return p.ResourceStore()
}

// assemble builds the requests over the database and the stores, with the
// emails linking to the portal's address.
func assemble(src source, d Deps) (accessreq.Deps, sectionSettings) {
	st := new(stores)
	*st = src.stores
	st.isAdmin, st.sites, st.files = d.IsAdmin, src.sites, filesOf(src.db, st.personas, d.IsAdmin)
	st.checker = access.New(access.Config{
		Assets: st.assets, Collections: st.collections, Shares: st.shares, Prompts: st.prompts, AdminRule: d.IsAdmin,
	})
	settings := sectionSettings{section: settingsjson.New[accessreq.Settings](src.db, accessreq.SettingsSection)}
	deps := accessreq.Deps{
		Store:    accessreq.NewStore(src.db),
		Resolve:  st.resolve,
		CanOpen:  st.canOpen,
		CanEdit:  st.canEdit,
		Portal:   d.Portal,
		Left:     src.left,
		IsAdmin:  func(u *access.User) bool { return u != nil && d.IsAdmin(u.Roles) },
		CanShare: canShare(st.personas),
		Settings: settings.Read,
		MayGive:  st.mayGive,
		Files:    st.files.waiting,
		Others:   st.others(src.admins),
		Holdings: holding.NewStore(src.db),
		Days:     reviewalert.PersonDays(src.db),
		Share:    share,
		Unshare:  unshare,
		Steps:    d.Steps,
	}
	if src.sites != nil {
		deps.ShareSite = src.sites.share
	}
	if bridge := d.Notify.PortalNotifier(notifydelivery.PortalStores{}, src.base); bridge != nil {
		deps.NotifyOwner, deps.NotifyRequester = notices(bridge, src)
		deps.Ended = bridge.WithdrawApprovalRequest
	}
	return deps, settings
}

// unshare ends the share an approval made, unless it was changed or ended
// since.
func unshare(ctx context.Context, on undo.Execer, id, permission, by string) (bool, error) {
	if strings.HasPrefix(id, siteGrantPrefix) {
		return unshareSite(ctx, on, id)
	}
	return changedOne(on.ExecContext(ctx,
		`UPDATE portal_shares SET revoked = TRUE, revoked_at = NOW(), revoked_by = $3 WHERE id = $1 AND permission = $2 AND NOT revoked`, id, permission, by))
}

// changedOne reports whether a statement changed anything.
func changedOne(res sql.Result, err error) (bool, error) {
	if err != nil {
		return false, fmt.Errorf("ending the share: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("ending the share: %w", err)
	}
	return n > 0, nil
}

// register mounts the routes.
func register(mux *http.ServeMux, src source, d Deps) {
	deps, settings := assemble(src, d)
	accessreq.Register(mux, d.Wrap, d.SignedIn, deps)
	d.Waiting.Add(accessreq.WaitingSource(deps))
	d.Holder.Add(waiting.KindAccessRequest, accessreq.Holding(deps))
	if d.AdminWrap != nil {
		accessreq.RegisterSettings(mux, d.AdminWrap, settings, d.Author)
	}
}

// canShare is Deps.CanShare over the persona registry: the persona the
// user's roles resolve to lets its people share.
func canShare(reg *persona.Registry) func(u *access.User) bool {
	return func(u *access.User) bool {
		per, ok := reg.GetForRoles(u.Roles)
		return ok && per.SharingAllowed()
	}
}

// stores are the item stores a request reads and the share store an
// approval writes, with the checker that says whether a person opens an item.
type stores struct {
	assets      portaldomain.AssetStore
	collections portaldomain.CollectionStore
	prompts     prompt.Store
	shares      portaldomain.ShareStore
	checker     *access.Checker
	// personas resolves the persona whose sharing an approval is held to.
	personas *persona.Registry
	// resources and resourceShares are the files a request can name and the
	// shares an approval of one writes (#2258); nil resources names none.
	resources      resourceReader
	resourceShares resourceShares
	// isAdmin is the administrator rule, for whether a person opens a file.
	isAdmin func([]string) bool
	// sites names a site that is asked for (#3535).
	sites *siteAccess
	// files says who gives access to a file.
	files *files
	// roles is the roles everybody has now, by address in lower case.
	roles func(ctx context.Context) (map[string][]string, error)
}

// resourceReader reads a file.
type resourceReader interface {
	Get(ctx context.Context, id string) (*resource.Resource, error)
}

// resourceShares is what a request for a file reads.
type resourceShares interface {
	Permission(ctx context.Context, resourceID string, rcpt resourceshare.Recipient) (string, error)
}

var errNoItem = errors.New("no such item")

// resolve reads the item a request names: a live asset or collection, or a
// prompt by its display name when it has one.
func (s stores) resolve(ctx context.Context, targetType, id string) (accessreq.Target, error) {
	var t *accessreq.Target
	switch targetType {
	case accessreq.TargetAsset:
		t = s.asset(ctx, id)
	case accessreq.TargetCollection:
		t = s.collection(ctx, id)
	case accessreq.TargetPrompt:
		t = s.prompt(ctx, id)
	case accessreq.TargetResource:
		t = s.resource(ctx, id)
	case accessreq.TargetSite:
		t = s.sites.target(ctx, id)
	}
	if t == nil {
		return accessreq.Target{}, errNoItem
	}
	return *t, nil
}

func (s stores) asset(ctx context.Context, id string) *accessreq.Target {
	a, err := s.assets.Get(ctx, id)
	if err != nil || a == nil || a.DeletedAt != nil {
		return nil
	}
	return &accessreq.Target{Name: a.Name, OwnerEmail: a.OwnerEmail}
}

func (s stores) collection(ctx context.Context, id string) *accessreq.Target {
	c, err := s.collections.Get(ctx, id)
	if err != nil || c == nil || c.DeletedAt != nil {
		return nil
	}
	return &accessreq.Target{Name: c.Name, OwnerEmail: c.OwnerEmail}
}

func (s stores) resource(ctx context.Context, id string) *accessreq.Target {
	r := s.file(ctx, id)
	if r == nil {
		return nil
	}
	return s.files.target(ctx, r)
}

// file reads a live file, nil for none.
func (s stores) file(ctx context.Context, id string) *resource.Resource {
	if s.resources == nil {
		return nil
	}
	r, err := s.resources.Get(ctx, id)
	if err != nil {
		return nil
	}
	return r
}

// mayGive reports whether a person may give access to an item now: its owner's
// authority over an asset, a collection or a prompt, managing a site, and
// files.judge for a file. An administrator has all of it.
func (s stores) mayGive(ctx context.Context, u *access.User, targetType, id string) bool {
	return s.giving(ctx, targetType, id)(u)
}

func nobody(*access.User) bool { return false }

// giving is mayGive for one item, which is read once for any number of people.
func (s stores) giving(ctx context.Context, targetType, id string) func(u *access.User) bool {
	switch targetType {
	case accessreq.TargetAsset:
		return s.givingAsset(ctx, id)
	case accessreq.TargetCollection:
		return s.givingCollection(ctx, id)
	case accessreq.TargetPrompt:
		if pr, err := s.prompts.GetByID(ctx, id); err == nil && pr != nil {
			return func(u *access.User) bool { return s.checker.CanManageEmail(pr.OwnerEmail, u) }
		}
	case accessreq.TargetResource:
		if r := s.file(ctx, id); r != nil {
			return func(u *access.User) bool { return s.files.judge(ctx, u)(r) }
		}
	case accessreq.TargetSite:
		return s.sites.managedBy(ctx, id)
	}
	return nobody
}

func (s stores) givingAsset(ctx context.Context, id string) func(u *access.User) bool {
	a, err := s.assets.Get(ctx, id)
	if err != nil || a == nil || a.DeletedAt != nil {
		return nobody
	}
	return func(u *access.User) bool { return s.checker.CanManageAsset(a, u) }
}

// givingCollection is giving for a collection, whose owner is an id and an
// address, as an asset's is recorded.
func (s stores) givingCollection(ctx context.Context, id string) func(u *access.User) bool {
	c, err := s.collections.Get(ctx, id)
	if err != nil || c == nil || c.DeletedAt != nil {
		return nobody
	}
	return func(u *access.User) bool {
		return s.checker.CanManage(c.OwnerID, u) || s.checker.CanManageEmail(c.OwnerEmail, u)
	}
}

// resourceReach reports whether the person already opens the file, through a
// folder they see, authority over its folder, or a share, and whether they
// change it.
func (s stores) resourceReach(ctx context.Context, u *access.User, id string) (opens, edits bool) {
	r := s.file(ctx, id)
	if r == nil {
		return false, false
	}
	name := ""
	if per, ok := s.personas.GetForRoles(u.Roles); ok {
		name = per.Name
	}
	perm, err := s.resourceShares.Permission(ctx, id, resourceshare.Recipient{UserID: u.UserID, Email: u.Email, Persona: name})
	if err != nil {
		perm = ""
	}
	claims := resource.BuildClaims(u.UserID, u.Email, name, u.Roles, s.isAdmin != nil && s.isAdmin(u.Roles))
	claims.Personas = iam.PersonasForRoles(s.personas)(u.Roles)
	return perm != "" || resource.CanAccessResource(claims, r),
		perm == string(portaldomain.PermissionEditor) || resource.CanEditResource(claims, r)
}

func (s stores) prompt(ctx context.Context, id string) *accessreq.Target {
	pr, err := s.prompts.GetByID(ctx, id)
	if err != nil || pr == nil {
		return nil
	}
	return &accessreq.Target{Name: promptName(pr), OwnerEmail: pr.OwnerEmail, Public: pr.Scope != prompt.ScopePersonal}
}

func promptName(pr *prompt.Prompt) string {
	if pr.DisplayName != "" {
		return pr.DisplayName
	}
	return pr.Name
}

// canOpen reports whether the user already opens the item.
func (s stores) canOpen(ctx context.Context, u *access.User, targetType, id string) bool {
	switch targetType {
	case accessreq.TargetAsset:
		a, err := s.assets.Get(ctx, id)
		return err == nil && a != nil && s.checker.CanViewAsset(ctx, id, a, u)
	case accessreq.TargetCollection:
		c, err := s.collections.Get(ctx, id)
		return err == nil && c != nil && s.checker.CanViewCollection(ctx, c, u)
	case accessreq.TargetPrompt:
		pr, err := s.prompts.GetByID(ctx, id)
		return err == nil && pr != nil && s.checker.CanViewPrompt(ctx, u, pr)
	case accessreq.TargetResource:
		opens, _ := s.resourceReach(ctx, u, id)
		return opens
	}
	return false
}

// canEdit reports whether the user already changes the item. A prompt that is
// not personal is nobody's to share, so there is nothing to ask for.
func (s stores) canEdit(ctx context.Context, u *access.User, targetType, id string) bool {
	switch targetType {
	case accessreq.TargetAsset:
		return s.checker.CanEditAssetSilent(ctx, id, u)
	case accessreq.TargetCollection:
		return s.checker.CanEditCollectionSilent(ctx, id, u)
	case accessreq.TargetPrompt:
		return s.editsPrompt(ctx, u, id)
	case accessreq.TargetResource:
		_, edits := s.resourceReach(ctx, u, id)
		return edits
	}
	return false
}

func (s stores) editsPrompt(ctx context.Context, u *access.User, id string) bool {
	pr, err := s.prompts.GetByID(ctx, id)
	if err != nil || pr == nil {
		return false
	}
	if pr.Scope != prompt.ScopePersonal || s.checker.IsAdmin(u) || pr.OwnedBy(u.Email) {
		return true
	}
	refs, err := s.shares.ListSharedPromptsWithUser(ctx, u.UserID, u.Email)
	return err == nil && slices.ContainsFunc(refs, func(ref portaldomain.SharedPromptRef) bool {
		return ref.PromptID == id && ref.Permission == portaldomain.PermissionEditor
	})
}

// share creates the person share an approval grants, recorded with origin
// access_request, on the transaction of the answer, and returns its id.
func share(ctx context.Context, on undo.Execer, by *access.User, req *accessreq.Request) (string, error) {
	s, err := portaldomain.BuildShare(shareTarget(req.TargetType, req.TargetID), by.Email, portaldomain.ShareSpec{
		RecipientEmail: req.RequesterEmail, Permission: req.Permission,
	})
	if err != nil {
		return "", fmt.Errorf("a share for a request: %w", err)
	}
	if _, err := on.ExecContext(ctx,
		`INSERT INTO portal_shares (id, asset_id, collection_id, prompt_id, resource_id, token, created_by, shared_with_email, permission, origin, access_mode)
		 VALUES ($1, NULLIF($2, ''), NULLIF($3, ''), NULLIF($4, '')::uuid, NULLIF($5, ''), $6, $7, $8, $9, $10, $11)`,
		s.ID, s.AssetID, s.CollectionID, s.PromptID, s.ResourceID, s.Token, s.CreatedBy, s.SharedWithEmail,
		string(s.Permission), string(portaldomain.OriginAccessRequest), string(s.AccessMode)); err != nil {
		return "", fmt.Errorf("saving a share for a request: %w", err)
	}
	return s.ID, nil
}

func shareTarget(targetType, id string) portaldomain.ShareTarget {
	switch targetType {
	case accessreq.TargetCollection:
		return portaldomain.ShareTarget{CollectionID: id}
	case accessreq.TargetPrompt:
		return portaldomain.ShareTarget{PromptID: id}
	case accessreq.TargetResource:
		return portaldomain.ShareTarget{ResourceID: id}
	default:
		return portaldomain.ShareTarget{AssetID: id}
	}
}

// notifier is the email side of a request: the owner told a request waits,
// the requester told how it was answered.
type notifier interface {
	NotifyAccessRequest(ctx context.Context, a notifydelivery.AccessNotice)
	NotifyAccessDecision(ctx context.Context, a notifydelivery.AccessNotice)
}

// notices are the emails to who is asked and to the requester. Administrators
// are told when nobody else is; an approval links the requester to what they
// asked for.
func notices(n notifier, src source) (owner func(context.Context, *accessreq.Request, string, []string), requester func(context.Context, *accessreq.Request, string)) {
	owner = func(ctx context.Context, req *accessreq.Request, name string, to []string) {
		if len(to) == 0 {
			to = src.admins(ctx)
		}
		for _, address := range to {
			n.NotifyAccessRequest(ctx, notifydelivery.AccessNotice{
				To: address, Actor: req.RequesterEmail, ItemTitle: name, ItemID: req.TargetID, Message: req.Message,
				Kind: itemKind(req.TargetType), Owner: req.OwnerEmail, Access: req.Wanted,
			})
		}
	}
	requester = func(ctx context.Context, req *accessreq.Request, name string) {
		link := opens(req, src.base)
		if req.TargetType == accessreq.TargetSite && link != "" {
			link = src.sites.link(ctx, req.TargetID, req.Environment)
		}
		n.NotifyAccessDecision(ctx, notifydelivery.AccessNotice{
			To: req.RequesterEmail, Actor: req.DecidedBy, ItemTitle: name, ItemID: req.TargetID, Message: reason(req), Link: link,
			Kind: itemKind(req.TargetType), Owner: req.OwnerEmail, Access: req.Permission, Status: req.Status,
		})
	}
	return owner, requester
}

// itemKind is the kind of item a request is for, empty for the portal and its
// sections, which are none.
func itemKind(targetType string) string {
	if targetType == accessreq.TargetPortal || targetType == accessreq.TargetSection {
		return ""
	}
	return targetType
}

// reason is what the person who said no wrote, and nothing for another answer.
func reason(req *accessreq.Request) string {
	if req.Status != accessreq.StatusDeclined {
		return ""
	}
	return req.Reason
}

// opens is what an approval opens for the requester, empty for another answer.
func opens(req *accessreq.Request, base string) string {
	switch {
	case req.Status != accessreq.StatusApproved:
		return ""
	case itemKind(req.TargetType) == "":
		return notification.PortalLink(base, "/")
	case req.TargetType == accessreq.TargetSite:
		return notification.PortalLink(base, "/sites")
	}
	return notification.PortalLink(base, "/"+req.TargetType+"s/"+req.TargetID)
}

// sectionSettings reads the section, falling back to the defaults.
type sectionSettings struct {
	section *settingsjson.Section[accessreq.Settings]
}

func (s sectionSettings) Read(ctx context.Context) accessreq.Settings {
	stored, err := s.section.Get(ctx)
	if err != nil || stored.Value.Validate() != nil {
		return accessreq.Defaults()
	}
	return stored.Value
}

func (s sectionSettings) Write(ctx context.Context, v accessreq.Settings, author string) error {
	return s.section.Set(ctx, v, author)
}
