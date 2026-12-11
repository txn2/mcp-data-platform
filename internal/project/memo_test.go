package project

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRemember: inside one read a value is computed once, by however many
// steps ask for it at once; outside a read, and in another read, it is
// computed again.
func TestRemember(t *testing.T) {
	var calls atomic.Int32
	read := func() int { return int(calls.Add(1)) }

	ctx := context.Background()
	assert.Equal(t, 1, Remember(ctx, "k", read))
	assert.Equal(t, 2, Remember(ctx, "k", read), "outside a read nothing is kept")

	one := WithReadMemo(ctx)
	assert.Same(t, one.Value(memoKey{}), WithReadMemo(one).Value(memoKey{}), "a read keeps its memo")
	var wg sync.WaitGroup
	got := make([]int, 16)
	for i := range got {
		wg.Go(func() { got[i] = Remember(one, "k", read) })
	}
	wg.Wait()
	for _, v := range got {
		assert.Equal(t, 3, v, "every step of one read shares one computation")
	}
	assert.Equal(t, 4, Remember(one, "other", read), "a different key is its own value")
	assert.Equal(t, 5, Remember(WithReadMemo(ctx), "k", read), "another read computes afresh")
}

// TestOpen_RemembersPerReader: one read opens a project once for a reader,
// and two readers in one read never share an answer.
func TestOpen_RemembersPerReader(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := fixture()
	p, err := svc.Create(ctx, priya, CreateInput{Name: "Orders"})
	require.NoError(t, err)

	one := WithReadMemo(ctx)
	a, err := svc.open(one, priya, p.ID)
	require.NoError(t, err)
	again, err := svc.open(one, priya, p.ID)
	require.NoError(t, err)
	assert.Same(t, a, again, "a read opens a project once for one reader")
	_, err = svc.open(one, sam, p.ID)
	require.ErrorIs(t, err, ErrNotFound, "another reader in the same read is judged on their own")
	b, err := svc.open(one, admin, p.ID)
	require.NoError(t, err)
	assert.NotSame(t, a, b)
}
