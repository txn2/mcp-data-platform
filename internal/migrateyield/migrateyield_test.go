package migrateyield

import (
	"errors"
	"fmt"
	"testing"
	"testing/fstest"

	"github.com/golang-migrate/migrate/v4/database"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/lib/pq"
	"github.com/lib/pq/pqerror"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCrossed(t *testing.T) {
	assert.True(t, crossed(database.Error{OrigErr: &pq.Error{Code: codeLockNotAvailable}}))
	assert.True(t, crossed(database.Error{OrigErr: &pq.Error{Code: codeDeadlock}}))
	assert.False(t, crossed(database.Error{OrigErr: &pq.Error{Code: "42P01"}}))
	assert.False(t, crossed(database.Error{OrigErr: errors.New("the connection is gone")}))
	assert.False(t, crossed(nil))
}

func TestOneTransaction(t *testing.T) {
	assert.True(t, oneTransaction([]byte("ALTER TABLE a ADD COLUMN b INT;")))
	assert.True(t, oneTransaction([]byte("-- Another part builds the index concurrently.\nCREATE TABLE a (b INT);")))
	assert.False(t, oneTransaction([]byte("create index concurrently a_b on a (b);")))
}

func TestAfterAndBefore(t *testing.T) {
	files, err := iofs.New(fstest.MapFS{"1_a.up.sql": {}, "4_b.up.sql": {}, "5_c.up.sql": {}}, ".")
	require.NoError(t, err)
	f := Files{Driver: files}
	assert.Equal(t, []int{3, 2, 1, 0}, []int{f.after(database.NilVersion), f.after(1), f.after(4), f.after(5)})
	for version, want := range map[uint]int{1: database.NilVersion, 4: 1, 5: 4} {
		got, err := f.before(version)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
}

// Only what PostgreSQL says about the file itself counts as a try.
func TestCodeOf(t *testing.T) {
	refused := fmt.Errorf("applying a migration: %w", database.Error{OrigErr: &pq.Error{Code: "42P01"}})
	assert.Equal(t, "42P01", codeOf(refused))
	assert.Equal(t, "42P01", codeOf(&pq.Error{Code: "42P01"}))
	assert.Empty(t, codeOf(errors.New("the connection is gone")))
	assert.Empty(t, codeOf(nil))
	none := &Driver{}
	for _, code := range []pqerror.Code{"08006", "40P01", "53100", "55P03", "57P01", "58030"} {
		assert.NoError(t, none.keepFailure(nil, &pq.Error{Code: code}), "%s is not kept", code)
	}
}

// The gate asks about every tenth released file whether its version is told
// apart by the fingerprint of the schema. After a change of the fingerprint ask
// about each once, MIGRATE_CUTOFF_EVERY_FILE=1 make migrate-check, and store the
// sum of the one that passed.
func TestTheFingerprintWasAsked(t *testing.T) {
	assert.Equal(t, "b708f4f64b91b200e8ac202e28ef83b10975850b964532bf2fc12392c3ae5194", sum([]byte(sqlSchema)))
}
