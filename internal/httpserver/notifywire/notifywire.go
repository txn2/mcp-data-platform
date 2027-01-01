// Package notifywire assembles the notification substrate for the HTTP
// composition root: the delivery handle, the branded templates, the review and
// connection alerts, and the portal's notifier and self-scoped preference
// routes.
//
// It was extracted from internal/httpserver (#1759) when that package reached
// its size budget. The seam is a real one: everything here takes a
// *platform.Platform and returns an assembled subsystem handle, and nothing in
// it touches a mux, a route or a middleware, which is what the composition root
// itself is about.
package notifywire

import (
	"context"
	"log/slog"
	"net/http"
	"net/mail"

	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/httpserver/channelhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/generalfeedbackwire"
	"github.com/txn2/mcp-data-platform/internal/httpserver/notifyhttp"
	"github.com/txn2/mcp-data-platform/internal/httpserver/outsidebrand"
	"github.com/txn2/mcp-data-platform/internal/httpserver/scripthttp/postshttp"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyalert"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyattach"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyqueue"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/platform/branding"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/platform/notifywiring"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/portal/generalfeedback"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/portal/mention"
)

// Brand is what an email says it is from and where its footer links go. The
// composition root resolves both -- the brand name has fallbacks that belong to
// the portal's config, and the unsubscribe link needs the browser-session
// signing key -- so they arrive here rather than being derived twice.
type Brand struct {
	// Name is the deployment's brand name, already resolved through its
	// fallbacks.
	Name string
	// UnsubscribeURL builds the no-login opt-out link for an address and the
	// category its email is of ("" for several), or nil when the endpoint
	// cannot be served.
	UnsubscribeURL func(email, category string) string
}

// BuildNotifications assembles the email-notification substrate from the
// platform's database, encryptor, and the brand supplied. Returns nil when the
// feature is unavailable (no platform, no database) or disabled by config;
// every consumer of the handle is nil-safe.
func BuildNotifications(p *platform.Platform, brand Brand) *notifydelivery.Handle {
	if p == nil || !p.Config().Notifications.IsEnabled() {
		return nil
	}
	handle, err := notifydelivery.New(notifydelivery.Config{
		DB:        p.DB(),
		DSN:       p.Config().Database.DSN,
		Encryptor: p.RestEncryptor(),
		Branding: notifyrender.Branding{
			Name:            brand.Name,
			BaseURL:         p.Config().Portal.PublicBaseURL,
			ImplementorName: p.Config().Portal.Implementor.Name,
			ImplementorURL:  p.Config().Portal.Implementor.URL,
			TermsURL:        p.Config().Portal.TermsURL,
			PrivacyURL:      p.Config().Portal.PrivacyURL,
			AboutText:       p.Config().Portal.AboutText,
			SupportContact:  p.Config().Portal.SupportContact,
			ReplyTo:         emailReplyTo(p.Config().Portal.ReplyTo),
			LogoPNG:         emailLogo(p.Config().Portal.LogoEmail),
			Zone:            outsidebrand.Zone(p),
			Daily:           p.Config().Notifications.Daily(p.Config().Portal.Timezone),
		},
		Daily:           p.Config().Notifications.Daily(p.Config().Portal.Timezone),
		InboxRetention:  notifydelivery.InboxRetention(p.Config().Notifications.InboxRetentionDays),
		UnsubscribeURL:  brand.UnsubscribeURL,
		ChannelUpstream: notifywiring.ChannelUpstream(p.ToolkitRegistry()),
		Attachments:     attachmentLoader(p),
	})
	if err != nil {
		// A renderer build failure means broken embedded templates — a build
		// defect, not an operator error. Degrade to no notifications.
		slog.Warn("email notifications unavailable", "error", err)
		return nil
	}
	if handle != nil {
		slog.Info("Email notifications enabled (queue + send worker)")
		// An alert routed to a persona tells its members as the directory
		// holds them when it is sent (#2909).
		if pr, users := p.PersonaRegistry(), people.Directory(p.UserStore(), p.BoundPrincipals()); pr != nil && users != nil {
			handle.SetPersonas(notifyalert.Personas{
				Known: func(name string) bool { _, ok := pr.Get(name); return ok },
				Members: func(ctx context.Context, name string) []string {
					return pr.Members(ctx, users, name)
				},
				Left: people.Left(p.BoundPrincipals()),
			})
		}
	}
	return handle
}

// emailReplyTo validates the configured portal.reply_to once at startup. An
// invalid address is dropped with a warning rather than failing every send
// with an opaque per-message error.
func emailReplyTo(addr string) string {
	if addr == "" {
		return ""
	}
	if _, err := mail.ParseAddress(addr); err != nil {
		slog.Warn("portal.reply_to is not a valid email address; leaving Reply-To off", "error", err)
		return ""
	}
	return addr
}

// emailLogo resolves the raster logo for notification emails once at startup,
// so no send path pays a fetch or races on a shared cache. An unset URL is the
// normal case and a failed fetch is not fatal: both leave the logo empty and
// emails render the text wordmark alone.
func emailLogo(url string) []byte {
	if url == "" {
		return nil
	}
	png, err := branding.FetchEmailLogoPNG(url)
	if err != nil {
		slog.Warn("email logo unavailable, using text wordmark", "error", err)
		return nil
	}
	return png
}

// feedbackNotificationSink is satisfied by the portal toolkit, which serves
// the MCP asset and feedback tools.
type feedbackNotificationSink interface {
	SetFeedbackNotifications(portal.Notifier)
}

// wireFeedbackToolNotifications hands the asset tool the trigger the portal
// REST handlers use, so a share an agent makes tells its recipient as one made
// in the portal does. A thread's notifications need nothing here: the
// feedback tool goes through the portal's thread routes (#2908). Toolkits are
// constructed before the notification substrate exists, so this runs here
// rather than at toolkit construction.
//
// It runs only on the HTTP path, which is where that substrate lives: under
// stdio the tool mails nothing (see portal.Toolkit.SetFeedbackNotifications).
func wireFeedbackToolNotifications(p *platform.Platform, notifier portal.Notifier) {
	registry := p.ToolkitRegistry()
	if registry == nil {
		return
	}
	for _, tk := range registry.GetByKind(PortalToolkitKind) {
		if sink, ok := tk.(feedbackNotificationSink); ok {
			sink.SetFeedbackNotifications(notifier)
		}
	}
}

// PortalToolkitKind is the registry kind of the asset-portal toolkit.
const PortalToolkitKind = "portal"

// WirePortalNotifications attaches the notification substrate to the portal
// dependency set: the share/thread trigger bridge and the self-scoped
// preference routes. A nil handle leaves both unset (feature unavailable).
//
// The mention audience is supplied rather than built here: the composition root
// builds one and hands the same one to every surface that resolves a mention.
//
// It returns the General feedback list (#2603) the notifier reads, built over
// the persona members already on deps, for the caller to mount its routes;
// nil when there is no notification handle.
func WirePortalNotifications(deps *portal.Deps, p *platform.Platform, notify *notifydelivery.Handle, audience *mention.Audience, reach *threadreach.Reach) *generalfeedback.Service {
	if notify == nil {
		return nil
	}
	general := generalfeedbackwire.Service(p, notify, deps.PersonaMembers)
	stores := notifydelivery.PortalStores{
		Assets:         p.PortalAssetStore(),
		Collections:    p.PortalCollectionStore(),
		Prompts:        p.PromptStore(),
		KnowledgePages: p.PortalKnowledgePageStore(),
	}
	// Assign only a live audience: a typed nil in the interface field would
	// read as wired and panic on the first lookup.
	if audience != nil {
		stores.Grantees = audience
	}
	// Set from the external accounts mounted before this (#2092, #2227).
	stores.External = deps.ExternalAddress
	// A reply notifies the thread's participants, and only the people who
	// can open its target now (#2512).
	if reach != nil {
		stores.Reach = reach
	}
	if participants, ok := p.PortalThreadStore().(notifydelivery.ThreadParticipants); ok {
		stores.Participants = participants
	}
	if events, ok := p.PortalThreadStore().(notifydelivery.ThreadEvents); ok {
		stores.Events = events
	}
	stores.General = general
	if followers, ok := deps.Discussion.(notifydelivery.PageFollowers); ok {
		stores.Followers = followers // who is told of what is said about a project's page (#3596)
	}
	stores.Topics = deps.Topics // and in its Discussions (#3597), nil where there are none
	// The people the list reaches handle General threads, so they change
	// their status (#2908).
	deps.GeneralFeedbackPeople = func(ctx context.Context) []string {
		people, _, _ := general.Recipients(ctx)
		return people
	}
	if channels := notify.AlertChannels(); channels != nil {
		stores.Channels = channels
	}
	// Every notification's link opens a page its recipient can open, and no
	// one is told about a thread they cannot read (#2907), whichever enqueuer
	// writes it: the script worker and the notify tool build their own.
	if reach != nil {
		notifydelivery.InstallRecipientGuard(p.Config().Portal.PublicBaseURL, reach.KnownPerson, reach.Access())
		notify.TellOnly(notifydelivery.StillOpens(reach))
	}
	if bridge := notify.PortalNotifier(stores, p.Config().Portal.PublicBaseURL); bridge != nil {
		deps.Notifier = bridge
		wireFeedbackToolNotifications(p, bridge)
	}
	callerEmail := func(r *http.Request) string {
		if user := portal.GetUser(r.Context()); user != nil {
			return user.Email
		}
		return ""
	}
	prefsAPI := &notifyhttp.PrefsAPI{
		Store: notify.Prefs(),
		// Backs delivery_available: the settings page states plainly when no
		// SMTP path exists rather than offering live controls over a
		// preference nothing can act on (#1099).
		Settings:       notify.Settings(),
		UserEmail:      callerEmail,
		InboxRetention: notifydelivery.InboxRetention(p.Config().Notifications.InboxRetentionDays),
		Daily:          p.Config().Notifications.Daily(p.Config().Portal.Timezone),
	}
	historyAPI := &notifyhttp.HistoryAPI{
		Store:     notify.History(),
		Inbox:     notify.Inbox(),
		UserEmail: callerEmail,
		Retention: notifydelivery.InboxRetention(p.Config().Notifications.InboxRetentionDays),
	}
	// Both surfaces are self-scoped to the same caller identity, so they
	// resolve it through one function rather than two spellings of it.
	// Share to a channel (#2241): the Share dialog's channel destination,
	// over the notify tool the signed-in person's agent would call.
	channelAPI := &channelhttp.API{Server: p.MCPServer(), SharingAllowed: channelhttp.SharingFor(p.PersonaRegistry(), p.Config().Admin.Persona)}
	// Unread mentions wait on the person until they are read (#2907).
	deps.Waiting.Add(historyAPI.MentionSource())
	deps.NotificationRegistrar = func(mux *http.ServeMux) {
		prefsAPI.Register(mux)
		historyAPI.Register(mux)
		channelAPI.Register(mux)
	}
	return general
}

// attachmentLoader reads a channel document's attachments from the stores the
// platform holds: portal assets and their versions, and managed resources.
// A store the deployment does not have leaves its kind of attachment sent as
// a link.
func attachmentLoader(p *platform.Platform) *notifyattach.Loader {
	l := &notifyattach.Loader{
		Resources:      p.ResourceStore(),
		ResourceObjs:   p.ResourceS3Client(),
		ResourceBucket: p.Config().Resources.Managed.S3Bucket,
		Scanner:        filescan.New(p.DB(), p.Config().FileScan),
	}
	if assets := p.PortalAssetStore(); assets != nil {
		l.Assets = assets
	}
	if versions := p.PortalVersionStore(); versions != nil {
		l.Versions = versions
	}
	if objs := p.PortalS3Client(); objs != nil {
		l.AssetObjects = objs
	}
	return l
}

// RunPosts reads a managed-script run's posts from the notification queue
// (#1723), or nil when this deployment has no notifications to read them
// from. The explicit nil keeps a typed nil out of the interface.
func RunPosts(p *platform.Platform) postshttp.PostReader {
	if p == nil || p.DB() == nil || !p.Config().Notifications.IsEnabled() {
		return nil
	}
	return notifyqueue.NewPostgresStore(p.DB())
}
