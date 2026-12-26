package sitetraffic

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"strconv"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPeriodOf(t *testing.T) {
	now := time.Date(2026, 12, 24, 13, 47, 0, 0, time.UTC)
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, time.UTC) }
	for name, want := range map[string]struct {
		from, to time.Time
		step     time.Duration
		steps    int
	}{
		"1h":  {at(24, 12, 50), at(24, 13, 50), 5 * time.Minute, 12},
		"24h": {at(23, 14, 0), at(24, 14, 0), time.Hour, 24},
		"7d":  {at(18, 0, 0), at(24, 14, 0), day, 7},
		"30d": {at(24, 0, 0).AddDate(0, 0, -29), at(24, 14, 0), day, 30},
	} {
		p, err := PeriodOf(name, "", "", time.UTC, now)
		require.NoError(t, err)
		assert.Equal(t, want.from, p.From, name)
		assert.Equal(t, want.to, p.To, name)
		assert.Equal(t, want.step, p.Step, name)
		n := 0
		for x := p.From; x.Before(p.To); x = p.next(x) {
			n++
		}
		assert.Equal(t, want.steps, n, name)
		assert.Equal(t, p.To.Sub(p.From), p.BeforeTo.Sub(p.BeforeFrom), name)
	}
	p, err := PeriodOf("", "2026-12-01", "2026-12-10", time.UTC, now)
	require.NoError(t, err)
	assert.Equal(t, at(11, 0, 0), p.To)
	assert.Equal(t, day, p.Step)
	p, err = PeriodOf("", "2026-12-24", "2026-12-24", time.UTC, now)
	require.NoError(t, err)
	assert.Equal(t, at(24, 14, 0), p.To, "today ends now")
	for want, days := range map[string][2]string{
		"Select a start and an end date.": {"", "x"}, "is before the start date": {"2026-12-10", "2026-12-01"}, "available for the last 90 days": {"2026-01-01", "2026-12-01"}, "is in the future": {"2026-12-26", "2026-12-27"},
	} {
		_, err := PeriodOf("", days[0], days[1], time.UTC, now)
		assert.ErrorContains(t, err, want)
	}
	_, err = PeriodOf("2h", "", "", time.UTC, now)
	assert.Error(t, err)
}

func TestPeriodOf_AZoneHalfAnHourOffTheHour(t *testing.T) {
	zone := time.FixedZone("+05:30", 19800)
	p, err := PeriodOf("", "2026-12-20", "2026-12-20", zone, time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	assert.Equal(t, time.Date(2026, 12, 19, 18, 0, 0, 0, time.UTC), p.From.UTC(), "a step begins where a stored hour does")
}

// asks is the last day of a site.
func asks(t *testing.T) FiguresQuery {
	t.Helper()
	p, err := PeriodOf("24h", "", "", time.UTC, time.Now())
	require.NoError(t, err)
	return FiguresQuery{Subject: "site_a", Environments: []string{"dev", "prod"}, Period: p, Recording: true}
}

func hourOf(at time.Time, env string, ok, fail int64) []driver.Value {
	vals := countVals(at, env)
	vals[2], vals[5] = ok, fail
	return vals
}

// measure has the database say that every hour was recorded.
func measure(mock sqlmock.Sqlmock, p Period) {
	hours := "{"
	for x := p.BeforeFrom; x.Before(p.To); x = x.Add(time.Hour) {
		if hours != "{" {
			hours += ","
		}
		hours += strconv.FormatInt(x.Unix(), 10)
	}
	mock.ExpectQuery("SELECT MIN").WillReturnRows(sqlmock.NewRows([]string{"min"}).AddRow(p.BeforeFrom))
	mock.ExpectQuery("SELECT ARRAY").WillReturnRows(sqlmock.NewRows([]string{"array"}).AddRow(hours + "}"))
}

func TestFigures(t *testing.T) {
	s, mock := newMock(t)
	mock.MatchExpectationsInOrder(false)
	ask := asks(t)
	third := ask.Period.From.Add(3 * time.Hour)
	rows := sqlmock.NewRows(countCols("at", "environment"))
	for _, r := range [][]driver.Value{hourOf(ask.Period.From, "prod", 50, 0), hourOf(third, "prod", 50, 50), hourOf(third, "dev", 5, 0)} {
		rows.AddRow(r...)
	}
	mock.ExpectQuery("date_bin").WillReturnRows(rows)
	mock.ExpectQuery("SELECT 'before'").WillReturnRows(sqlmock.NewRows(countCols("before")).AddRow(countVals("before")...))
	measure(mock, ask.Period)
	mock.ExpectQuery("SELECT to_release").WillReturnRows(sqlmock.NewRows([]string{"to_release"}).AddRow(16))
	got, err := s.Figures(t.Context(), ask)
	require.NoError(t, err)
	assert.Len(t, got.Steps, 24)
	assert.Zero(t, got.Unmeasured)
	assert.NotNil(t, got.Before)
	require.NotNil(t, got.Failing)
	assert.Equal(t, Failing{Environment: "prod", Since: third.UTC(), Release: 16, Failed: 48}, *got.Failing, "answers that were turned away are not failures")
	assert.Len(t, got.Environments, 2)
}

func TestFigures_WhatCannotBeCompared(t *testing.T) {
	ask := asks(t)
	none := &hours{}
	gap := &hours{first: ask.Period.BeforeFrom, ran: map[int64]bool{}}
	why := func(change func(*FiguresQuery), h *hours) string {
		q, f := ask, &Figures{}
		change(&q)
		f.compare(q, Counts{}, h)
		return f.NotCompared
	}
	assert.Equal(t, TooNew, why(func(q *FiguresQuery) { q.Created = time.Now() }, none))
	assert.Equal(t, NotKept, why(func(q *FiguresQuery) { q.Period.BeforeFrom = time.Now().AddDate(0, 0, -100) }, none))
	assert.Equal(t, NotMeasured, why(func(*FiguresQuery) {}, gap))
	assert.Empty(t, why(func(*FiguresQuery) {}, none))
	f := &Figures{}
	f.fill(ask.Period, nil, gap)
	assert.Equal(t, 23, f.Unmeasured, "the hour that is not over yet is not judged")
	assert.False(t, manyFail(Counts{}))
}

func TestFigures_WhatCannotBeRead(t *testing.T) {
	s, mock := newMock(t)
	_, err := s.Figures(t.Context(), asks(t))
	require.Error(t, err)
	mock.ExpectQuery("SELECT MIN").WillReturnRows(sqlmock.NewRows([]string{"min"}).AddRow(sql.NullTime{}))
	h, err := s.measured(t.Context(), time.Now(), time.Now())
	require.NoError(t, err)
	assert.False(t, h.missing(time.Now().Add(-9*time.Hour), time.Now()), "nothing was ever recorded")
}

func TestBeat(t *testing.T) {
	s, mock := newMock(t)
	mock.ExpectExec("INSERT INTO site_traffic_replicas").WillReturnResult(sqlmock.NewResult(0, 1))
	at, beats := time.Date(2026, 12, 24, 13, 5, 0, 0, time.UTC), 0
	f := &Flusher{Instance: "a", Now: func() time.Time { return at }, Beat: func(ctx context.Context, hour time.Time, instance string) error {
		beats++
		return s.Beat(ctx, hour, instance)
	}}
	f.mark(t.Context())
	f.mark(t.Context())
	assert.Equal(t, 1, beats, "once an hour")
	at = at.Add(time.Hour)
	f.mark(t.Context())
	f.mark(t.Context())
	assert.Equal(t, 3, beats, "again when it was not marked")
}
