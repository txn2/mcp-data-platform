package whalert

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
)

// The page shows, beside each level, the value the alert compares with it.
func TestStateIsWhatTheAlertsCompare(t *testing.T) {
	r := spool(func(sp *whstore.SpoolState) { sp.ConsecutiveFailures = 3 })
	silent := 30
	settings := Defaults()
	settings.Sources = map[string]SourceRules{"esp": {SilentAfterMinutes: &silent}, "old-shop": {SilentAfterMinutes: &silent}}
	r.Grace = time.Minute
	r.Sources = map[string]bool{"esp": true, "quiet": true, "off": false}
	r.PerSource = map[string]*whstore.SourceReadings{
		"esp": {Ack: whstore.AckLatency{Count: 9, P99MS: 250}, LastSegmentAt: ago(time.Hour), OldestOwedEnd: ago(11 * time.Minute)},
		"off": {Ack: whstore.AckLatency{Count: 9, P99MS: 9000}},
	}
	got := stateOf(settings, r)

	assert.Equal(t, levelalert.Reading{Value: 3, Of: r.Spools[0].Replica}, got.Now["drain_failures"])
	assert.Equal(t, levelalert.Reading{Value: 250, Of: "esp"}, got.Now["defaults.ack_p99_ms"], "a source that is turned off is not watched")
	assert.InDelta(t, 10, got.Now["defaults.compaction_overdue_minutes"].Value, 0.01)
	assert.Equal(t, []string{"old-shop"}, got.Gone)
	names := map[string]SourceState{}
	for _, s := range got.Sources {
		names[s.Name] = s
	}
	assert.True(t, names["esp"].Received)
	assert.True(t, names["esp"].OwnLevels)
	assert.True(t, names["esp"].Watched)
	assert.False(t, names["quiet"].Received)
	assert.False(t, names["quiet"].Watched)
}

func TestAStoppedServerIsNotTheWorst(t *testing.T) {
	r := spool(func(sp *whstore.SpoolState) { sp.ConsecutiveFailures = 3; sp.UpdatedAt = *ago(24 * time.Hour) })
	assert.Empty(t, stateOf(Defaults(), r).Now)
}
