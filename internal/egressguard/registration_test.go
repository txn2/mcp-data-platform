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

// An internal name is refused before it is looked up while no private range is
// allowed, whatever it would resolve to. With one allowed it is looked up, and
// reaches an address inside that range alone.
func TestCheckAnInternalName(t *testing.T) {
	const name = "vault.internal"
	check := func(answer string, allow ...string) (looked bool, err error) {
		g, err := New(allow)
		require.NoError(t, err)
		g.lookup = func(context.Context, string) ([]netip.Addr, error) {
			looked = true
			return []netip.Addr{netip.MustParseAddr(answer)}, nil
		}
		err = g.Check(context.Background(), name)
		return looked, err
	}
	refused := func(err error) {
		t.Helper()
		blocked, ok := errors.AsType[*BlockedError](err)
		require.True(t, ok, "%v", err)
		assert.Equal(t, ClassInternalHostname, blocked.Class)
	}
	looked, err := check("8.8.8.8")
	refused(err)
	assert.False(t, looked, "the name was looked up")

	_, err = check("10.0.0.7", "10.0.0.0/8")
	require.NoError(t, err)
	_, err = check("8.8.8.8", "10.0.0.0/8")
	refused(err)
}
