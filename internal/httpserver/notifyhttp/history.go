package notifyhttp

import (
	"context"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// HistoryAPI serves a user's own notification history: what the platform has
// sent them, what is queued, and what never arrived.
//
// It is self-scoped the same way PrefsAPI is, and by the same mechanism: the
// authenticated caller's address is the only recipient it ever queries. There
// is no recipient parameter to omit or forge -- a caller cannot express a
// request for someone else's rows. The cross-user view is a separate,
// admin-gated surface (internal/admin/notifyapi).
type HistoryAPI struct {
	// Store reads the delivery history.
	Store notification.HistoryStore
	// UserEmail resolves the authenticated user's email from the request,
	// returning "" when unauthenticated.
	UserEmail func(*http.Request) string
	// Inbox is the read state of the caller's rows (#2512): an unread count
	// and list that work with no mail server. nil reports every row read and
	// leaves the read routes unregistered.
	Inbox notification.InboxStore
	// Retention is how long the Inbox keeps a notification (#2906),
	// reported so the screen can say how far back it reaches. Zero omits the
	// claim.
	Retention time.Duration
}

// HistoryItem is one notification as its recipient sees it in their Inbox
// (#2906): the kind's sentence, the actor, the item, and the excerpt the
// email carries.
//
// It deliberately carries no delivery state: whether, and when, an email was
// sent is the administrators' delivery history. A notification reaches the
// Inbox whatever the person chose for email and whether or not a mail server
// is configured.
type HistoryItem struct {
	ID       int64  `json:"id"`
	Category string `json:"category"`
	Kind     string `json:"kind"`
	// Subject is the kind's sentence, the line the email's subject carries.
	Subject string `json:"subject"`
	// ItemID is the item or thread the notification is about (#2907): a
	// mention's thread, which a reply from the Inbox is posted to.
	ItemID    string `json:"item_id,omitempty"`
	ItemTitle string `json:"item_title,omitempty"`
	Actor     string `json:"actor,omitempty"`
	// Persona names the persona a share was addressed to, when the caller
	// was told of it as one of its members.
	Persona string `json:"persona,omitempty"`
	// Automation names the automation that sent a message for Actor (#3044).
	Automation string `json:"automation,omitempty"`
	// Excerpt is the message the email quotes, or the start of what it says.
	Excerpt string `json:"excerpt,omitempty"`
	Link    string `json:"link,omitempty"`
	// ReceivedAt is when the notification reached the Inbox.
	ReceivedAt time.Time `json:"received_at"`
	// Unread reports a row the caller has not read in the portal (#2512).
	Unread bool `json:"unread"`
}

// HistoryResponse is one page of the caller's own notifications.
type HistoryResponse struct {
	Data    []HistoryItem `json:"data"`
	Total   int           `json:"total"`
	Page    int           `json:"page"`
	PerPage int           `json:"per_page"`
	// RetentionDays is the window this history covers. Zero means the
	// deployment did not report one.
	RetentionDays int `json:"retention_days"`
}

// Register mounts the history endpoint on mux.
func (a *HistoryAPI) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/portal/notifications", a.listMine)
	if a.Inbox != nil {
		mux.HandleFunc("GET /api/v1/portal/notifications/unread-count", a.unreadCount)
		mux.HandleFunc("POST /api/v1/portal/notifications/read", a.markRead)
	}
}

// listMine handles GET /api/v1/portal/notifications.
//
// @Summary      List my notifications
// @Description  Returns the calling user's Inbox notifications, newest first: the kind's sentence, actor, item, message excerpt and read state. Every notification addressed to the caller is here, whatever they chose for email and whether or not a mail server is configured; delivery state is not shown. A caller whose persona has no Feedback area is shown no notification about a feedback thread. A notification about a page of a project the caller can no longer open is left out, and so is one about a budget of an item they cannot open or of figures they may not read, and one about work assigned to them that is gone or in a project they cannot open. Server-side self-scoped -- the caller's address is the only recipient queried, and there is no parameter to widen it. Kept for notifications.inbox_retention_days (90 by default).
// @Tags         Notifications
// @Produce      json
// @Param        category  query  string   false  "Filter by category (share, comment, mention, chat, assigned, budget, approval, alert, script_run, connection_auth, review_queue, verification, channel, message, account)"
// @Param        unread    query  boolean  false  "Only the notifications not yet read in the portal"
// @Param        page      query  integer  false  "Page number, 1-based (default: 1)"
// @Param        per_page  query  integer  false  "Results per page (default: 50, max: 200)"
// @Success      200  {object}  HistoryResponse
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/notifications [get]
func (a *HistoryAPI) listMine(w http.ResponseWriter, r *http.Request) {
	email := a.callerEmail(w, r)
	if email == "" {
		return
	}
	filter := historyFilter(r, email)

	rows, err := a.Store.List(r.Context(), filter)
	if err != nil {
		writePrefsError(w, http.StatusInternalServerError, "reading notification history failed")
		return
	}
	countFilter := filter
	countFilter.Limit, countFilter.Offset = 0, 0
	total, err := a.Store.Count(r.Context(), countFilter)
	if err != nil {
		writePrefsError(w, http.StatusInternalServerError, "reading notification history failed")
		return
	}

	limit := filter.EffectiveLimit()
	unread := a.unreadAmong(r, email, rows)
	data := make([]HistoryItem, 0, len(rows))
	for _, n := range rows {
		item := historyItem(n)
		item.Unread = unread[n.ID]
		data = append(data, item)
	}
	writePrefsJSON(w, HistoryResponse{
		Data:          data,
		Total:         total,
		Page:          filter.Offset/limit + 1,
		PerPage:       limit,
		RetentionDays: int(a.Retention / (24 * time.Hour)),
	})
}

// historyFilter builds the history filter for this request. The recipient is
// always the caller: it is set last so no query parameter can displace it.
func historyFilter(r *http.Request, email string) notification.HistoryFilter {
	q := r.URL.Query()
	filter := notification.HistoryFilter{
		Category: q.Get("category"),
		Limit:    httpjson.ParseLimit(q),
		Unread:   q.Get("unread") == "true",
		Inbox:    true,
		Opened:   true,
	}
	filter.Offset = httpjson.ParsePageOffset(q, filter.EffectiveLimit())
	filter.Recipient = email
	filter.ExceptKinds = hiddenKinds(r.Context())
	return filter
}

// readsThreads reports whether the caller's portal areas read feedback
// threads (#2907).
func readsThreads(ctx context.Context) bool {
	return portalperm.Admits(ctx, http.MethodGet, portalperm.ThreadsRoute)
}

// hiddenKinds are the notification kinds the caller's Inbox leaves out: a
// persona without the Feedback area is shown nothing about a thread, written
// before its areas changed or not (#2907).
func hiddenKinds(ctx context.Context) []string {
	if readsThreads(ctx) {
		return nil
	}
	return notification.ThreadKinds()
}

// callerEmail resolves the authenticated caller, writing a 401 when absent.
func (a *HistoryAPI) callerEmail(w http.ResponseWriter, r *http.Request) string {
	email := ""
	if a.UserEmail != nil {
		// The queue keys rows by the normalized address, so a caller whose
		// identity carries a display name still reads their own history.
		email = notification.NormalizeAddress(a.UserEmail(r))
	}
	if email == "" {
		writePrefsError(w, http.StatusUnauthorized, "authentication required")
	}
	return email
}

// historyItem projects a queue row onto the recipient-facing shape.
//
// Of what a message to people records beside its document (#3044) it carries
// the automation's name alone: who else the message named, and how each could
// open it, is the sender's.
func historyItem(n notification.Notification) HistoryItem {
	automation := ""
	if n.Payload.People != nil {
		automation = n.Payload.People.Automation
	}
	return HistoryItem{
		Automation: automation,
		ID:         n.ID,
		Category:   n.Category,
		Kind:       n.Payload.Kind,
		Subject:    notifyrender.Subject(n),
		ItemID:     n.Payload.ItemID,
		ItemTitle:  n.Payload.ItemTitle,
		Actor:      n.Payload.Actor,
		Persona:    n.Payload.Persona,
		Excerpt:    notifyrender.Excerpt(n),
		Link:       n.Payload.Link,
		ReceivedAt: n.VisibleAt,
	}
}
