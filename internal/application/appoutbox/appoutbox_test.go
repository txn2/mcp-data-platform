package appoutbox

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/application"
)

// store is sources by name with their outbox table; a table in exists is
// readable.
type store struct {
	tables  map[string]string
	exists  map[string]bool
	enabled []string
	failOn  map[string]error
}

func (s *store) Waiting(_ context.Context, name, _ string) (table string, waiting bool, err error) {
	if failed := s.failOn[name]; failed != nil {
		return "", false, failed
	}
	table, ok := s.tables[name]
	return table, ok && !s.exists[table], nil
}

func (s *store) Enable(_ context.Context, name string) error {
	s.enabled = append(s.enabled, name)
	return s.failOn["enable:"+name]
}

func shop() *application.Application {
	return &application.Application{
		Name: "shop", Connection: "orders", Schema: "orders",
		Environments: []application.Environment{{Name: "dev", Schema: "orders_dev", Release: 2}, {Name: "prod"}},
		Parts: []application.Part{
			{Kind: application.KindSource, ID: "signups"},
			{Kind: application.KindSource, ID: "refunds"},
			{Kind: application.KindSource, ID: "broken"},
			{Kind: application.KindSource, ID: "elsewhere"},
			{Kind: application.KindScript, ID: "s1"},
		},
	}
}

func schemaOf(a *application.Application) func(*application.Environment) string {
	return func(e *application.Environment) string {
		if e.Schema != "" {
			return e.Schema
		}
		return a.Schema
	}
}

// A source part waits for its table in the environment whose schema holds
// it; one whose table is readable, one that cannot be read, one on a schema
// no environment runs in and an application with no schema show nothing
// (#3152).
func TestWaits(t *testing.T) {
	ctx := context.Background()
	st := &store{
		tables: map[string]string{"signups": "orders.outbox", "refunds": "orders_dev.outbox", "elsewhere": "public.outbox"},
		exists: map[string]bool{"orders_dev.outbox": false}, failOn: map[string]error{"broken": errors.New("down")},
	}
	a := shop()
	got := Waits(ctx, st, a, schemaOf(a))
	assert.Equal(t, map[string]*Wait{
		"signups": {Table: "orders.outbox", Environment: "prod"},
		"refunds": {Table: "orders_dev.outbox", Environment: "dev", Released: true},
	}, got, "a table in no environment's schema is not told")
	assert.Empty(t, Waiting(ctx, nil, a))
	a.Connection = ""
	assert.Empty(t, Waiting(ctx, st, a))
}

// The release that creates a waiting source's table enables it; a source
// still waiting is left off, and a failed enable is logged.
func TestEnableCreated(t *testing.T) {
	ctx := context.Background()
	st := &store{
		tables: map[string]string{"signups": "orders.outbox", "refunds": "orders_dev.outbox"},
		exists: map[string]bool{}, failOn: map[string]error{"enable:signups": errors.New("locked")},
	}
	a := shop()
	before := Waiting(ctx, st, a)
	EnableCreated(ctx, st, a, nil)
	assert.Empty(t, st.enabled, "nothing waited")
	st.exists["orders.outbox"] = true
	EnableCreated(ctx, st, a, before)
	assert.Equal(t, []string{"signups"}, st.enabled)
}
