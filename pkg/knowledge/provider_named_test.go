package knowledge

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A person's own search leaves the tools, which are an assistant's, out unless
// it names them.
func TestRouter_APersonsSearchHasNoTools(t *testing.T) {
	tools := &fakeProvider{name: SourceTools, scope: ScopeShared}
	r := NewRouter(nil, nil, tools)
	for _, c := range []struct {
		q    Query
		want bool
	}{
		{Query{Intent: "x"}, true}, {Query{Intent: "x", Person: true}, false}, {Query{Intent: "x", Person: true, Sources: []string{"tools"}}, true},
	} {
		tools.called = false
		_, err := r.Search(context.Background(), c.q)
		require.NoError(t, err)
		assert.Equal(t, c.want, tools.called)
	}
}

func TestNameScore(t *testing.T) {
	names := []string{"Harbor Street", "HRB"}
	for query, want := range map[string]float64{
		"harbor street": scoreName, "hrb": scoreName, "stre": scoreInName, "budget of the harbor street project": scoreNamed,
		"booking": scoreText, "harbor book": scoreText, "arbor": 0, "harbor budget": 0,
	} {
		assert.InDelta(t, want, NameScore(&Query{Intent: query}, names, "Add booking."), 0.001, query)
	}
	assert.Zero(t, NameScore(&Query{Intent: "harbor"}, nil, ""), "what has no name and no text")
}
