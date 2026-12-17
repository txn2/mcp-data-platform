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

// SetPassword stores value as the mailbox's password for the person the
// source names, recording who set it and when. It changes nothing else: an
// enabled source reads with it at its next check, and a source waiting for
// it stays off until an administrator enables it.
func (s *Service) SetPassword(ctx context.Context, name, value, actor string, at time.Time) (whsource.Source, error) {
	cur, err := s.deps.Sources.Get(ctx, name)
	if err != nil {
		return whsource.Source{}, err //nolint:wrapcheck // ErrNotFound is what a surface renders
	}
	if !Setter(cur.WithDefaults(), actor) {
		return whsource.Source{}, ErrNotSetter
	}
	if err := s.checkEncryption(whsource.AuthIMAP, value); err != nil {
		return whsource.Source{}, err
	}
	next := cur
	next.Auth = cur.Auth.Rotate(value, 0, at)
	next.Auth.SecretSetBy, next.Auth.SecretSetAt = strings.ToLower(strings.TrimSpace(actor)), at.UTC()
	updatedAt, err := s.deps.Sources.Update(ctx, next)
	if err != nil {
		return whsource.Source{}, err //nolint:wrapcheck // ErrNotFound is what a surface renders
	}
	next.UpdatedAt = updatedAt
	s.deps.Changed()
	return next.WithDefaults(), nil
}
