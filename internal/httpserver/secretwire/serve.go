package secretwire

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/admin/secretneeds"
	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/connreconcile"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// maxServedAtOnce bounds how many connections one changed secret puts into
// service at a time; each may dial its upstream.
const maxServedAtOnce = 8

// connectionService puts the connections that name a stored secret into
// service again when it changed, here and, over the reload bus, on every other
// replica: when the value it waited for is entered (#3199), and when a value is
// replaced, its scope changes or it is deleted (#3489). It is what a save of
// each of them would do, without changing any.
//
// The kinds that read their credential once, as they build their client, need
// it for every change; without it they keep what they read. Those that ask
// their upstream something when a connection is added (mcp its tools, graphql
// its schema) need it once there is a value. A connection it does not reach is
// taken on by the next call that names it.
type connectionService struct {
	// connections holds every connection, a declared one's row included.
	connections platform.ConnectionStore
	toolkits    connreconcile.ToolkitSource
	// served is the configuration a stored connection runs on.
	served func(*platform.ConnectionInstance) map[string]any
	// announce tells the other replicas.
	announce func(kind, name string, op platform.ConnectionReloadOp)
}

// secretChanged puts the connections naming secret into service again: all of
// them when it has just got the value it waited for (filled), else those that
// hold what they read. A failure is logged: the change is stored.
func (s connectionService) secretChanged(ctx context.Context, secret string, filled bool) {
	stored, err := s.connections.List(ctx)
	if err != nil {
		slog.WarnContext(ctx, "a stored secret changed, and the connections that use it could not be read; each keeps what it had until it is saved or the platform starts again",
			"secret", logsan.SanitizeForLog(secret), "error", logsan.SanitizeForLog(err.Error()))
		return
	}
	var group errgroup.Group
	group.SetLimit(maxServedAtOnce)
	for i := range stored {
		inst := &stored[i]
		if (!filled && !secretneeds.Held[inst.Kind]) || !slices.Contains(connsecretref.Names(s.served(inst)), secret) {
			continue
		}
		group.Go(func() error {
			s.serve(ctx, inst.Kind, inst.Name)
			return nil
		})
	}
	_ = group.Wait() // no function returns an error
}

// serve puts one connection into service from its row as it is now, so a save
// or a delete made since the list was read is not undone.
func (s connectionService) serve(ctx context.Context, kind, name string) {
	inst, err := s.connections.Get(ctx, kind, name)
	if errors.Is(err, platform.ErrConnectionNotFound) || (err == nil && inst == nil) {
		return
	}
	if err != nil {
		slog.WarnContext(ctx, "a connection whose secret changed could not be read",
			"kind", kind, "name", logsan.SanitizeForLog(name), "error", logsan.SanitizeForLog(err.Error()))
		return
	}
	for _, f := range connreconcile.New(s.toolkits).Upsert(kind, name, s.served(inst)) {
		slog.WarnContext(ctx, "a connection whose secret changed could not be put into service",
			"kind", kind, "name", logsan.SanitizeForLog(name), "phase", f.Phase.String(), "error", logsan.SanitizeForLog(f.Err.Error()))
	}
	s.announce(kind, name, platform.ReloadUpsert)
}
