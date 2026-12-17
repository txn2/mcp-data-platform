package secretref

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAppName pins the grammar of an application secret's name (#3116).
func TestAppName(t *testing.T) {
	app, secret, ok := AppName("app/support/ticket-key")
	require.True(t, ok)
	assert.Equal(t, "support", app)
	assert.Equal(t, "ticket-key", secret)
	for _, bad := range []string{"ticket-key", "app/support", "app//x", "app/Support/x", "app/support/x/y", "app/9x/y", "apps/support/x"} {
		_, _, ok := AppName(bad)
		assert.False(t, ok, bad)
	}
	assert.False(t, ValidName("app/support/ticket-key"), "no administrator's secret is named so")
}

// TestPlaceholdersNameApplicationSecrets reads the application form in a
// request's text, and in a path as path_params escaped it.
func TestPlaceholdersNameApplicationSecrets(t *testing.T) {
	assert.Equal(t, []string{"app/support/ticket-key", "totp:app/support/seed"},
		Names("Bearer {{secret:app/support/ticket-key}} {{totp:app/support/seed}}"))
	assert.False(t, Malformed("{{secret:app/support/ticket-key}}"))
	assert.True(t, Malformed("{{secret:app/support/a/b}}"))

	values := map[string]string{"app/support/ticket-key": "zd/123"}
	look := func(name string) (string, error) { return values[name], nil }
	for _, path := range []string{"/t/%7B%7Bsecret:app%2Fsupport%2Fticket-key%7D%7D", "/t/%7B%7Bsecret:app/support/ticket-key%7D%7D", "/t/{{secret:app/support/ticket-key}}"} {
		got, err := FillPath(path, look)
		require.NoError(t, err, path)
		assert.Equal(t, "/t/zd%2F123", got, path)
	}
}
