package scriptlib

import (
	"context"
	"errors"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/libraryuse"
)

var pinCols = []string{"name", "pinned", "latest", "version", "summary", "author", "created_at"}

// TestOf_PinnedLatestAndTheVersionsNotTaken holds #3252: a script loading
// dates at 3 with 5 saved is behind and told 4 and 5; a vendor library is
// marked and left to the portal; a library up to date has no changes.
func TestPins_PinnedLatestAndTheVersionsNotTaken(t *testing.T) {
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	at := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	mock.ExpectQuery("FROM unnest").WillReturnRows(sqlmock.NewRows(pinCols).
		AddRow("dates", 3, 5, 4, "Adds week_start(tz).", "priya@example.com", at).
		AddRow("dates", 3, 5, 5, "Fixes month_end().", "priya@example.com", at).
		AddRow("money", 2, 2, nil, "", nil, nil).
		AddRow("gone", 1, 1, nil, "", nil, nil))
	pins := Pins(context.Background(), db, []string{"dates@3", "stripe/helpers@12", "money@2", "bad", "x@y"})
	require.Len(t, pins, 3)
	assert.Equal(t, Pin{Name: "dates", Version: 3, Latest: 5, Behind: true, Changes: []PinChange{
		{Version: 4, Summary: "Adds week_start(tz).", Author: "priya@example.com", CreatedAt: at},
		{Version: 5, Summary: "Fixes month_end().", Author: "priya@example.com", CreatedAt: at},
	}}, pins[0])
	assert.Equal(t, Pin{Name: "stripe/helpers", Version: 12, Changes: []PinChange{}, Vendor: true}, pins[1])
	assert.Equal(t, Pin{Name: "money", Version: 2, Latest: 2, Changes: []PinChange{}}, pins[2])

	mock.ExpectQuery("FROM unnest").WillReturnError(errors.New("down"))
	pins = Pins(context.Background(), db, []string{"dates@3"})
	assert.Equal(t, []Pin{{Name: "dates", Version: 3, Changes: []PinChange{}}}, pins, "a failed read answers the pins alone")

	mock.ExpectQuery("FROM unnest").WillReturnRows(sqlmock.NewRows([]string{"name"}).AddRow("dates"))
	assert.Equal(t, 0, Pins(context.Background(), db, []string{"dates@3"})[0].Latest)
	assert.Equal(t, []Pin{}, Pins(context.Background(), nil, nil), "an empty list is [], never null")
	require.NoError(t, mock.ExpectationsWereMet())
}

type pinStore struct {
	pins []Pin
	uses []libraryuse.Use
	err  error
}

func (s pinStore) LibraryPins(context.Context, []string) []Pin { return s.pins }
func (s pinStore) UsedBy(context.Context, string) ([]libraryuse.Use, error) {
	return s.uses, s.err
}

func TestPinFields(t *testing.T) {
	behind := []libraryuse.Use{{Name: "weekly-sales", Version: 3, Latest: 5, Behind: true}}
	fields := map[string]any{}
	PinFields(context.Background(), pinStore{pins: []Pin{{Name: "x"}}, uses: behind}, PinScript{Name: "dates", Library: true}, fields)
	assert.Equal(t, []Pin{{Name: "x"}}, fields["libraries"])
	assert.Equal(t, behind, fields["used_by"])

	fields = map[string]any{}
	PinFields(context.Background(), pinStore{err: errors.New("down")}, PinScript{Name: "dates", Library: true}, fields)
	assert.Equal(t, []libraryuse.Use{}, fields["used_by"])

	fields = map[string]any{}
	PinFields(context.Background(), nil, PinScript{Name: "weekly", Loads: []string{"dates@1"}}, fields)
	assert.Equal(t, []Pin{{Name: "dates", Version: 1, Changes: []PinChange{}}}, fields["libraries"])
	assert.NotContains(t, fields, "used_by")
}

func TestPinsForRefs(t *testing.T) {
	assert.Equal(t, []Pin{{Name: "dates", Version: 2, Changes: []PinChange{}}}, PinsForRefs(context.Background(), nil, []Ref{{Name: "dates", Version: 2}}))
}
