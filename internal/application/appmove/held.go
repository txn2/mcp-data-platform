package appmove

import "context"

type heldKey struct{}

// held is one application held on a context, and whether it still is.
type held struct {
	id    string
	check func(context.Context) error
}

// holds reports whether ctx is the work of a move that holds the application.
func holds(ctx context.Context, applicationID string) bool {
	h, ok := ctx.Value(heldKey{}).(held)
	return ok && h.id == applicationID
}

// StillHeld is application.MoveLock's, for whoever has the context of a move
// and not its lock.
func StillHeld(ctx context.Context) error {
	if h, ok := ctx.Value(heldKey{}).(held); ok {
		return h.check(ctx)
	}
	return nil
}

// StillHeld implements application.MoveLock.
func (*Locks) StillHeld(ctx context.Context) error { return StillHeld(ctx) }
