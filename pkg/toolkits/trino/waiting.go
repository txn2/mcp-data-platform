package trino

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"reflect"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	trinoclient "github.com/txn2/mcp-trino/pkg/client"
	"github.com/txn2/mcp-trino/pkg/multiserver"
	trinotools "github.com/txn2/mcp-trino/pkg/tools"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/trinotool"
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

// asked is one connection as it was given.
type asked struct {
	conn multiserver.ConnectionConfig
	// alone is a connection that takes nothing from the default one: what it
	// leaves empty is empty (#3472).
	alone bool
}

// askedOf is each connection of ms as its instance gave it, the default under
// its own name.
func askedOf(ms multiserver.Config, instances map[string]Config) map[string]asked {
	out := map[string]asked{ms.Default: {conn: explicit(ms.Primary)}}
	for name, conn := range ms.Connections {
		out[name] = asked{conn: conn, alone: instances[name].Standalone}
	}
	return out
}

// detachDefault is ms with every connection's settings written out and the
// default one served under its own name, so the manager lends no connection
// what another holds. One that would have taken a default password that could
// not be read joins unread: without it it would be opened with none.
func detachDefault(ms multiserver.Config, given map[string]asked, unread map[string]error) multiserver.Config {
	out := multiserver.Config{
		Primary:     trinoclient.Config{Timeout: ms.Primary.Timeout, Source: ms.Primary.Source},
		Connections: make(map[string]multiserver.ConnectionConfig, len(given)),
	}
	noDefault := unread[ms.Default]
	for name, a := range given {
		switch {
		case name == ms.Default && noDefault != nil:
		case !a.alone && a.conn.Password == "" && noDefault != nil:
			unread[name] = inheritedError(name, ms.Default, noDefault)
		default:
			out.Connections[name] = a.settled(ms.Primary, name)
		}
	}
	return out
}

// settled is the connection with everything it inherits written out.
func (a asked) settled(primary trinoclient.Config, name string) multiserver.ConnectionConfig {
	if a.alone {
		primary = trinoclient.Config{SSLVerify: true}
	}
	return writtenOut(primary, name, a.conn)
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

// settled is the connection as the manager is handed it, with everything it
// inherits written out. unread stands in for a default password that could not
// be read, where the settings are only judged; "" refuses a connection that
// would take it.
func (t *Toolkit) settled(name string, config map[string]any, unread string) (multiserver.ConnectionConfig, error) {
	given := askedFor(config)
	if name == t.name {
		cfg, err := ParseConfig(config)
		if err != nil {
			return given.conn, err
		}
		return explicit(buildMultiserverConfig(name, cfg, map[string]Config{name: cfg}).Primary), nil
	}
	t.connMu.RLock()
	defer t.connMu.RUnlock()
	if !given.alone && given.conn.Password == "" && t.unreadDefault != nil {
		if unread == "" {
			return given.conn, inheritedError(name, t.name, t.unreadDefault)
		}
		given.conn.Password = unread
	}
	return given.settled(t.primary, name), nil
}

// LentPassword is the default connection when config has no password of its own
// and would send that one's to another address, or less protected than the
// default connection does; "" when it would not.
func (t *Toolkit) LentPassword(name string, config map[string]any) string {
	t.connMu.RLock()
	defer t.connMu.RUnlock()
	if name == t.name || (t.primary.Password == "" && t.unreadDefault == nil) || !askedFor(config).borrowsElsewhere(t.primary, name) {
		return ""
	}
	return t.name
}

// WouldLend are the connections that the password of the default connection
// would be sent to another address by, were config saved for it: those with no
// password of their own that this process serves or stored holds, by name.
// Where it already is sent and moved is false, a save changes nothing about it,
// and the connection is left out. Empty for another connection than the default.
func (t *Toolkit) WouldLend(name string, config map[string]any, moved bool, stored func() map[string]map[string]any) ([]string, error) {
	if name != t.name {
		return []string{}, nil
	}
	cfg, err := ParseConfig(config)
	if err != nil {
		return nil, err
	}
	next := buildMultiserverConfig(name, cfg, map[string]Config{name: cfg}).Primary
	if next.Password == "" {
		return []string{}, nil
	}
	return t.newBorrowers(next, moved, stored()), nil
}

// newBorrowers are the connections, as they are stored or else served, that
// take the password of next, the default connection's settings to be, to
// another server and do not do so now.
func (t *Toolkit) newBorrowers(next trinoclient.Config, moved bool, stored map[string]map[string]any) []string {
	t.connMu.RLock()
	defer t.connMu.RUnlock()
	others := maps.Clone(t.asked)
	for name, config := range stored {
		if len(config) > 0 { // the record of one the file declares is empty
			others[name] = askedFor(config)
		}
	}
	delete(others, t.name)
	lends := !moved && (t.primary.Password != "" || t.unreadDefault != nil)
	out := []string{}
	for name, a := range others {
		if a.borrowsElsewhere(next, name) && (!lends || !a.borrowsElsewhere(t.primary, name)) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// askedFor is a connection as its configuration gives it.
func askedFor(config map[string]any) asked {
	return asked{conn: dynamicConnection(config), alone: getBool(config, "standalone")}
}

// borrowsElsewhere reports whether the connection takes the password of the
// default one, whose settings are primary, to another server.
func (a asked) borrowsElsewhere(primary trinoclient.Config, name string) bool {
	return !a.alone && a.conn.Password == "" && !trinotool.SameServer(effective(primary, name, a.conn), primary)
}

// warnLentElsewhere names, when the platform starts, the connections that send
// the password of the default one to another address by their settings.
func warnLentElsewhere(primary trinoclient.Config, defaultName string, given map[string]asked) {
	for name, a := range given {
		if name != defaultName && primary.Password != "" && a.borrowsElsewhere(primary, name) {
			slog.Warn("trino: a connection with no password of its own sends that of the default connection to another address; give it its own, or set standalone: true",
				"connection", logsan.SanitizeForLog(name), "default", logsan.SanitizeForLog(defaultName))
		}
	}
}

// recordAsked keeps what a connection was given, for what it inherits and for
// its bounds. When it is the default one, each connection that takes something
// from it is served again with its new settings. The caller holds connMu.
func (t *Toolkit) recordAsked(name string, config map[string]any, served multiserver.ConnectionConfig) {
	t.bounds[name] = boundsFrom(t.config, getInt(config, "default_limit", 0), getInt(config, "max_limit", 0), configuredTimeout(config))
	if name != t.name {
		t.asked[name] = askedFor(config)
		return
	}
	before := t.primary
	t.primary = effective(t.primary, name, served)
	t.unreadDefault = nil
	t.asked[name] = asked{conn: served}
	for other, a := range t.asked {
		now := a.settled(t.primary, other)
		if other == name || !t.manager.HasConnection(other) || reflect.DeepEqual(now, a.settled(before, other)) {
			continue
		}
		if err := t.manager.AddConnection(other, now); err != nil {
			slog.Warn("trino: a connection keeps what it took from the default one before", "connection", logsan.SanitizeForLog(other), "error", logsan.SanitizeForLog(err.Error()))
		}
	}
}

// UpdateConnection implements toolkit.ConnectionUpdater. The connection is
// built again from its new configuration, or taken out of service when that
// names a secret with no value: the credential it was built with is no longer
// the connection's.
func (t *Toolkit) UpdateConnection(name string, config map[string]any) error {
	if t.manager == nil {
		return errors.New("dynamic connections require multi-connection mode")
	}
	if err := t.takeOut(name); err != nil {
		return err
	}
	return t.AddConnection(name, config)
}

// ConnectionInfos is every connection with a client, the default marked: the
// manager's own list without the place the default leaves in it and
// without a default waiting for a secret's value. The default is first and the
// others follow by name: the manager keeps them in no order.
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
	slices.SortFunc(out, func(a, b multiserver.ConnectionInfo) int {
		switch {
		case a.IsDefault:
			return -1
		case b.IsDefault:
			return 1
		}
		return cmp.Compare(a.Name, b.Name)
	})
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
	return ctx, m.t.waiting.Of(m.t.name)
}

// After implements trinotools.ToolMiddleware.
func (waitingMiddleware) After(_ context.Context, _ *trinotools.ToolContext, result *mcp.CallToolResult, err error) (*mcp.CallToolResult, error) {
	return result, err
}
