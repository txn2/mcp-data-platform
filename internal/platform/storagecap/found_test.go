package storagecap

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
)

// A place that grew faster this week is full on two days, and its level is of
// the earlier one, while an alert waits for the later.
func TestMark_UsesTheEarlierDay(t *testing.T) {
	total := int64(1000)
	points := make([]Point, 0, 30)
	for d := 29; d >= 0; d-- {
		used := int64(400 - 5*d)
		if d < 7 {
			used = int64(400 + 40*(7-d))
		}
		points = append(points, Point{At: now.Add(-time.Duration(d) * day), Used: used, Total: &total})
	}
	f := Project(points, now, time.Time{})
	require.NotNil(t, f.FullAt7d)
	require.NotNil(t, f.FullAt30d)
	assert.True(t, f.FullAt7d.Before(*f.FullAt30d))
	assert.Equal(t, *f.FullAt30d, *f.ExhaustionAt)

	used := 68.0
	early := f.FullAt7d.Sub(now).Hours() / 24
	settings := Settings{DaysLeft: levelalert.Thresholds{Warning: early + 2, Critical: early + 1}}
	r := Report{GeneratedAt: now, Stores: []StoreView{
		{Store: "database", PercentUsed: &used, Forecast: f}, {Store: "bucket:a", PercentUsed: &used, Forecast: f, CapacityFrom: KindSeaweedFS}, {Store: "bucket:b"},
	}}
	mark(&r, settings)
	assert.Equal(t, "critical", r.Stores[0].Level)
	assert.Empty(t, r.Stores[1].Level, "it is full when the disks are")
	assert.Empty(t, r.Stores[2].Level)
	assert.Empty(t, Findings(r, settings, ""), "the alert waits for the later day")
}

func TestUnread(t *testing.T) {
	total, free := int64(100), int64(40)
	r := Report{SeaweedFS: &ClusterView{Error: "no answer"}, Spools: []SpoolView{
		{Replica: "one", Reporting: true, FsTotal: &total, FsFree: &free}, {Replica: "two", FsTotal: &total, FsFree: &free, UpdatedAt: now}, {Replica: "three"},
	}}
	unread(&r, map[string][]Point{KindSeaweedFS: {{At: now.Add(-time.Hour), Used: 7}, {At: now, Used: 9, Total: &total}}})
	assert.Equal(t, []UnreadView{
		{Store: "seaweedfs", Kind: "seaweedfs", Name: "SeaweedFS cluster", Why: "no_answer", UsedBytes: 9, TotalBytes: &total, At: now},
		{Store: "spool:two", Kind: "spool", Name: "Webhook spool on two", Why: "not_reporting", UsedBytes: 60, TotalBytes: &total, At: now},
	}, r.Unread)
	r = Report{}
	unread(&r, nil)
	assert.NotNil(t, r.Unread)
}
