package whadmin

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whoutbox"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// CanStore is why connection cannot keep a source's events, nil when its
// settings say that it can (#3491). It asks nothing of the connection:
// CheckConnection does.
func (s *Service) CanStore(connection string) error {
	_, err := s.deps.Tables.TargetFor(connection)
	return err
}

// removeTimeout bounds taking the tables of a check away again, which goes on
// when the person who asked has left.
const removeTimeout = 30 * time.Second

// CheckConnection does on connection what a new source needs, for a name of
// its own, and takes it away again (#3491): the tables and the view are made,
// read, and given a window. An error is ErrUnusable with the engine's words, or
// a refusal of the connection's settings.
func (s *Service) CheckConnection(ctx context.Context, connection string) error {
	tg, err := s.deps.Tables.TargetFor(connection)
	if err != nil {
		return err
	}
	src := whsource.Source{Name: "check-" + strings.ToLower(rand.Text()[:16]), Connection: connection}.WithDefaults()
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), removeTimeout)
		defer cancel()
		if err := s.deps.Tables.Drop(ctx, tg, src); err != nil {
			s.warn("removing the tables of a connection's check", src.Name, err)
		}
	}()
	if err := s.deps.Tables.Create(ctx, tg, src); err != nil {
		return unusable{err}
	}
	if err := s.deps.Tables.Probe(ctx, tg, src); err != nil {
		return unusable{err}
	}
	return nil
}

// ErrNoDatabases is a deployment that reads no application databases.
var ErrNoDatabases = whsource.Refusal("this deployment has no application databases a source could read")

// DatabaseTables lists the tables of an application database, with which of
// them an outbox source could read and why not the others (#3493). more is set
// when there are more than are listed.
func (s *Service) DatabaseTables(ctx context.Context, connection string) (tables []whoutbox.Table, more bool, err error) {
	if s.deps.Database == nil {
		return nil, false, ErrNoDatabases
	}
	tables, more, err = s.deps.Database.Tables(ctx, connection)
	if err != nil {
		return nil, false, fmt.Errorf("listing the tables of %s: %w", connection, err)
	}
	return tables, more, nil
}

// Look signs in to a mailbox with src's settings and lists what is there
// (#3492). It stores nothing. A failure is whimap.ErrRefused or
// whimap.ErrDown.
func (s *Service) Look(ctx context.Context, src whsource.Source) (whimap.Look, error) {
	if s.deps.Mailbox == nil {
		return whimap.Look{}, errors.New("this deployment has no mailbox input")
	}
	ctx, cancel := context.WithTimeout(ctx, lookTimeout)
	defer cancel()
	return s.deps.Mailbox.Look(ctx, src.WithDefaults())
}
