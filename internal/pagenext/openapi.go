package pagenext

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

// FromOpenAPI reads the query parameters of an OpenAPI operation -- its
// path item's and its own, in that order -- with their declared defaults
// and minimums.
func FromOpenAPI(lists ...openapi3.Parameters) []Param {
	var out []Param
	for _, list := range lists {
		for _, ref := range list {
			if ref == nil || ref.Value == nil || ref.Value.In != openapi3.ParameterInQuery {
				continue
			}
			out = append(out, declared(ref.Value.Name, ref.Value.Schema))
		}
	}
	return out
}

// declared is a parameter with the default and the minimum its schema gives.
func declared(name string, ref *openapi3.SchemaRef) Param {
	p := Param{Name: name}
	if ref == nil || ref.Value == nil {
		return p
	}
	if ref.Value.Default != nil {
		p.Default = fmt.Sprint(ref.Value.Default)
	}
	p.Minimum = ref.Value.Min
	types := ref.Value.Type
	p.Text = types.Includes(openapi3.TypeString) && !types.Includes(openapi3.TypeInteger) && !types.Includes(openapi3.TypeNumber)
	return p
}

// maxSchemaDepth bounds how far allOf is followed: a schema may refer to
// itself.
const maxSchemaDepth = 8

// FromRequestBody reads the top-level fields an OpenAPI operation's JSON
// request body declares, those of the schemas it is composed of included, by
// name. It is nil for an operation whose body is not JSON.
func FromRequestBody(ref *openapi3.RequestBodyRef) []Param {
	if ref == nil || ref.Value == nil {
		return nil
	}
	fields := map[string]Param{}
	for media, content := range ref.Value.Content {
		if content != nil && isJSON(media) {
			addFields(fields, content.Schema, maxSchemaDepth)
		}
	}
	out := make([]Param, 0, len(fields))
	for _, name := range slices.Sorted(maps.Keys(fields)) {
		out = append(out, fields[name])
	}
	return out
}

func isJSON(media string) bool {
	name, _, _ := strings.Cut(strings.ToLower(media), ";")
	name = strings.TrimSpace(name)
	return name == "application/json" || strings.HasSuffix(name, "+json")
}

func addFields(fields map[string]Param, ref *openapi3.SchemaRef, depth int) {
	if ref == nil || ref.Value == nil || depth == 0 {
		return
	}
	for _, part := range ref.Value.AllOf {
		addFields(fields, part, depth-1)
	}
	for name, prop := range ref.Value.Properties {
		fields[name] = declared(name, prop)
	}
}
