package notifyprefs

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

func newMockPrefsStore(t *testing.T) (*PostgresStore, sqlmock.Sqlmock, func()) {
	t.Helper()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	return NewPostgresStore(db), mock, func() { _ = db.Close() }
}

// prefsColumns mirrors the stored preference columns, in select order.
var prefsColumns = []string{"email", "category_modes", "updated_at"}

const selectPrefs = "SELECT email, category_modes, updated_at"

func prefsRows(t *testing.T, modes map[string]string) *sqlmock.Rows {
	t.Helper()
	raw, err := json.Marshal(modes)
	if err != nil {
		t.Fatal(err)
	}
	return sqlmock.NewRows(prefsColumns).AddRow("a@b.io", raw, time.Now())
}

func TestPrefsStore_Get(t *testing.T) {
	store, mock, done := newMockPrefsStore(t)
	defer done()

	// A row written before a category existed reads that category's default.
	mock.ExpectQuery(selectPrefs).
		WithArgs("a@b.io").
		WillReturnRows(prefsRows(t, map[string]string{notification.CategoryShare: notification.ModeDaily, notification.CategoryComment: notification.ModeOff}))

	p, err := store.Get(context.Background(), "a@b.io")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if p.ModeFor(notification.CategoryShare) != notification.ModeDaily || p.ModeFor(notification.CategoryComment) != notification.ModeOff {
		t.Errorf("stored choices not read: %+v", p.Categories)
	}
	if p.ModeFor(notification.CategoryAlert) != notification.ModeImmediate || len(p.Categories) != len(notification.EmailCategories) {
		t.Errorf("a category the row does not name must read its default: %+v", p.Categories)
	}
}

func TestPrefsStore_Get_DefaultsWhenAbsent(t *testing.T) {
	store, mock, done := newMockPrefsStore(t)
	defer done()

	mock.ExpectQuery(selectPrefs).WillReturnRows(sqlmock.NewRows(prefsColumns))

	p, err := store.Get(context.Background(), "new@b.io")
	if err != nil {
		t.Fatalf("Get absent: %v", err)
	}
	if p.Email != "new@b.io" || p.AllOff() || p.ModeFor(notification.CategoryShare) != notification.ModeImmediate {
		t.Errorf("absent row must yield defaults: %+v", p)
	}
}

func TestPrefsStore_Get_Errors(t *testing.T) {
	store, mock, done := newMockPrefsStore(t)
	defer done()

	mock.ExpectQuery(selectPrefs).WillReturnError(errors.New("boom"))
	if _, err := store.Get(context.Background(), "a@b.io"); err == nil {
		t.Fatal("expected error")
	}
	mock.ExpectQuery(selectPrefs).WillReturnRows(sqlmock.NewRows(prefsColumns).AddRow("a@b.io", []byte("not json"), time.Now()))
	if _, err := store.Get(context.Background(), "a@b.io"); err == nil {
		t.Fatal("expected a decode error")
	}
}

func TestPrefsStore_Set_AppliesOverDefaults(t *testing.T) {
	store, mock, done := newMockPrefsStore(t)
	defer done()

	// No existing row: Set applies the update over the defaults and stores
	// every category.
	mock.ExpectQuery(selectPrefs).WillReturnRows(sqlmock.NewRows(prefsColumns))
	want := notification.DefaultPrefs("a@b.io")
	want.Categories[notification.CategoryComment] = notification.ModeDaily
	stored, err := json.Marshal(want.Categories)
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery("INSERT INTO user_notification_prefs").
		WithArgs("a@b.io", stored).
		WillReturnRows(sqlmock.NewRows([]string{"updated_at"}).AddRow(time.Now()))

	p, err := store.Set(context.Background(), "a@b.io", notification.PrefsUpdate{
		Categories: map[string]string{notification.CategoryComment: notification.ModeDaily},
	})
	if err != nil {
		t.Fatalf("Set: %v", err)
	}
	if p.ModeFor(notification.CategoryComment) != notification.ModeDaily || p.ModeFor(notification.CategoryShare) != notification.ModeImmediate {
		t.Errorf("unexpected result: %+v", p.Categories)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("unmet expectations: %v", err)
	}
}

func TestPrefsStore_Set_PartialUpdatePreservesStored(t *testing.T) {
	store, mock, done := newMockPrefsStore(t)
	defer done()

	mock.ExpectQuery(selectPrefs).
		WillReturnRows(prefsRows(t, map[string]string{notification.CategoryShare: notification.ModeOff}))
	mock.ExpectQuery("INSERT INTO user_notification_prefs").
		WillReturnRows(sqlmock.NewRows([]string{"updated_at"}).AddRow(time.Now()))

	p, err := store.Set(context.Background(), "a@b.io", notification.PrefsUpdate{
		Categories: map[string]string{notification.CategoryMention: notification.ModeDaily},
	})
	if err != nil {
		t.Fatalf("Set: %v", err)
	}
	if p.ModeFor(notification.CategoryShare) != notification.ModeOff || p.ModeFor(notification.CategoryMention) != notification.ModeDaily {
		t.Errorf("partial update clobbered stored values: %+v", p.Categories)
	}
}

func TestPrefsStore_Set_RefusedBeforeAnyRead(t *testing.T) {
	store, mock, done := newMockPrefsStore(t)
	defer done()

	for _, u := range []map[string]string{
		{notification.CategoryShare: "hourly"},
		{notification.CategoryAccount: notification.ModeOff},
	} {
		if _, err := store.Set(context.Background(), "a@b.io", notification.PrefsUpdate{Categories: u}); err == nil {
			t.Errorf("Set(%v) was accepted", u)
		}
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Errorf("a refused update touched the database: %v", err)
	}
}

func TestPrefsStore_Set_UpsertError(t *testing.T) {
	store, mock, done := newMockPrefsStore(t)
	defer done()

	mock.ExpectQuery(selectPrefs).WillReturnRows(sqlmock.NewRows(prefsColumns))
	mock.ExpectQuery("INSERT INTO user_notification_prefs").WillReturnError(errors.New("write failed"))

	if _, err := store.Set(context.Background(), "a@b.io", notification.PrefsUpdate{}); err == nil {
		t.Fatal("expected upsert error")
	}
}

func TestPrefsStore_Set_GetError(t *testing.T) {
	store, mock, done := newMockPrefsStore(t)
	defer done()

	mock.ExpectQuery(selectPrefs).WillReturnError(errors.New("read failed"))

	if _, err := store.Set(context.Background(), "a@b.io", notification.PrefsUpdate{}); err == nil {
		t.Fatal("expected read error")
	}
}
