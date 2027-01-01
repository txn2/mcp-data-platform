package pagemaps

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// answers is a page that answers each question about its maps from a list, and
// counts how often it was left to rest.
func answers(rests *int, given ...int) Page {
	return Page{
		Count: func(context.Context, string) (int, error) {
			if len(given) == 0 {
				return 0, errors.New("the page is gone")
			}
			n := given[0]
			given = given[1:]
			return n, nil
		},
		Rest: func(context.Context, time.Duration, time.Duration) { *rests++ },
	}
}

// TestAwait holds #3729: a page with no map is not waited on, one whose maps
// stay drawn is looked at once more, and one that began to draw again after
// its data arrived is waited for again. One that has loaded the map runtime and
// made no map is given the time to make one (#3765).
func TestAwait(t *testing.T) {
	for name, c := range map[string]struct {
		given []int
		rests int
	}{
		"no map":             {[]int{0, 0}, 0},
		"none came":          {[]int{0, 1, 0}, 1},
		"one came late":      {[]int{0, 1, 1, 1, 0}, 2},
		"drawn":              {[]int{2, 0}, 1},
		"drawn once more":    {[]int{1, 1, 1, 0}, 2},
		"the maps were gone": {[]int{1, 1, 0, 1, 0}, 2},
	} {
		rests := 0
		require.NoError(t, Await(t.Context(), answers(&rests, c.given...)), name)
		assert.Equal(t, c.rests, rests, name)
	}
	rests := 0
	assert.Error(t, Await(t.Context(), answers(&rests)), "a page that does not answer")
	assert.Error(t, Await(t.Context(), answers(&rests, 1)), "one that stops answering")
	assert.Error(t, Await(t.Context(), answers(&rests, 0)), "one that stops before it says whether a map may come")
}
