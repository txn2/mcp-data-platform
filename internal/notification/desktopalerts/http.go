package desktopalerts

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

const (
	path    = "/api/v1/portal/desktop/alerts"
	maxBody = 4 << 10
)

// ErrBusy refuses a test while one is being sent, and ErrNotReady when this replica
// does not reach the others.
var (
	ErrBusy     = errors.New("a test alert is being sent; try again in a moment")
	ErrNotReady = errors.New("live updates are interrupted; try again in a moment")
)

// API serves a person's desktop alerts.
type API struct {
	Alerts *Alerts
	// Test sends a test alert to the open apps of a person and names the computers
	// it was sent to.
	Test func(ctx context.Context, person string) ([]string, error)
	// UserEmail is the address of who asks.
	UserEmail func(*http.Request) string
}

// Sent is the computers a test alert was sent to.
type Sent struct {
	// SentTo is empty when the app is open on none.
	SentTo []string `json:"sent_to" example:"Dana-MacBook-Pro"`
}

// Mount serves the routes behind wrap, the portal's authentication.
func (a *API) Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler) {
	mux.Handle("GET "+path, wrap(a.mine(a.get)))
	mux.Handle("PUT "+path, wrap(a.mine(a.set)))
	mux.Handle("POST "+path+"/test", wrap(a.mine(a.test)))
	mux.Handle("GET "+path+"/{id}", wrap(a.mine(a.one)))
}

func (a *API) mine(next func(http.ResponseWriter, *http.Request, string)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		person := notification.NormalizeAddress(a.UserEmail(r))
		if person == "" {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		next(w, r, person)
	})
}

func failed(w http.ResponseWriter, r *http.Request, saying string, err error) {
	reqlog.Failed(r, "desktop alerts failed", err)
	httpjson.WriteError(w, http.StatusInternalServerError, saying)
}

// get handles GET /api/v1/portal/desktop/alerts.
//
// @Summary      Read what the desktop app alerts me to
// @Description  The caller's choices for the alerts of Plexara Desktop, the same on all of their computers: the types that alert (of mention, assigned, comment, approval, message, share, script_run), the quiet hours with the time zone they are in, and whether an alert says what was written. A person who chose nothing has the first five, no quiet hours, and the message shown.
// @Tags         Notifications
// @Produce      json
// @Param        tz  query  string  false  "The time zone the reader is in, which quiet hours that were never set are given in"
// @Success      200  {object}  Settings
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/desktop/alerts [get]
func (a *API) get(w http.ResponseWriter, r *http.Request, person string) {
	out, err := a.Alerts.Store.Get(r.Context(), person, r.URL.Query().Get("tz"))
	if err != nil {
		failed(w, r, "your desktop alerts could not be loaded", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// set handles PUT /api/v1/portal/desktop/alerts.
//
// @Summary      Choose what the desktop app alerts me to
// @Description  Changes the caller's choices for the alerts of Plexara Desktop. A field left out stays as it is. kinds is the whole list of the types that alert. quiet is sent whole: from and to are times of day in zone, and from a time to an earlier one is over midnight. What is not alerted to is in the Inbox all the same.
// @Tags         Notifications
// @Accept       json
// @Produce      json
// @Param        tz    query  string  false  "The time zone the reader is in"
// @Param        body  body   Change  true   "What changes"
// @Success      200  {object}  Settings
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/desktop/alerts [put]
func (a *API) set(w http.ResponseWriter, r *http.Request, person string) {
	var c Change
	if err := httpjson.DecodeBody(w, r, &c, maxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "the choices could not be read: send kinds, quiet or show_message")
		return
	}
	out, err := a.Alerts.Store.Set(r.Context(), person, r.URL.Query().Get("tz"), c)
	if refused, ok := errors.AsType[*RefusedError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, refused.Error())
		return
	}
	if err != nil {
		failed(w, r, "your choice could not be saved; try again", err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// one handles GET /api/v1/portal/desktop/alerts/{id}.
//
// @Summary      Read an alert
// @Description  What a computer shows of one of the caller's notifications, which the stream of live updates named. 404 when it is not to be shown now: it is somebody else's, about something the caller can no longer open, read already, of a type they turned off, or it is a quiet hour. body is empty when they have the message hidden, and title then says only who wrote.
// @Tags         Notifications
// @Produce      json
// @Param        id  path  integer  true  "Notification"
// @Success      200  {object}  Alert
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/desktop/alerts/{id} [get]
func (a *API) one(w http.ResponseWriter, r *http.Request, person string) {
	const none = "there is nothing to alert to"
	id, err := strconv.ParseInt(r.PathValue("id"), decimal, int64Bits)
	if err != nil {
		httpjson.WriteError(w, http.StatusNotFound, none)
		return
	}
	out, _, err := a.Alerts.Of(r.Context(), person, id)
	switch {
	case err != nil:
		failed(w, r, "the alert could not be read", err)
	case out == nil:
		httpjson.WriteError(w, http.StatusNotFound, none)
	default:
		httpjson.WriteJSON(w, http.StatusOK, out)
	}
}

// test handles POST /api/v1/portal/desktop/alerts/test.
//
// @Summary      Send myself a test alert
// @Description  Sends an alert to every computer on which the caller has Plexara Desktop open, whichever replica it is connected to, and names those computers. An empty list says that the app is open on none. One test is sent at a time.
// @Tags         Notifications
// @Produce      json
// @Success      200  {object}  Sent
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/desktop/alerts/test [post]
func (a *API) test(w http.ResponseWriter, r *http.Request, person string) {
	to, err := a.Test(r.Context(), person)
	switch {
	case errors.Is(err, ErrBusy):
		httpjson.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrNotReady):
		httpjson.WriteError(w, http.StatusServiceUnavailable, err.Error())
	case err != nil:
		failed(w, r, "the test alert could not be sent; try again", err)
	default:
		httpjson.WriteJSON(w, http.StatusOK, Sent{SentTo: append([]string{}, to...)})
	}
}
