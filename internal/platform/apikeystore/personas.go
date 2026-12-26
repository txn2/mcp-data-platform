package apikeystore

import (
	"context"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/auth"
)

// withPersonas is a key store whose keys are handed over after the personas
// their roles name.
type withPersonas struct {
	Store
	answered func(roles []string) bool
	load     func(ctx context.Context)
}

// WithPersonas is store as a replica authenticates against it. The
// authenticator reads the store for a key it does not hold, so a key created
// through another replica works here before that replica's notice of it
// arrives; the persona created just before it has only the notice, and until
// it was applied the key answered as a caller no persona admits. A read that
// finds a key whose roles are not answered by a persona this replica holds
// therefore calls load, which makes its personas match the database, before it
// returns.
func WithPersonas(store Store, answered func(roles []string) bool, load func(ctx context.Context)) Store {
	return withPersonas{Store: store, answered: answered, load: load}
}

// HashedKeys reads the keys first and the personas second, so a persona stored
// before a key this read found is in the personas it loads.
func (k withPersonas) HashedKeys(ctx context.Context) ([]auth.APIKey, error) {
	keys, err := k.Store.HashedKeys(ctx)
	if err != nil {
		return nil, err
	}
	if k.unanswered(keys) {
		k.load(ctx)
	}
	return keys, nil
}

// unanswered reports whether a key in use carries roles no persona this replica
// holds answers to. A key with none takes its person's, and an expired one is
// refused whatever its roles.
func (k withPersonas) unanswered(keys []auth.APIKey) bool {
	for i := range keys {
		expired := keys[i].ExpiresAt != nil && time.Now().After(*keys[i].ExpiresAt)
		if len(keys[i].Roles) == 0 || expired {
			continue
		}
		if !k.answered(keys[i].Roles) {
			return true
		}
	}
	return false
}

// RecordKeyUse passes a use to a store that keeps when a key was last used.
func (k withPersonas) RecordKeyUse(ctx context.Context, name string, stored bool) {
	if rec, ok := k.Store.(auth.UseRecorder); ok {
		rec.RecordKeyUse(ctx, name, stored)
	}
}

// RecordKeyDigest passes a digest to a store that keeps them.
func (k withPersonas) RecordKeyDigest(ctx context.Context, name, keyHash, digest string) error {
	if rec, ok := k.Store.(auth.DigestRecorder); ok {
		return rec.RecordKeyDigest(ctx, name, keyHash, digest)
	}
	return nil
}
