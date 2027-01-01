package notifyhttp

import (
	"encoding/json"
	"net/http"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// The portal's unread notifications (#2512). A mention or a reply is a
// notification row whether or not a mail server delivers it, so the portal
// can count and list what a person has not read yet: a deployment with no
// SMTP, or mail that a filter swallowed, still tells people.

// UnreadCountResponse is how many of the caller's notifications are unread.
type UnreadCountResponse struct {
	Unread int `json:"unread"`
}

// MarkReadRequest names the rows to mark read: by id, or every row about one
// item; neither marks every row.
type MarkReadRequest struct {
	IDs []int64 `json:"ids"`
	// ItemID marks the rows about one item read: the asset, collection or
	// other shared item, or the thread, a notification is about. The portal
	// sends it when the person opens one (#2906).
	ItemID string `json:"item_id,omitempty"`
}

// maxItemIDLen bounds item_id: far above any id the platform mints.
const maxItemIDLen = 200

// MarkReadResponse is how many rows changed.
type MarkReadResponse struct {
	Marked int64 `json:"marked"`
}

// maxMarkRead bounds one mark-read request.
const maxMarkRead = notification.MaxHistoryLimit

// unreadCount handles GET /api/v1/portal/notifications/unread-count.
//
// @Summary      Count my unread notifications
// @Description  Returns how many of the calling user's own notifications they have not read in the portal, counted as the Inbox lists them: a caller whose persona has no Feedback area is not counted notifications about feedback threads. One about a page of a project the caller can no longer open is not counted, nor one about a budget the caller may not read. Self-scoped server-side. Works with no mail server configured.
// @Tags         Notifications
// @Produce      json
// @Success      200  {object}  UnreadCountResponse
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/notifications/unread-count [get]
func (a *HistoryAPI) unreadCount(w http.ResponseWriter, r *http.Request) {
	email := a.callerEmail(w, r)
	if email == "" {
		return
	}
	n, err := a.Store.Count(r.Context(), notification.HistoryFilter{
		Recipient: email, Unread: true, Inbox: true, Opened: true, ExceptKinds: hiddenKinds(r.Context()),
	})
	if err != nil {
		writePrefsError(w, http.StatusInternalServerError, "reading unread notifications failed")
		return
	}
	writePrefsJSON(w, UnreadCountResponse{Unread: n})
}

// markRead handles POST /api/v1/portal/notifications/read.
//
// @Summary      Mark my notifications read
// @Description  Marks the calling user's own notifications read: the ones named in ids, the ones about the item or thread named by item_id (sent when the person opens it), or every one when neither is given. An id that is not the caller's changes nothing.
// @Tags         Notifications
// @Accept       json
// @Produce      json
// @Param        body  body  MarkReadRequest  false  "Rows to mark read"
// @Success      200  {object}  MarkReadResponse
// @Failure      400  {object}  map[string]string
// @Failure      401  {object}  map[string]string
// @Failure      500  {object}  map[string]string
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/notifications/read [post]
func (a *HistoryAPI) markRead(w http.ResponseWriter, r *http.Request) {
	email := a.callerEmail(w, r)
	if email == "" {
		return
	}
	var req MarkReadRequest
	if r.ContentLength != 0 {
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxMarkReadBody)).Decode(&req); err != nil {
			writePrefsError(w, http.StatusBadRequest, "invalid request body")
			return
		}
	}
	if msg := req.problem(); msg != "" {
		writePrefsError(w, http.StatusBadRequest, msg)
		return
	}
	var (
		n   int64
		err error
	)
	if req.ItemID != "" {
		n, err = a.Inbox.MarkReadAbout(r.Context(), email, req.ItemID)
	} else {
		n, err = a.Inbox.MarkRead(r.Context(), email, req.IDs)
	}
	if err != nil {
		writePrefsError(w, http.StatusInternalServerError, "marking notifications read failed")
		return
	}
	writePrefsJSON(w, MarkReadResponse{Marked: n})
}

// problem returns why the request cannot be served, or "".
func (req MarkReadRequest) problem() string {
	switch {
	case len(req.IDs) > maxMarkRead:
		return "too many ids"
	case req.ItemID != "" && len(req.IDs) > 0:
		return "give ids or item_id, not both"
	case len(req.ItemID) > maxItemIDLen:
		return "item_id is too long"
	}
	return ""
}

// maxMarkReadBody bounds the request body: maxMarkRead ids and their commas.
const maxMarkReadBody = 64 << 10

// unreadAmong reports which listed rows are unread. A failed read reports
// none: the listing still answers.
func (a *HistoryAPI) unreadAmong(r *http.Request, email string, rows []notification.Notification) map[int64]bool {
	if a.Inbox == nil || len(rows) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(rows))
	for _, n := range rows {
		ids = append(ids, n.ID)
	}
	unread, err := a.Inbox.UnreadAmong(r.Context(), email, ids)
	if err != nil {
		return nil
	}
	return unread
}
