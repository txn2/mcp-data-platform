// Package undo keeps what a change replaced for a few minutes, so the person
// who made it can take it back (#3584). It is for a change whose opposite the
// page cannot send itself: a decision, a delete, a change to many items that
// each had another value before.
//
// A kind of change names the route that makes it, who may take it back and how
// it is restored. The step is taken back once, by the person who made it, within
// Window, while they still pass what guards that route and may do now what
// taking it back does. A restore that finds the thing changed since refuses with
// ErrChanged and changes nothing.
package undo

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

// Window is how long a change can be taken back.
const Window = 10 * time.Minute

// Path is the route that takes a change back.
const Path = "/api/v1/portal/undo/{id}"

// What a restore refuses with.
var (
	// ErrChanged is for a thing somebody changed since.
	ErrChanged = errors.New("this was changed since, so it stays as it is now")
	// ErrNotThere is for a step that is not the caller's, was used, or is over.
	ErrNotThere = errors.New("this can no longer be undone")
	// ErrNotAllowed is for a person who may not do now what the step does.
	// Nothing changes, and the step can be taken back once they may again.
	ErrNotAllowed = errors.New("you are not allowed to do this any more, so it stays as it is now")
)

// PartError is for a step of many items of which only some were put back.
type PartError struct {
	// Left is how many items were not put back.
	Left int
	// Again is set when some failed for a reason that passes, so the step can
	// be taken back again for them.
	Again bool
	// Rest replaces what the step holds when it can be taken back again, so
	// that only the items left are tried. Nil keeps the step as it is.
	Rest any
}

func (e *PartError) Error() string { return fmt.Sprintf("%d items were not put back", e.Left) }

// refusal is an error that says, to the person, why a change is not made now.
type refusal interface {
	error
	Refusal() string
}

// Step is one change as it can be taken back.
type Step struct {
	Kind, Subject string
	// By is who made the change: only they can take it back.
	By string
	// Before is what the kind's restore needs. Never a secret: it is stored as
	// it is.
	Before any
}

// Ticket goes to the person with the answer to their change.
type Ticket struct {
	ID    string    `json:"id" example:"5QYV0K3MZ1"`
	Until time.Time `json:"until"`
}

// May decides whether by, who made the change and is signed in, may do now what
// taking the step back does. It answers ErrNotAllowed when they may not, and
// it is asked before anything is restored.
type May func(ctx context.Context, by, subject string, before json.RawMessage) error

// Door is what guards the route that makes a change of a kind. The request that
// asks for the change to be taken back has to pass it too, before the kind's own
// check is asked, so whoever may not make the change any more cannot take it
// back either: without a persona, with the area switched off, or without the
// tool the change needs.
type Door struct {
	// method and path are the route's, for one behind the portal's gate.
	method, path string
	// gate guards a route that is not behind the portal's gate.
	gate http.Handler
	open bool
}

// Route is the door of a change that a portal route makes, such as
// Route("POST", "/api/v1/portal/sites/{site}/files/move").
func Route(method, path string) Door { return Door{method: method, path: path} }

// Behind is the door of a change whose routes are behind wrap, such as the
// sign-in of the administrators.
func Behind(wrap func(http.Handler) http.Handler) Door { return Door{gate: wrap(inside)} }

// SignedIn is the door of a change that everybody who is signed in can make,
// also without a persona.
func SignedIn() Door { return Door{open: true} }

// named reports whether the door says what guards it.
func (d Door) named() bool { return d.open || d.gate != nil || d.method != "" && d.path != "" }

type insideKey struct{}

// inside goes on with what is behind a door, for a request that passed it.
var inside http.Handler = http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
	if then, ok := r.Context().Value(insideKey{}).(func(context.Context)); ok {
		then(r.Context())
	}
})

// through runs then with what the door put on the request, or answers
// ErrNotAllowed when the request does not pass it. portal guards the portal's
// routes.
func (d Door) through(ctx context.Context, portal http.Handler, then func(ctx context.Context) error) error {
	if d.open {
		return then(ctx)
	}
	asked, there := Request(ctx)
	gate := d.gate
	if gate == nil {
		gate = portal
	}
	if !there || gate == nil {
		return ErrNotAllowed
	}
	err := ErrNotAllowed
	r := asked.Clone(context.WithValue(ctx, insideKey{}, func(ctx context.Context) { err = then(ctx) }))
	r.Method, r.Body, r.ContentLength = http.MethodGet, http.NoBody, 0
	if d.gate == nil {
		r.Method, r.URL.Path, r.URL.RawPath = d.method, d.path, ""
	}
	gate.ServeHTTP(&unread{header: http.Header{}}, r)
	return err
}

// unread is an answer nobody reads.
type unread struct{ header http.Header }

// Header is where the route puts its headers.
func (u *unread) Header() http.Header { return u.header }

func (*unread) Write(b []byte) (int, error) { return len(b), nil }

// WriteHeader takes the status and leaves it.
func (*unread) WriteHeader(int) {}

// TheirOwn is the check of a kind whose restore reaches only what belongs to
// by, such as their notifications. That they made the change is known.
func TheirOwn(_ context.Context, by, _ string, _ json.RawMessage) error {
	if by == "" {
		return ErrNotAllowed
	}
	return nil
}

// Restore puts back what a step replaced. by is who asks, the one who made the
// change, and the kind's May has let them.
type Restore func(ctx context.Context, by, subject string, before json.RawMessage) error

// Execer is the database, or the transaction of the change itself.
type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// Steps stores the steps and knows how each kind is restored.
type Steps struct {
	db    *sql.DB
	kinds map[string]way
	// portal guards the portal's routes, and record writes the audit log. Mount
	// gives both.
	portal http.Handler
	record Record
}

// way is what guards the route of a kind, who may take one back, and how.
type way struct {
	door    Door
	may     May
	restore Restore
}

// New returns the steps over db.
func New(db *sql.DB) *Steps { return &Steps{db: db, kinds: map[string]way{}} }

// Register names what guards the route that makes a change of a kind, who may
// take one back and how it is restored. It is called while the server is put
// together, before any request, so a kind that lacks one of them, or that is
// there already, stops the start.
func (s *Steps) Register(kind string, door Door, may May, restore Restore) {
	if !door.named() || may == nil || restore == nil {
		panic(fmt.Sprintf("undo: %q needs the route that makes it, a check of who may take it back, and a restore", kind))
	}
	if _, there := s.kinds[kind]; there {
		panic(fmt.Sprintf("undo: %q is registered twice", kind))
	}
	s.kinds[kind] = way{door: door, may: may, restore: restore}
}

// Kinds are the kinds that can be taken back.
func (s *Steps) Kinds() []string { return slices.Sorted(maps.Keys(s.kinds)) }

// Keep stores a step, in the change's own transaction when on is one.
func (s *Steps) Keep(ctx context.Context, on Execer, step Step) (*Ticket, error) {
	if _, ok := s.kinds[step.Kind]; !ok {
		return nil, fmt.Errorf("undo: nothing restores a %q", step.Kind)
	}
	before, err := json.Marshal(step.Before)
	if err != nil {
		return nil, fmt.Errorf("undo: encoding what was before: %w", err)
	}
	t := &Ticket{ID: rand.Text(), Until: time.Now().UTC().Add(Window)}
	if _, err := on.ExecContext(ctx, `WITH over AS (DELETE FROM undo_steps WHERE expires_at < NOW())
		INSERT INTO undo_steps (id, kind, subject, made_by, before, expires_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		t.ID, step.Kind, step.Subject, strings.ToLower(step.By), before, t.Until); err != nil {
		return nil, fmt.Errorf("undo: keeping the step: %w", err)
	}
	return t, nil
}

const (
	readSQL = `SELECT kind, subject, before FROM undo_steps
		WHERE id = $1 AND made_by = $2 AND used_at IS NULL AND expires_at > NOW()`
	// useSQL marks the step before it is restored, so of two requests one
	// restores it.
	useSQL = `UPDATE undo_steps SET used_at = NOW()
		WHERE id = $1 AND made_by = $2 AND used_at IS NULL AND expires_at > NOW()`
	ofSQL = `SELECT id FROM undo_steps WHERE kind = $1 AND subject = $2 AND made_by = $3
		AND used_at IS NULL AND expires_at > NOW() ORDER BY expires_at DESC LIMIT 1`
	freeSQL = `UPDATE undo_steps SET used_at = NULL, before = COALESCE($2::jsonb, before) WHERE id = $1`
)

// Of is the id of the last step by made of kind on subject that can still be
// taken back, ErrNotThere when there is none.
func (s *Steps) Of(ctx context.Context, kind, subject, by string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, ofSQL, kind, subject, strings.ToLower(by)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotThere
	}
	if err != nil {
		return "", fmt.Errorf("undo: finding the step: %w", err)
	}
	return id, nil
}

// Taken is a try to take a change back, as the audit log has it.
type Taken struct {
	By, Kind, Subject string
	// Admin is set for a change whose routes are not the portal's own.
	Admin bool
	// Left is how many items of a change to many were not put back.
	Left int
	// Err is why it was refused, in the words the person was given.
	Err error
}

// Record writes a try to the audit log.
type Record func(ctx context.Context, t Taken)

type recordedKey struct{}

// Recorded says that a restore wrote its own entry to the audit log, so that
// there is no second one.
func Recorded(ctx context.Context) {
	if done, ok := ctx.Value(recordedKey{}).(*atomic.Bool); ok {
		done.Store(true)
	}
}

// Take takes a change back for by, when they may do so now, and records it.
func (s *Steps) Take(ctx context.Context, id, by string) error {
	var kind, subject string
	var before []byte
	err := s.db.QueryRowContext(ctx, readSQL, id, strings.ToLower(by)).Scan(&kind, &subject, &before)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotThere
	}
	if err != nil {
		return fmt.Errorf("undo: reading the step: %w", err)
	}
	how, ok := s.kinds[kind]
	if !ok {
		return ErrNotThere
	}
	var recorded atomic.Bool
	ctx = context.WithValue(ctx, recordedKey{}, &recorded)
	err = how.door.through(ctx, s.portal, func(ctx context.Context) error {
		if err := how.may(ctx, by, subject, before); err != nil {
			return err
		}
		return s.use(ctx, id, by, func() error { return how.restore(ctx, by, subject, before) })
	})
	if s.record != nil && !recorded.Load() {
		s.record(context.WithoutCancel(ctx), taken(Taken{By: by, Kind: kind, Subject: subject, Admin: how.door.gate != nil}, err))
	}
	return err
}

// taken is t with what became of it.
func taken(t Taken, err error) Taken {
	if part, ok := errors.AsType[*PartError](err); ok {
		t.Left = part.Left
		return t
	}
	if err != nil {
		_, words := said(err)
		t.Err = errors.New(words)
	}
	return t
}

// use marks a step as used and restores it, and frees it again when nothing
// was changed.
func (s *Steps) use(ctx context.Context, id, by string, restore func() error) error {
	res, err := s.db.ExecContext(ctx, useSQL, id, strings.ToLower(by))
	if err != nil {
		return fmt.Errorf("undo: using the step: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return ErrNotThere
	}
	err = restore()
	if !usable(err) {
		return err
	}
	if notFreed := s.free(context.WithoutCancel(ctx), id, err); notFreed != nil {
		return fmt.Errorf("undo: restoring: %w: %w", err, notFreed)
	}
	return err
}

// free lets a step be taken back again, for what err says is left of it.
func (s *Steps) free(ctx context.Context, id string, err error) error {
	var rest sql.NullString
	var part *PartError
	if errors.As(err, &part) && part.Rest != nil {
		left, err := json.Marshal(part.Rest)
		if err != nil {
			return fmt.Errorf("undo: encoding what is left: %w", err)
		}
		rest = sql.NullString{String: string(left), Valid: true}
	}
	if _, err := s.db.ExecContext(ctx, freeSQL, id, rest); err != nil {
		return fmt.Errorf("undo: keeping the step for later: %w", err)
	}
	return nil
}

// usable reports whether a step can be taken back again after its restore
// answered err: it failed and changed nothing, or left some items for later.
func usable(err error) bool {
	if part, ok := errors.AsType[*PartError](err); ok {
		return part.Again
	}
	return err != nil && !errors.Is(err, ErrChanged)
}

type requestKey struct{}

// Request is the request that asked for the step on ctx to be taken back, for
// a restore that goes through routes and asks them as the same caller. It has
// ctx, on which the route's gate put the caller's persona.
func Request(ctx context.Context) (*http.Request, bool) {
	r, ok := ctx.Value(requestKey{}).(*http.Request)
	if !ok {
		return nil, false
	}
	return r.WithContext(ctx), true
}

// Portal is what the route is mounted with.
type Portal struct {
	// SignedIn is the portal's authentication. Gate comes after it on every
	// route of the portal and asks what the caller's persona allows; here it is
	// asked about the route that makes the change.
	SignedIn, Gate func(http.Handler) http.Handler
	// Who names the caller, empty when nobody is signed in.
	Who func(*http.Request) string
	// Record writes the audit log, nil for none.
	Record Record
}

// Mount serves the route.
func (s *Steps) Mount(mux *http.ServeMux, p Portal) {
	s.portal, s.record = p.Gate(inside), p.Record
	mux.Handle("POST "+Path, p.SignedIn(s.handler(p.Who)))
}

// Answer is what became of a step.
type Answer struct {
	Status string `json:"status" example:"ok"`
	// NotRestored is how many items stay as they are now, left out when all
	// were put back.
	NotRestored int `json:"not_restored,omitempty" example:"3"`
	// Again is true when the same id can be sent again for them.
	Again bool `json:"again,omitempty"`
}

// handler answers POST Path.
//
// @Summary      Take back a change
// @Description  Undoes a change its answer gave an undo id for. Only the person who made it can, once, within 10 minutes, and only while they may still make that change and do what taking it back does, with the same persona, area and tool the change needs: otherwise it answers 403, nothing changes and the id stays good until its time is over. A thing somebody changed since is left as it is, with 409, and so is one that a rule keeps, such as the last administrator: the answer says which. not_restored counts the items of a change to many that stay as they are now, and again says that the same id can be sent once more for them. The audit log records it, a refusal included.
// @Tags         Undo
// @Produce      json
// @Param        id  path  string  true  "The undo id of the change"
// @Success      200  {object}  Answer
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      409  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/undo/{id} [post]
func (s *Steps) handler(who func(*http.Request) string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		by := who(r)
		if by == "" {
			httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		answer(w, r, s.Take(context.WithValue(r.Context(), requestKey{}, r), r.PathValue("id"), by))
	}
}

func answer(w http.ResponseWriter, r *http.Request, err error) {
	if err == nil {
		httpjson.WriteJSON(w, http.StatusOK, Answer{Status: "ok"})
		return
	}
	if part, ok := errors.AsType[*PartError](err); ok {
		httpjson.WriteJSON(w, http.StatusOK, Answer{Status: "ok", NotRestored: part.Left, Again: part.Again})
		return
	}
	status, words := said(err)
	if status == http.StatusInternalServerError {
		reqlog.Failed(r, "undo failed", err)
	}
	httpjson.WriteError(w, status, words)
}

// said is the answer to a refusal or a failure, in words for the person.
func said(err error) (status int, words string) {
	var refused refusal
	switch {
	case errors.Is(err, ErrNotAllowed):
		return http.StatusForbidden, ErrNotAllowed.Error()
	case errors.Is(err, ErrNotThere):
		return http.StatusNotFound, ErrNotThere.Error()
	case errors.Is(err, ErrChanged):
		return http.StatusConflict, ErrChanged.Error()
	case errors.As(err, &refused):
		return http.StatusConflict, refused.Refusal()
	}
	return http.StatusInternalServerError, "it could not be undone; it is as it was before you tried"
}
