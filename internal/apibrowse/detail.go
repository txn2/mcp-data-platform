package apibrowse

import (
	"cmp"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/soap"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

// Kinds of operations.
const (
	kindREST    = "rest"
	kindSOAP    = "soap"
	kindGraphQL = "graphql"

	asJSON = "json"
)

// Detail is one operation: what it takes and what comes back.
type Detail struct {
	Op
	Kind        string `json:"kind" enums:"rest,soap,graphql" example:"rest"`
	Description string `json:"description,omitempty"`
	// Parameters are what is sent beside a body: in the path, after the
	// address, in the headers, or the arguments of a GraphQL operation.
	Parameters []Parameter `json:"parameters"`
	Body       *Body       `json:"body,omitempty"`
	Responses  []Response  `json:"responses"`
	// Document and Variables call a GraphQL operation.
	Document  string `json:"document,omitempty"`
	Variables string `json:"variables,omitempty"`
	Shapes    Shapes `json:"shapes" swaggertype:"object"`
	// Saved are calls that worked here, for a connection.
	Saved []Saved `json:"saved"`
}

// Parameter is one value that is sent beside a body.
type Parameter struct {
	Name        string `json:"name" example:"order_id"`
	In          string `json:"in" enums:"path,query,header,cookie,argument" example:"path"`
	Required    bool   `json:"required"`
	Description string `json:"description,omitempty" example:"The number of the order"`
	Schema      any    `json:"schema,omitempty" swaggertype:"object"`
}

// Body is what is sent as the body of a call.
type Body struct {
	// As is how the caller writes it. A SOAP body is sent as json, and the
	// portal writes the XML.
	As           string   `json:"as" enums:"json,form,text,file" example:"json"`
	Required     bool     `json:"required"`
	Description  string   `json:"description,omitempty"`
	ContentTypes []string `json:"content_types"`
	Schema       any      `json:"schema,omitempty" swaggertype:"object"`
}

// Response is one answer the service describes.
type Response struct {
	// Status is empty for a GraphQL operation, and may be default or 4XX.
	Status       string   `json:"status" example:"200"`
	Description  string   `json:"description,omitempty" example:"The order"`
	ContentTypes []string `json:"content_types"`
	Schema       any      `json:"schema,omitempty" swaggertype:"object"`
}

// OfREST is one operation of a REST or SOAP service as its page shows it.
func OfREST(src *apigateway.OperationSource) *Detail {
	s := newShaper(maxShapes)
	out := restDetail(src.Document, s)
	out.Op = fromREST([]apigateway.BrowsedOperation{src.BrowsedOperation})[0]
	out.Description = src.Description
	out.Shapes = s.close()
	return out
}

func restDetail(op *openapi3.Operation, s *shaper) *Detail {
	out := &Detail{Kind: kindREST, Parameters: []Parameter{}, Responses: []Response{}, Saved: []Saved{}}
	if _, ok := soap.ExtensionFrom(op); ok {
		out.Kind = kindSOAP
	}
	for _, p := range op.Parameters {
		if p == nil || p.Value == nil {
			continue
		}
		out.Parameters = append(out.Parameters, parameter(p.Value, s))
	}
	if op.RequestBody != nil && op.RequestBody.Value != nil {
		out.Body = requestBody(op.RequestBody.Value, out.Kind, s)
	}
	if op.Responses != nil {
		out.Responses = responses(op.Responses, s)
	}
	return out
}

func parameter(v *openapi3.Parameter, s *shaper) Parameter {
	schema := v.Schema
	for _, media := range v.Content {
		if schema == nil && media != nil {
			schema = media.Schema
		}
	}
	return Parameter{
		Name: v.Name, In: v.In, Required: v.Required || v.In == openapi3.ParameterInPath, Description: v.Description, Schema: s.schema(schema),
	}
}

func requestBody(b *openapi3.RequestBody, kind string, s *shaper) *Body {
	types, media := mediaOf(b.Content)
	as := writtenAs(types)
	if kind == kindSOAP {
		as = asJSON
	}
	out := &Body{As: as, Required: b.Required, Description: b.Description, ContentTypes: types}
	if media != nil {
		out.Schema = s.schema(media.Schema)
	}
	return out
}

func responses(all *openapi3.Responses, s *shaper) []Response {
	out := []Response{}
	for status, r := range all.Map() {
		if r != nil && r.Value != nil {
			out = append(out, response(status, r.Value, s))
		}
	}
	slices.SortFunc(out, func(a, b Response) int { return cmp.Compare(a.Status, b.Status) })
	return out
}

func response(status string, r *openapi3.Response, s *shaper) Response {
	types, media := mediaOf(r.Content)
	out := Response{Status: status, ContentTypes: types}
	if r.Description != nil {
		out.Description = *r.Description
	}
	if media != nil && media.Schema != nil {
		out.Schema = s.schema(media.Schema)
	}
	return out
}

// mediaOf is the forms of a body with the one the portal shows first: JSON
// where there is one.
func mediaOf(content openapi3.Content) ([]string, *openapi3.MediaType) {
	types := make([]string, 0, len(content))
	for t := range content {
		types = append(types, t)
	}
	slices.SortFunc(types, func(a, b string) int {
		if isJSON(a) != isJSON(b) {
			if isJSON(a) {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
	})
	if len(types) == 0 {
		return types, nil
	}
	return types, content[types[0]]
}

func isJSON(contentType string) bool {
	base, _, _ := strings.Cut(contentType, ";")
	return strings.HasSuffix(base, "/json") || strings.HasSuffix(base, "+json") || base == "*/*"
}

func writtenAs(types []string) string {
	switch {
	case len(types) == 0 || isJSON(types[0]):
		return asJSON
	case strings.HasPrefix(types[0], "multipart/") || strings.HasPrefix(types[0], "application/x-www-form-urlencoded"):
		return "form"
	case strings.HasPrefix(types[0], "text/") || strings.Contains(types[0], "xml"):
		return "text"
	}
	return "file"
}

func ofGraphQL(schema *gqlschema.Schema, op gqlschema.Operation, spec string) (*Detail, error) {
	shape, err := gqlschema.ShapeOf(schema, op)
	if err != nil {
		return nil, err
	}
	document, variables, err := graphql.DocumentFor(schema, op)
	if err != nil {
		return nil, err
	}
	out := &Detail{
		Op: fromGraphQL([]gqlschema.Operation{op}, spec)[0], Kind: kindGraphQL, Description: op.Description,
		Parameters: []Parameter{}, Document: document, Variables: variables, Saved: []Saved{},
		Responses: []Response{{ContentTypes: []string{}, Schema: shape.Returns}},
	}
	names := []string{}
	for _, a := range op.Arguments {
		schema := shape.Arguments[a.Name]
		out.Parameters = append(out.Parameters, Parameter{Name: a.Name, In: "argument", Required: a.Required, Description: a.Description, Schema: schema})
		names = refsIn(schema, names)
	}
	out.Shapes = graphShapes(schema, refsIn(shape.Returns, names))
	return out, nil
}
