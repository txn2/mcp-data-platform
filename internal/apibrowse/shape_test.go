package apibrowse

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
)

const bodiesSpec = `openapi: 3.0.0
info: {title: Files, version: "1"}
paths:
  /upload:
    post:
      operationId: upload
      parameters:
        - {name: filter, in: query, content: {application/json: {schema: {type: object, properties: {age: {type: integer}}}}}}
      requestBody: {content: {multipart/form-data: {schema: {type: object}}}}
      responses: {default: {description: ok}}
  /note:
    post:
      operationId: note
      requestBody: {content: {text/plain: {schema: {type: string}}}}
      responses: {default: {description: ok}}
  /image:
    post:
      operationId: image
      requestBody: {content: {image/png: {}, application/octet-stream: {}}}
      responses: {default: {description: ok}}
  /either:
    post:
      operationId: either
      requestBody: {content: {text/csv: {}, application/x-www-form-urlencoded: {}, application/json: {schema: {$ref: "#/components/schemas/Pet"}}}}
      responses: {default: {description: ok}}
  /quote:
    post:
      operationId: quote
      x-soap: {input: {element: Quote}}
      requestBody: {content: {text/xml: {schema: {type: object}}}}
      responses: {default: {description: ok}}
components:
  schemas:
    Pet:
      type: object
      additionalProperties: {type: string}
      properties:
        kind: {type: string, enum: [cat, dog], default: cat, example: dog, deprecated: true}
        chip: {type: string, nullable: true, readOnly: true, pattern: "^[0-9]+$"}
        secret: {type: string, writeOnly: true}
        owner: {oneOf: [{$ref: "#/components/schemas/Person"}, {type: string}]}
        tags: {allOf: [{type: array, items: {type: string}}]}
        size: {anyOf: [{type: integer}, {type: number, format: double}]}
    Person: {type: object, title: A person, properties: {pet: {$ref: "#/components/schemas/Pet"}}}
`

func filesOp(t *testing.T, id string) *Detail {
	t.Helper()
	all, err := apigateway.SpecSources(bodiesSpec, "files", "")
	require.NoError(t, err)
	for i := range all {
		if all[i].OperationID == id {
			return OfREST(&all[i])
		}
	}
	require.Fail(t, "no operation "+id)
	return nil
}

func TestHowABodyIsWritten(t *testing.T) {
	for id, want := range map[string]struct {
		kind, as string
		types    []string
	}{
		"upload": {kindREST, "form", []string{"multipart/form-data"}},
		"note":   {kindREST, "text", []string{"text/plain"}},
		"image":  {kindREST, "file", []string{"image/png", "application/octet-stream"}},
		"either": {kindREST, asJSON, []string{"application/json", "text/csv", "application/x-www-form-urlencoded"}},
		"quote":  {kindSOAP, asJSON, []string{"text/xml"}},
	} {
		d := filesOp(t, id)
		require.NotNil(t, d.Body, id)
		assert.Equal(t, want.kind, d.Kind, id)
		assert.Equal(t, want.as, d.Body.As, id)
		assert.Equal(t, want.types, d.Body.ContentTypes, id)
	}
	filter := filesOp(t, "upload").Parameters[0]
	assert.Equal(t, map[string]any{"type": "object", "properties": map[string]any{"age": map[string]any{"type": "integer"}}}, filter.Schema,
		"a value that is itself JSON shows what is in it")
}

func TestAShapeKeepsWhatTheDocumentSays(t *testing.T) {
	shapes := filesOp(t, "either").Shapes
	pet := shapes["Pet"]
	assert.Equal(t, map[string]any{"type": "string"}, in(pet, "additionalProperties"))
	props, ok := in(pet, "properties").(obj)
	require.True(t, ok)
	assert.Equal(t, map[string]any{"type": "string", "enum": []any{"cat", "dog"}, "default": "cat", "example": "dog", "deprecated": true}, props["kind"])
	assert.Equal(t, map[string]any{"type": "string", "nullable": true, "readOnly": true, "pattern": "^[0-9]+$"}, props["chip"])
	assert.Equal(t, map[string]any{"type": "string", "writeOnly": true}, props["secret"])
	assert.Equal(t, map[string]any{"oneOf": []any{map[string]any{"$ref": "#/shapes/Person"}, map[string]any{"type": "string"}}}, props["owner"])
	assert.Equal(t, map[string]any{"allOf": []any{map[string]any{"type": "array", "items": map[string]any{"type": "string"}}}}, props["tags"])
	assert.Equal(t, map[string]any{"anyOf": []any{map[string]any{"type": "integer"}, map[string]any{"type": "number", "format": "double"}}}, props["size"])
	assert.Contains(t, shapes, "Person", "a shape named inside a choice is there too")
	assert.Equal(t, []string{"Person"}, refsIn(map[string]any{"oneOf": in(props, "owner", "oneOf")}, nil))
}
