package postgres

import (
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAddRefusesSQLThatEndsItsTransaction(t *testing.T) {
	tk, _ := schemaToolkit(&fakeLedger{exists: true}, baseConfig())
	_, text := run(t.Context(), t, tk, schemaInput{Command: schemaAdd, Version: 1, Name: "x", Up: "CREATE TABLE a (id int); COMMIT; DROP TABLE b"})
	assert.Contains(t, text, "statement 2 is COMMIT")
	_, text = run(t.Context(), t, tk, schemaInput{Command: schemaAdd, Version: 1, Name: "x", Up: "CREATE TABLE a (id int)", Down: "ROLLBACK"})
	assert.Contains(t, text, "down SQL")
	no := false
	_, text = run(t.Context(), t, tk, schemaInput{Command: schemaAdd, Version: 1, Name: "x", Up: "CREATE INDEX CONCURRENTLY i ON a (id); CREATE INDEX CONCURRENTLY j ON a (id)", Transactional: &no})
	assert.Contains(t, text, "exactly one statement")
	// A non-transactional migration's down runs alone too, so it holds one
	// statement; a transactional one's down may not run CONCURRENTLY (#2490).
	_, text = run(t.Context(), t, tk, schemaInput{
		Command: schemaAdd, Version: 1, Name: "x", Up: "CREATE INDEX CONCURRENTLY i ON a (id)",
		Down: "DROP INDEX CONCURRENTLY i; SELECT 1", Transactional: &no,
	})
	assert.Contains(t, text, "down SQL: a migration that runs outside a transaction holds exactly one statement")
	_, text = run(t.Context(), t, tk, schemaInput{Command: schemaAdd, Version: 1, Name: "x", Up: "CREATE TABLE a (id int)", Down: "DROP INDEX CONCURRENTLY IF EXISTS i"})
	assert.Contains(t, text, "add the migration with transactional=false")
}

func TestPlanOneEncodesAndLaysOutTheRows(t *testing.T) {
	sd := &pgconn.StatementDescription{Name: "stmt_x", ParamOIDs: []uint32{oidInt4}, Fields: []pgconn.FieldDescription{field("n", oidText)}}
	types := []typeInfo{fakeTypes()[oidInt4], fakeTypes()[oidText]}
	plan, values, err := planOne(0, sd, []any{json.Number("7")}, types, 10)
	require.NoError(t, err)
	assert.Equal(t, "stmt_x", plan.name)
	assert.Equal(t, [][]byte{[]byte("7")}, values)
	assert.Equal(t, []Column{{Name: "n", Type: "text"}}, plan.read.set.columns)
	assert.Equal(t, 10, plan.read.limit)
	_, _, err = planOne(1, &pgconn.StatementDescription{ParamOIDs: []uint32{oidBytea}}, []any{"not base64!"}, []typeInfo{fakeTypes()[oidBytea]}, 10)
	require.ErrorContains(t, err, "statement 2 of the batch")
}

func TestRevertMigrations(t *testing.T) {
	applied := []Applied{{Version: 1}, {Version: 2}}
	ms := []Migration{{Version: 1, Down: "DROP TABLE a"}, {Version: 2, Down: "DROP TABLE b"}}
	got, err := revertMigrations(applied, ms, -1)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, 2, got[0].Version)
	got, err = revertMigrations(applied, ms, 0)
	require.NoError(t, err)
	assert.Len(t, got, 2)
	ms[1].Down = ""
	_, err = revertMigrations(applied, ms, -1)
	require.ErrorContains(t, err, "no down SQL")
}

func TestPlanOneRefusesMismatchedTypes(t *testing.T) {
	_, _, err := planOne(0, &pgconn.StatementDescription{ParamOIDs: []uint32{oidInt4}}, []any{"1"}, nil, 10)
	require.ErrorContains(t, err, "0 types for 1 parameters")
}
