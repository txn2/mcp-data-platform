package appsvc

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appoutbox"
	"github.com/txn2/mcp-data-platform/internal/application/appschema"
)

// fakeOutboxes is webhook sources by name: each one's outbox table, whether
// it is disabled, and the tables that exist.
type fakeOutboxes struct {
	tables   map[string]string
	disabled map[string]bool
	exists   map[string]bool
	enabled  []string
	failRead error
	failOn   error
}

func (f *fakeOutboxes) Waiting(_ context.Context, name, connection string) (table string, waiting bool, err error) {
	if f.failRead != nil {
		return "", false, f.failRead
	}
	table, ok := f.tables[name]
	if !ok || connection != "orders" || !f.disabled[name] {
		return "", false, nil
	}
	return table, !f.exists[table], nil
}

func (f *fakeOutboxes) Enable(_ context.Context, name string) error {
	f.enabled = append(f.enabled, name)
	f.disabled[name] = false
	return f.failOn
}

// createsTable makes a release of the fake schema create table.
type createsTable struct {
	*fakeSchema
	out   *fakeOutboxes
	table string
}

func (c createsTable) ApplyIn(ctx context.Context, at appschema.Target, actor string, upTo int) (*appschema.Applied, error) {
	c.out.exists[c.table] = true
	return c.fakeSchema.ApplyIn(ctx, at, actor, upTo)
}

// A disabled outbox source that is a part of an application waits for its
// environment's first release, and that release, which creates its table,
// enables it (#3152). A source disabled with its table there is left alone.
func TestOutboxSource_WaitsAndIsEnabledByTheRelease(t *testing.T) {
	ctx := context.Background()
	fx := stagingProd(t)
	_, err := fx.svc.AddPart(ctx, jane, "shop", application.KindSchema, "orders/orders")
	require.NoError(t, err)
	out := &fakeOutboxes{
		tables:   map[string]string{"orders-hook": "orders_staging.signups_outbox", "paused": "orders_staging.audit_outbox"},
		disabled: map[string]bool{"orders-hook": true, "paused": true},
		exists:   map[string]bool{"orders_staging.audit_outbox": true},
	}
	fx.svc.Outboxes = out
	fx.svc.Sources = fakeSources{"orders-hook": true, "paused": true}
	_, err = fx.svc.AddPart(ctx, admin, "shop", application.KindSource, "orders-hook")
	require.NoError(t, err)
	_, err = fx.svc.AddPart(ctx, admin, "shop", application.KindSource, "paused")
	require.NoError(t, err)

	a, err := fx.svc.Find(ctx, "shop")
	require.NoError(t, err)
	parts := fx.svc.MarkWaiting(ctx, a, fx.svc.Describe(ctx, admin, a.Parts, nil))
	waits := map[string]*appoutbox.Wait{}
	for _, p := range parts {
		if p.Kind == application.KindSource {
			waits[p.ID] = p.Waiting
		}
	}
	require.NotNil(t, waits["orders-hook"])
	assert.Equal(t, appoutbox.Wait{Table: "orders_staging.signups_outbox", Environment: "staging"}, *waits["orders-hook"])
	assert.Nil(t, waits["paused"], "a source whose table exists waits for nothing")

	fx.svc.Schema = createsTable{fakeSchema: fx.schema, out: out, table: "orders_staging.signups_outbox"}
	fx.schema.pending = []int{3}
	_, err = fx.svc.Release(ctx, admin, "shop", "first")
	require.NoError(t, err)
	assert.Equal(t, []string{"orders-hook"}, out.enabled, "only the source whose table the release created is enabled")
}

// A failure reading a source or enabling it is logged; the page and the
// release carry on.
func TestOutboxSource_FailuresAreLogged(t *testing.T) {
	ctx := context.Background()
	fx := stagingProd(t)
	_, err := fx.svc.AddPart(ctx, jane, "shop", application.KindSchema, "orders/orders")
	require.NoError(t, err)
	_, err = fx.svc.AddPart(ctx, admin, "shop", application.KindSource, "orders-hook")
	require.NoError(t, err)
	out := &fakeOutboxes{
		tables:   map[string]string{"orders-hook": "orders_staging.signups_outbox"},
		disabled: map[string]bool{"orders-hook": true}, exists: map[string]bool{}, failRead: errors.New("down"),
	}
	fx.svc.Outboxes = out
	a, _ := fx.svc.Find(ctx, "shop")
	parts := fx.svc.MarkWaiting(ctx, a, fx.svc.Describe(ctx, admin, a.Parts, nil))
	for _, p := range parts {
		assert.Nil(t, p.Waiting)
	}

	out.failRead, out.failOn = nil, errors.New("locked")
	fx.svc.Schema = createsTable{fakeSchema: fx.schema, out: out, table: "orders_staging.signups_outbox"}
	_, err = fx.svc.Release(ctx, admin, "shop", "first")
	require.NoError(t, err, "a source that could not be enabled does not fail the release")
	assert.Equal(t, []string{"orders-hook"}, out.enabled)

	assert.Empty(t, appoutbox.Waiting(ctx, nil, a), "with no store nothing waits")
}
