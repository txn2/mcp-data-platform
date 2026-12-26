package graphql

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// onlyReads lets a persona ask and never change.
type onlyReads struct{}

func (onlyReads) Allow(_ context.Context, _, method, _, _ string) (allowed bool, reason string) {
	return !strings.EqualFold(method, "mutation"), ""
}

const shopSDL = `type Query { order(id: ID!): Order } type Mutation { refund(id: ID!): Order } type Order { id: ID total: Float }`

func TestBrowse_ShowsWhatThePersonaAllows(t *testing.T) {
	u := newUpstream(t)
	tk := newToolkit(t, u, "", nil)
	bare, err := tk.Browse(t.Context(), "gql")
	require.NoError(t, err)
	assert.Nil(t, bare.Schema, "the schema is not known yet")
	assert.Empty(t, bare.Operations)

	require.NoError(t, tk.SetSchema(t.Context(), "gql", []byte(shopSDL)))
	all, err := tk.Browse(t.Context(), "gql")
	require.NoError(t, err)
	assert.Len(t, all.Operations, 2)
	assert.False(t, all.More)
	assert.Equal(t, u.server.URL, all.Endpoint)

	tk.SetRoutePolicy(onlyReads{})
	some, err := tk.Browse(t.Context(), "gql")
	require.NoError(t, err)
	require.Len(t, some.Operations, 1)
	assert.Equal(t, "query:order", some.Operations[0].ID)
	assert.True(t, some.More, "it says that there are others, never how many")
	document, variables, err := DocumentFor(some.Schema, some.Operations[0])
	require.NoError(t, err)
	assert.Contains(t, document, "order(")
	assert.Contains(t, variables, `"id"`)
	gone := some.Operations[0]
	gone.Path = []string{"gone"}
	_, _, err = DocumentFor(some.Schema, gone)
	require.Error(t, err)
	_, err = tk.Browse(t.Context(), "gone")
	require.Error(t, err)

	whole, err := tk.Held(t.Context(), "gql")
	require.NoError(t, err)
	assert.Len(t, whole.Operations, 2, "administrators see what no persona may use")
	_, err = tk.Held(t.Context(), "gone")
	assert.Error(t, err)
}

// Reading a schema somebody gives changes nothing of the connection.
func TestReadUpload(t *testing.T) {
	tk := newToolkit(t, newUpstream(t), "", nil)
	got, err := tk.ReadUpload(t.Context(), "gql", []byte(shopSDL))
	require.NoError(t, err)
	assert.Len(t, got.Operations, 2)
	held, err := tk.Held(t.Context(), "gql")
	require.NoError(t, err)
	assert.Nil(t, held.Schema)
	_, err = tk.ReadUpload(t.Context(), "gql", []byte("type Query {"))
	require.Error(t, err)
	_, err = tk.ReadUpload(t.Context(), "gone", []byte(shopSDL))
	require.Error(t, err)
	assert.Empty(t, tk.SchemaCatalog("gql"))
	assert.Empty(t, tk.SchemaCatalog("gone"))

	onCatalog, _ := catalogBackedToolkit(t)
	assert.Equal(t, "erp", onCatalog.SchemaCatalog("gql"))
	_, err = onCatalog.ReadUpload(t.Context(), "gql", []byte(shopSDL))
	assert.ErrorContains(t, err, "takes its schema from catalog erp")
}
