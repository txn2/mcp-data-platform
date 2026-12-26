// Package appmove holds an application for one move at a time, on every
// replica (#3584): a session lock in the platform's database, on the one
// session the process keeps such locks on, so a move that runs for minutes
// takes no connection of the pool for itself.
package appmove

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/binary"
	"errors"
	"fmt"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/advisorylock"
	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// Locks holds applications by a lock of a session.
type Locks struct{ session *advisorylock.Session }

// Over is Locks on the process's own lock session over db.
func Over(db *sql.DB) *Locks { return On(advisorylock.For(db)) }

// On is Locks on a session; a test stands two replicas on one database with it.
func On(s *advisorylock.Session) *Locks { return &Locks{session: s} }

const bitsOfByte = 8

// key is the lock of one application.
func key(applicationID string) advisorylock.Key {
	sum := sha256.Sum256([]byte("application-move:" + applicationID))
	var id int64
	for _, b := range sum[:binary.Size(id)] {
		id = id<<bitsOfByte | int64(b)
	}
	return advisorylock.ID(id)
}

// Hold implements application.MoveLock.
func (l *Locks) Hold(ctx context.Context, applicationID string) (work context.Context, release func(), err error) {
	if holds(ctx, applicationID) {
		if err := StillHeld(ctx); err != nil {
			return nil, nil, err
		}
		return ctx, func() {}, nil
	}
	lease, ok, err := l.session.Lease(ctx, key(applicationID))
	if err != nil {
		return nil, nil, fmt.Errorf("holding the application for a move: %w", err)
	}
	if !ok {
		return nil, nil, application.ErrMoving
	}
	return context.WithValue(ctx, heldKey{}, held{id: applicationID, check: func(ctx context.Context) error {
		err := lease.Check(ctx)
		if errors.Is(err, advisorylock.ErrLost) {
			slog.WarnContext(ctx, "an application move lost its hold and was stopped",
				"application", logsan.SanitizeForLog(applicationID), "error", logsan.SanitizeForLog(err.Error()))
			return application.ErrMoveLost
		}
		return err
	}}), lease.Release, nil
}

// Governing is the hold of the application that holds a schema, for a
// migration applied or taken back there by whichever way (#3584): holding
// names the application, "" for none, which needs no hold.
func (l *Locks) Governing(holding func(ctx context.Context, connection, schema string) (applicationID string, err error)) func(ctx context.Context, connection, schema string) (held context.Context, release func(), err error) {
	return func(ctx context.Context, connection, schema string) (context.Context, func(), error) {
		id, err := holding(ctx, connection, schema)
		if err != nil {
			return nil, nil, fmt.Errorf("reading which application holds schema %s: %w", schema, err)
		}
		if id == "" {
			return ctx, func() {}, nil
		}
		return l.Hold(ctx, id)
	}
}
