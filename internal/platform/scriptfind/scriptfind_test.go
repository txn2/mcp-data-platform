package scriptfind

import (
	"context"
	"errors"
	"testing"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNamedReadsEveryOwner(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	p := Postgres{DB: db}
	cols := []string{"id", "owner_email"}
	mock.ExpectQuery("SELECT id, owner_email FROM scripts").WithArgs("weekly", maxFound).
		WillReturnRows(sqlmock.NewRows(cols).AddRow("a", "dana@example.com").AddRow("b", "lee@example.com"))
	got, err := p.Named(context.Background(), "weekly")
	require.NoError(t, err)
	assert.Equal(t, []Found{{"a", "dana@example.com"}, {"b", "lee@example.com"}}, got)
	msg := Several("weekly", got)
	assert.Contains(t, msg, "dana@example.com (mcp:script:a), lee@example.com (mcp:script:b)")
	assert.Contains(t, msg, "owner_email")

	boom := errors.New("db down")
	mock.ExpectQuery("SELECT").WillReturnError(boom)
	_, err = p.Named(context.Background(), "weekly")
	require.ErrorIs(t, err, boom)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(cols).AddRow(nil, "x"))
	_, err = p.Named(context.Background(), "weekly")
	require.Error(t, err)
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(cols).AddRow("a", "x").RowError(0, boom))
	_, err = p.Named(context.Background(), "weekly")
	require.ErrorIs(t, err, boom)
}

func TestAReferenceNamesAnID(t *testing.T) {
	const id = "0b8a2f2e-6f56-4c4e-9a55-0d3b1f9b2f10"
	assert.True(t, IsReference("mcp:script:"+id))
	assert.False(t, IsReference("weekly"))
	assert.Equal(t, id, ID("mcp:script:"+id))
	assert.Empty(t, ID("mcp:script:weekly"), "a malformed reference never reaches the database")
}

// TestReference_NamesTheScriptItWasMadeFrom: a reference reads back as the id
// it was built of, and is one to every reader.
func TestReference_NamesTheScriptItWasMadeFrom(t *testing.T) {
	const id = "6b0e3c1e-52a8-4b52-9d5c-0c5c0a6f7a10"
	ref := Reference(id)
	assert.True(t, IsReference(ref))
	assert.Equal(t, id, ID(ref))
	assert.Empty(t, ID(Reference("not-an-id")))
}
