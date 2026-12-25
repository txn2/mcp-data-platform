package apibrowse

import (
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
)

const (
	refPrefix  = "#/shapes/"
	components = "#/components/schemas/"
	// maxShapes is how many named shapes one answer holds. The page asks for
	// the others by name when a reader opens them.
	maxShapes = 100
	// maxInline bounds a shape written out in place, which no document can
	// nest endlessly without a name.
	maxInline = 64
	// maxSearch bounds the shapes that are read to find one by name.
	maxSearch = 20000
)

// Shapes are the named shapes that schemas refer to with
// {"$ref": "#/shapes/<name>"}. A shape may refer to itself.
type Shapes map[string]any

// shaper writes schemas and gathers the shapes they name.
type shaper struct {
	found Shapes
	limit int
	queue []named
	seen  map[string]bool
}

type named struct {
	name  string
	value *openapi3.Schema
}

func newShaper(limit int) *shaper {
	return &shaper{found: Shapes{}, limit: limit, seen: map[string]bool{}}
}

// schema is ref as JSON schema.
func (s *shaper) schema(ref *openapi3.SchemaRef) any { return s.at(ref, 0) }

func (s *shaper) at(ref *openapi3.SchemaRef, depth int) any {
	if ref == nil || ref.Value == nil || depth > maxInline {
		return map[string]any{}
	}
	if ref.Ref == "" {
		return s.inline(ref.Value, depth)
	}
	name := strings.TrimPrefix(ref.Ref, components)
	if !s.seen[name] {
		s.seen[name] = true
		s.queue = append(s.queue, named{name, ref.Value})
	}
	return map[string]any{"$ref": refPrefix + name}
}

func (s *shaper) inline(v *openapi3.Schema, depth int) map[string]any {
	out := map[string]any{}
	facts(out, v)
	if len(v.Properties) > 0 {
		props := make(map[string]any, len(v.Properties))
		for name, p := range v.Properties {
			props[name] = s.at(p, depth+1)
		}
		out["properties"] = props
	}
	if v.Items != nil {
		out["items"] = s.at(v.Items, depth+1)
	}
	if v.AdditionalProperties.Schema != nil {
		out["additionalProperties"] = s.at(v.AdditionalProperties.Schema, depth+1)
	}
	for name, refs := range map[string]openapi3.SchemaRefs{"oneOf": v.OneOf, "anyOf": v.AnyOf, "allOf": v.AllOf} {
		if len(refs) == 0 {
			continue
		}
		each := make([]any, len(refs))
		for i, r := range refs {
			each[i] = s.at(r, depth+1)
		}
		out[name] = each
	}
	return out
}

func typeOf(out map[string]any, types []string) {
	if len(types) == 1 {
		out["type"] = types[0]
	} else if len(types) > 1 {
		out["type"] = types
	}
}

func facts(out map[string]any, v *openapi3.Schema) {
	typeOf(out, v.Type.Slice())
	for key, text := range map[string]string{"title": v.Title, "format": v.Format, "description": v.Description, "pattern": v.Pattern} {
		if text != "" {
			out[key] = text
		}
	}
	for key, value := range map[string]any{"default": v.Default, "const": v.Const, "example": v.Example} {
		if value != nil {
			out[key] = value
		}
	}
	for key, yes := range map[string]bool{"deprecated": v.Deprecated, "nullable": v.Nullable, "readOnly": v.ReadOnly, "writeOnly": v.WriteOnly} {
		if yes {
			out[key] = true
		}
	}
	if len(v.Enum) > 0 {
		out["enum"] = v.Enum
	}
	if len(v.Required) > 0 {
		out["required"] = v.Required
	}
}

// close reads the shapes that were named, the nearest first, up to the limit.
func (s *shaper) close() Shapes {
	for len(s.queue) > 0 && len(s.found) < s.limit {
		next := s.queue[0]
		s.queue = s.queue[1:]
		s.found[next.name] = s.inline(next.value, 0)
	}
	return s.found
}

// ShapesOf are the shapes from the one with the given name on, as the
// operation refers to it; nil when it does not.
func ShapesOf(op *openapi3.Operation, name string) Shapes {
	all := newShaper(maxSearch)
	restDetail(op, all)
	for len(all.queue) > 0 && len(all.found) < all.limit {
		next := all.queue[0]
		all.queue = all.queue[1:]
		if next.name == name {
			from := newShaper(maxShapes)
			from.seen[name] = true
			from.queue = []named{next}
			return from.close()
		}
		all.found[next.name] = all.inline(next.value, 0)
	}
	return nil
}

// graphShapes are the shapes of a GraphQL schema from the named ones on.
func graphShapes(schema *gqlschema.Schema, names []string) Shapes {
	out := Shapes{}
	for len(names) > 0 && len(out) < maxShapes {
		name := names[0]
		names = names[1:]
		if _, ok := out[name]; ok {
			continue
		}
		shape := gqlschema.Shape(schema, name)
		if shape == nil {
			continue
		}
		out[name] = shape
		names = append(names, refsIn(shape, nil)...)
	}
	return out
}

// refsIn are the names of the shapes v refers to.
func refsIn(v any, names []string) []string {
	switch v := v.(type) {
	case map[string]any:
		if ref, ok := v["$ref"].(string); ok {
			return append(names, strings.TrimPrefix(ref, refPrefix))
		}
		for _, inner := range v {
			names = refsIn(inner, names)
		}
	case []any:
		for _, inner := range v {
			names = refsIn(inner, names)
		}
	}
	return names
}
