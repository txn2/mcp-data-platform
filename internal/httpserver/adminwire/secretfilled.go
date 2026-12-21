package adminwire

import (
	"context"
	"errors"
	"log/slog"
	"slices"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/connreconcile"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// maxServedAtOnce bounds how many connections one entered value puts into
// service at a time; each may dial its upstream.
const maxServedAtOnce = 8

// connectionService puts the connections that name a stored secret into
// service when an administrator enters the value it waited for (#3199), here
// and, over the reload bus, on every other replica. It is what a save of each
// of them would do, without changing any.
//
// It is needed by the kinds that read their credential once, as they build
// their client (trino, s3, appdb), and by those that ask their upstream
// something when a connection is added (mcp its tools, graphql its schema). A
// connection it does not reach is taken on by the next call that names it.
type connectionService struct {
	// connections holds every connection, a declared one's row included.
	connections platform.ConnectionStore
	toolkits    connreconcile.ToolkitSource
	// served is the configuration a stored connection runs on.
	served func(*platform.ConnectionInstance) map[string]any
	// announce tells the other replicas.
	announce func(kind, name string, op platform.ConnectionReloadOp)
}

// secretFilled puts every connection naming secret into service. A failure is
// logged: the value is stored, and each connection is tried again by the next
// call that names it.
func (s connectionService) secretFilled(ctx context.Context, secret string) {
	stored, err := s.connections.List(ctx)
	if err != nil {
		slog.WarnContext(ctx, "a stored secret has its value, and the connections waiting for it could not be read; each is served from its next call on",
			"secret", logsan.SanitizeForLog(secret), "error", logsan.SanitizeForLog(err.Error()))
		return
	}
	var group errgroup.Group
	group.SetLimit(maxServedAtOnce)
	for i := range stored {
		inst := &stored[i]
		if !slices.Contains(connsecretref.Names(s.served(inst)), secret) {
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
		slog.WarnContext(ctx, "a connection whose secret has its value could not be read",
			"kind", kind, "name", logsan.SanitizeForLog(name), "error", logsan.SanitizeForLog(err.Error()))
		return
	}
	for _, f := range connreconcile.New(s.toolkits).Upsert(kind, name, s.served(inst)) {
		slog.WarnContext(ctx, "a connection whose secret has its value could not be put into service",
			"kind", kind, "name", logsan.SanitizeForLog(name), "phase", f.Phase.String(), "error", logsan.SanitizeForLog(f.Err.Error()))
	}
	s.announce(kind, name, platform.ReloadUpsert)
}
