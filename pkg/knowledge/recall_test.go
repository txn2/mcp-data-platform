package knowledge

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// asks counts the calls to an embedder that answers vec.
func asks(n *atomic.Int32, vec []float32) func(context.Context) []float32 {
	return func(context.Context) []float32 { n.Add(1); return vec }
}

func TestRecallAsksOnceForTheSameWords(t *testing.T) {
	var r recall
	var n atomic.Int32
	first := r.vector(t.Context(), "m1", "churn", asks(&n, []float32{1, 2}))
	first[0] = 9
	assert.Equal(t, []float32{1, 2}, r.vector(t.Context(), "m1", "churn", asks(&n, nil)), "a caller's change reaches no other")
	assert.EqualValues(t, 1, n.Load())

	assert.Equal(t, []float32{3}, r.vector(t.Context(), "m2", "churn", asks(&n, []float32{3})), "another model's vector is another")
	assert.Equal(t, []float32{4}, r.vector(t.Context(), "m1", "churn rate", asks(&n, []float32{4})))
}

func TestRecallForgets(t *testing.T) {
	now := time.Now()
	r := recall{now: func() time.Time { return now }}
	var n atomic.Int32
	ask := func(text string) { r.vector(t.Context(), "m", text, asks(&n, []float32{1})) }

	ask("churn")
	now = now.Add(recallFor - time.Second)
	ask("churn")
	require.EqualValues(t, 1, n.Load())
	now = now.Add(time.Second)
	ask("churn")
	require.EqualValues(t, 2, n.Load(), "one that is too old is asked for again")

	for i := range recallMost + 50 {
		now = now.Add(time.Millisecond)
		ask(fmt.Sprint("words ", i))
	}
	assert.Len(t, r.kept, recallMost)
	before := n.Load()
	ask(fmt.Sprint("words ", recallMost+49))
	assert.Equal(t, before, n.Load(), "the newest are kept")
	ask("churn")
	assert.Equal(t, before+1, n.Load(), "the oldest left")
}

func TestRecallKeepsNoFailure(t *testing.T) {
	var r recall
	var n atomic.Int32
	assert.Nil(t, r.vector(t.Context(), "m", "churn", asks(&n, nil)))
	assert.Empty(t, r.kept)
	assert.Panics(t, func() { r.vector(t.Context(), "m", "churn", func(context.Context) []float32 { panic("boom") }) })
	assert.Equal(t, []float32{1}, r.vector(t.Context(), "m", "churn", asks(&n, []float32{1})), "nobody waits on a call that ended")
}

// Searches for the same words at one time are one call. When the first gives
// up, one of the others asks.
func TestRecallSharesACallThatIsUnderWay(t *testing.T) {
	var r recall
	var n atomic.Int32
	began, release := make(chan struct{}), make(chan struct{})
	first := make(chan []float32, 1)
	go func() {
		first <- r.vector(context.Background(), "m", "churn", func(context.Context) []float32 { close(began); <-release; return nil })
	}()
	<-began

	gone, leave := context.WithCancel(t.Context())
	leave()
	assert.Nil(t, r.vector(gone, "m", "churn", asks(&n, []float32{1})), "a search that ended does not wait")

	var others sync.WaitGroup
	for range 4 {
		others.Go(func() {
			assert.Equal(t, []float32{1}, r.vector(context.Background(), "m", "churn", asks(&n, []float32{1})))
		})
	}
	close(release)
	others.Wait()
	assert.Nil(t, <-first)
	assert.EqualValues(t, 1, n.Load())
}
