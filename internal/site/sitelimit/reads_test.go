package sitelimit

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestReads_ASiteWaitsOnItselfAlone(t *testing.T) {
	ctx := context.Background()
	gone, cancel := context.WithCancel(ctx)
	cancel()
	// busy reports that a site's read has to wait.
	busy := func(r *Reads, site string) bool {
		_, err := r.Wait(gone, site)
		return err != nil
	}
	r := NewReads(2, 1)
	a, err := r.Wait(ctx, "a")
	require.NoError(t, err)
	for range 50 {
		assert.True(t, busy(r, "a"))
	}
	b, err := r.Wait(ctx, "b")
	require.NoError(t, err, "the reads a waited for took no place of b's")
	for range 50 {
		assert.True(t, busy(r, "c"), "as many as there are in all")
	}

	waited := make(chan func())
	go func() {
		done, _ := r.Wait(ctx, "a")
		waited <- done
	}()
	a()
	again := <-waited
	again()
	b()
	c, err := r.Wait(ctx, "c")
	require.NoError(t, err)
	c()
	assert.Empty(t, r.by, "a site that reads nothing is not held")
	assert.Empty(t, r.all)
}
