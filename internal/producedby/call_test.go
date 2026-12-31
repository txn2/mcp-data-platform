package producedby

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A request that a tool call makes to the platform itself is part of that call,
// a call made inside another is one of its own, and what else ctx says stays.
func TestTheCallAWriteIsPartOf(t *testing.T) {
	ctx := context.Background()
	assert.Empty(t, CallID(ctx))
	one, other := InSomeCall(ctx), InSomeCall(ctx)
	assert.NotEmpty(t, CallID(one))
	assert.NotEqual(t, CallID(one), CallID(other))
	assert.Equal(t, CallID(one), CallID(InSomeCall(one)))

	in := InCall(InRun(With(ctx, Producer{Kind: KindScript, ID: "s1"}), &Run{ID: "sr_1"}), "call-1")
	assert.Equal(t, "call-1", CallID(InSomeCall(in)))
	assert.Equal(t, "call-2", CallID(InCall(in, "call-2")))
	assert.Equal(t, "sr_1", RunID(in))
	who, _ := From(in)
	assert.Equal(t, "s1", who.ID)
	assert.Equal(t, "call-1", CallID(InRun(in, &Run{ID: "sr_2"})))
}

// The database is told of a run, and of nothing for a person's change.
func TestInTx(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	defer func() { _ = db.Close() }()
	mock.ExpectBegin()
	mock.ExpectExec("set_config").WithArgs("sr_1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec("set_config").WillReturnError(assert.AnError)
	tx, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	require.NoError(t, InTx(context.Background(), tx))
	run := InRun(context.Background(), &Run{ID: "sr_1"})
	require.NoError(t, InTx(run, tx))
	require.ErrorIs(t, InTx(run, tx), assert.AnError)
	require.NoError(t, mock.ExpectationsWereMet())
}
