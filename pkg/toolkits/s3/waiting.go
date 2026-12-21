package s3

import (
	"fmt"
	"maps"

	s3tools "github.com/txn2/mcp-s3/pkg/tools"

	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// A connection whose key names a stored secret with no value yet has no client
// (#3199). A call to it is refused naming the secret, and it is built the next
// time it is added: by the save that enters the value, or by the call after it
// on a replica that missed the announcement.

// Interface checks.
var (
	_ toolkit.ConnectionWaiter  = (*Toolkit)(nil)
	_ toolkit.ConnectionUpdater = (*Toolkit)(nil)
)

// UnreadInstance is an instance with no keys to open it with.
type UnreadInstance struct {
	// Config is the instance without its keys.
	Config Config
	// Err is why a stored secret it names could not be read.
	Err error
}

// all is every instance, one whose secret could not be read without its keys.
func (mc MultiConfig) all() map[string]Config {
	out := make(map[string]Config, len(mc.Instances))
	maps.Copy(out, mc.Instances)
	for name, u := range mc.Unread {
		out[name] = u.Config
	}
	return out
}

// WaitingConnection implements toolkit.ConnectionWaiter.
func (t *Toolkit) WaitingConnection(name string) error { return t.waiting.Of(name) }

// clientFor is the client a call naming connection uses, "" for the default
// connection, refused by name while the connection waits for a secret.
func (t *Toolkit) clientFor(connection string) (s3tools.S3Client, error) {
	if connection == "" {
		connection = t.name
	}
	if err := t.waiting.Of(connection); err != nil {
		return nil, err
	}
	client, err := t.s3Toolkit.GetClient(connection)
	if err != nil {
		return nil, fmt.Errorf("resolving the S3 connection: %w", err)
	}
	return client, nil
}

// notServed is the refusal of a reader naming a connection with no client.
func notServed(connection string, err error) error {
	if waiting := secretref.Waiting(err); waiting != nil {
		return waiting
	}
	return fmt.Errorf("no S3 connection named %q", connection)
}

// holdUnread notes the instances the toolkit starts without, by the name a
// call binds.
func (t *Toolkit) holdUnread(unread map[string]UnreadInstance) {
	t.unreadAs = make(map[string]string, len(unread))
	for name, u := range unread {
		bound := applyDefaults(name, u.Config).ConnectionName
		t.unreadAs[name] = bound
		t.waiting.Note(bound, u.Err)
	}
}

// boundWhenUnread is the name an instance the toolkit started without was
// declared to be called by, when that is not its instance name, so it is
// served under it once it can be read.
func (t *Toolkit) boundWhenUnread(name string) (string, bool) {
	t.connMu.Lock()
	defer t.connMu.Unlock()
	bound, ok := t.unreadAs[name]
	delete(t.unreadAs, name)
	return bound, ok && bound != name
}

// UpdateConnection implements toolkit.ConnectionUpdater. The connection's new
// client takes the place of the one a call was served by; one that now names a
// secret with no value is served by none, since the keys it was built with are
// no longer its own.
func (t *Toolkit) UpdateConnection(name string, config map[string]any) error {
	if name != t.name {
		if err := t.RemoveConnection(name); err != nil {
			return err
		}
	}
	return t.AddConnection(name, config)
}
