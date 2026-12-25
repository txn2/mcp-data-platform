package whadmin

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whoutbox"
	"github.com/txn2/mcp-data-platform/internal/webhook/whpgstate"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// fakeDatabase records the connections it was asked to check and refuses
// while refuse is set.
type fakeDatabase struct {
	checked []string
	refuse  error
	state   whpgstate.State
	waiting OutboxWaiting
}

func (f *fakeDatabase) Tables(_ context.Context, connection string) ([]whoutbox.Table, bool, error) {
	f.checked = append(f.checked, connection)
	return []whoutbox.Table{{Name: "public.outbox", Outbox: true, Usable: true}}, true, f.refuse
}

func (f *fakeDatabase) Waiting(context.Context, whsource.Source) (OutboxWaiting, error) {
	return f.waiting, f.refuse
}

func (f *fakeDatabase) Check(_ context.Context, src whsource.Source) error {
	f.checked = append(f.checked, src.Config.Postgres.Connection)
	return f.refuse
}

func (f *fakeDatabase) Listener(context.Context, string) (whpgstate.State, error) {
	return f.state, nil
}

func postgresInput() whsource.Source {
	return whsource.Source{
		Name: "orders-outbox", Enabled: true, Connection: "scratch", CreatedBy: "admin@example.com",
		Config: whsource.Config{Input: whsource.InputPostgres, Postgres: &whsource.Postgres{
			Connection: "orders", Mode: whsource.PostgresOutbox, Table: "public.outbox",
		}},
	}
}

func TestCreateAndUpdate_CheckTheDatabase(t *testing.T) {
	r := newRig()
	db := &fakeDatabase{refuse: errBoom}
	r.svc.deps.Database = db

	_, err := r.svc.Create(ctx, postgresInput())
	require.ErrorIs(t, err, whsource.ErrInvalid, "a database the listener cannot read is refused")
	assert.ErrorContains(t, err, "the source's database could not be read (outbox public.outbox on connection orders): boom")
	assert.Zero(t, r.tables.created, "nothing is built for a refused source")

	_, err = r.svc.Create(ctx, input())
	require.NoError(t, err, "an http source is never checked")

	db.refuse = nil
	src, err := r.svc.Create(ctx, postgresInput())
	require.NoError(t, err)
	assert.Equal(t, whsource.InputPostgres, src.Config.Input)

	cfg := postgresInput().Config
	cfg.Postgres.Connection = "billing"
	db.refuse = errBoom
	_, err = r.svc.Update(ctx, "orders-outbox", Update{Config: cfg})
	require.ErrorIs(t, err, whsource.ErrInvalid)
	db.refuse = nil
	src, err = r.svc.Update(ctx, "orders-outbox", Update{Config: cfg})
	require.NoError(t, err)
	assert.Equal(t, "billing", src.Config.Postgres.Connection)
	assert.Equal(t, []string{"orders", "orders", "billing", "billing"}, db.checked)
}

func TestListener(t *testing.T) {
	r := newRig()
	got, err := r.svc.Listener(ctx, "orders-outbox")
	require.NoError(t, err)
	assert.Equal(t, whpgstate.State{}, got, "no database reports no listener")

	r.svc.deps.Database = &fakeDatabase{state: whpgstate.State{Replica: "platform-0", Delivered: 4}}
	got, err = r.svc.Listener(ctx, "orders-outbox")
	require.NoError(t, err)
	assert.Equal(t, "platform-0", got.Replica)
}

// A postgres source saved disabled is not read, and says when it will be;
// enabling it runs the check and is refused while the outbox is missing
// (#3152).
func TestDisabledSource_IsCheckedWhenEnabled(t *testing.T) {
	r := newRig()
	db := &fakeDatabase{refuse: errBoom}
	r.svc.deps.Database = db

	in := postgresInput()
	in.Enabled = false
	src, err := r.svc.Create(ctx, in)
	require.NoError(t, err, "a disabled source saves without reading its outbox")
	assert.Empty(t, db.checked)
	got := r.svc.Warnings(ctx, src)
	require.Len(t, got, 1)
	assert.Contains(t, got[0], "the source is disabled, so its outbox public.outbox on connection orders was not read")

	_, err = r.svc.Update(ctx, "orders-outbox", Update{Config: in.Config})
	require.NoError(t, err, "a disabled source's edit is not checked either")
	assert.Empty(t, db.checked)

	on := true
	_, err = r.svc.Update(ctx, "orders-outbox", Update{Enabled: &on, Config: in.Config})
	require.ErrorIs(t, err, whsource.ErrInvalid, "enabling runs the check")
	require.ErrorContains(t, err, "boom")
	assert.Equal(t, []string{"orders"}, db.checked)

	db.refuse = nil
	src, err = r.svc.Update(ctx, "orders-outbox", Update{Enabled: &on, Config: in.Config})
	require.NoError(t, err)
	assert.True(t, src.Enabled)
	assert.Empty(t, r.svc.Warnings(ctx, src))

	notify := postgresInput()
	notify.Enabled = false
	notify.Config.Postgres.Mode, notify.Config.Postgres.Table, notify.Config.Postgres.Channels = "notify", "", []string{"orders", "refunds"}
	assert.Contains(t, waitingCheck(notify), "its channels orders, refunds on connection orders was not read")
	assert.Empty(t, waitingCheck(input()))
}
