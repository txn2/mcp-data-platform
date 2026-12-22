package scripthandler

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// The last environment named is kept as "", any other name as written, and
// an environment that cannot be read is an error: guessing would make a
// second handler for the last environment under its name (#3255).
func TestNormalEnvironment(t *testing.T) {
	ctx := context.Background()
	sc := &script.Script{ID: "s1"}

	s := &Service{Environments: lastEnvs{}}
	for env, want := range map[string]string{"": "", "prod": "", "dev": "dev"} {
		got, err := s.normalEnvironment(ctx, sc, env)
		require.NoError(t, err, env)
		assert.Equal(t, want, got, env)
	}

	down := errors.New("down")
	s = &Service{Environments: envs{err: down}}
	_, err := s.normalEnvironment(ctx, sc, "dev")
	require.ErrorIs(t, err, down)
	assert.Contains(t, err.Error(), "reading environment dev")

	got, err := (&Service{}).normalEnvironment(ctx, sc, "dev")
	require.NoError(t, err)
	assert.Equal(t, "dev", got, "with no environments, a name is kept")
}
