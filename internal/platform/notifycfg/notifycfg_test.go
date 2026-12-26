package notifycfg

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsEnabled(t *testing.T) {
	t.Parallel()
	assert.True(t, (&Config{}).IsEnabled())
	assert.True(t, (&Config{Enabled: new(true)}).IsEnabled())
	assert.False(t, (&Config{Enabled: new(false)}).IsEnabled())
}

// TestDaily: an hour in the deployment's zone is the same hour on the wall in
// January and in July; a UTC hour stays what it was.
func TestDaily(t *testing.T) {
	t.Parallel()
	chicago := (&Config{LocalDigestHour: new(7), DigestHourUTC: new(5)}).Daily("America/Chicago")
	for _, month := range []time.Month{time.January, time.July} {
		next := chicago.Next(time.Date(2026, month, 10, 0, 30, 0, 0, time.UTC))
		assert.Equal(t, 7, next.In(chicago.Zone).Hour(), month.String())
	}
	for _, c := range []struct {
		hour *int
		want int
	}{{nil, 13}, {new(0), 0}, {new(23), 23}, {new(24), 13}, {new(-1), 13}} {
		at := (&Config{DigestHourUTC: c.hour}).Daily("America/Chicago")
		assert.Equal(t, c.want, at.Hour)
		assert.Nil(t, at.Zone, "digest_hour_utc is read in UTC whatever the zone")
	}
}

func TestValidate(t *testing.T) {
	t.Parallel()
	require.NoError(t, (&Config{}).Validate())
	require.NoError(t, (&Config{LocalDigestHour: new(0)}).Validate())
	for _, h := range []int{-1, 24} {
		assert.EqualError(t, (&Config{LocalDigestHour: &h}).Validate(), "notifications.digest_hour must be from 0 to 23")
	}
}
