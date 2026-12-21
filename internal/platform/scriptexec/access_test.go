package scriptexec

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptgate"
	"github.com/txn2/mcp-data-platform/internal/runstate"
	"github.com/txn2/mcp-data-platform/internal/storedfile"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type refusals map[string]string

func (r refusals) RunRefusal(address string) string { return r[address] }

// A run acting for a person set to No access is not executed: its owner may
// not trigger it and its author's roles may not act (#2269).
func TestRunner_RefusesARunForAPersonWithNoAccess(t *testing.T) {
	sc, v, run := executableState()
	sc.OwnerEmail, v.Author = "owner@example.com", "author@example.com"
	for _, address := range []string{"owner@example.com", "author@example.com"} {
		r := newRunner(&fakeRuns{}, Config{Access: refusals{address: address + " is set to No access"}})
		out := r.execute(context.Background(), run, sc, v)
		require.Equal(t, script.RunStatusFailed, out.result.Status)
		assert.False(t, out.retryable)
		assert.Equal(t, runstate.CauseRefused, out.result.Cause)
		assert.Equal(t, "Not run: "+address+" is set to No access", out.result.Error)
	}

	// A watch run acts as the approving administrator, who is checked instead.
	run.RunAs = &runstate.RunAs{Email: "approver@example.com"}
	r := newRunner(&fakeRuns{}, Config{Access: refusals{"approver@example.com": "approver@example.com is set to No access"}})
	assert.Equal(t, runstate.CauseRefused, r.execute(context.Background(), run, sc, v).result.Cause)

	// Nobody refused: the run goes on to open its session.
	r = newRunner(&fakeRuns{}, Config{Access: refusals{}})
	assert.True(t, r.execute(context.Background(), run, sc, v).retryable, "no server, so the session fails next")
}

// heldVersions is the versions runs are held to, as the test has them.
type heldVersions struct {
	scriptgate.Store
	err error
}

func (h heldVersions) Held(context.Context, string) ([]scriptgate.Held, error) { return nil, h.err }

// A run that goes on after an approval is held to the version approved before
// anything opens. One whose file is gone fails, and one whose versions could
// not be read is tried again (#2439).
func TestRunner_ARunHeldToAVersionItCannotRead(t *testing.T) {
	sc, v, run := executableState()
	run.ContinuesRunID = "dpx_waited"
	for _, tt := range []struct {
		err       error
		cause     string
		retryable bool
	}{
		{&scriptgate.GoneError{Version: 7, Kind: "resource"}, runstate.CauseRefused, false},
		{errors.New("the database is away"), runstate.CausePlatform, true},
	} {
		r := newRunner(&fakeRuns{}, Config{Gate: scriptgate.New(scriptgate.Config{
			Approvals: struct{ scriptgate.Approvals }{}, Files: struct{ storedfile.Finder }{}, Store: heldVersions{err: tt.err},
			Caller: middleware.GetPlatformContext, Classifier: &toolwrite.Classifier{},
		})})
		out := r.execute(context.Background(), run, sc, v)
		assert.Equal(t, script.RunStatusFailed, out.result.Status)
		assert.Equal(t, tt.cause, out.result.Cause)
		assert.Equal(t, tt.retryable, out.retryable)
		assert.Equal(t, tt.err.Error(), out.result.Error)
	}
}

func TestNotInEnvironment(t *testing.T) {
	run := &script.Run{Environment: "prod"}
	out := notInEnvironment(run, fmt.Errorf("sync is in no release of prod: %w", appenv.ErrNotReleased))
	assert.Equal(t, runstate.CauseRefused, out.result.Cause)
	assert.Contains(t, out.result.Error, "Not run: sync is in no release of prod")
	assert.False(t, out.retryable)

	out = notInEnvironment(run, errors.New("down"))
	assert.Equal(t, "reading the run's environment prod failed: down", out.result.Error)
	assert.True(t, out.retryable)
}
