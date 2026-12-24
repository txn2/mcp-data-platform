package peoplewire

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/pkg/platform/personastore"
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
	mock.ExpectExec("INSERT INTO platform_settings").WithArgs("personas", []byte(`{"combine":"priority"}`), "ana@example.com", sqlmock.AnyArg()).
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

type fakePersonaStore map[string]*personastore.Definition

func (f fakePersonaStore) Get(_ context.Context, name string) (*personastore.Definition, error) {
	if d, ok := f[name]; ok {
		return d, nil
	}
	return nil, errors.New("not found")
}

// TestStoredPersona reads a persona another replica created from the shared
// store, with its external flag; a name the store does not hold is not one.
func TestStoredPersona(t *testing.T) {
	if storedPersona(nil) != nil {
		t.Error("no persona store reads the registry alone")
	}
	read := storedPersona(fakePersonaStore{"support": {Name: "support", DisplayName: "Support", Roles: []string{"dp_support"}, External: true}})
	p, ok := read(context.Background(), "support")
	if !ok || p.Name != "support" || !p.External {
		t.Fatalf("support = %+v %v", p, ok)
	}
	if _, ok := read(context.Background(), "nobody"); ok {
		t.Error("a name the store does not hold is no persona")
	}
}
