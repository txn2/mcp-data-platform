package notification

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRoutingInputApply is the write shape of an alert's recipients
// (#2909): a list left out keeps the stored one, an empty list clears it, a
// list sent replaces it normalized, and a person that is not an address or a
// list past its bound is refused.
func TestRoutingInputApply(t *testing.T) {
	stored := Routing{People: []string{"lee@example.com"}, Personas: []string{"ops"}, Channels: []string{"chat"}}
	list := func(s ...string) *[]string { return &s }

	got, err := (*RoutingInput)(nil).Apply(stored)
	require.NoError(t, err)
	assert.Equal(t, stored, got, "no input keeps every list")

	got, err = (&RoutingInput{Channels: list()}).Apply(stored)
	require.NoError(t, err)
	assert.Equal(t, Routing{People: []string{"lee@example.com"}, Personas: []string{"ops"}, Channels: []string{}}, got,
		"an empty list clears, the lists left out are kept")

	got, err = (&RoutingInput{People: list("Ana <ANA@example.com>", " ana@example.com ", ""), Personas: list(" finance ", "finance")}).Apply(stored)
	require.NoError(t, err)
	assert.Equal(t, Routing{People: []string{"ana@example.com"}, Personas: []string{"finance"}, Channels: []string{"chat"}}, got)

	_, err = (&RoutingInput{People: list("ana")}).Apply(stored)
	require.EqualError(t, err, `the person "ana" is not an email address`)

	many := func(n int, f string) *[]string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf(f, i)
		}
		return &out
	}
	_, err = (&RoutingInput{People: many(MaxRoutingPeople+1, "p%d@example.com")}).Apply(Routing{})
	require.ErrorContains(t, err, "at most 50 people")
	_, err = (&RoutingInput{Personas: many(MaxRoutingPersonas+1, "p%d")}).Apply(Routing{})
	require.ErrorContains(t, err, "at most 20 personas")
	_, err = (&RoutingInput{Channels: many(MaxRoutingChannels+1, "c%d")}).Apply(Routing{})
	require.ErrorContains(t, err, "at most 10 channels")
}

// TestRoutingJSON: a routing reads back with every list as [], never null,
// so a client has one empty state.
func TestRoutingJSON(t *testing.T) {
	raw, err := json.Marshal(Routing{People: []string{"a@example.com"}})
	require.NoError(t, err)
	assert.JSONEq(t, `{"people":["a@example.com"],"personas":[],"channels":[]}`, string(raw))
	assert.True(t, Routing{}.Empty())
	assert.True(t, Routing{People: []string{}}.Empty())
	assert.False(t, Routing{Personas: []string{"ops"}}.Empty())
	assert.Equal(t, Routing{People: []string{}, Personas: []string{}, Channels: []string{}}, Routing{}.Normalized())
}
