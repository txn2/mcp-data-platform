package sitenames

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/user"
)

type people struct {
	mu    sync.Mutex
	most  int
	calls int
	err   error
}

func (p *people) Names(_ context.Context, emails []string) (map[string]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls++
	p.most = max(p.most, len(emails))
	out := map[string]string{}
	for _, e := range emails {
		out[e] = "Name of " + e
	}
	return out, p.err
}

// More people than one read takes are read in several, each person once.
func TestOf(t *testing.T) {
	emails := make([]string, 0, 500)
	for i := range 250 {
		emails = append(emails, fmt.Sprintf("p%d@example.com", i), fmt.Sprintf(" P%d@example.com", i))
	}
	p := &people{}
	got, err := Of(t.Context(), p, append(emails, ""))
	require.NoError(t, err)
	assert.Len(t, got, 250)
	assert.Equal(t, "Name of p7@example.com", got["p7@example.com"])
	assert.Equal(t, 3, p.calls)
	assert.Equal(t, user.MaxNames, p.most)

	got, err = Of(t.Context(), nil, emails)
	require.NoError(t, err)
	assert.Empty(t, got)

	p.err = errors.New("down")
	_, err = Of(t.Context(), p, emails)
	require.ErrorIs(t, err, p.err)
}
