package appdbwatch

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/appdbhealth"
	"github.com/txn2/mcp-data-platform/internal/platform/levelalert"
)

func TestWorstNamesTheDatabase(t *testing.T) {
	got := Worst([]Point{
		{Connection: "shop", Sample: Sample{Reachable: true, Summary: appdbhealth.Summary{Connections: 20, MaxConnections: 100, MaxDeadRatio: 0.9, MaxDeadTable: "prices", DeadTables: []appdbhealth.DeadTable{{Table: "orders", BehindRatio: 0.4}, {Table: "prices"}}}}},
		{Connection: "crm", Sample: Sample{Reachable: true, Summary: appdbhealth.Summary{Connections: 70, MaxConnections: 100}}},
		{Connection: "down", Sample: Sample{Summary: appdbhealth.Summary{InvalidIndexes: 9}}},
	})
	assert.Equal(t, levelalert.Reading{Value: 70, Of: "crm"}, got["connections_percent"])
	assert.Equal(t, levelalert.Reading{Value: 40, Of: "shop", Detail: "orders"}, got["dead_tuple_percent"])
	assert.Zero(t, got["invalid_indexes"].Value, "a database that did not answer has no values")
	assert.NotContains(t, got, "drift_objects", "no schema was checked")
}

func TestLevelsHaveAMost(t *testing.T) {
	s := Defaults()
	s.ConnectionsPercent = levelalert.Thresholds{Warning: 80, Critical: 120}
	require.ErrorContains(t, s.Validate(), "at most 100")
	s = Defaults()
	s.IntervalSeconds = MaxIntervalSeconds + 1
	require.ErrorContains(t, s.Validate(), "at most 86400")
}
