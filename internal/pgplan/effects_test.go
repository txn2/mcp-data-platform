package pgplan

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// answers is a transaction that answers each read with its rows, or fails the
// one that holds fails.
type answers struct {
	changed []string
	locks   []Lock
	fails   string
}

var errDown = errors.New("the connection is gone")

func (a answers) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	if a.fails != "" && strings.Contains(sql, a.fails) {
		return nil, errDown
	}
	rows := &textRows{}
	if strings.Contains(sql, "pg_locks") {
		for _, l := range a.locks {
			rows.rows = append(rows.rows, []string{l.Relation, l.Mode})
		}
		return rows, nil
	}
	for _, c := range a.changed {
		rows.rows = append(rows.rows, []string{c})
	}
	return rows, nil
}

type textRows struct {
	pgx.Rows
	rows [][]string
	at   int
}

func (*textRows) Close()       {}
func (*textRows) Err() error   { return nil }
func (r *textRows) Next() bool { r.at++; return r.at <= len(r.rows) }
func (r *textRows) Scan(dest ...any) error {
	for i := range dest {
		text, ok := dest[i].(*string)
		if !ok {
			return fmt.Errorf("column %d is a text, and is read into a %T", i, dest[i])
		}
		*text = r.rows[r.at-1][i]
	}
	return nil
}

func TestEffects(t *testing.T) {
	ctx := context.Background()
	locks := []Lock{{Relation: "dev.orders", Mode: "AccessExclusiveLock"}}
	changed, took, err := Effects(ctx, answers{changed: []string{"dev.orders", "dev.orders.total"}, locks: locks})
	require.NoError(t, err)
	assert.Equal(t, []string{"dev.orders", "dev.orders.total"}, changed)
	assert.Equal(t, locks, took)

	changed, took, err = Effects(ctx, answers{})
	require.NoError(t, err)
	assert.NotNil(t, changed, "an empty list is [], never null")
	assert.NotNil(t, took, "an empty list is [], never null")

	for _, fails := range []string{"pg_attribute", "pg_locks"} {
		_, _, err = Effects(ctx, answers{fails: fails})
		require.ErrorIs(t, err, errDown, fails)
	}
}
