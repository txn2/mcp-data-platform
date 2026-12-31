// Package formpublishwire mounts what a form's owner publishes it with
// (#2494): the preview the script page opens, and the Approvals queue
// (#2437) a public form's version is approved through, with the emails each
// request and decision sends.
package formpublishwire

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprhttp"
	"github.com/txn2/mcp-data-platform/internal/approval/apprlist"
	"github.com/txn2/mcp-data-platform/internal/approval/apprwaits"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eppreview"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/platform/reviewalert"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/holder"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Deps is what the routes are mounted with.
type Deps struct {
	Wrap    func(http.Handler) http.Handler
	IsAdmin func([]string) bool
	Notify  *notifydelivery.Handle
	// Waiting is the Inbox's Waiting on you (#2907); the requests a person
	// can decide are added to it. nil adds nothing.
	Waiting *waiting.Service
	// Holder is where a request is taken, handed over and reminded of (#3710).
	// nil adds nothing.
	Holder *holder.Service
}

// Mount registers the preview route and the Approvals routes, and points the
// queue's emails at the notification handle. Nothing without endpoints.
func Mount(mux *http.ServeMux, p *platform.Platform, d Deps) {
	e := p.Endpoints()
	if e == nil || p.DB() == nil {
		return
	}
	// Who a request waits on is worked out whether or not anybody is told.
	users := user.NewPostgresStore(p.DB())
	asked := apprwaits.People{
		Approvers: Administrators(p, d.IsAdmin), Left: people.Left(p.BoundPrincipals()),
		Members: func(ctx context.Context, name string) []string {
			return p.PersonaRegistry().Members(ctx, people.Directory(users, p.BoundPrincipals()), name)
		},
		Holdings: holding.NewStore(p.DB()), Days: reviewalert.PersonDays(p.DB()),
	}
	e.Approvals.Asked = asked.Asked
	outside := external(p.PersonaRegistry())
	e.Approvals.Tell = asked.Teller(p.Config().Portal.PublicBaseURL, outside)
	e.Approvals.Changes = changes(outside, holding.NewStore(p.DB()))
	if bridge := d.Notify.PortalNotifier(notifydelivery.PortalStores{}, p.Config().Portal.PublicBaseURL); bridge != nil {
		e.Approvals.Notifier = Notifier{Bridge: bridge}
	}
	e.Approvals.Connections = connections(p.ToolkitRegistry().All, platform.StoredConnections(p))
	register(mux, d, routes{
		approvals: e.Approvals, previews: e.Previews, db: p.DB(), personaOf: personaName(p.PersonaRegistry()), asked: asked,
		audit: p.Audit().Logger(), recent: recentCalls(e.CallHandlers, p.DB()),
	})
}

// Administrators lists whom a request that administrators answer is told to.
func Administrators(p *platform.Platform, isAdmin func([]string) bool) func(ctx context.Context) []string {
	return Approvers(people.Directory(user.NewPostgresStore(p.DB()), p.BoundPrincipals()), isAdmin, keyAdmins(p.Config().Auth.APIKeys.Keys, isAdmin)...)
}

// keyAdmins are the addresses of the configured API keys whose roles make
// them administrators: a deployment administered by keys, whose people never
// sign in through the identity provider, still has someone to tell.
func keyAdmins(keys []platform.APIKeyDef, isAdmin func([]string) bool) []string {
	var out []string
	for _, k := range keys {
		if k.Email != "" && isAdmin(k.Roles) {
			out = append(out, k.Email)
		}
	}
	return out
}

// personaName is the persona a caller's roles resolve to, "" for none.
func personaName(reg *persona.Registry) func(roles []string) string {
	return func(roles []string) string {
		if reg == nil {
			return ""
		}
		if found, ok := reg.GetForRoles(roles); ok && found != nil {
			return found.Name
		}
		return ""
	}
}

// external reports whether whoever a tool call is made for is a person of an
// external persona. A caller nobody knows counts as one.
func external(reg *persona.Registry) func(ctx context.Context) bool {
	return func(ctx context.Context) bool {
		pc := middleware.GetPlatformContext(ctx)
		return pc == nil || reg.IsExternalRoles(pc.Roles)
	}
}

// changes is who took and handed over a request, for a tool's answer to
// somebody who works here.
func changes(outside func(context.Context) bool, store *holding.Store) func(ctx context.Context, id string) ([]holding.Change, error) {
	return func(ctx context.Context, id string) ([]holding.Change, error) {
		if outside(ctx) {
			return nil, nil
		}
		return store.History(ctx, holding.KindApproval, id)
	}
}

// routes is what the routes are served from.
type routes struct {
	approvals *approval.Service
	previews  *eppreview.Previews
	db        *sql.DB
	personaOf func([]string) string
	asked     apprwaits.People
	audit     middleware.AuditLogger
	recent    func(ctx context.Context, r *approval.Request) ([]apprhttp.RecentCall, error)
}

// recentCalls reads a call request's requester's recent calls through the
// tool-call handlers' evaluator, nil with none.
func recentCalls(rt *callrun.Runtime, db *sql.DB) func(ctx context.Context, r *approval.Request) ([]apprhttp.RecentCall, error) {
	if rt == nil || rt.Evaluator == nil {
		return nil
	}
	return func(ctx context.Context, r *approval.Request) ([]apprhttp.RecentCall, error) {
		got, err := rt.Evaluator.RecentCalls(ctx, db, r)
		if err != nil {
			return nil, err
		}
		out := make([]apprhttp.RecentCall, 0, len(got))
		for _, c := range got {
			out = append(out, apprhttp.RecentCall{At: c.At, Items: c.Items, Outcome: c.Outcome})
		}
		return out, nil
	}
}

// register mounts the preview route and the Approvals routes behind d.Wrap.
func register(mux *http.ServeMux, d Deps, r routes) {
	(&eppreview.Portal{Previews: r.previews, Scripts: scriptstore.New(r.db), Opener: Opener(d.IsAdmin)}).Register(mux, d.Wrap)
	cfg := apprhttp.Config{Service: r.approvals, Actor: Actor(d.IsAdmin, r.personaOf), Audit: r.audit, Recent: r.recent, As: as(d.IsAdmin, r.personaOf), Lists: &apprlist.Lists{DB: r.db, Disconnected: r.approvals.Disconnected, WaitsOn: r.asked.WaitsOn}}
	apprhttp.Register(mux, d.Wrap, cfg)
	d.Waiting.Add(apprhttp.WaitingSource(cfg))
	d.Holder.Add(waiting.KindApproval, apprhttp.Holding(cfg, r.asked))
}

// Opener is the portal caller as the opener of a preview, nil when signed out.
func Opener(isAdmin func([]string) bool) func(r *http.Request) *eppreview.Opener {
	return func(r *http.Request) *eppreview.Opener {
		u := portal.GetUser(r.Context())
		if u == nil {
			return nil
		}
		return &eppreview.Opener{UserID: u.UserID, Email: u.Email, Roles: u.Roles, AuthType: u.AuthType, Admin: isAdmin(u.Roles)}
	}
}

// Actor is the portal caller as an approval actor, nil when signed out.
func Actor(isAdmin func([]string) bool, personaOf func([]string) string) func(r *http.Request) *approval.Actor {
	return func(r *http.Request) *approval.Actor {
		u := portal.GetUser(r.Context())
		if u == nil {
			return nil
		}
		return &approval.Actor{Email: u.Email, Admin: isAdmin(u.Roles), Persona: personaOf(u.Roles), Roles: u.Roles}
	}
}

// as is a portal request's context carrying its caller as the platform knows
// one, which the reader of stored files judges.
func as(isAdmin func([]string) bool, personaOf func([]string) string) func(r *http.Request) context.Context {
	return func(r *http.Request) context.Context {
		u := portal.GetUser(r.Context())
		if u == nil {
			return r.Context()
		}
		pc := middleware.NewPlatformContext("")
		pc.UserID, pc.UserEmail, pc.PersonaName, pc.Roles, pc.IsAdmin = u.UserID, u.Email, personaOf(u.Roles), u.Roles, isAdmin(u.Roles)
		return middleware.WithPlatformContext(r.Context(), pc)
	}
}

// Approvers lists the administrators to notify, each once: the people whose
// roles make them administrators, and the configured addresses. users is
// people.Directory, so that a role or a persona given in the platform counts,
// and somebody set to No access does not.
func Approvers(users people.Lister, isAdmin func([]string) bool, configured ...string) func(ctx context.Context) []string {
	return func(ctx context.Context) []string {
		seen := map[string]bool{}
		out := []string{}
		add := func(email string) {
			key := strings.ToLower(email)
			if email != "" && !seen[key] {
				seen[key] = true
				out = append(out, email)
			}
		}
		for _, email := range configured {
			add(email)
		}
		known, err := people.Everybody(ctx, users)
		if err != nil {
			slog.WarnContext(ctx, "approvals: listing administrators failed", "error", logsan.SanitizeForLog(err.Error()))
		}
		for _, u := range known {
			if isAdmin(u.Roles) {
				add(u.Email)
			}
		}
		return out
	}
}

// Bridge sends the portal's emails (notifydelivery.PortalNotifier).
type Bridge interface {
	NotifyApprovalRequest(ctx context.Context, approvers []string, a notifydelivery.AccessNotice)
	NotifyApprovalDecision(ctx context.Context, a notifydelivery.AccessNotice)
	WithdrawApprovalRequest(ctx context.Context, requestID string)
}

// Notifier sends the queue's two emails through the portal's notifier.
type Notifier struct{ Bridge Bridge }

// Requested tells each approver a request waits.
func (n Notifier) Requested(ctx context.Context, r *approval.Request, approvers []string) {
	a := notifydelivery.AccessNotice{Actor: r.RequesterEmail, ItemID: r.ID, ItemTitle: approval.Describe(r), Message: r.Reason}
	if r.ExpiresAt != nil {
		a.Until = *r.ExpiresAt
	}
	n.Bridge.NotifyApprovalRequest(ctx, approvers, a)
}

// Withdraw drops the approvers' notices of a decided request not sent yet
// (#2725).
func (n Notifier) Withdraw(ctx context.Context, r *approval.Request) {
	n.Bridge.WithdrawApprovalRequest(ctx, r.ID)
}

// Decided tells the requester how their request was decided.
func (n Notifier) Decided(ctx context.Context, r *approval.Request) {
	// The email says yes or no itself, and quotes what the approver wrote.
	message := approval.Decided(r)
	if r.Status == approval.StatusApproved || r.Status == approval.StatusDenied {
		message = r.DecisionComment
	}
	n.Bridge.NotifyApprovalDecision(ctx, notifydelivery.AccessNotice{
		To: r.RequesterEmail, Actor: r.DecidedBy, ItemID: r.ID, ItemTitle: approval.Describe(r), Message: message, Status: r.Status,
	})
}
