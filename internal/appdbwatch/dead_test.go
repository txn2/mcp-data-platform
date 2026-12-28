package appdbwatch

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/appdbhealth"
	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
)

func deadReport() *appdbhealth.Report {
	r := report()
	r.Connection, r.Naptime = "shop", time.Minute
	r.Tables = []appdbhealth.TableStats{{Schema: "public", Name: "orders", LiveTuples: 40_000, DeadTuples: 60_000, DeadRatio: 0.6, SizeBytes: 90 << 20, Replaced: 60_000}}
	return r
}

const readingsQ = `SELECT sampled_at, summary->'dead_tables' FROM appdb_health_samples`

func readingRows() *sqlmock.Rows { return sqlmock.NewRows([]string{"sampled_at", "dead_tables"}) }

const held = `[{"table":"public.orders","live":60000,"dead":40000,"size_bytes":90000000,"replaced":40000,"vacuums":0}]`

func TestJudgeDead(t *testing.T) {
	ctx := context.Background()
	rig := newSvc(t, &fakeKit{}, &fakeSettings{}, nil)
	r := deadReport()
	rig.mock.ExpectQuery(readingsQ).WithArgs("shop", now.Add(-15*time.Minute), now).
		WillReturnRows(readingRows().AddRow(now.Add(-5*time.Minute), []byte(held)))
	require.NoError(t, rig.svc.JudgeDead(ctx, r, 5*time.Minute))
	assert.InDelta(t, 0.4, r.Dead[0].BehindRatio, 1e-9)

	quiet := report()
	require.NoError(t, rig.svc.JudgeDead(ctx, quiet, time.Minute), "with nothing to judge no sample is read")
	assert.Equal(t, []appdbhealth.DeadTable{}, quiet.Dead)

	for _, rows := range []*sqlmock.Rows{
		readingRows().AddRow(now, []byte(`{`)), readingRows().AddRow("x", []byte(`[]`)),
		readingRows().AddRow(now, []byte(`[]`)).RowError(0, errors.New("cut")),
	} {
		rig.mock.ExpectQuery(readingsQ).WillReturnRows(rows)
		require.Error(t, rig.svc.JudgeDead(ctx, r, time.Minute))
		assert.True(t, r.Dead[0].Unjudged, "what could not be read judges nothing")
	}
	require.NoError(t, rig.mock.ExpectationsWereMet())
}

func TestBehindOfASchema(t *testing.T) {
	ctx := context.Background()
	stored := func(warning float64) *fakeSettings {
		f := &fakeSettings{}
		s := Defaults()
		s.DeadTuplePercent = levelalert.Thresholds{Warning: warning}
		require.NoError(t, f.Set(ctx, s, "a@example.com"))
		return f
	}
	for name, tc := range map[string]struct {
		settings *fakeSettings
		want     int
	}{
		"the defaults": {&fakeSettings{}, 1}, "settings that cannot be read": {&fakeSettings{err: errors.New("down")}, 1},
		"a higher limit": {stored(45), 0}, "an alert that is off": {stored(0), 1},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newSvc(t, &fakeKit{}, tc.settings, nil)
			rig.mock.ExpectQuery(readingsQ).WillReturnRows(readingRows().AddRow(now.Add(-5*time.Minute), []byte(held)))
			assert.Len(t, rig.svc.Behind(ctx, deadReport()), tc.want)
		})
	}
	rig := newSvc(t, &fakeKit{}, &fakeSettings{}, nil)
	rig.mock.ExpectQuery(readingsQ).WillReturnError(errors.New("down"))
	assert.Empty(t, rig.svc.Behind(ctx, deadReport()))
}

// An alert that stands is neither ended nor sent again by a sample that cannot
// say, which is every first one after an update from a release before #3642.
func TestDeadUnknown(t *testing.T) {
	limits := DefaultDeadTuplePercent
	of := func(d ...appdbhealth.DeadTable) appdbhealth.Summary { return appdbhealth.Summary{DeadTables: d} }
	assert.True(t, deadUnknown(appdbhealth.Summary{}, limits), "the tables were not read")
	assert.True(t, deadUnknown(of(appdbhealth.DeadTable{Live: 4, Dead: 6, Unjudged: true}), limits))
	assert.False(t, deadUnknown(of(appdbhealth.DeadTable{Live: 90, Dead: 10, Unjudged: true}), limits), "it is under every limit")
	assert.False(t, deadUnknown(of(appdbhealth.DeadTable{Live: 4, Dead: 6}), limits), "autovacuum removed the rows")
	assert.False(t, deadUnknown(of([]appdbhealth.DeadTable{}...), limits), "no table is worth looking at")
}

func TestDeadBody_ATableNeverVacuumed(t *testing.T) {
	assert.Contains(t, deadBody(appdbhealth.DeadTable{Dead: 1}, appdbhealth.Summary{}, Notice{}), "Autovacuum has never finished it.")
}
