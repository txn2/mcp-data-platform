package scripthandler

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler/scriptfind"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// ConnectionStore lists and orders tool-call handlers by connection
// (callhandler.Store).
type ConnectionStore interface {
	All(ctx context.Context) ([]callhandler.Handler, error)
	Stats(ctx context.Context, connection string) (map[string]callhandler.Stat, error)
	SetOrder(ctx context.Context, ids []string, by string) error
}

// ConnectionHandlers is every tool-call handler that applies to a
// connection, named by either of its names (#2649), as the connection's page lists it: policies, transforms in the
// order they run, then watches, each with its script, the version it runs and
// the one waiting, and its last day's counts. An administrator's only.
func (s *Service) ConnectionHandlers(ctx context.Context, connection string, c Caller) ([]map[string]any, error) {
	if !c.Admin {
		return nil, fmt.Errorf("a connection's handlers are an administrator's: %w", ErrNotAllowed)
	}
	connection = s.CallName(connection)
	store, ok := s.Calls.(ConnectionStore)
	if s.Calls == nil || !ok {
		return []map[string]any{}, nil
	}
	all, err := store.All(ctx)
	if err != nil {
		return nil, storeErr(err)
	}
	stats, err := store.Stats(ctx, connection)
	if err != nil {
		stats = map[string]callhandler.Stat{}
	}
	on := onConnection(all, connection)
	rows := make([]map[string]any, len(on))
	var g errgroup.Group
	g.SetLimit(rowsAtOnce)
	for i, h := range on {
		g.Go(func() error {
			if sc, err := s.Scripts.GetByID(ctx, h.ScriptID); err == nil && sc != nil {
				rows[i] = s.connectionRow(ctx, sc, h)
				rows[i]["stats"] = stats[h.ID]
			}
			return nil
		})
	}
	_ = g.Wait()
	return slices.DeleteFunc(rows, func(r map[string]any) bool { return r == nil }), nil
}

// rowsAtOnce is how many handlers of a connection are read together.
const rowsAtOnce = 8

// connectionRow is one handler with what the connection's page says of its
// automation, who changed it last, and why the version it runs cannot serve
// it (#3463).
func (s *Service) connectionRow(ctx context.Context, sc *script.Script, h callhandler.Handler) map[string]any {
	row := s.callFields(ctx, sc, h, Caller{})
	row["automation"] = map[string]any{
		"id": sc.ID, "name": sc.Name, "display_name": sc.DisplayName, "description": scriptfind.FirstLine(sc.Description),
		"owner_email": sc.OwnerEmail, "version": sc.Version,
	}
	row["created_at"], row["updated_by"], row["updated_at"] = h.CreatedAt, h.UpdatedBy, h.UpdatedAt
	row["cannot_run"] = s.cannotRun(ctx, sc, h.Kind)
	return row
}

// cannotRun is why the version of sc that is approved for its handlers cannot
// be one of a kind, "" when it can or none is approved.
func (s *Service) cannotRun(ctx context.Context, sc *script.Script, kind string) string {
	k, ok := KindOf(kind)
	if !ok || k.Check == nil || s.Versions == nil {
		return ""
	}
	running, _, _ := s.Versions.State(ctx, sc)
	src := sc.Source
	if running != sc.Version {
		if src, ok = s.Versions.Source(ctx, sc, running); !ok || running == 0 {
			return ""
		}
	}
	if err := k.Check(src); err != nil {
		return err.Error()
	}
	return ""
}

// onConnection is the handlers on connection: policies, transforms in the
// order they run, then watches.
func onConnection(all []callhandler.Handler, connection string) []callhandler.Handler {
	var on []callhandler.Handler
	for _, h := range all {
		if callhandler.ConnectionMatches(h.Connection, connection) {
			on = append(on, h)
		}
	}
	slices.SortStableFunc(on, func(a, b callhandler.Handler) int {
		return cmp.Or(cmp.Compare(kindRank(a.Kind), kindRank(b.Kind)), cmp.Compare(a.Order, b.Order), a.CreatedAt.Compare(b.CreatedAt))
	})
	return on
}

func kindRank(kind string) int {
	switch kind {
	case KindPolicy:
		return 0
	case KindTransform:
		return 1
	}
	return 2
}

// OrderTransforms sets the order a connection's transforms run in, ids first
// to last: each of the ones it has now, so an order made from an older list is
// refused rather than mixed with a transform it does not name. An
// administrator's only.
func (s *Service) OrderTransforms(ctx context.Context, connection string, ids []string, c Caller) error {
	if !c.Admin {
		return fmt.Errorf("an administrator orders a connection's transforms: %w", ErrNotAllowed)
	}
	store, ok := s.Calls.(ConnectionStore)
	if s.Calls == nil || !ok {
		return fmt.Errorf("this deployment keeps no tool-call handlers: %w", ErrInvalid)
	}
	all, err := store.All(ctx)
	if err != nil {
		return storeErr(err)
	}
	var now []string
	for _, h := range onConnection(all, s.CallName(connection)) {
		if h.Kind == KindTransform {
			now = append(now, h.ID)
		}
	}
	if !slices.Equal(slices.Sorted(slices.Values(now)), slices.Sorted(slices.Values(ids))) {
		return fmt.Errorf("the transforms of this connection changed meanwhile: load them again, then set the order: %w", ErrInvalid)
	}
	if err := store.SetOrder(ctx, ids, c.Email); err != nil {
		return storeErr(err)
	}
	return nil
}
