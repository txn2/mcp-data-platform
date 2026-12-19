package platform

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
)

// An entry of egress.deny_cidrs that does not parse stops the start-up, in
// the configuration's own check and in New, naming the entry (#3181).
func TestEgressDenyCIDRs_ABadEntryStopsStartup(t *testing.T) {
	cfg, err := LoadConfigFromBytes([]byte("apiVersion: v1\nserver:\n  name: acme\negress:\n  deny_cidrs: [203.0.113.0/24, office-network]\n"))
	require.NoError(t, err)
	_, newErr := New(WithConfig(cfg))
	for _, err := range []error{cfg.Validate(), newErr} {
		require.Error(t, err)
		assert.Contains(t, err.Error(), `egress.deny_cidrs: "office-network"`)
	}
}

// New puts the list in force for every guard before anything is built.
func TestEgressDenyCIDRs_AreInForceAfterNew(t *testing.T) {
	t.Cleanup(func() { require.NoError(t, egressguard.Configure(egressguard.Config{})) })
	cfg, err := LoadConfigFromBytes([]byte("apiVersion: v1\nserver:\n  name: acme\negress:\n  deny_cidrs: [203.0.113.0/24]\n"))
	require.NoError(t, err)
	p, err := New(WithConfig(cfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	assert.Equal(t, []string{"203.0.113.0/24"}, egressguard.DeniedRanges())
}
