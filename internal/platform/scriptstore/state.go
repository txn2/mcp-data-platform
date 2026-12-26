package scriptstore

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore/statesql"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Compile-time interface verification.
var _ script.StateStore = (*Store)(nil)

// GetState returns the script's state (statesql.Get).
func (s *Store) GetState(ctx context.Context, scriptID string) (*script.State, error) {
	return statesql.Get(ctx, s.db, scriptID)
}

// SetState replaces the script's state as a person (statesql.Set).
func (s *Store) SetState(ctx context.Context, scriptID string, value map[string]any, by string) (*script.State, error) {
	return statesql.Set(ctx, s.db, scriptID, value, by)
}

// ReplacedState is what the last change by hand replaced (statesql.Replaced).
func (s *Store) ReplacedState(ctx context.Context, scriptID string) (st *script.State, found bool, err error) {
	return statesql.Replaced(ctx, s.db, scriptID)
}
