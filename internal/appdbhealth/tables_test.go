package appdbhealth

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
)

// answers is a database that answers every statement alike.
type answers struct {
	value any
	err   error
}

func (a answers) Query(context.Context, postgres.Statement) (*postgres.Result, error) {
	if a.err != nil {
		return nil, a.err
	}
	return &postgres.Result{Columns: []postgres.Column{{Name: "tables"}}, Rows: [][]any{{a.value}}}, nil
}

func TestTables(t *testing.T) {
	got, err := Tables(context.Background(), answers{value: `[
		{"schema":"public","name":"orders","size_bytes":9007199254740993,"row_estimate":10,"live_tuples":60,"dead_tuples":40,"last_autovacuum":"2026-12-22T10:00:00.5+00:00"},
		{"schema":"loyalty","name":"members","size_bytes":5,"row_estimate":90,"live_tuples":1,"dead_tuples":0,"last_vacuum":"2026-12-23T10:00:00+00:00"}]`}, "shop")
	require.NoError(t, err)
	assert.Equal(t, int64(9007199254740993), got[0].SizeBytes, "a size is not rounded")
	assert.InDelta(t, 0.4, got[0].DeadRatio, 1e-9)
	for order, first := range map[string]string{
		"": "orders", "name": "members", "size": "members", "-size": "orders", "-rows": "members", "-dead": "orders",
		"-vacuumed": "members", "analyzed": "orders",
	} {
		name, desc := strings.CutPrefix(order, "-")
		items, counts := TableList.Of(got, listquery.Request{Sort: name, Desc: desc, Page: 1, PerPage: 50})
		assert.Equal(t, first, items[0].Name, order)
		assert.Equal(t, 2, counts.Total)
	}

	for _, bad := range []answers{{err: errors.New("down")}, {value: "not json"}} {
		_, err := Tables(context.Background(), bad, "shop")
		require.Error(t, err)
	}
}

// scripted answers each statement by a part of its text.
type scripted map[string]*postgres.Result

func (s scripted) Query(_ context.Context, st postgres.Statement) (*postgres.Result, error) {
	for part, res := range s {
		if strings.Contains(st.SQL, part) {
			return res, nil
		}
	}
	return &postgres.Result{}, nil
}

// Every session is marked by whether the platform would stop it: its own
// roles in this database, and no other.
func TestMarkStoppable(t *testing.T) {
	cols := []postgres.Column{{Name: "pid"}, {Name: "usename"}, {Name: "blocked_by"}, {Name: "query"}}
	holders := []postgres.Column{{Name: "pid"}, {Name: "usename"}, {Name: "here"}, {Name: "query"}}
	r := Read(context.Background(), scripted{
		"cardinality(pg_blocking_pids":  {Columns: cols, Rows: [][]any{{int64(1), "store_app", []any{int64(7), int64(8), int64(9)}, "UPDATE a"}}},
		"IS NOT DISTINCT FROM current_": {Columns: holders, Rows: [][]any{{int64(7), "store_app", true, "x"}, {int64(8), "backup", true, "y"}, {int64(9), "store_app", false, "z"}}},
	}, "shop", Options{})
	r.Sessions = []Session{{PID: 1, User: "store_app"}, {PID: 2, User: "backup"}}
	r.MarkStoppable([]string{"store_app"})
	require.Len(t, r.Blocking, 1)
	require.Len(t, r.Blocking[0].Holders, 3)
	assert.True(t, r.Blocking[0].Holders[0].MayStop)
	assert.False(t, r.Blocking[0].Holders[1].MayStop, "another role's")
	assert.False(t, r.Blocking[0].Holders[2].MayStop, "in another database")
	assert.True(t, r.Blocking[0].MayStop)
	assert.True(t, r.Sessions[0].MayStop)
	assert.False(t, r.Sessions[1].MayStop)
}

// A database that does not answer is asked once.
func TestRead_Down(t *testing.T) {
	r := Read(context.Background(), answers{err: errors.New("down")}, "shop", Options{})
	assert.Equal(t, []SectionError{{Section: SectionServer, Error: "down"}}, r.Errors)
}
