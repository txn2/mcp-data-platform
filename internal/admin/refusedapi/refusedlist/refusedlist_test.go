package refusedlist

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

func TestNowCountsTheAddresses(t *testing.T) {
	require.NoError(t, egressguard.Configure(egressguard.Config{DenyCIDRs: []string{"203.0.113.0/24", "2001:db8:40::/48"}}))
	t.Cleanup(func() { require.NoError(t, egressguard.Configure(egressguard.Config{})) })
	got := Now()
	assert.Equal(t, []Range{{Range: "203.0.113.0/24", Addresses: 256}, {Range: "2001:db8:40::/48"}}, got.Denied)
	assert.Len(t, got.Always, 8)
}
