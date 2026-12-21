package trino

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	trinoclient "github.com/txn2/mcp-trino/pkg/client"
	"github.com/txn2/mcp-trino/pkg/multiserver"
	trinotools "github.com/txn2/mcp-trino/pkg/tools"

	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// A connection whose password names a stored secret with no value yet has no
// client (#3199). A call to it is refused naming the secret, and it is built
// the next time it is added: by the save that enters the value, or by the
// call after it on a replica that missed the announcement.
//
// The client manager takes its default connection once and never replaces it,
// and gives every other connection what it leaves unset from it. A default
// that cannot be built when the platform starts is therefore left out of the
// manager: its place there holds no host, so nothing is opened from it, each
// other connection carries what it inherits written out, and the default is
// added under its own name when its password can be read. The toolkit is then
// detached.

// Interface checks.
var (
	_ toolkit.ConnectionWaiter  = (*Toolkit)(nil)
	_ toolkit.ConnectionUpdater = (*Toolkit)(nil)
	_ trinotools.ToolMiddleware = waitingMiddleware{}
)

// WaitingConnection implements toolkit.ConnectionWaiter.
func (t *Toolkit) WaitingConnection(name string) error { return t.waiting.Of(name) }

// unreadErrors is why each unread instance could not be read, by name.
func (mc MultiConfig) unreadErrors() map[string]error {
	out := make(map[string]error, len(mc.Unread))
	for name, u := range mc.Unread {
		out[name] = u.Err
	}
	return out
}

// detachDefault is ms with its default connection left out. A connection that
// would have taken the default's password joins unread: without it the
// connection would be opened with none.
func detachDefault(ms multiserver.Config, unread map[string]error) multiserver.Config {
	out := multiserver.Config{
		Primary:     trinoclient.Config{Timeout: ms.Primary.Timeout, Source: ms.Primary.Source},
		Connections: make(map[string]multiserver.ConnectionConfig, len(ms.Connections)),
	}
	for name, conn := range ms.Connections {
		if conn.Password == "" {
			unread[name] = inheritedError(name, ms.Default, unread[ms.Default])
			continue
		}
		out.Connections[name] = writtenOut(ms.Primary, name, conn)
	}
	return out
}

// inheritedError is why name has no password: it takes the default
// connection's, which could not be read for cause.
func inheritedError(name, defaultName string, cause error) error {
	if w, ok := errors.AsType[*secretref.WaitingError](cause); ok {
		return &secretref.WaitingError{Secret: w.Secret, Connection: name}
	}
	return fmt.Errorf("connection %q takes its password from the default connection %q: %w", name, defaultName, cause)
}

// writtenOut is conn with everything it leaves unset taken from primary, as
// the manager takes it.
func writtenOut(primary trinoclient.Config, name string, conn multiserver.ConnectionConfig) multiserver.ConnectionConfig {
	return explicit(effective(primary, name, conn))
}

// effective is the client settings the manager builds conn from.
func effective(primary trinoclient.Config, name string, conn multiserver.ConnectionConfig) trinoclient.Config {
	ms := multiserver.Config{Primary: primary, Connections: map[string]multiserver.ConnectionConfig{name: conn}}
	cc, err := ms.ClientConfig(name)
	if err != nil {
		return trinoclient.Config{}
	}
	return cc
}

// explicit is a client's settings as a connection that inherits none of them.
func explicit(cc trinoclient.Config) multiserver.ConnectionConfig {
	return multiserver.ConnectionConfig{
		Host: cc.Host, Port: cc.Port, User: cc.User, Password: cc.Password, Catalog: cc.Catalog, Schema: cc.Schema,
		SSL: &cc.SSL, SSLVerify: &cc.SSLVerify,
	}
}

// readConnection fills a connection's stored secret and returns its
// configuration and what the manager is handed for it.
func (t *Toolkit) readConnection(name string, config map[string]any) (map[string]any, multiserver.ConnectionConfig, error) {
	filled, err := secretref.FillConfigKeys(context.Background(), name, config, SecretKeys...)
	if err != nil {
		return nil, multiserver.ConnectionConfig{}, err
	}
	conn, err := t.settled(name, filled, "")
	return filled, conn, err
}

// settled is the connection as the manager is handed it. On a detached
// toolkit that is with everything it inherits written out. unread stands in
// for a default password that could not be read, where the settings are only
// judged; "" refuses a connection that would take it.
func (t *Toolkit) settled(name string, config map[string]any, unread string) (multiserver.ConnectionConfig, error) {
	conn := dynamicConnection(config)
	if !t.detached {
		return conn, nil
	}
	if name == t.name {
		cfg, err := ParseConfig(config)
		if err != nil {
			return conn, err
		}
		return explicit(buildMultiserverConfig(name, cfg, map[string]Config{name: cfg}).Primary), nil
	}
	t.connMu.RLock()
	defer t.connMu.RUnlock()
	if conn.Password == "" && t.unreadDefault != nil {
		if unread == "" {
			return conn, inheritedError(name, t.name, t.unreadDefault)
		}
		conn.Password = unread
	}
	return writtenOut(t.primary, name, conn), nil
}

// attachDefault records the settings a detached toolkit's default connection
// was built with, which the connections added after it inherit from. The
// caller holds connMu.
func (t *Toolkit) attachDefault(name string, conn multiserver.ConnectionConfig) {
	if !t.detached || name != t.name {
		return
	}
	t.primary = effective(t.primary, name, conn)
	t.unreadDefault = nil
}

// UpdateConnection implements toolkit.ConnectionUpdater. The connection is
// built again from its new configuration, or taken out of service when that
// names a secret with no value: the credential it was built with is no longer
// the connection's. The manager's own default cannot be taken out, so it is
// refused while it waits; any other change to it takes effect when the
// platform restarts, and is reported as the manager reports it.
func (t *Toolkit) UpdateConnection(name string, config map[string]any) error {
	if name == t.name && !t.detached {
		_, _, err := t.readConnection(name, config)
		if waiting := secretref.Waiting(err); waiting != nil {
			t.waiting.Note(name, waiting)
			return waiting
		}
	}
	if err := t.RemoveConnection(name); err != nil {
		return err
	}
	return t.AddConnection(name, config)
}

// ConnectionInfos is every connection with a client, the default marked: the
// manager's own list without the place a detached default left in it and
// without a default waiting for a secret's value.
func (t *Toolkit) ConnectionInfos() []multiserver.ConnectionInfo {
	if t.manager == nil {
		return nil
	}
	infos := t.manager.ConnectionInfos()
	out := make([]multiserver.ConnectionInfo, 0, len(infos))
	for _, info := range infos {
		if info.Name == "" || t.waiting.Of(info.Name) != nil {
			continue
		}
		info.IsDefault = info.Name == t.name
		out = append(out, info)
	}
	return out
}

// served is every instance this toolkit starts with a client for.
func served(instances map[string]Config, unread map[string]error) map[string]Config {
	out := maps.Clone(instances)
	for name := range unread {
		delete(out, name)
	}
	return out
}

// waitingMiddleware refuses a tool call to a connection that waits for a
// secret's value, before anything of the call is read.
type waitingMiddleware struct{ t *Toolkit }

// Before implements trinotools.ToolMiddleware.
func (m waitingMiddleware) Before(ctx context.Context, tc *trinotools.ToolContext) (context.Context, error) {
	if tc.Name == trinotools.ToolListConnections {
		return ctx, nil
	}
	name := extractConnectionFromInput(tc.Input)
	if name != "" {
		return ctx, m.t.waiting.Of(name)
	}
	if err := m.t.waiting.Of(m.t.name); err != nil {
		return ctx, err
	}
	if m.t.detached {
		return ctx, fmt.Errorf("name the connection: the default, %s, had no password when the platform started, and is used only by a call that names it until the platform restarts", m.t.name)
	}
	return ctx, nil
}

// After implements trinotools.ToolMiddleware.
func (waitingMiddleware) After(_ context.Context, _ *trinotools.ToolContext, result *mcp.CallToolResult, err error) (*mcp.CallToolResult, error) {
	return result, err
}
