package gqlschema

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const shapesSDL = `scalar DateTime
type Query { deals(filter: Filter!, first: Int = 20): [Deal!] find(text: String): [Hit] }
"A sale that is not closed yet."
type Deal implements Owned { id: ID! "What it is worth." total: Float open: Boolean stage: Stage closes: DateTime owner: String }
type Note { text: String }
interface Owned { owner: String }
union Hit = Deal | Note
enum Stage { OPEN WON }
input Filter { owner: ID! stage: Stage! = OPEN near: Filter }`

func TestShapeOf(t *testing.T) {
	s, err := Load(shapesSDL)
	require.NoError(t, err)
	got, err := ShapeOf(s, mustLookup(t, s, "query:deals"))
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"type": "array", "items": map[string]any{"$ref": "#/shapes/Deal"}}, got.Returns)
	assert.Equal(t, map[string]any{"filter": map[string]any{"$ref": "#/shapes/Filter"}, "first": map[string]any{"type": "integer"}}, got.Arguments)

	_, err = ShapeOf(nil, Operation{})
	require.ErrorIs(t, err, ErrOperationNotFound)
	_, err = ShapeOf(s, Operation{ID: "query:gone", Kind: "query", Path: []string{"gone"}})
	assert.Error(t, err)
}

func TestShape(t *testing.T) {
	s, err := Load(shapesSDL)
	require.NoError(t, err)
	deal := Shape(s, "Deal")
	assert.Equal(t, "A sale that is not closed yet.", deal["description"])
	assert.NotContains(t, deal, "required", "an answer says nothing of what is needed")
	assert.Equal(t, map[string]any{
		"id": map[string]any{"type": "string"}, "total": map[string]any{"type": "number", "description": "What it is worth."},
		"open": map[string]any{"type": "boolean"}, "stage": map[string]any{"$ref": "#/shapes/Stage"},
		"closes": map[string]any{"type": "string", "format": "DateTime"}, "owner": map[string]any{"type": "string"},
	}, deal["properties"])

	filter := Shape(s, "Filter")
	assert.Equal(t, []string{"owner"}, filter["required"], "what has a default is not needed")
	fields, ok := filter["properties"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, map[string]any{"$ref": "#/shapes/Stage", "default": "OPEN"}, fields["stage"])
	assert.Equal(t, map[string]any{"$ref": "#/shapes/Filter"}, fields["near"], "a type that holds itself ends")

	assert.Equal(t, map[string]any{"type": "string", "enum": []string{"OPEN", "WON"}}, Shape(s, "Stage"))
	assert.ElementsMatch(t, []any{map[string]any{"$ref": "#/shapes/Deal"}, map[string]any{"$ref": "#/shapes/Note"}}, Shape(s, "Hit")["oneOf"])
	assert.Equal(t, []any{map[string]any{"$ref": "#/shapes/Deal"}}, Shape(s, "Owned")["oneOf"])
	assert.Equal(t, map[string]any{"type": "string", "format": "DateTime"}, Shape(s, "DateTime"))
	assert.Nil(t, Shape(s, "Gone"))
	assert.Nil(t, Shape(nil, "Deal"))
	for _, name := range typeNames(Shape(s, "Query")) {
		assert.NotContains(t, name, "__", "the schema's own fields are not shown")
	}
}

func typeNames(shape map[string]any) []string {
	out := []string{}
	if fields, ok := shape["properties"].(map[string]any); ok {
		for name := range fields {
			out = append(out, name)
		}
	}
	return out
}

func TestCompare_ArgumentsAndAnswers(t *testing.T) {
	got := Compare(
		snapshot(t, `type Query { deals(owner: ID, stage: String, near: Old): [String] total: Int } input Old { a: Int }`),
		snapshot(t, `type Query { deals(owner: String, near: New, first: Int): [String] total: Float @deprecated(reason: "use sum") } input New { a: Int }`),
	)
	what := map[string][]string{}
	for _, c := range got.Changed {
		what[c.ID] = c.What
	}
	assert.Equal(t, map[string][]string{
		"query:deals": {"“owner” is String, before ID", "“near” is New, before Old", "“first” is new", "“stage” is gone"},
		"query:total": {"it gives back Float, before Int", "it is marked as outdated"},
	}, what)
}
