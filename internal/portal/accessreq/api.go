package accessreq

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Target is the item a request is about, as its owner holds it.
type Target struct {
	Name       string
	OwnerEmail string
	// OwnerOut is a file whose uploader may not give access to it any more, so
	// that Others are asked: the Leads of its project, or the person whose
	// library it is in.
	OwnerOut bool
	Others   []string
	// Public is a prompt that is not one person's any more, so that there is
	// nothing to share.
	Public bool
}

// asks is who a request for the item goes to, nobody when administrators
// answer it.
func (d Deps) asks(t Target) []string {
	to := []string{t.OwnerEmail}
	if t.OwnerOut {
		to = t.Others
	}
	out := []string{}
	for _, email := range to {
		if !d.ownerLeft(email) {
			out = append(out, email)
		}
	}
	return out
}

// asked is the one address a page and the request name: the first who is
// asked, or the owner who left.
func (d Deps) asked(t Target) string {
	if to := d.asks(t); len(to) > 0 {
		return to[0]
	}
	if t.OwnerOut {
		return ""
	}
	return t.OwnerEmail
}

// Requests is the store the routes read and write; *Store implements it.
type Requests interface {
	Open(ctx context.Context, r Request) (*Request, bool, error)
	Pending(ctx context.Context, targetType, targetID, requesterID string) (*Request, error)
	Before(ctx context.Context, targetType, targetID, requesterID string) (History, error)
	Get(ctx context.Context, id string) (*Request, error)
	ListForOwner(ctx context.Context, f ListFilter) (list []Request, total int, err error)
	Change(ctx context.Context, id string, change func(ctx context.Context, on undo.Execer, r *Request) error) (*Request, error)
}

// Deps is what the routes are built from.
type Deps struct {
	Store Requests
	// Resolve reads an item; an error is an item that does not exist.
	Resolve func(ctx context.Context, targetType, id string) (Target, error)
	// CanOpen reports whether the user already opens the item.
	CanOpen func(ctx context.Context, user *access.User, targetType, id string) bool
	// CanEdit reports whether the user already changes the item: somebody who
	// only opens it can ask for that.
	CanEdit func(ctx context.Context, user *access.User, targetType, id string) bool
	// Portal is the user's portal access; has is false for an account nobody
	// gave a persona.
	Portal func(user *access.User) (a persona.PortalAccess, has bool)
	// Left reports an address whose person can no longer sign in, whose items
	// administrators answer for. Nil knows of nobody.
	Left func(email string) bool
	// IsAdmin is the platform's administrator rule.
	IsAdmin func(user *access.User) bool
	// CanShare reports whether the user's persona lets them share what they
	// own (persona.SharingAllowed): an approval writes a share, so an owner
	// whose persona withholds sharing cannot approve (#2257). An
	// administrator always can. Nil admits every owner.
	CanShare func(user *access.User) bool
	// MayGive reports whether the user may give access to the item now, where
	// it is now: who answers the requests for it, and takes an answer back.
	MayGive func(ctx context.Context, user *access.User, targetType, id string) bool
	// Files are the ids of the files with a waiting request that the user is
	// asked about. Nil lists no file.
	Files func(ctx context.Context, user *access.User) ([]string, error)
	// Share creates the person share an approval grants, as by, on the
	// transaction of the answer, and returns its id.
	Share func(ctx context.Context, on undo.Execer, by *access.User, req *Request) (shareID string, err error)
	// ShareSite lets the requester of a site view its environment, as by, on
	// that transaction, and says what takes that away again. after is run once
	// the answer stands. Nil on a deployment without sites.
	ShareSite func(ctx context.Context, on undo.Execer, by *access.User, req *Request) (shareID string, after func(), err error)
	// Unshare ends that share in the transaction that takes the approval back,
	// and reports false for one that was changed or ended since.
	Unshare func(ctx context.Context, on undo.Execer, shareID, permission, by string) (bool, error)
	// Steps keeps what takes an answer back.
	Steps *undo.Steps
	// NotifyOwner tells those who are asked that a request is waiting, the
	// administrators for nobody; NotifyRequester tells the requester how it was
	// answered. Either may be nil.
	NotifyOwner     func(ctx context.Context, req *Request, itemName string, to []string)
	NotifyRequester func(ctx context.Context, req *Request, itemName string)
	// Holdings reads whose a request is by hand (#3710); nil knows of none.
	Holdings Holdings
	// Days are the periods of Settings > Approvals; nil is the defaults.
	Days func(ctx context.Context) holding.Days
	// Others judges the people who are not asking, for one reading of who
	// requests wait on. Nil lets nobody else answer.
	Others func(ctx context.Context) Others
	// Ended drops the notices about a request that were not sent yet, once it
	// was answered or taken back. Nil drops none.
	Ended func(ctx context.Context, id string)
	// Settings reads the stored configuration; nil uses Defaults.
	Settings func(ctx context.Context) Settings
}

// plural maps the route segment to the target type.
var plural = map[string]string{
	"assets": TargetAsset, "collections": TargetCollection, "prompts": TargetPrompt, "resources": TargetResource,
}

const (
	maxBody     = 8 << 10
	errNotFound = "not found"
	errAuth     = "authentication required"
)

type handler struct{ d Deps }

// Register mounts the routes, each behind wrap, the portal's authentication.
// signedIn is that authentication without the persona gate: a new account has
// no persona, and asking for one is all it can do (#3434).
func Register(mux *http.ServeMux, wrap, signedIn func(http.Handler) http.Handler, d Deps) {
	h := &handler{d: d}
	d.Steps.Register(answerKind, undo.Route("POST", "/api/v1/portal/access-requests/{id}/approve"), h.mayUnanswer, h.unanswer)
	// Only who took a request back has the step, and it is their own request. They
	// may have no persona yet: that is what they ask for.
	d.Steps.Register(withdrawKind, undo.SignedIn(), undo.TheirOwn, h.askAgain)
	mux.Handle("GET /api/v1/portal/assets/{id}/access-request", wrap(http.HandlerFunc(h.page)))
	mux.Handle("GET /api/v1/portal/collections/{id}/access-request", wrap(http.HandlerFunc(h.page)))
	mux.Handle("GET /api/v1/portal/prompts/{id}/access-request", wrap(http.HandlerFunc(h.page)))
	mux.Handle("GET /api/v1/portal/resources/{id}/access-request", wrap(http.HandlerFunc(h.page)))
	mux.Handle("POST /api/v1/portal/assets/{id}/access-requests", wrap(http.HandlerFunc(h.open)))
	mux.Handle("POST /api/v1/portal/collections/{id}/access-requests", wrap(http.HandlerFunc(h.open)))
	mux.Handle("POST /api/v1/portal/prompts/{id}/access-requests", wrap(http.HandlerFunc(h.open)))
	mux.Handle("POST /api/v1/portal/resources/{id}/access-requests", wrap(http.HandlerFunc(h.open)))
	mux.Handle("GET /api/v1/portal/access-requests", wrap(http.HandlerFunc(h.list)))
	mux.Handle("GET /api/v1/portal/access-requests/portal", signedIn(http.HandlerFunc(h.portalPage)))
	mux.Handle("POST /api/v1/portal/access-requests/portal", signedIn(http.HandlerFunc(h.openPortal)))
	mux.Handle("DELETE /api/v1/portal/access-requests/{id}", signedIn(http.HandlerFunc(h.withdraw)))
	mux.Handle("POST /api/v1/portal/access-requests/{id}/approve", wrap(http.HandlerFunc(h.approve)))
	mux.Handle("POST /api/v1/portal/access-requests/{id}/decline", wrap(http.HandlerFunc(h.decline)))
}

// ended drops the notices about a request that waits no more.
func (d Deps) ended(ctx context.Context, id string) {
	if d.Ended != nil {
		d.Ended(ctx, id)
	}
}

func (d Deps) settings(ctx context.Context) Settings {
	if d.Settings == nil {
		return Defaults()
	}
	return d.Settings(ctx)
}

// item is the item a route names.
type item struct {
	targetType, id string
	Target
}

// target reads the item a route names, writing 404 and returning nil when
// there is none.
func (h *handler) target(w http.ResponseWriter, r *http.Request) *item {
	seg, _, _ := strings.Cut(r.URL.Path[len("/api/v1/portal/"):], "/")
	targetType, id := plural[seg], r.PathValue("id")
	t, err := h.d.Resolve(r.Context(), targetType, id)
	if targetType == "" || err != nil {
		httpjson.WriteError(w, http.StatusNotFound, errNotFound)
		return nil
	}
	return &item{targetType: targetType, id: id, Target: t}
}

// page handles GET /api/v1/portal/{assets|collections|prompts|resources}/{id}/access-request.
//
// @Summary      Read the request-access page
// @Description  What the page shown to a signed-in person who cannot open an item says (#2090): whether they already open it, who a request goes to, the item's name when the access_requests setting reveals names, and their pending request for it if they have one. last is their newest request when it was declined, with the reason, or ended without an answer (#3306); can_ask is false while one waits and after three in a day; can_edit is whether they also change it, and owner_left that an administrator answers because the owner no longer signs in. owner_email is the owner; for a file whose uploader may not give access to it any more, a Lead of its project or the person whose library it is in.
// @Tags         Access requests
// @Produce      json
// @Param        id  path  string  true  "Item id"
// @Success      200  {object}  Page
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/access-request [get]
// @Router       /portal/collections/{id}/access-request [get]
// @Router       /portal/prompts/{id}/access-request [get]
// @Router       /portal/resources/{id}/access-request [get]
func (h *handler) page(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuth)
		return
	}
	it := h.target(w, r)
	if it == nil {
		return
	}
	page := Page{
		HasAccess: h.d.CanOpen(r.Context(), user, it.targetType, it.id), OwnerEmail: h.d.asked(it.Target),
		OwnerLeft: len(h.d.asks(it.Target)) == 0,
	}
	page.CanEdit = page.HasAccess && h.d.CanEdit(r.Context(), user, it.targetType, it.id)
	if h.d.settings(r.Context()).RevealNames || page.HasAccess {
		page.Name = it.Name
	}
	if it.targetType == TargetResource && h.outside(user) {
		page.OwnerEmail = access.Told(true, page.OwnerEmail, user.Email)
	}
	h.writePage(w, r, page, Request{TargetType: it.targetType, TargetID: it.id, RequesterID: user.UserID})
}

// outside reports a person of an external persona.
func (h *handler) outside(user *access.User) bool {
	if user == nil || h.d.Portal == nil {
		return false
	}
	perms, _ := h.d.Portal(user)
	return perms.External
}

// told is a request as the person who made it reads it: one of an external
// persona is told neither who owns a file nor who, besides the owner of an
// item, answered.
func (h *handler) told(user *access.User, req *Request) *Request {
	if req == nil || !h.outside(user) {
		return req
	}
	out, known := *req, []string{user.Email}
	if req.TargetType != TargetResource {
		known = append(known, req.OwnerEmail)
	}
	out.OwnerEmail = access.Told(true, req.OwnerEmail, known...)
	out.DecidedBy = access.Told(true, req.DecidedBy, known...)
	return &out
}

// writePage completes a page with what the caller asked for before, and
// writes it.
func (h *handler) writePage(w http.ResponseWriter, r *http.Request, page Page, about Request) {
	before, err := h.d.Store.Before(r.Context(), about.TargetType, about.TargetID, about.RequesterID)
	if err != nil {
		fail(w, r, err)
		return
	}
	user := access.GetUser(r.Context())
	page.Pending, page.AskedToday, page.CanAsk = h.told(user, before.Pending), before.Today, before.Pending == nil && before.Today < MaxPerDay
	if l := before.Last; l != nil && (l.Status == StatusDeclined || l.Status == StatusExpired) {
		page.Last = h.told(user, l)
	}
	httpjson.WriteJSON(w, http.StatusOK, page)
}

// ownerLeft reports an item nobody of its own answers for any more.
func (d Deps) ownerLeft(owner string) bool {
	return owner == "" || d.Left != nil && d.Left(owner)
}

// open handles POST /api/v1/portal/{assets|collections|prompts|resources}/{id}/access-requests.
//
// @Summary      Request access to an item
// @Description  Asks the owner of an asset, collection, prompt or file for access (#2090), or for a file whose uploader may not give access to it any more the Leads of its project or the person whose library it is in, with an optional message of up to 1,000 characters. wanted is viewer to look at it, the default, or editor to change it too, which a person who can only open it can ask for as well (#3306). The owner, or the administrators when the owner no longer signs in, is notified by their notification preferences with Approve as viewer, Approve as editor and Decline. A second request while one is pending answers 200 with that request and notifies nobody; a person who already has what they ask for is refused with 409, and one who has asked three times for it in a day with 429.
// @Tags         Access requests
// @Accept       json
// @Produce      json
// @Param        id    path  string       true  "Item id"
// @Param        body  body  OpenRequest  false "The message"
// @Success      201  {object}  Request
// @Success      200  {object}  Request
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      429  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/assets/{id}/access-requests [post]
// @Router       /portal/collections/{id}/access-requests [post]
// @Router       /portal/prompts/{id}/access-requests [post]
// @Router       /portal/resources/{id}/access-requests [post]
func (h *handler) open(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuth)
		return
	}
	it := h.target(w, r)
	if it == nil {
		return
	}
	in, ok := readRequest(w, r)
	if !ok {
		return
	}
	req, created, err := h.d.open(r.Context(), user, it, in)
	writeAsked(w, r, outcome{h.told(user, req), created, err})
}

// outcome is what came of asking.
type outcome struct {
	req     *Request
	created bool
	err     error
}

func writeAsked(w http.ResponseWriter, r *http.Request, a outcome) {
	req, created, err := a.req, a.created, a.err
	switch {
	case errors.Is(err, ErrHasAccess):
		httpjson.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrTooMany):
		httpjson.WriteError(w, http.StatusTooManyRequests, err.Error())
	case err != nil:
		fail(w, r, err)
	case !created:
		httpjson.WriteJSON(w, http.StatusOK, req)
	default:
		httpjson.WriteJSON(w, http.StatusCreated, req)
	}
}

// Ask records user's request for an item and tells its owner, for a page
// outside the portal that offers it (#3531, #3535). It is what the portal's
// own route does: the same limit a day, the same settings.
func (d Deps) Ask(ctx context.Context, user *access.User, targetType, id, message string) error {
	msg, err := CleanMessage(message)
	if err != nil {
		return err
	}
	t, err := d.Resolve(ctx, targetType, id)
	if err != nil {
		return ErrNotFound
	}
	_, _, err = d.open(ctx, user, &item{targetType: targetType, id: id, Target: t}, OpenRequest{Message: msg, Wanted: WantView})
	return err
}

// open records a request, or returns the one already pending with created
// false and tells nobody.
func (d Deps) open(ctx context.Context, user *access.User, it *item, in OpenRequest) (req *Request, created bool, err error) {
	if d.CanOpen(ctx, user, it.targetType, it.id) && (in.Wanted != WantEdit || d.CanEdit(ctx, user, it.targetType, it.id)) {
		return nil, false, ErrHasAccess
	}
	return d.record(ctx, Request{
		TargetType: it.targetType, TargetID: it.id, RequesterID: user.UserID, RequesterEmail: user.Email,
		OwnerEmail: d.asked(it.Target), Message: in.Message, Wanted: in.Wanted,
	}, it.Target)
}

// record stores a request and tells who answers it.
func (d Deps) record(ctx context.Context, r Request, t Target) (req *Request, created bool, err error) {
	r.ID = uuid.NewString()
	r.ExpiresAt = time.Now().Add(time.Duration(d.settings(ctx).ExpireDays) * 24 * time.Hour)
	req, created, err = d.Store.Open(ctx, r)
	if err == nil && created && d.NotifyOwner != nil {
		d.NotifyOwner(ctx, req, t.Name, d.asks(t))
	}
	return req, created, err
}

// list handles GET /api/v1/portal/access-requests.
//
// @Summary      List access requests waiting on me
// @Description  Returns the pending requests for items the caller owns (#2090), and for files they may give access to now that they uploaded, that are in their own library or in the folder of a project they lead; every pending request for an administrator, those for the portal and its sections included (#3434). With target_type and target_id, one item's, for anybody who may give access to it. The caller's own requests are never among them: somebody else answers those. gone is an item deleted since: its request can only be declined. At most 200 are listed, the newest first; total counts all of them.
// @Tags         Access requests
// @Produce      json
// @Param        target_type  query  string  false  "asset, collection, prompt, resource, portal or section"
// @Param        target_id    query  string  false  "Item id"
// @Success      200  {object}  RequestList
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/access-requests [get]
func (h *handler) list(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, errAuth)
		return
	}
	q := r.URL.Query()
	f, err := h.d.waitingOn(r.Context(), user)
	if err != nil {
		fail(w, r, err)
		return
	}
	f.TargetType, f.TargetID, f.Limit = q.Get("target_type"), q.Get("target_id"), listMax
	if !f.All && f.TargetType != "" && f.TargetID != "" {
		f.All = h.d.MayGive(r.Context(), user, f.TargetType, f.TargetID)
	}
	reqs, total, err := h.d.Store.ListForOwner(r.Context(), f)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, RequestList{Requests: reqs, Total: total})
}

// waitingOn chooses the requests user answers: an administrator every one, and
// anybody else those that wait on them.
func (d Deps) waitingOn(ctx context.Context, user *access.User) (f ListFilter, err error) {
	if d.IsAdmin != nil && d.IsAdmin(user) {
		return ListFilter{Owner: user.Email, OwnerID: user.UserID, All: true}, nil
	}
	return d.asOwner(ctx, user)
}

// asOwner chooses the requests that wait on user by name.
func (d Deps) asOwner(ctx context.Context, user *access.User) (f ListFilter, err error) {
	f = ListFilter{Owner: user.Email, OwnerID: user.UserID}
	if d.Files != nil {
		if f.Files, err = d.Files(ctx, user); err != nil {
			return f, fmt.Errorf("reading the files a person is asked about: %w", err)
		}
	}
	return f, nil
}

// readRequest reads the optional body of a request for access, writing 400
// for one that is malformed or too long.
func readRequest(w http.ResponseWriter, r *http.Request) (in OpenRequest, ok bool) {
	if r.ContentLength != 0 && !decode(w, r, &in) {
		return in, false
	}
	if in.Wanted == "" {
		in.Wanted = WantView
	}
	var err error
	if in.Message, err = CleanMessage(in.Message); err == nil && in.Wanted != WantView && in.Wanted != WantEdit {
		err = errors.New("wanted is viewer to look or editor to change")
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return in, false
	}
	return in, true
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return false
	}
	return true
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	reqlog.Failed(r, "access requests", err)
	httpjson.WriteError(w, http.StatusInternalServerError, "access requests are unavailable")
}
