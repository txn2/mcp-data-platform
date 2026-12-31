// Package holder is whose a waiting request is by hand (#3710): somebody takes
// it, hands it to another person, puts it back or reminds whom it waits on,
// through one service with one rule for every kind of request.
//
// The rule: whoever may decide a request may do all of it, a request is handed
// only to somebody who may decide it, and an agent does none of it, since what
// an agent does for a person is not that person's decision. None of it decides
// anything: who may decide is each kind's own, asked again when they do.
//
// The kinds a person decides by a rule they share with others are requests for
// approval and requests for access. Feedback, a mention and a fix to confirm
// are written to one person, and nobody else can answer for them.
//
// A caller who may not read a request is told what they would be told of one
// that does not exist, before anything else is said.
package holder

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/waiting"
	"github.com/txn2/mcp-data-platform/internal/selfcall"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Request is a request of one kind, as far as whose it is.
type Request struct {
	ID string
	// Ended says how it ended, "" while it waits.
	Ended string
	// MayDecide is whether whoever opened it may decide it.
	MayDecide bool
	Asked     holding.Asked
}

// Kind is one kind of request that somebody can take.
type Kind interface {
	// Open is the request with the id as the caller of r may read it, and
	// ErrNotFound for any other.
	Open(r *http.Request, id string) (*Request, error)
	// Pending is every request that waits.
	Pending(ctx context.Context) ([]Request, error)
	// Say is what a request asks for, and the portal path it is answered at.
	Say(ctx context.Context, id string) (title, path string, err error)
}

// ErrNotFound is a request the caller may not read, or none.
var ErrNotFound = errors.New("not found")

// refusedError is a change that is refused, with the status it is answered with.
type refusedError struct {
	status int
	msg    string
}

func (e *refusedError) Error() string { return e.msg }

func refuse(status int, format string, args ...any) error {
	return &refusedError{status: status, msg: fmt.Sprintf(format, args...)}
}

// Store keeps the changes (holding.Store).
type Store interface {
	Change(ctx context.Context, kind, id string, seq int, c holding.Change) (bool, error)
	History(ctx context.Context, kind, id string) ([]holding.Change, error)
	Remind(ctx context.Context, kind, id, person, by string) (bool, error)
	RemindOnce(ctx context.Context, kind, id, person string) (bool, error)
	Forget(ctx context.Context, kind, id, person string, once bool) error
}

// Person is somebody of the directory.
type Person struct {
	Name string
	// External is a person of an external persona, who opens no request that
	// is not their own.
	External bool
}

// Service changes whose a request is.
type Service struct {
	Store Store
	// People is the directory, by address in lower case.
	People func(ctx context.Context) (map[string]Person, error)
	// Tell is nil on a deployment that sends no notices.
	Tell Teller
	// Audit is nil when the platform keeps no audit log, and PersonaName names
	// the persona of a person with these roles.
	Audit       middleware.AuditLogger
	PersonaName func(roles []string) string
	// Days are the periods of Settings > Approvals.
	Days func(ctx context.Context) holding.Days

	mu    sync.RWMutex
	kinds map[string]Kind
}

// Add adds a kind. Kinds are added as the features that own them are wired. A
// nil Service adds nothing.
func (s *Service) Add(name string, k Kind) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kinds == nil {
		s.kinds = map[string]Kind{}
	}
	s.kinds[name] = k
}

func (s *Service) kind(name string) (Kind, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if k, ok := s.kinds[name]; ok {
		return k, nil
	}
	if slices.Contains([]string{waiting.KindFeedback, waiting.KindMention, waiting.KindValidation}, name) {
		return nil, refuse(http.StatusUnprocessableEntity, "Only the person it is written to can answer it, so nobody can take it or hand it over.")
	}
	return nil, ErrNotFound
}

// asked is one request to the service.
type asked struct {
	r        *http.Request
	kindName string
	kind     Kind
	me       *access.User
	req      *Request
}

func (s *Service) open(r *http.Request, me *access.User, kind, id string) (*asked, error) {
	k, err := s.kind(kind)
	if err != nil {
		return nil, err
	}
	a := &asked{r: r, kindName: kind, kind: k, me: me}
	if err := a.read(id); err != nil {
		return nil, err
	}
	return a, nil
}

func (a *asked) read(id string) (err error) {
	if a.req, err = a.kind.Open(a.r, id); err != nil {
		return fmt.Errorf("opening a request: %w", err)
	}
	return nil
}

// AgentRefusal answers an agent that did with a waiting request what a person
// does: every such refusal is in these words, whatever the kind of request.
func AgentRefusal(does string) string {
	return "APPROVAL_REQUIRED: a person " + does + ", signed in, in the portal. Give them the link to the request."
}

// mayChange refuses whoever may not change whose the request is.
func (a *asked) mayChange() error {
	switch {
	case !a.req.MayDecide:
		return refuse(http.StatusForbidden, "Only somebody who may decide this request can do this.")
	case selfcall.ByTool(a.r.Context()):
		return refuse(http.StatusConflict, "%s", AgentRefusal("says whose a request is"))
	case a.req.Ended != "":
		return refuse(http.StatusConflict, "%s", a.req.Ended)
	}
	return nil
}

const maxNote = 500

// change is what in asks for: taking the request, which handing it to oneself
// is too, or handing it to somebody.
func (a *asked) change(in Hold) holding.Change {
	me, to := strings.ToLower(a.me.Email), strings.ToLower(strings.TrimSpace(in.Person))
	if to == "" || to == me {
		return holding.Change{What: holding.ChangeTaken, Holder: me, By: a.me.Email}
	}
	return holding.Change{What: holding.ChangeHanded, Holder: to, Note: strings.TrimSpace(in.Note), By: a.me.Email}
}

// hold takes the request for the caller, or hands it to somebody. Taking what
// is already theirs changes nothing.
func (s *Service) hold(a *asked, in Hold) (told bool, err error) {
	ctx, c := a.r.Context(), a.change(in)
	switch {
	case utf8.RuneCountInString(c.Note) > maxNote:
		return false, refuse(http.StatusBadRequest, "The message is longer than %d characters.", maxNote)
	case c.What == holding.ChangeTaken && strings.EqualFold(a.req.Asked.HeldBy(), c.Holder):
		return false, nil
	}
	people, err := s.People(ctx)
	if err != nil {
		return false, fmt.Errorf("reading who can decide a request: %w", err)
	}
	if err := a.mayHold(people, c.Holder, in.HeldBy); err != nil {
		return false, err
	}
	if err := s.save(a, people, c); err != nil {
		return false, err
	}
	return c.What == holding.ChangeHanded && s.tell(ctx, a, c), nil
}

// mayHold refuses giving the request to somebody who cannot decide it, and a
// change made without seeing who has it now.
func (a *asked) mayHold(people map[string]Person, to, seen string) error {
	if !a.req.Asked.May(to) || people[to].External {
		return refuse(http.StatusUnprocessableEntity, "%s cannot decide this request. Choose somebody who can.", said(people, to))
	}
	if held := a.req.Asked.HeldBy(); !strings.EqualFold(held, strings.TrimSpace(seen)) || strings.EqualFold(held, to) {
		return faster(people, held)
	}
	return nil
}

// save records c, unless somebody was faster. Whoever was handed the request
// before has it no longer, and a notice that says so is not sent any more.
func (s *Service) save(a *asked, people map[string]Person, c holding.Change) error {
	made, err := s.Store.Change(a.r.Context(), a.kindName, a.req.ID, a.req.Asked.State.Seq, c)
	if err != nil {
		return fmt.Errorf("saving who has a request: %w", err)
	}
	if !made {
		return changed(a, people)
	}
	if s.Tell != nil {
		s.Tell.Unhanded(a.r.Context(), a.req.ID)
	}
	return nil
}

// faster says that somebody else changed whose the request is.
func faster(people map[string]Person, held string) error {
	if held == "" {
		return refuse(http.StatusConflict, "This request was put back since you opened it. Take it again if you still want it.")
	}
	return refuse(http.StatusConflict, "%s has this request now.", said(people, held))
}

// changed says why a change was not made: somebody was faster, or the request
// ended.
func changed(a *asked, people map[string]Person) error {
	if err := a.read(a.req.ID); err != nil {
		return err
	}
	if a.req.Ended != "" {
		return refuse(http.StatusConflict, "%s", a.req.Ended)
	}
	return faster(people, a.req.Asked.HeldBy())
}

func (s *Service) tell(ctx context.Context, a *asked, c holding.Change) bool {
	title, path, err := a.kind.Say(ctx, a.req.ID)
	if err != nil || s.Tell == nil {
		return false
	}
	return s.Tell.Handed(ctx, Notice{To: c.Holder, By: c.By, ID: a.req.ID, Title: title, Path: path, Note: c.Note})
}

// putBack returns the caller's request to the group.
func (s *Service) putBack(a *asked) error {
	people, err := s.People(a.r.Context())
	if err != nil {
		return fmt.Errorf("reading who has a request: %w", err)
	}
	switch held := a.req.Asked.HeldBy(); {
	case held == "":
		return refuse(http.StatusConflict, "Nobody took this request, so there is nothing to put back.")
	case !strings.EqualFold(held, a.me.Email):
		return refuse(http.StatusConflict, "%s has this request, and only they can put it back. You can take it.", said(people, held))
	}
	return s.save(a, people, holding.Change{What: holding.ChangePutBack, By: a.me.Email})
}

// said is a person as a sentence names them.
func said(people map[string]Person, email string) string {
	return user.Shown(people[strings.ToLower(email)].Name, email)
}

func (s *Service) days(ctx context.Context) holding.Days {
	if s.Days == nil {
		return holding.Days{Remind: holding.DefaultRemindDays, Show: holding.DefaultShowDays}
	}
	return s.Days(ctx)
}
