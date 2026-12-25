package appvars

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
)

func TestNamesRead(t *testing.T) {
	assert.Equal(t, []string{"API_BASE", "KEY", "LIMIT"}, namesRead(`
base = platform.env("API_BASE")
key = platform.env( 'KEY' )
again = platform.env("API_BASE")
limit = int(platform.env(name="LIMIT", default="5"))
built = platform.env("PRE" + name)
other = os.env("NOT_THIS")
`))
	assert.Empty(t, namesRead("pass"))
}

func TestCheck(t *testing.T) {
	a := &application.Application{Name: "shop", Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}}}
	now := []application.Variable{{Name: "KEY", Value: "a"}, {Name: "KEY", Environment: "prod", Value: "b"}, {Name: "OTHER", Value: "c"}}
	c, err := Check(a, now, Change{Name: "KEY", Values: map[string]string{"dev": ""}}, "dana@example.com")
	require.NoError(t, err, "a value may be empty")
	assert.ElementsMatch(t, []string{"", "prod"}, c.Remove)
	assert.Equal(t, "dana@example.com", c.By)
	for name, bad := range map[string]Change{
		"none": {Name: "KEY"}, "environment": {Name: "KEY", Values: map[string]string{"test": "x"}}, "name": {Name: "key", Values: map[string]string{"": "x"}},
	} {
		_, err := Check(a, now, bad, "")
		var refused *application.RefusedError
		assert.ErrorAs(t, err, &refused, name)
	}
}

func TestConnections(t *testing.T) {
	a := &application.Application{Environments: []application.Environment{{Name: "dev"}, {Name: "prod"}}}
	vars := []application.Variable{{Name: "A", Value: "warehouse"}, {Name: "A", Environment: "prod", Value: "supplier"}, {Name: "B", Value: "supplier"}, {Name: "C", Value: "hidden"}}
	assert.Equal(t, map[string][]string{"dev": {"supplier", "warehouse"}, "prod": {"supplier"}},
		Connections(a, vars, []string{"warehouse", "supplier"}), "one the caller does not reach is not named")
}
