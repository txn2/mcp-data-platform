package versionview

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/savedtogether"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

func TestBetween(t *testing.T) {
	for _, c := range []struct{ live, from, to, older, newer int }{
		{live: 3, older: 2, newer: 3},
		{live: 3, to: 2, older: 3, newer: 2},
		{live: 3, from: 1, older: 1, newer: 3},
		{live: 3, from: 1, to: 2, older: 1, newer: 2},
	} {
		older, newer, err := Between(c.live, c.from, c.to)
		require.NoError(t, err)
		assert.Equal(t, []int{c.older, c.newer}, []int{older, newer})
	}
	_, _, err := Between(1, 0, 0)
	assert.ErrorContains(t, err, "no earlier version")
}

// versions answers one version, an error for another, and nothing else.
type versions struct{ script.VersionStore }

func (versions) GetVersion(_ context.Context, _ string, v int) (*script.Version, error) {
	switch v {
	case 4:
		return &script.Version{Version: 4, Source: "four"}, nil
	case 5:
		return nil, errors.New("db down")
	}
	return nil, nil //nolint:nilnil // no such version
}

func TestSource(t *testing.T) {
	sc := &script.Script{ID: "s1", Version: 6, Source: "live"}
	listed := []script.Version{{Version: 3, Source: "three"}}
	read := func(v int) (string, error) { return Source(context.Background(), versions{}, listed, sc, v) }
	for v, want := range map[int]string{3: "three", 4: "four", 6: "live"} {
		got, err := read(v)
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
	_, err := read(5)
	assert.EqualError(t, err, "failed to read version 5", "the store's error is not the caller's to read")
	_, err = read(9)
	assert.ErrorContains(t, err, "version 9 not found")
}

func TestFields(t *testing.T) {
	agreed := time.Now()
	v := &script.Version{Version: 2, Author: "jane@example.com", ChangeSummary: "Two.", ChangeAgreedBy: "jane@example.com", ChangeAgreedAt: &agreed}
	plain := Fields(v, false)
	assert.NotContains(t, plain, "author_roles")
	assert.Equal(t, []string{}, plain["tags"])
	assert.Equal(t, []string{"sales"}, Fields(&script.Version{Tags: []string{"sales"}}, false)["tags"])
	assert.Equal(t, "Two.", plain["change_summary"])
	assert.Equal(t, "jane@example.com", plain["change_agreed_by"])
	assert.Equal(t, []string{}, Fields(v, true)["author_roles"])
	assert.NotContains(t, Fields(&script.Version{}, false), "change_summary")
	assert.NotContains(t, plain, "saved_together")
	assert.NotContains(t, plain, "by_agent")
	v.ByAgent = true
	assert.Equal(t, true, Fields(v, false)["by_agent"])
	v.SavedTogether = &savedtogether.Change{Scripts: []savedtogether.Script{{Name: "orders-rollup", Version: 2}}, Others: 1}
	assert.Equal(t, v.SavedTogether, Fields(v, false)["saved_together"])
}
