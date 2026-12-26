package gqlschema

import (
	"github.com/vektah/gqlparser/v2/ast"
)

// refPrefix starts a reference to a named shape.
const refPrefix = "#/shapes/"

// keyType is where a JSON schema says its type, and typeString the one of text.
const (
	keyType    = "type"
	typeString = "string"
)

// OperationShape is what an operation takes and returns, as JSON schemas that
// refer to the types of the schema by name (#3425).
type OperationShape struct {
	// Arguments has a schema for each argument, by name.
	Arguments map[string]any
	Returns   any
}

// ShapeOf reads the shape of one operation.
func ShapeOf(s *Schema, op Operation) (OperationShape, error) {
	if s == nil || s.ast == nil {
		return OperationShape{}, ErrOperationNotFound
	}
	field, err := resolveField(s.ast, op)
	if err != nil {
		return OperationShape{}, err
	}
	out := OperationShape{Arguments: map[string]any{}, Returns: typeSchema(s.ast, field.Type)}
	for _, a := range field.Arguments {
		out.Arguments[a.Name] = typeSchema(s.ast, a.Type)
	}
	return out, nil
}

// Shape is the JSON schema of one named type, nil when there is none.
func Shape(s *Schema, name string) map[string]any {
	if s == nil || s.ast == nil {
		return nil
	}
	def := s.ast.Types[name]
	if def == nil {
		return nil
	}
	out := described(map[string]any{}, def.Description)
	switch def.Kind {
	case ast.Enum:
		values := make([]string, 0, len(def.EnumValues))
		for _, v := range def.EnumValues {
			values = append(values, v.Name)
		}
		out[keyType], out["enum"] = typeString, values
	case ast.Union, ast.Interface:
		options := []any{}
		for _, t := range s.ast.GetPossibleTypes(def) {
			options = append(options, map[string]any{"$ref": refPrefix + t.Name})
		}
		out["oneOf"] = options
	case ast.Scalar:
		return scalarSchema(name)
	default:
		addFields(s.ast, out, def)
	}
	return out
}

func addFields(schema *ast.Schema, out map[string]any, def *ast.Definition) {
	fields, required := map[string]any{}, []string{}
	for _, f := range def.Fields {
		if len(f.Name) > 1 && f.Name[:2] == "__" {
			continue
		}
		field := described(typeSchema(schema, f.Type), f.Description)
		if f.DefaultValue != nil {
			field["default"] = f.DefaultValue.String()
		}
		if fields[f.Name] = field; f.Type.NonNull && f.DefaultValue == nil {
			required = append(required, f.Name)
		}
	}
	out[keyType], out["properties"] = "object", fields
	if def.Kind == ast.InputObject && len(required) > 0 {
		out["required"] = required
	}
}

func described(schema map[string]any, text string) map[string]any {
	if text != "" {
		schema["description"] = text
	}
	return schema
}

func typeSchema(schema *ast.Schema, t *ast.Type) map[string]any {
	if t.Elem != nil {
		return map[string]any{keyType: "array", "items": typeSchema(schema, t.Elem)}
	}
	if def := schema.Types[t.NamedType]; def != nil && def.Kind == ast.Scalar {
		return scalarSchema(t.NamedType)
	}
	return map[string]any{"$ref": refPrefix + t.NamedType}
}

func scalarSchema(name string) map[string]any {
	switch name {
	case scalarInt:
		return map[string]any{keyType: "integer"}
	case scalarFloat:
		return map[string]any{keyType: "number"}
	case scalarBoolean:
		return map[string]any{keyType: "boolean"}
	case "ID", "String":
		return map[string]any{keyType: typeString}
	}
	return map[string]any{keyType: typeString, "format": name}
}
