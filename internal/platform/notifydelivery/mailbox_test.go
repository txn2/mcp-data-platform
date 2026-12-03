package notifydelivery

import (
	"context"
	"database/sql"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestMailbox(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	box := mailbox(db)

	mock.ExpectQuery("SELECT CASE WHEN p.notify_email").WithArgs("dr@example.com").
		WillReturnRows(sqlmock.NewRows([]string{"to"}).AddRow("dana.r@example.com"))
	if got := box(context.Background(), "dr@example.com"); got != "dana.r@example.com" {
		t.Errorf("mailbox = %q; want the address the person chose", got)
	}
	mock.ExpectQuery("SELECT CASE").WillReturnError(sql.ErrNoRows)
	if got := box(context.Background(), "stranger@example.com"); got != "" {
		t.Errorf("a recipient the directory does not hold = %q; want the row's own", got)
	}
	mock.ExpectQuery("SELECT CASE").WillReturnError(sql.ErrConnDone)
	if got := box(context.Background(), "dana@example.com"); got != "" {
		t.Errorf("a failed read = %q; want the row's own", got)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}
