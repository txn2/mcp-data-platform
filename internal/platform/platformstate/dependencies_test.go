package platformstate

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDependencies_SinceWhen(t *testing.T) {
	now := time.Date(2026, 12, 24, 15, 0, 0, 0, time.UTC)
	var down error
	s := New(Deps{Dependencies: map[string]Pinger{"query": PingFunc(func(context.Context) error { return down })}})
	s.now = func() time.Time { return now }
	first := now

	got := s.Dependencies(context.Background())
	require.Len(t, got, 1, "the first reading waits for the first answer")
	assert.Equal(t, Dependency{Name: "query", Up: true, Since: first}, got[0])

	down, now = errors.New("refused"), now.Add(10*time.Minute)
	s.Refresh(context.Background())
	stopped := now
	now = now.Add(10 * time.Minute)
	s.Refresh(context.Background())
	assert.Equal(t, []Dependency{{Name: "query", Up: false, Since: stopped}}, s.Dependencies(context.Background()))

	assert.Nil(t, (*Sampler)(nil).Dependencies(context.Background()))
}
