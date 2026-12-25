// Package connread reads the stored connections as they run: each with the
// configuration the file gives the ones it declares.
package connread

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Reader is the read side of the connection store.
type Reader interface {
	List(ctx context.Context) ([]platform.ConnectionInstance, error)
	Get(ctx context.Context, kind, name string) (*platform.ConnectionInstance, error)
}

// Store reads each connection with the configuration it runs on. The record of
// one the file declares holds none, so signing in to it, and renewing that,
// needs the file's (#3461).
type Store struct {
	stored Reader
	served func(*platform.ConnectionInstance) map[string]any
}

// NewStore reads stored; served is platform.Config's ServedConfig.
func NewStore(stored Reader, served func(*platform.ConnectionInstance) map[string]any) Store {
	return Store{stored: stored, served: served}
}

// List implements Reader.
func (s Store) List(ctx context.Context) ([]platform.ConnectionInstance, error) {
	all, err := s.stored.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the stored connections: %w", err)
	}
	for i := range all {
		all[i].Config = s.served(&all[i])
	}
	return all, nil
}

// Get implements Reader.
func (s Store) Get(ctx context.Context, kind, name string) (*platform.ConnectionInstance, error) {
	inst, err := s.stored.Get(ctx, kind, name)
	if err != nil {
		return nil, fmt.Errorf("reading a stored connection: %w", err)
	}
	if inst == nil {
		return nil, platform.ErrConnectionNotFound
	}
	out := *inst
	out.Config = s.served(inst)
	return &out, nil
}
