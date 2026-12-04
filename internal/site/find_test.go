package site

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// findStore answers FindReleases alone and records the text it was asked for.
type findStore struct {
	Store
	numbers []int
	err     error
	asked   []string
}

func (f *findStore) FindReleases(_ context.Context, _, text string) ([]int, error) {
	f.asked = append(f.asked, text)
	return f.numbers, f.err
}

func TestFindReleases(t *testing.T) {
	rels := func() []Release { return []Release{{Number: 3}, {Number: 2}, {Number: 1}} }
	numbers := func(rs []Release) []int {
		out := make([]int, 0, len(rs))
		for _, r := range rs {
			out = append(out, r.Number)
		}
		return out
	}

	t.Run("an empty text keeps every release and asks nothing", func(t *testing.T) {
		store := &findStore{}
		got, err := FindReleases(context.Background(), store, "s", "   ", rels())
		require.NoError(t, err)
		assert.Equal(t, []int{3, 2, 1}, numbers(got))
		assert.Empty(t, store.asked)
	})
	t.Run("the store's matches are kept in the listed order, the text trimmed", func(t *testing.T) {
		store := &findStore{numbers: []int{1, 3}}
		got, err := FindReleases(context.Background(), store, "s", "  excel ", rels())
		require.NoError(t, err)
		assert.Equal(t, []int{3, 1}, numbers(got))
		assert.Equal(t, []string{"excel"}, store.asked)
	})
	t.Run("no match is an empty list", func(t *testing.T) {
		got, err := FindReleases(context.Background(), &findStore{numbers: []int{}}, "s", "nothing", rels())
		require.NoError(t, err)
		assert.Empty(t, got)
	})
	t.Run("a text past MaxFind characters is refused before the store", func(t *testing.T) {
		store := &findStore{}
		_, err := FindReleases(context.Background(), store, "s", strings.Repeat("é", MaxFind+1), rels())
		require.ErrorIs(t, err, ErrFindTooLong)
		assert.Empty(t, store.asked)
		_, err = FindReleases(context.Background(), store, "s", strings.Repeat("é", MaxFind), rels())
		require.NoError(t, err, "MaxFind characters of two bytes each are within the bound")
	})
	t.Run("the store's failure is returned", func(t *testing.T) {
		boom := errors.New("boom")
		_, err := FindReleases(context.Background(), &findStore{err: boom}, "s", "x", rels())
		require.ErrorIs(t, err, boom)
	})
}
