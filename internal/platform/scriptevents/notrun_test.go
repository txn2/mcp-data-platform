package scriptevents

import (
	"context"
	"database/sql/driver"
	"errors"
	"regexp"
	"slices"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/platform/schedulefire"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// secretText stands for what a reason never repeats: a payload, a stored
// value, a database error's text.
const secretText = "hunter2-canary"

// versionErr fails every version read.
type versionErr struct{ fakeScripts }

func (versionErr) GetVersion(context.Context, string, int) (*script.Version, error) {
	return nil, errors.New("pq: " + secretText)
}

// #3193: each way an event starts no run is kept on the handler: how many
// events, the last one's id and time, and a reason from the platform's own
// sentences.
func TestStored_KeepsWhyAnEventStartedNoRun(t *testing.T) {
	disabled, live := liveScript("s1"), liveScript("s1")
	disabled.Enabled = false
	version := func(params ...script.Param) map[string]*script.Version {
		return map[string]*script.Version{"s1": {ID: "v1", Version: 2, Params: params}}
	}
	has := map[string]*script.Script{"s1": live}
	bound := func() *fakeStore { return &fakeStore{scripts: map[string][]string{"shop": {"s1"}}} }
	down := errors.New("pq: " + secretText)

	for name, tc := range map[string]struct {
		store   *fakeStore
		scripts Scripts
		envs    appenv.Resolver
		env     string
		script  string
		want    string
	}{
		"a required parameter": {
			store: bound(), script: "s1", want: "the script needs a value for `region`, and an event gives it none; give `region` a default in the script",
			scripts: fakeScripts{scripts: has, versions: version(script.Param{Name: "region", Type: script.ParamTypeString, Required: true})},
		},
		"two required parameters": {
			store: bound(), script: "s1", want: "the script needs values for `region`, `day`, and an event gives it none; give each a default in the script",
			scripts: fakeScripts{scripts: has, versions: version(
				script.Param{Name: "region", Type: script.ParamTypeString, Required: true},
				script.Param{Name: "limit", Type: script.ParamTypeInt, Required: true, Default: 5},
				script.Param{Name: "day", Type: script.ParamTypeString, Required: true},
			)},
		},
		"a default that does not fit": {
			store: bound(), script: "s1", want: "the default of `limit` does not fit its type; correct it in the script",
			scripts: fakeScripts{scripts: has, versions: version(script.Param{Name: "limit", Type: script.ParamTypeInt, Default: secretText})},
		},
		"a disabled script": {
			store: bound(), script: "s1", want: "the script is disabled",
			scripts: fakeScripts{scripts: map[string]*script.Script{"s1": disabled}, versions: version()},
		},
		"a deleted script": {store: bound(), script: "s1", want: "the script does not exist", scripts: fakeScripts{}},
		"no release": {
			store: bound(), script: "s1", env: "prod", envs: pins{"prod": 0},
			want:    "environment prod runs no release that holds script s1; release or promote one to it",
			scripts: fakeScripts{scripts: has, versions: version()},
		},
		"no version": {store: bound(), script: "s1", want: "version 2 of the script is missing from its history", scripts: fakeScripts{scripts: has}},
		"a version that cannot be read": {
			store: bound(), script: "s1", want: reasonNotRead, scripts: versionErr{fakeScripts{scripts: has}},
		},
		"a script that cannot be read": {store: bound(), script: "s1", want: reasonNotRead, scripts: fakeScripts{err: down}},
		"a run that cannot be queued": {
			store:  &fakeStore{scripts: map[string][]string{"shop": {"s1"}}, enqErr: down},
			script: "s1", want: reasonNotQueued, scripts: fakeScripts{scripts: has, versions: version()},
		},
		"bindings that cannot be read": {store: &fakeStore{listErr: down}, script: "", want: reasonNotRead, scripts: fakeScripts{}},
	} {
		t.Run(name, func(t *testing.T) {
			e := enqueuer(tc.store, tc.scripts, 0)
			e.Environments = tc.envs
			key := tc.script
			if tc.env != "" {
				tc.store.scripts, tc.store.bound = nil, map[string][]Bound{"shop": {{ScriptID: tc.script, Environment: tc.env}}}
				key += "@" + tc.env
			}
			evs := events("ev1", "ev2")
			evs[1].Payload = []byte(`{"note":"` + secretText + `"}`)
			evs[1].ReceivedAt = received.Add(time.Minute)
			e.Stored(t.Context(), "shop", evs)
			assert.Empty(t, tc.store.enqueued)
			assert.Equal(t, map[string][]NotRun{
				key: {{Count: 2, EventID: "ev2", ReceivedAt: received.Add(time.Minute), Reason: tc.want}},
			}, tc.store.notRun)
		})
	}
}

// What failed may be the enqueue running out of its time: the reason is still
// written. A reason that cannot be written fails nothing.
func TestStored_RecordsPastItsOwnDeadline(t *testing.T) {
	store := &fakeStore{scripts: map[string][]string{"shop": {"s1"}}, recordErr: errDown}
	e := enqueuer(store, fakeScripts{err: context.DeadlineExceeded}, 0)
	e.Timeout = time.Nanosecond
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	assert.NotPanics(t, func() { e.Stored(ctx, "shop", events("ev1")) })
	recorded := 0
	for _, n := range store.notRun {
		recorded += len(n)
	}
	assert.Equal(t, 1, recorded)
}

func TestReader_AFailedReadIsNoRefusal(t *testing.T) {
	_, _, err := Reader{Saved: versionErr{}}.Resolve(t.Context(), liveScript("s1"), "")
	require.Error(t, err)
	assert.Nil(t, schedulefire.Refused(err))
}

func TestRecordNotRun(t *testing.T) {
	s, mock := mockStore(t)
	record := regexp.QuoteMeta("SET not_run_count = not_run_count + $3")
	n := NotRun{Count: 2, EventID: "ev2", ReceivedAt: received, Reason: "the script is disabled"}
	mock.ExpectExec(record).WithArgs("shop", "s1", 2, "ev2", received, "the script is disabled", "").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.RecordNotRun(t.Context(), "shop", Bound{ScriptID: "s1"}, n))
	mock.ExpectExec(record).WithArgs("shop", "s1", 2, "ev2", received, "the script is disabled", "dev").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, s.RecordNotRun(t.Context(), "shop", Bound{ScriptID: "s1", Environment: "dev"}, n), "kept on the dev handler alone (#3255)")
	mock.ExpectExec(record).WithArgs("shop", nil, 2, "ev2", received, "the script is disabled", "").WillReturnResult(sqlmock.NewResult(0, 3))
	require.NoError(t, s.RecordNotRun(t.Context(), "shop", Bound{}, n))
	mock.ExpectExec(record).WillReturnError(errDown)
	require.ErrorIs(t, s.RecordNotRun(t.Context(), "shop", Bound{ScriptID: "s1"}, n), errDown)
	require.NoError(t, mock.ExpectationsWereMet())
}

// A run made pending clears what the handler kept, in the transaction that
// made it; a run skipped past the bound, and a handler that keeps nothing,
// write nothing to it.
func TestEnqueueEvents_ClearsWhatStartedNoRun(t *testing.T) {
	insert, cleared := regexp.QuoteMeta("INSERT INTO script_runs"), regexp.QuoteMeta(clearNotRunSQL)
	made := sqlmock.NewResult(0, 1)

	s, mock := mockStore(t)
	expectEnqueueAfter(mock, 0, true)
	mock.ExpectExec(insert).WillReturnResult(made)
	mock.ExpectExec(cleared).WithArgs("s1", "shop", "").WillReturnResult(made)
	mock.ExpectCommit()
	mock.ExpectExec(regexp.QuoteMeta("SELECT pg_notify")).WillReturnResult(sqlmock.NewResult(0, 0))
	_, err := s.EnqueueEvents(t.Context(), []*script.Run{runFor("a")}, 10)
	require.NoError(t, err)
	require.NoError(t, mock.ExpectationsWereMet())

	s, mock = mockStore(t)
	expectEnqueueAfter(mock, 10, true)
	mock.ExpectExec(insert).WillReturnResult(made)
	mock.ExpectCommit()
	got, err := s.EnqueueEvents(t.Context(), []*script.Run{runFor("a")}, 10)
	require.NoError(t, err)
	assert.Equal(t, EventEnqueue{Skipped: 1}, got)
	require.NoError(t, mock.ExpectationsWereMet())

	s, mock = mockStore(t)
	expectEnqueueAfter(mock, 0, true)
	mock.ExpectExec(insert).WillReturnResult(made)
	mock.ExpectExec(cleared).WillReturnError(errDown)
	mock.ExpectRollback()
	_, err = s.EnqueueEvents(t.Context(), []*script.Run{runFor("a")}, 10)
	require.ErrorIs(t, err, errDown)
}

func TestHandlerByID_WhatStartedNoRun(t *testing.T) {
	s, mock := mockStore(t)
	row := slices.Concat(handlerRow("wh1", "s1", "shop")[:9], []driver.Value{3, "ev9", handlerTime, "the script is disabled"})
	mock.ExpectQuery(regexp.QuoteMeta("FROM script_webhook_handlers WHERE id = $1")).WillReturnRows(sqlmock.NewRows(handlerCols).AddRow(row...))
	h, err := s.HandlerByID(t.Context(), "wh1")
	require.NoError(t, err)
	assert.Equal(t, &NotRun{Count: 3, EventID: "ev9", ReceivedAt: handlerTime, Reason: "the script is disabled"}, h.NotRun)
}
