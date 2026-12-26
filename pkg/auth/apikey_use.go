package auth

import "context"

// UseRecorder is a HashedKeySource that keeps when each key was last used
// (#3486). stored is false for a key of the configuration file. It must not
// hold up the request.
type UseRecorder interface {
	RecordKeyUse(ctx context.Context, name string, stored bool)
}

// used tells source, when it keeps that, that a request came with key.
func used(ctx context.Context, source HashedKeySource, key *APIKey, stored bool) {
	if rec, ok := source.(UseRecorder); ok {
		rec.RecordKeyUse(ctx, key.Name, stored)
	}
}
