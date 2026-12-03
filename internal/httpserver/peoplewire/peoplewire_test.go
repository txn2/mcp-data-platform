package peoplewire

import (
	"context"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
)

func TestSettings_ReadsAndWritesTheSectionTheTriggerWatches(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	s := settings{s: settingsjson.New[value](db, Section)}
	at := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	mock.ExpectQuery("FROM platform_settings").WithArgs("personas").
		WillReturnRows(sqlmock.NewRows([]string{"value", "by", "at"}).AddRow([]byte(`{"combine":"all"}`), "ana@example.com", at))
	got, err := s.Get(context.Background())
	if err != nil || got.Combine != "all" || got.UpdatedBy != "ana@example.com" || !got.UpdatedAt.Equal(at) {
		t.Fatalf("Get = %+v %v", got, err)
	}
	mock.ExpectQuery("FROM platform_settings").WillReturnRows(sqlmock.NewRows([]string{"value", "by", "at"}))
	if _, err := s.Get(context.Background()); err == nil {
		t.Error("a section never saved answers an error the handler reads as unsaved")
	}
	mock.ExpectExec("INSERT INTO platform_settings").WithArgs("personas", []byte(`{"combine":"priority"}`), "ana@example.com").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := s.Set(context.Background(), "priority", "ana@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

func TestAddressAdded_NoNotificationsSendsNothing(t *testing.T) {
	if addressAdded(nil) != nil {
		t.Error("a deployment with no notifications has no hook")
	}
}
