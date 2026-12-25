package pathtemplate

import (
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWalk(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData([]byte(`openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /orders/{id}:
    parameters:
      - {name: id, in: path, required: true, description: shared, schema: {type: string}}
      - {name: lang, in: query, schema: {type: string}}
    get:
      operationId: orderGet
      parameters: [{name: id, in: path, required: true, description: its own, schema: {type: string}}]
      responses: {"200": {description: ok}}
    options: {responses: {"200": {description: ok}}}
    delete: {responses: {"200": {description: ok}}}
`))
	require.NoError(t, err)
	got := map[string]*openapi3.Operation{}
	Walk(doc, func(method, path string, op *openapi3.Operation) { got[OperationID(op, method, path)] = op })
	require.Len(t, got, 2, "OPTIONS is not one an assistant calls")
	require.Len(t, got["orderGet"].Parameters, 2, "what the path declares for all its operations is part of each")
	assert.Equal(t, "its own", got["orderGet"].Parameters.GetByInAndName("path", "id").Description)
	assert.Len(t, got["DELETE /orders/{id}"].Parameters, 2)
	assert.Len(t, doc.Paths.Value("/orders/{id}").Get.Parameters, 1, "the document stays as it was read")
	assert.True(t, Listable("PATCH"))
	assert.False(t, Listable("OPTIONS"))
	Walk(nil, nil)
}
