package scriptevents

import (
	"context"
	"errors"
	"regexp"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

type pins map[string]int

func (p pins) ForScript(_ context.Context, _, env string) (*appenv.Script, error) {
	v, ok := p[env]
	if !ok {
		return nil, appenv.ErrNoEnvironment
	}
	return &appenv.Script{OK: true, Environment: env, Version: v}, nil
}

// An event run of a handler naming an environment runs that environment's
// pinned version and records the environment (#2696); a script with a handler
// in two environments runs once in each, each run kept under its own event
// key (#3255).
func TestStored_RunsInTheHandlersEnvironment(t *testing.T) {
	base := &fakeStore{bound: map[string][]Bound{"shop": {{ScriptID: "s1", Environment: "dev"}}}}
	scripts := fakeScripts{scripts: map[string]*script.Script{"s1": liveScript("s1")}, versions: map[string]*script.Version{"s1": {ID: "v1", Version: 1}}}
	e := &Enqueuer{Store: base, Bindings: &Bindings{Reader: base}, Scripts: scripts, Environments: pins{"dev": 1}}
	e.Stored(t.Context(), "shop", events("ev1"))
	require.Len(t, base.enqueued, 1)
	run := base.enqueued[0][0]
	assert.Equal(t, "dev", run.Environment)
	assert.Equal(t, "ev1@dev", run.EventID, "kept under the dev handler's own key")
	assert.Equal(t, "ev1", run.Event[KeyID], "run.event carries the event's own id")

	base.enqueued = nil
	e.Environments = pins{}
	e.Stored(t.Context(), "shop", events("ev2"))
	assert.Empty(t, base.enqueued, "an environment the application lacks enqueues nothing")
	assert.Len(t, base.notRun["s1@dev"], 1, "the reason is kept on the dev handler")
}

func TestStored_OneRunPerHandler(t *testing.T) {
	base := &fakeStore{bound: map[string][]Bound{"shop": {{ScriptID: "s1", Environment: "dev"}, {ScriptID: "s1"}}}}
	scripts := fakeScripts{scripts: map[string]*script.Script{"s1": liveScript("s1")}, versions: map[string]*script.Version{"s1": {ID: "v1", Version: 1}}}
	e := &Enqueuer{Store: base, Bindings: &Bindings{Reader: base}, Scripts: scripts, Environments: pins{"dev": 1, "": 2}}
	e.Stored(t.Context(), "shop", events("ev1"))
	require.Len(t, base.enqueued, 2)
	keys := []string{base.enqueued[0][0].EventID, base.enqueued[1][0].EventID}
	assert.ElementsMatch(t, []string{"ev1@dev", "ev1"}, keys)
}

func TestSetHandlerEnvironmentStore(t *testing.T) {
	s, mock := mockStore(t)
	ctx := context.Background()
	update := regexp.QuoteMeta("SET environment = $2")
	mock.ExpectExec(update).WithArgs("wh1", "dev", "admin", nil).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.SetHandlerEnvironment(ctx, "wh1", "dev", "admin", nil))
	mock.ExpectExec(update).WillReturnResult(sqlmock.NewResult(0, 0))
	require.ErrorIs(t, s.SetHandlerEnvironment(ctx, "gone", "dev", "admin", nil), ErrHandlerNotFound)
	mock.ExpectExec(update).WillReturnError(errors.New("down"))
	require.Error(t, s.SetHandlerEnvironment(ctx, "wh1", "dev", "admin", nil))
	mock.ExpectExec(update).WillReturnError(&pq.Error{Code: "23505"})
	require.ErrorIs(t, s.SetHandlerEnvironment(ctx, "wh1", "prod", "admin", nil), ErrHandlerTaken, "an environment with a handler for the source refuses the move")
	require.NoError(t, mock.ExpectationsWereMet())
}
