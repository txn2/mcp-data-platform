package auditredact

import (
	"context"
	"slices"
	"sync"
)

type secretsKey struct{}

// SecretNames are the names of the stored secrets one call sent, so the call's
// audit row can say which they were (#3489). It never holds a value. A call may
// send several requests beside each other.
type SecretNames struct {
	mu    sync.Mutex
	names []string
}

// WithSecretNames is ctx collecting into a new SecretNames.
func WithSecretNames(ctx context.Context) (context.Context, *SecretNames) {
	n := &SecretNames{}
	return context.WithValue(ctx, secretsKey{}, n), n
}

// NoteSecret adds a secret to the call ctx belongs to; outside a call it does
// nothing.
func NoteSecret(ctx context.Context, name string) {
	n, ok := ctx.Value(secretsKey{}).(*SecretNames)
	if !ok {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if !slices.Contains(n.names, name) {
		n.names = append(n.names, name)
	}
}

// List is what was noted, sorted, nil for nothing.
func (n *SecretNames) List() []string {
	if n == nil {
		return nil
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Sorted(slices.Values(n.names))
}
