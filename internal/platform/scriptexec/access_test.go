package scriptexec

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/runstate"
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
