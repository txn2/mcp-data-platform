package period

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var berlin, _ = time.LoadLocation("Europe/Berlin")

func at(text string) time.Time {
	t, _ := time.ParseInLocation("2006-01-02 15:04", text, berlin)
	return t
}

func TestHoursEndNowAndCompareWithTheSamePointBefore(t *testing.T) {
	now := at("2026-12-22 14:37")
	p, err := Of("24h", berlin, now)
	require.NoError(t, err)
	require.Len(t, p.Starts, 24)
	assert.Equal(t, at("2026-12-21 15:00"), p.From)
	assert.True(t, now.Equal(p.To))
	assert.Equal(t, at("2026-12-20 15:00"), p.BeforeFrom)
	assert.True(t, at("2026-12-21 14:37").Equal(p.BeforeTo))
	short, err := Of("1h", nil, now)
	require.NoError(t, err)
	assert.Len(t, short.Starts, 12)
	assert.Equal(t, "5m", short.Step)
}

func TestDaysAreTheCallers(t *testing.T) {
	now := at("2026-12-22 14:37")
	p, err := Of("7d", berlin, now)
	require.NoError(t, err)
	require.Len(t, p.Starts, 7)
	assert.Equal(t, at("2026-12-16 00:00"), p.From)
	assert.Equal(t, at("2026-12-09 00:00"), p.BeforeFrom)
	assert.Equal(t, at("2026-12-15 14:37"), p.BeforeTo)

	one, err := Of("2026-12-20..2026-12-20", berlin, now)
	require.NoError(t, err)
	assert.Equal(t, "hour", one.Step)
	assert.Len(t, one.Starts, 24)
	assert.Equal(t, at("2026-12-21 00:00"), one.To)

	// The day the clocks go back has 25 hours.
	autumn, err := Of("2026-10-25..2026-10-25", berlin, now)
	require.NoError(t, err)
	assert.Len(t, autumn.Starts, 25)

	open, err := Of("2026-12-20..", berlin, now)
	require.NoError(t, err)
	assert.Len(t, open.Starts, 3)
	assert.True(t, now.Equal(open.To))
}

func TestWhatIsNoTimeIsRefused(t *testing.T) {
	now := at("2026-12-22 14:37")
	for _, name := range []string{"..2026-12-05", "2027-01-01..2027-01-02", "2020-01-01..2026-12-01", "0d", "9999d", "soon", "2026-13-01..", "2026-12-20T10:00:00Z..2026-12-20T11:00:00Z"} {
		_, err := Of(name, berlin, now)
		assert.Error(t, err, name)
	}
}

func TestRead(t *testing.T) {
	now := at("2026-12-22 14:37")
	p, err := Read(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x?tz=Europe/Berlin&q=other", http.NoBody), "7d", now, "24h", "7d")
	require.NoError(t, err)
	assert.Len(t, p.Starts, 7)
	assert.Equal(t, "Europe/Berlin", p.Place.String())
	_, err = Read(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x?at=90d", http.NoBody), "7d", now, "24h", "7d")
	assert.ErrorContains(t, err, "use 24h, 7d or days")
	_, err = Read(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x?tz=Nowhere", http.NoBody), "7d", now, "7d")
	assert.Error(t, err)
	assert.True(t, p.Kept(0, now))
	assert.True(t, p.Kept(90, now))
	assert.False(t, p.Kept(10, now))
}
