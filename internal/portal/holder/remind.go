package holder

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/bgloop"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
)

// Reminded is what came of a reminder.
type Reminded struct {
	// People are who was reminded.
	People []string `json:"people" example:"dana@example.com"`
	// Again is when the same people can be reminded of the request again,
	// whoever asks: once in 24 hours.
	Again time.Time `json:"again_at"`
}

// remind reminds whom the request waits on.
func (s *Service) remind(a *asked) (*Reminded, error) {
	on, _ := a.req.Asked.Waits()
	switch {
	case len(on.People) == 0:
		return nil, refuse(http.StatusConflict, "This request waits on nobody by name. Take it, or hand it to somebody.")
	case on.Is(a.me.Email):
		return nil, refuse(http.StatusConflict, "This request waits on you.")
	case s.Tell == nil:
		return nil, refuse(http.StatusConflict, "Notifications are off on this platform, so nobody can be reminded.")
	}
	ctx := a.r.Context()
	n, err := s.notice(ctx, a.kind, a.req.ID)
	if err != nil {
		return nil, err
	}
	n.By = a.me.Email
	out := &Reminded{People: []string{}, Again: time.Now().Add(holding.Every).UTC().Truncate(time.Second)}
	early := ""
	for _, n.To = range on.People {
		sent, claimed, err := s.once(ctx, a.kindName, n, func() (bool, error) { return s.Store.Remind(ctx, a.kindName, n.ID, n.To, n.By) })
		if err != nil {
			return nil, err
		}
		if !claimed {
			early = n.To
		}
		if sent {
			out.People = append(out.People, n.To)
		}
	}
	if len(out.People) == 0 {
		return nil, s.nobodyReminded(a, on.People, early)
	}
	return out, nil
}

// Notice is one notice about a request, to To. By is empty for the platform's.
type Notice struct {
	To, By, ID, Title, Path, Note string
}

// Teller sends the notices, and reports whether one reached the person's Inbox.
type Teller interface {
	Handed(ctx context.Context, n Notice) bool
	Reminder(ctx context.Context, n Notice) bool
	// Unhanded drops what Handed sent about the request and has not gone out
	// yet.
	Unhanded(ctx context.Context, id string)
}

// notice is a notice about a request, as yet to nobody.
func (*Service) notice(ctx context.Context, k Kind, id string) (Notice, error) {
	title, path, err := k.Say(ctx, id)
	if err != nil {
		return Notice{}, fmt.Errorf("reading what a request asks: %w", err)
	}
	return Notice{ID: id, Title: title, Path: path}, nil
}

// once sends the reminder n when claim is the caller's, and gives the claim up
// when nothing reached the person's Inbox, so that a later one can.
func (s *Service) once(ctx context.Context, kind string, n Notice, claim func() (bool, error)) (sent, claimed bool, err error) {
	if claimed, err = claim(); err != nil || !claimed {
		if err != nil {
			err = fmt.Errorf("reminding a person: %w", err)
		}
		return false, claimed, err
	}
	if s.Tell.Reminder(ctx, n) {
		return true, true, nil
	}
	if err := s.Store.Forget(ctx, kind, n.ID, n.To, n.By == ""); err != nil {
		return false, true, fmt.Errorf("reminding a person: %w", err)
	}
	return false, true, nil
}

// nobodyReminded says why a reminder reached nobody.
func (s *Service) nobodyReminded(a *asked, people []string, early string) error {
	names, err := s.People(a.r.Context())
	if err != nil {
		return fmt.Errorf("reading who a request waits on: %w", err)
	}
	if early == "" {
		return refuse(http.StatusConflict, "%s cannot be notified now.", said(names, people[0]))
	}
	if err := a.read(a.req.ID); err != nil {
		return err
	}
	if a.req.Ended != "" {
		return refuse(http.StatusConflict, "%s", a.req.Ended)
	}
	last := a.req.Asked.State.Reminded[strings.ToLower(early)]
	return refuse(http.StatusTooManyRequests, "%s was already reminded. A person is reminded of a request once in 24 hours, so the next reminder can be sent at %s.",
		said(names, early), last.Add(holding.Every).UTC().Format("15:04 UTC on January 2"))
}

// RemindDue reminds everybody a request has waited on for the period of
// Settings > Approvals, once for each request and person, whichever replica
// gets to it first. A request of the group is nobody's, and nobody is reminded
// of it. One that fails keeps nobody else from being reminded: the errors are
// answered together.
func (s *Service) RemindDue(ctx context.Context) error {
	days := s.days(ctx).Remind
	if days <= 0 || s.Tell == nil {
		return nil
	}
	due := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	var failed []error
	for _, name := range s.names() {
		failed = append(failed, s.remindKind(ctx, name, due)...)
	}
	if err := errors.Join(failed...); err != nil {
		return fmt.Errorf("reminding people of requests: %w", err)
	}
	return nil
}

// remindKind is RemindDue for the requests of one kind. Being stopped ends it.
func (s *Service) remindKind(ctx context.Context, name string, due time.Time) (failed []error) {
	k, err := s.kind(name)
	if err != nil {
		return []error{err}
	}
	all, err := k.Pending(ctx)
	if err != nil {
		return []error{fmt.Errorf("reading the requests that wait (%s): %w", name, err)}
	}
	for i := range all {
		if ctx.Err() != nil {
			break
		}
		for _, err := range s.remindOf(ctx, name, k, &all[i], due) {
			failed = append(failed, fmt.Errorf("request %s (%s): %w", all[i].ID, name, err))
		}
	}
	return failed
}

// names are the kinds, in order.
func (s *Service) names() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.kinds))
	for name := range s.kinds {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// remindOf reminds everybody r has waited on since due or before.
func (s *Service) remindOf(ctx context.Context, name string, k Kind, r *Request, due time.Time) (failed []error) {
	on, since := r.Asked.Waits()
	if len(on.People) == 0 || since.After(due) {
		return nil
	}
	n, err := s.notice(ctx, k, r.ID)
	if err != nil {
		return []error{err}
	}
	for _, n.To = range on.People {
		if _, _, err := s.once(ctx, name, n, func() (bool, error) { return s.Store.RemindOnce(ctx, name, n.ID, n.To) }); err != nil {
			failed = append(failed, err)
		}
	}
	return failed
}

// checkEvery is how often requests that waited long enough are looked for.
const checkEvery = time.Hour

// StartReminders looks for due reminders every so often, checkEvery for 0, and
// returns what stops it.
func (s *Service) StartReminders(ctx context.Context, every time.Duration) (stop func()) {
	if s == nil {
		return func() {}
	}
	if every <= 0 {
		every = checkEvery
	}
	ctx, cancel := context.WithCancel(ctx)
	var done sync.WaitGroup
	done.Go(func() {
		bgloop.Run(ctx, bgloop.Loop{Name: bgloop.NameRequestReminders, Every: every, Body: func(ctx context.Context) error {
			err := s.RemindDue(ctx)
			if err != nil && ctx.Err() == nil {
				slog.WarnContext(ctx, "people were not reminded of the requests that wait on them",
					"error", logsan.SanitizeForLog(strings.ReplaceAll(err.Error(), "\n", "; ")))
			}
			return err
		}})
	})
	return func() {
		cancel()
		done.Wait()
	}
}
