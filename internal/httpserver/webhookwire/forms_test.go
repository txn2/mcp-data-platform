package webhookwire

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcollect"
	"github.com/txn2/mcp-data-platform/internal/pglisten"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptevents"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/webhook/receiver"
	"github.com/txn2/mcp-data-platform/internal/webhook/whadmin"
	"github.com/txn2/mcp-data-platform/internal/webhook/whevent"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// noSources is a source store holding none.
type noSources struct{}

func (noSources) List(context.Context) ([]whsource.Source, error) { return nil, nil }
func (noSources) Get(context.Context, string) (whsource.Source, error) {
	return whsource.Source{}, whsource.ErrNotFound
}
func (noSources) Create(context.Context, whsource.Source) error { return nil }
func (noSources) Update(context.Context, whsource.Source) (time.Time, error) {
	return time.Time{}, nil
}

func (noSources) SetEnabled(context.Context, string, bool) (time.Time, error) {
	return time.Time{}, nil
}

func (noSources) Reminded(context.Context, string, time.Time, time.Duration) (bool, error) {
	return false, nil
}
func (noSources) NotReminded(context.Context, string) error               { return nil }
func (noSources) LastReminded(context.Context, string) (time.Time, error) { return time.Time{}, nil }
func (noSources) Delete(context.Context, string) error                    { return nil }

type formRunner struct{ c *epcollect.Collector }

func (f *formRunner) SetCollector(c *epcollect.Collector) { f.c = c }

type formCommands struct{ f epcmd.FormSources }

func (f *formCommands) SetForms(s epcmd.FormSources) { f.f = s }

// #2178: forms store through this replica's receiver, endpoint_set makes a
// form's source through the source service, and platform.decrypt is answered.
func TestAttachForms(t *testing.T) {
	w := &Webhooks{Service: whadmin.New(whadmin.Deps{Sources: noSources{}}), receiver: receiver.New(receiver.Config{}), files: &formFiles{}}
	run, cmds, tokens := &formRunner{}, &formCommands{}, &scripttoken.Issuer{}
	w.AttachForms(FormDeps{Runner: run, Commands: cmds, Tokens: tokens, MaxFileBytes: func(context.Context) int64 { return 1 << 20 }})
	require.NotNil(t, run.c)
	assert.Same(t, w.receiver, run.c.Writer)
	assert.True(t, run.c.CanSaveFiles(), "#2333: a form's files are saved through the source's library")
	assert.Equal(t, int64(1<<20), run.c.MaxFileBytes(t.Context()))
	require.NotNil(t, cmds.f)

	_, err := tokens.Bind(scripttoken.Binding{ScriptID: "s"}, nil).CallTool(context.Background(), scripttoken.CapabilityDecrypt,
		map[string]any{"form": "nope", "payload": map[string]any{}})
	require.ErrorContains(t, err, `no form named "nope"`, "the decrypter is attached")
}

// A replica without the receiver refuses each submission rather than
// dropping it.
func TestAttachForms_NoReceiver(t *testing.T) {
	w := &Webhooks{Service: whadmin.New(whadmin.Deps{})}
	run := &formRunner{}
	w.AttachForms(FormDeps{Runner: run, Commands: &formCommands{}, Tokens: &scripttoken.Issuer{}})
	require.NotNil(t, run.c)
	assert.False(t, run.c.CanSaveFiles(), "a replica without the receiver saves no file")
	err := run.c.Store(context.Background(), epcollect.Submission{ScriptID: "s"})
	require.ErrorIs(t, err, errNoReceiver)
	src, ok := noReceiver{}.FormSource(context.Background(), "s")
	assert.True(t, ok)
	assert.True(t, src.IsForm())
	require.ErrorIs(t, noReceiver{}.Deliver(context.Background(), whsource.Source{}, whevent.Event{}, nil), errNoReceiver)
}

func TestAttachForms_NoWebhooks(t *testing.T) {
	var none *Webhooks
	run := &formRunner{}
	none.AttachForms(FormDeps{Runner: run})
	assert.Nil(t, run.c, "a deployment without webhooks stores nothing, as before")
}

// #2480: the listener that drops the enqueuer's map starts with the feature
// and stops with it; a database that never answers leaves the map to its
// re-read interval and does not hold up Stop.
func TestStartBindings(t *testing.T) {
	w := &Webhooks{bindings: pglisten.New("postgres://127.0.0.1:1/none?sslmode=disable&connect_timeout=1",
		scriptevents.BindingsChannel, &scriptevents.Bindings{})}
	w.startBindings(t.Context())
	w.bindings.Stop()
	(&Webhooks{}).startBindings(t.Context())
}

func TestAttachScriptRuns(t *testing.T) {
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	w := &Webhooks{}
	w.wireEventRuns(db, "", 5)
	assert.Nil(t, w.bindings, "no DSN, no listener: the map is re-read on its interval")
	w.wireEventRuns(db, "postgres://127.0.0.1:1/none", 5)
	assert.NotNil(t, w.bindings)
	var none *Webhooks
	none.AttachScriptRuns(nil)
}
