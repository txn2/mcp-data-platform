package whoutbox

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

type answers struct {
	rows [][][]any
	err  error
	asks int
}

func (a *answers) Query(context.Context, postgres.Statement) (*postgres.Result, error) {
	if a.asks >= len(a.rows) {
		return nil, a.err
	}
	a.asks++
	return &postgres.Result{Rows: a.rows[a.asks-1]}, nil
}

func TestWhy(t *testing.T) {
	assert.Equal(t, whySelect, why(found{Name: "a.b", Outbox: true, Remove: true}))
	assert.Empty(t, why(found{Name: "a.b", Outbox: true, Read: true, Remove: true}))
}

func TestList_SaysThatACountStops(t *testing.T) {
	got, _, err := List(context.Background(), &answers{rows: [][][]any{
		{{`[{"name":"a.outbox","outbox":true,"read":true,"remove":true}]`}},
		{{`[{"i":0,"n":10001,"oldest":"2026-12-24T08:00:00Z"}]`}},
	}}, "orders")
	require.NoError(t, err)
	assert.Equal(t, int64(maxCounted), got[0].Waiting.Rows)
	assert.True(t, got[0].Waiting.More)
}

func TestList_Failures(t *testing.T) {
	down := errors.New("the database is away")
	for name, a := range map[string]*answers{
		"the first question": {err: down},
		"no row":             {rows: [][][]any{{}}},
		"no text":            {rows: [][][]any{{{1}}}},
		"no JSON":            {rows: [][][]any{{{"x"}}}},
		"the count":          {rows: [][][]any{{{`[{"name":"a.outbox","outbox":true,"read":true,"remove":true}]`}}}, err: down},
	} {
		_, _, err := List(context.Background(), a, "orders")
		assert.ErrorContains(t, err, "orders", name)
	}
	_, err := Count(context.Background(), &answers{}, "orders", []string{"Mixed.Case"})
	assert.Error(t, err)
}
