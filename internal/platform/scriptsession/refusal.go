package scriptsession

import (
	"context"
	"sync/atomic"
)

type refusalKey struct{}

// Refusal is which call a run that persists nothing was refused (#3070), kept
// for whoever asked for the capture the run answers: the page's own request
// reads only that the endpoint failed.
type Refusal struct{ call atomic.Pointer[string] }

// WithRefusal returns ctx with somewhere for a run under it to leave the call
// it was refused.
func WithRefusal(ctx context.Context) (context.Context, *Refusal) {
	r := &Refusal{}
	return context.WithValue(ctx, refusalKey{}, r), r
}

// NoteRefusal leaves call, as toolwrite.RefusedError.Named names it, for
// whoever asked for the run. It is dropped when nobody did, and for a run that
// may write, which no capture asked for.
func NoteRefusal(ctx context.Context, call string) {
	if !NoWrites(ctx) {
		return
	}
	if r, ok := ctx.Value(refusalKey{}).(*Refusal); ok {
		r.call.Store(&call)
	}
}

// Reason is why the run failed, in the platform's words: "" when it was
// refused nothing.
func (r *Refusal) Reason() string {
	call := r.call.Load()
	if call == nil {
		return ""
	}
	return *call + " was refused: a page being captured writes nothing"
}
