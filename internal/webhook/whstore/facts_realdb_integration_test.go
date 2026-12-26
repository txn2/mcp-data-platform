//go:build integration

package whstore

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
)

// What the list of sources says of each: counts, storage and the reason most
// of the last day's refusals share, which is told by the requests and not by
// the rows they are kept in.
func TestFactsRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	got, err := st.Facts(ctx, "", now)
	require.NoError(t, err)
	assert.Empty(t, got)

	_, err = db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch'), ('crm', 'scratch'), ('old', 'scratch'), ('stored', 'scratch')`)
	require.NoError(t, err)
	require.NoError(t, st.RecordCounts(ctx, []Count{{Source: "esp", Minute: now, Outcome: "accepted", Count: 3}}))
	window := now.Add(-3 * time.Hour).Truncate(time.Hour)
	require.NoError(t, st.MarkSegment(ctx, SegmentMark{Source: "stored", Start: window, Length: time.Hour, Bytes: 500, Events: 2}))
	_, err = db.ExecContext(ctx, `INSERT INTO webhook_rejections (source, rejected_at, outcome, reason, count) VALUES
		('esp', $1::timestamptz - INTERVAL '3 hours', 'unauthorized', 'the signature does not match', 90),
		('esp', $1::timestamptz - INTERVAL '2 hours', 'unauthorized', 'the signature does not match', 5),
		('esp', $1::timestamptz - INTERVAL '3 minutes', 'too_large', 'the body is over the limit', 1),
		('esp', $1::timestamptz - INTERVAL '2 minutes', 'too_large', 'the body is over the limit', 1),
		('esp', $1::timestamptz - INTERVAL '1 minute', 'too_large', 'the body is over the limit', 1),
		('esp', $1::timestamptz - INTERVAL '25 hours', 'rate_limited', 'too many requests', 900),
		('crm', $1::timestamptz - INTERVAL '2 hours', 'unauthorized', 'no signature', 4),
		('crm', $1::timestamptz - INTERVAL '1 hour', 'too_large', 'the body is over the limit', 4),
		('old', $1::timestamptz - INTERVAL '30 hours', 'unauthorized', 'no signature', 4)`, now)
	require.NoError(t, err)

	got, err = st.Facts(ctx, "", now)
	require.NoError(t, err)
	esp := got["esp"]
	assert.Equal(t, map[string]int64{"accepted": 3}, esp.LastHour)
	assert.Equal(t, &RefusedMost{Outcome: "unauthorized", Reason: "the signature does not match", Count: 95, At: now.Add(-2 * time.Hour)}, esp.Refused)
	require.NotNil(t, got["crm"].Refused)
	assert.Equal(t, "too_large", got["crm"].Refused.Outcome, "of two as frequent the last one")
	assert.NotNil(t, got["crm"].LastDay, "a source that only refused has counts, all empty")
	assert.Equal(t, SourceStorage{Source: "stored", RawBytes: 500, RawSegments: 1, Events: 2}, got["stored"].Storage)
	assert.Nil(t, got["stored"].Refused)
	assert.NotContains(t, got, "old", "what was refused before the last day does not count")

	got, err = st.Facts(ctx, "crm", now)
	require.NoError(t, err)
	assert.Len(t, got, 1, "one source is asked for alone")
	assert.Contains(t, got, "crm")

	// Without one of the reads the list would say that nothing was refused.
	_, err = db.ExecContext(ctx, `ALTER TABLE webhook_rejections RENAME TO away`)
	require.NoError(t, err)
	_, err = st.Facts(ctx, "", now)
	assert.ErrorContains(t, err, "why webhook requests were refused")
}

func TestOutcomeCountsRealDB(t *testing.T) {
	db := testdb.New(t)
	st := New(db)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO webhook_sources (name, connection_name) VALUES ('esp', 'scratch'), ('crm', 'scratch')`)
	require.NoError(t, err)
	at := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	require.NoError(t, st.RecordCounts(ctx, []Count{
		{Source: "esp", Minute: at.Add(-time.Minute), Outcome: "unauthorized", Count: 100},
		{Source: "esp", Minute: at, Outcome: "unauthorized", Count: 4},
		{Source: "crm", Minute: at.Add(30 * time.Minute), Outcome: "unauthorized", Count: 2},
		{Source: "crm", Minute: at.Add(30 * time.Minute), Outcome: "accepted", Count: 7},
		{Source: "esp", Minute: at.Add(time.Hour), Outcome: "too_large", Count: 9},
	}))
	for name, c := range map[string]struct {
		sources []string
		to      time.Time
		want    map[string]int64
	}{
		"every source":          {nil, at.Add(time.Hour), map[string]int64{"unauthorized": 6, "accepted": 7}},
		"one source":            {[]string{"crm"}, at.Add(time.Hour), map[string]int64{"unauthorized": 2, "accepted": 7}},
		"until now":             {[]string{"esp"}, time.Time{}, map[string]int64{"unauthorized": 4, "too_large": 9}},
		"a source there is not": {[]string{"none"}, time.Time{}, map[string]int64{}},
	} {
		got, err := st.OutcomeCounts(ctx, c.sources, at, c.to)
		require.NoError(t, err, name)
		assert.Equal(t, c.want, got, name)
	}
}
