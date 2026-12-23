package egressguard

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestForRegistration(t *testing.T) {
	t.Cleanup(func() { require.NoError(t, Configure(Config{})) })
	require.NoError(t, Configure(Config{}))
	check := func(host string) error {
		g, err := ForRegistration()
		require.NoError(t, err)
		return g.Check(context.Background(), host)
	}
	for _, host := range []string{"127.0.0.1", "10.0.0.1", "169.254.169.254", "100.64.0.1", "::1", "localhost"} {
		_, blocked := errors.AsType[*BlockedError](check(host))
		assert.True(t, blocked, host)
	}
	require.NoError(t, check("8.8.8.8"))

	require.NoError(t, Configure(Config{DenyCIDRs: []string{"10.9.0.0/16", "8.8.8.0/24"}, OAuthRegistrationAllowPrivateCIDRs: []string{"10.0.0.0/8"}}))
	require.NoError(t, check("10.0.0.1"))
	require.Error(t, check("10.9.0.1"), "the deny list wins")
	require.Error(t, check("8.8.8.8"))
	require.Error(t, check("127.0.0.1"))

	bad := Config{OAuthRegistrationAllowPrivateCIDRs: []string{"everything"}}
	for _, err := range []error{bad.Validate(), Configure(bad)} {
		require.ErrorContains(t, err, RegistrationField)
	}
}

func TestCheckResolves(t *testing.T) {
	g, err := New([]string{"10.0.0.0/8"})
	require.NoError(t, err)
	answers := map[string][]netip.Addr{
		"mixed.example": {netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("8.8.8.8")}, "none.example": {},
		"private.example": {netip.MustParseAddr("192.168.0.1")},
	}
	g.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		if a, ok := answers[host]; ok {
			return a, nil
		}
		return nil, errors.New("no such host")
	}
	require.NoError(t, g.Check(context.Background(), "mixed.example"), "a dial would reach the permitted address")
	for _, host := range []string{"none.example", "private.example", "missing.example"} {
		require.Error(t, g.Check(context.Background(), host), host)
	}
}
