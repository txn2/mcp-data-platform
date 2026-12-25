package workpage

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/require"
)

func TestAValueIsWrittenOrCleared(t *testing.T) {
	ctx, by := context.Background(), Edit{Page: "kp_a", By: "dana@example.com"}
	tx, mock := begun(t)
	const writes, clears = "INSERT INTO item_attribute_values", "DELETE FROM item_attribute_values"
	// What is matched is in lower case, and what is shown is as it was typed.
	mock.ExpectExec(writes).WithArgs(sqlmock.AnyArg(), "kp_a", "atr_assignee", "Sam@Example.com", "sam@example.com", by.By).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, SetValue(ctx, tx, by, "atr_assignee", "Sam@Example.com"))
	mock.ExpectExec(clears).WithArgs("kp_a", "atr_assignee").WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, SetValue(ctx, tx, by, "atr_assignee", ""))
	mock.ExpectExec(writes).WillReturnError(errDB)
	require.ErrorIs(t, SetValue(ctx, tx, by, "atr_assignee", "x"), errDB)
	mock.ExpectExec(clears).WillReturnError(errDB)
	require.ErrorIs(t, SetValue(ctx, tx, by, "atr_assignee", ""), errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}

func TestTheValuesOfNewPagesAreOneStatement(t *testing.T) {
	ctx := context.Background()
	tx, mock := begun(t)
	require.NoError(t, SetValues(ctx, tx, "dana@example.com", nil), "no statement for no values")
	mock.ExpectExec("INSERT INTO item_attribute_values").
		WithArgs(sqlmock.AnyArg(), `{"kp_a","kp_b"}`, `{"atr_1","atr_2"}`, `{"Todo","Sam"}`, `{"todo","sam"}`, "dana@example.com").WillReturnResult(sqlmock.NewResult(0, 2))
	list := []Value{{Page: "kp_a", Attr: "atr_1", Text: "Todo"}, {Page: "kp_b", Attr: "atr_2", Text: "Sam"}}
	require.NoError(t, SetValues(ctx, tx, "dana@example.com", list))
	mock.ExpectExec("INSERT INTO item_attribute_values").WillReturnError(errDB)
	require.ErrorIs(t, SetValues(ctx, tx, "dana@example.com", list), errDB)
	require.NoError(t, mock.ExpectationsWereMet())
}
