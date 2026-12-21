package scriptrun

import (
	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptenv"
)

// TestInputs is the parameters and state a test gave its run in place of the
// recording's (#1953): a branch that runs only when saved state is present is
// reached by a test that sets the state and declares what that branch's calls
// are answered. Set is false until the test sets either.
type TestInputs struct {
	Params map[string]any
	State  map[string]any
	// Call is what run.call reads once a test set it (#2635): the tool call
	// a watch's run is handed. Nil leaves the run's own.
	Call map[string]any
	// Data is what run.data reads once a test set it (#2439).
	Data map[string]any
	Set  bool
	// RemainingMS is what platform.remaining_ms returns for the rest of the
	// test, nil to read the recording's values (#2004).
	RemainingMS        *int64
	scriptenv.Override // what platform.env and platform.environment read once a test sets them (#3077)
}

// runBinding is what "run" is bound to: the frozen record, or in a test whose
// inputs can be set, a record read afresh from them on every access.
func (h *hostState) runBinding() starlark.Value {
	if h.opts.Test == nil || h.opts.Test.Inputs == nil {
		return h.runValue()
	}
	return &testRun{h: h}
}

// testRun is run in a test: the record the test's inputs make, rebuilt from
// them on each access and frozen like a run's, so a script reads it exactly
// as it reads a run's.
type testRun struct{ h *hostState }

func (r *testRun) record() *starlarkstruct.Struct {
	in, params, state, call, data := r.h.opts.Test.Inputs, r.h.opts.Params, r.h.opts.State, r.h.opts.Call, r.h.opts.Data
	if in.Set {
		params, state = in.Params, in.State
	}
	if in.Call != nil {
		call = in.Call
	}
	if in.Data != nil {
		data = in.Data
	}
	return r.h.runRecord(params, state, call, data)
}

// String, Type, Freeze, Truth and Hash make testRun read as the run record.
func (r *testRun) String() string { return r.record().String() }

// Type is the record's.
func (r *testRun) Type() string { return r.record().Type() }

// Freeze has nothing to freeze: every record handed out is frozen.
func (*testRun) Freeze() {}

// Truth is the record's.
func (*testRun) Truth() starlark.Bool { return starlark.True }

// Hash refuses, as the record's does.
func (r *testRun) Hash() (uint32, error) { return r.record().Hash() } //nolint:wrapcheck // the record's own refusal

// Attr reads one field of the record.
func (r *testRun) Attr(name string) (starlark.Value, error) {
	return r.record().Attr(name) //nolint:wrapcheck // the record's own "no such field"
}

// AttrNames is the record's.
func (r *testRun) AttrNames() []string { return r.record().AttrNames() }
