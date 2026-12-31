package producedby

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
)

// HeldVersion is one version of a stored file as its row names it: what a read
// of the file serves in place of its newest.
type HeldVersion struct {
	Version     int
	SizeBytes   int64
	ContentType string
	Bucket, Key string
}

// Run is the script execution the calls of a context are made in: the run a
// version it writes is recorded against, and the version it is held to of each
// file it asked to have approved (#2439).
//
// It travels with the producer because the stores that keep files read both
// from the same place. A run held to a version is served that version by every
// read of the file, whichever tool or host call made it: the store that reads
// the row overlays the held one, so no surface has to know. A nil Run holds
// nothing.
type Run struct {
	// ID is the run's, "" for an execution that is not a saved run (a draft, an
	// endpoint's request, a policy).
	ID string

	mu   sync.Mutex
	held map[heldKey]*heldFile
}

type heldKey struct{ kind, id string }

// heldFile is the version a file is served at, the newest version of it the
// run may read, and those past it the run wrote itself.
type heldFile struct {
	at       HeldVersion
	approved int
	own      map[int]bool
}

// InRun returns ctx carrying the execution r is, and the producer ctx had.
func InRun(ctx context.Context, r *Run) context.Context {
	w := writerOf(ctx)
	w.run = r
	return context.WithValue(ctx, contextKey{}, w)
}

// RunOf is the execution ctx is part of, nil outside one.
func RunOf(ctx context.Context) *Run { return writerOf(ctx).run }

// InTx names the run ctx is part of to tx, for what the database itself writes
// down of a change: a budget that a run's entries used up is told as that run's
// (#3740). Outside a run it does nothing.
func InTx(ctx context.Context, tx *sql.Tx) error {
	run := RunID(ctx)
	if run == "" {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `SELECT set_config('platform.run_id', $1, true)`, run); err != nil {
		return fmt.Errorf("name the run of a change: %w", err)
	}
	return nil
}

// RunID is the id of the saved run ctx is part of, "" outside one.
func RunID(ctx context.Context) string {
	if r := RunOf(ctx); r != nil {
		return r.ID
	}
	return ""
}

// AsStored is ctx for a read of what is stored rather than of what the run is
// served: to delete every object a file has, or to compare an upload with the
// version it would replace. What it reads is never the run's to see.
func AsStored(ctx context.Context) context.Context {
	r := RunOf(ctx)
	if r == nil {
		return ctx
	}
	return InRun(ctx, &Run{ID: r.ID})
}

// Hold serves the run version v of a file from now on, and none newer.
func (r *Run) Hold(targetKind, id string, v HeldVersion) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.held == nil {
		r.held = map[heldKey]*heldFile{}
	}
	r.held[heldKey{targetKind, id}] = &heldFile{at: v, approved: v.Version, own: map[int]bool{}}
}

// Held is the version of a file the run is served, ok false for a file it is
// not held to a version of.
func (r *Run) Held(targetKind, id string) (v HeldVersion, ok bool) {
	if r == nil {
		return HeldVersion{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	f, ok := r.held[heldKey{targetKind, id}]
	if !ok {
		return HeldVersion{}, false
	}
	return f.at, true
}

// Reads reports whether the run may read a version of a file: any of a file it
// is not held on, and of one it is, those up to the version held and those it
// wrote itself.
func (r *Run) Reads(targetKind, id string, version int) bool {
	if r == nil {
		return true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	f, ok := r.held[heldKey{targetKind, id}]
	return !ok || version <= f.approved || f.own[version]
}

// Wrote notes a version the run wrote of a file it is held on: it reads back
// what it wrote. The versions somebody else wrote in between stay out of
// reach.
func (r *Run) Wrote(targetKind, id string, v HeldVersion) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if f, ok := r.held[heldKey{targetKind, id}]; ok {
		f.at, f.own[v.Version] = v, true
	}
}
