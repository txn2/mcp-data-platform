package whadmin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/siteaddr"
	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whtable"
)

// SetEnabled turns a source on or off and leaves its settings alone (#3490).
// Turning one on makes the checks a save makes: its mailbox opens, its
// database can be read, and a mailbox that checks its senders knows its
// server's name. Turning one off is always possible, and ends a re-read of its
// mailbox.
func (s *Service) SetEnabled(ctx context.Context, name string, on bool) (whsource.Source, error) {
	cur, err := s.deps.Sources.Get(ctx, name)
	if err != nil {
		return whsource.Source{}, err
	}
	next := cur.WithDefaults()
	next.Enabled = on
	if on && !cur.Enabled {
		if err := s.checkOn(ctx, next); err != nil {
			return whsource.Source{}, err
		}
	}
	if next.UpdatedAt, err = s.deps.Sources.SetEnabled(ctx, name, on); err != nil {
		return whsource.Source{}, err
	}
	s.deps.Changed()
	if !on {
		s.endReread(ctx, next)
	}
	return next, nil
}

func (s *Service) endReread(ctx context.Context, src whsource.Source) {
	if !src.IsIMAP() || s.deps.Mailbox == nil {
		return
	}
	if _, err := s.deps.Mailbox.StopReread(ctx, src.Name); err != nil && !errors.Is(err, whimap.ErrNoReread) {
		s.warn("stopping the re-read of a source that was turned off", src.Name, err)
	}
}

func (s *Service) checkOn(ctx context.Context, src whsource.Source) error {
	if err := whsource.Validate(src); err != nil {
		return err
	}
	return s.checkInput(ctx, src)
}

// ErrEnterAgain refuses to use a stored password with another mail server,
// other trusted certificates or another account than it was entered for (#3492).
var ErrEnterAgain = whsource.Refusal("the mail server, the certificates it is trusted by or the account changed, so enter the password again: the stored one is only used with those it was entered for")

// keepPassword settles a save that brings no password for a mailbox whose
// server or account changed. The stored one is not used there: an
// administrator enters it again, and one another person entered is dropped, so
// the source is off until that person enters it for the new mailbox.
func keepPassword(cur whsource.Source, next *whsource.Source, entered bool) error {
	if entered || !cur.IsIMAP() || cur.Auth.Secret == "" || SameMailbox(cur, *next) {
		return nil
	}
	if next.Auth.SecretSetter == "" {
		return ErrEnterAgain
	}
	next.Auth.Secret, next.Auth.PreviousSecret, next.Auth.PreviousUntil = "", "", time.Time{}
	next.Auth.SecretSetBy, next.Auth.SecretSetAt = "", time.Time{}
	next.Enabled = false
	if m := next.Config.IMAP; !sameServer(cur, *next) && m != nil && m.TrustedAuthServID == cur.Config.IMAP.TrustedAuthServID {
		// The name is the old server's, and is read again with the password.
		moved := *m
		moved.TrustedAuthServID = ""
		next.Config.IMAP = &moved
	}
	return nil
}

// SameMailbox reports whether the password stored for the mailbox source was
// may be used for the source to, in a save and in a try alike: both sign in at
// the same server as the same account, and to trusts no certificate that was
// did not.
func SameMailbox(was, to whsource.Source) bool {
	return sameServer(was, to) && strings.TrimSpace(was.Auth.Username) == strings.TrimSpace(to.Auth.Username)
}

func sameServer(was, to whsource.Source) bool {
	x, y := was.WithDefaults().Config.IMAP, to.WithDefaults().Config.IMAP
	if x == nil || y == nil || siteaddr.Host(x.Host) != siteaddr.Host(y.Host) || x.Port != y.Port {
		return false
	}
	ca := strings.TrimSpace(y.TLSCABundlePEM)
	return ca == "" || ca == strings.TrimSpace(x.TLSCABundlePEM)
}

// lookTimeout bounds the sign-in that reads the server's name after a person
// entered a mailbox's password: they wait for the answer.
const lookTimeout = 20 * time.Second

// findServerName signs in with the password just entered and keeps the name
// the mail server signs its checks with, when the source needs one and the
// mailbox leaves no doubt about it (#3492). A sign-in that fails changes
// nothing here: the check before the source is turned on says so.
func (s *Service) findServerName(ctx context.Context, src *whsource.Source) {
	m := src.Config.IMAP
	if s.deps.Mailbox == nil || m == nil || !m.NeedsServerName() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, lookTimeout)
	defer cancel()
	look, err := s.deps.Mailbox.Look(ctx, src.WithDefaults())
	if err != nil || !whimap.Certain(look.Server) {
		return
	}
	found := *m
	found.TrustedAuthServID = look.Server.Name
	src.Config.IMAP = &found
}

// EnableReminders sets how a person is written to. It is called while the
// server is put together, before any request.
func (s *Service) EnableReminders(send func(ctx context.Context, r Reminder) error) {
	s.deps.Remind = send
}

// remindGap is how long after a reminder the next one may go out.
const remindGap = time.Hour

// Reminder is what the person with a mailbox's password is told.
type Reminder struct {
	To, Source, Username, Host, By string
}

// The refusals of a reminder.
var (
	ErrNothingToRemind = whsource.Refusal("this source does not wait for a person to enter a password")
	ErrRemindedAlready = errors.New("this person was reminded less than an hour ago")
	ErrNoMessages      = whsource.Refusal("this platform cannot send messages to people")
)

// Remind writes to the person who has the password of a mailbox source that
// waits for it (#3495), at most once an hour whoever asks. It answers who was
// written to.
func (s *Service) Remind(ctx context.Context, name, by string) (string, error) {
	src, err := s.deps.Sources.Get(ctx, name)
	if err != nil {
		return "", err
	}
	src = src.WithDefaults()
	switch {
	case !src.WaitsForPassword() || src.Auth.SecretSetter == "" || src.Config.IMAP == nil:
		return "", ErrNothingToRemind
	case s.deps.Remind == nil:
		return "", ErrNoMessages
	}
	ok, err := s.deps.Sources.Reminded(ctx, name, s.deps.Now(), remindGap)
	if err != nil {
		return "", fmt.Errorf("recording the reminder: %w", err)
	}
	if !ok {
		return "", ErrRemindedAlready
	}
	to := src.Auth.SecretSetter
	if err := s.deps.Remind(ctx, Reminder{To: to, Source: name, Username: src.Auth.Username, Host: src.Config.IMAP.Host, By: by}); err != nil {
		s.warn("reminding the person with a mailbox's password", name, err)
		if again := s.deps.Sources.NotReminded(context.WithoutCancel(ctx), name); again != nil {
			s.warn("taking back a reminder", name, again)
		}
		return "", fmt.Errorf("sending the reminder: %w", err)
	}
	return to, nil
}

// LastReminded is when the person with a source's password was last reminded,
// the zero time when never.
func (s *Service) LastReminded(ctx context.Context, name string) (time.Time, error) {
	at, err := s.deps.Sources.LastReminded(ctx, name)
	if err != nil {
		return time.Time{}, fmt.Errorf("reading the reminder of %s: %w", logsan.SanitizeForLog(name), err)
	}
	return at, nil
}

// StopReread ends a source's re-read (#3495).
func (s *Service) StopReread(ctx context.Context, name string) (whimap.Reread, error) {
	if _, err := s.deps.Sources.Get(ctx, name); err != nil {
		return whimap.Reread{}, err
	}
	if s.deps.Mailbox == nil {
		return whimap.Reread{}, whimap.ErrNoReread
	}
	r, err := s.deps.Mailbox.StopReread(ctx, name)
	if err != nil {
		return whimap.Reread{}, fmt.Errorf("stopping the re-read: %w", err)
	}
	return r, nil
}

// CountSince is how many messages a re-read of folder from since would read,
// refused as the re-read itself would be (#3495).
func (s *Service) CountSince(ctx context.Context, name string, req RereadRequest) (int, error) {
	src, err := s.deps.Sources.Get(ctx, name)
	if err != nil {
		return 0, err
	}
	src = src.WithDefaults()
	day, err := s.rereadable(src, req)
	if err != nil {
		return 0, err
	}
	if s.deps.Mailbox == nil {
		return 0, whsource.Refusal("this deployment has no mailbox input")
	}
	n, err := s.deps.Mailbox.CountSince(ctx, src, req.Folder, day)
	if errors.Is(err, whimap.ErrRefused) || errors.Is(err, whimap.ErrDown) {
		return 0, whsource.Refusal("%s", err.Error())
	}
	if err != nil {
		return 0, fmt.Errorf("counting the messages to re-read: %w", err)
	}
	return n, nil
}

// NameFree reports whether a new source could be called name on connection,
// and in a sentence why not (#3491). connection may be empty: then only the
// name and the other sources are compared.
func (s *Service) NameFree(ctx context.Context, name, connection string) (reason string, err error) {
	if why := whsource.NameRefused(name); why != "" {
		return why, nil
	}
	_, err = s.deps.Sources.Get(ctx, name)
	if err == nil {
		return "A source with this name already exists.", nil
	}
	if !errors.Is(err, whsource.ErrNotFound) {
		return "", fmt.Errorf("reading webhook sources: %w", err)
	}
	if connection == "" {
		return "", nil
	}
	tg, ok := s.targetOf(connection)
	if !ok {
		return "", nil
	}
	table := whsource.Source{Name: name}.TableName()
	holder, err := s.deps.Registrations.ByName(ctx, tg.Connection, tg.Catalog, tg.Schema, table)
	if err != nil {
		return "", fmt.Errorf("checking the table name: %w", err)
	}
	if holder != nil {
		return "The table " + holder.QualifiedName() + " already exists. Enter another name for the source.", nil
	}
	return "", nil
}

// targetOf is where connection keeps a source's table; false when it cannot,
// which the connection's own check says.
func (s *Service) targetOf(connection string) (whtable.Target, bool) {
	tg, err := s.deps.Tables.TargetFor(connection)
	return tg, err == nil
}

// Waiting is what an outbox source's table holds that is not an event yet
// (#3496); ok is false for a source that reads no outbox.
func (s *Service) Waiting(ctx context.Context, src whsource.Source) (w OutboxWaiting, ok bool, err error) {
	if !src.IsPostgres() || s.deps.Database == nil || src.Config.Postgres == nil || src.Config.Postgres.Mode != whsource.PostgresOutbox {
		return w, false, nil
	}
	w, err = s.deps.Database.Waiting(ctx, src)
	if err != nil {
		return w, false, fmt.Errorf("counting the waiting rows: %w", err)
	}
	return w, true, nil
}
