package whadmin

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// A mailbox source's password set by the one person its administrator named
// (#3129): they see the sources naming them and set or replace the password,
// nothing else.

// ErrNotSetter refuses a password from anyone but the person the source
// names.
var ErrNotSetter = errors.New("not the person who sets this source's password")

// Setter reports whether email is the person src names to set its password.
func Setter(src whsource.Source, email string) bool {
	return src.IsIMAP() && src.Auth.SecretSetter != "" && strings.EqualFold(src.Auth.SecretSetter, strings.TrimSpace(email))
}

// PasswordsFor is every mailbox source that names email to set its
// password, by name.
func (s *Service) PasswordsFor(ctx context.Context, email string) ([]whsource.Source, error) {
	list, err := s.deps.Sources.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing webhook sources: %w", err)
	}
	out := make([]whsource.Source, 0)
	for _, src := range list {
		if src = src.WithDefaults(); Setter(src, email) {
			out = append(out, src)
		}
	}
	return out, nil
}

// ErrMovedMailbox refuses a password that was entered for another mailbox than
// the source reads now.
var ErrMovedMailbox = errors.New("the mail server or the account of this mailbox has just changed")

// Entered is a password as a person entered it: who, when, and the server and
// the account they were shown, empty from a client that does not say.
type Entered struct {
	Value, By      string
	At             time.Time
	Host, Username string
}

// isFor reports whether the password was entered for the mailbox src reads.
func (e Entered) isFor(src whsource.Source) bool {
	m := src.WithDefaults().Config.IMAP
	return (e.Host == "" || m != nil && strings.EqualFold(e.Host, m.Host)) && (e.Username == "" || e.Username == src.Auth.Username)
}

// SetPassword stores a mailbox's password for the person the
// source names, recording who set it and when. It is only stored for the
// server and the account it was entered for (#3492). It changes nothing else: an
// enabled source reads with it at its next check, and a source waiting for
// it stays off until an administrator enables it.
func (s *Service) SetPassword(ctx context.Context, name string, in Entered) (whsource.Source, error) {
	var first *whsource.Source
	saved, err := s.change(ctx, name, func(cur whsource.Source) (whsource.Source, error) {
		if first == nil {
			first = &cur
		}
		if !Setter(cur.WithDefaults(), in.By) {
			return whsource.Source{}, ErrNotSetter
		}
		if !in.isFor(cur) || !SameMailbox(*first, cur) {
			return whsource.Source{}, ErrMovedMailbox
		}
		return s.withPassword(ctx, cur, in)
	})
	if err != nil {
		return whsource.Source{}, err
	}
	return saved.WithDefaults(), nil
}

// withPassword is a source with the password its person entered.
func (s *Service) withPassword(ctx context.Context, cur whsource.Source, in Entered) (whsource.Source, error) {
	if err := s.checkEncryption(whsource.AuthIMAP, in.Value); err != nil {
		return whsource.Source{}, err
	}
	next := cur
	next.Auth = cur.Auth.Rotate(in.Value, 0, in.At)
	next.Auth.SecretSetBy, next.Auth.SecretSetAt = strings.ToLower(strings.TrimSpace(in.By)), in.At.UTC()
	s.findServerName(ctx, &next)
	return next, nil
}

// ErrNoPassword refuses to try a mailbox whose password nobody set yet.
var ErrNoPassword = errors.New("nobody has entered the password of this mailbox yet")

// TryPassword signs in to the mailbox with the password that is stored, for
// the person the source names (#3434). An error of imapmail.ErrLogin is a
// password the mailbox did not accept.
func (s *Service) TryPassword(ctx context.Context, name, actor string) error {
	src, err := s.deps.Sources.Get(ctx, name)
	if err != nil {
		return err
	}
	src = src.WithDefaults()
	switch {
	case !Setter(src, actor):
		return ErrNotSetter
	case src.Auth.Secret == "" || s.deps.Mailbox == nil:
		return ErrNoPassword
	}
	if err := s.deps.Mailbox.Check(ctx, src); err != nil {
		return fmt.Errorf("trying the password of a mailbox: %w", err)
	}
	return nil
}
