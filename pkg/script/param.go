package script

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Parameter type names. The set is deliberately closed and stricter than
// prompt.Argument's untyped strings: a script's parameters are bound once at
// run creation and then frozen into run.params, so a value that reaches the
// interpreter has already been checked. Anything richer than a scalar belongs
// in the script's own logic, not in its signature.
const (
	ParamTypeString = "string"
	ParamTypeInt    = "int"
	ParamTypeFloat  = "float"
	ParamTypeBool   = "bool"
	ParamTypeDate   = "date"
	ParamTypeEnum   = "enum"

	// ParamTypeConnection is a connection name (#1361). It binds as a string,
	// and it is a type of its own because the platform knows the whole set of
	// values it can take. That is the difference from a string: a surface
	// asking for one can OFFER the connections the caller's persona reaches
	// instead of asking somebody to remember the spelling, and a value outside
	// that set is refused by the middleware at the query it names.
	ParamTypeConnection = "connection"

	// ParamTypeList is a list of values of one element type, named by Items
	// (#1844). It binds as a JSON array with every element checked, and
	// reaches the script as a Starlark list, which platform.query binds as a
	// parenthesized SQL list: WHERE id IN :ids.
	ParamTypeList = "list"

	// ParamTypeDateRange is a pair of dates, {"from": ..., "to": ...}, with
	// from on or before to (#1844), so a report script does not re-implement
	// that check with fail().
	ParamTypeDateRange = "date_range"
)

// ConnectionParamKind is the toolkit kind a connection-typed parameter's value
// names.
//
// A connection is identified by kind and name together, and a deployment may
// legitimately carry one name across several kinds (#1384). The kind is a
// property of the binding the value is passed to. The one host binding that
// takes a connection is platform.query, which runs its statement through the
// Trino toolkit (internal/platform/scriptrun/host.go calls trino_query), so
// the connection a run reaches under a given name is the Trino one, whatever
// else carries that name. platform.export names a configured destination
// rather than a connection, so it does not widen this.
//
// Adding a binding that takes a connection of another kind means this stops
// being one constant, and the picker route that reads it is where that would
// show first.
const ConnectionParamKind = "trino"

// validParamTypes is the set of allowed parameter types.
var validParamTypes = map[string]bool{
	ParamTypeString:     true,
	ParamTypeInt:        true,
	ParamTypeFloat:      true,
	ParamTypeBool:       true,
	ParamTypeDate:       true,
	ParamTypeEnum:       true,
	ParamTypeConnection: true,
	ParamTypeList:       true,
	ParamTypeDateRange:  true,
}

// DateLayout is the one accepted wire form for a date parameter and the form
// every date-module function reads and returns. One layout, everywhere: a
// script that computes a report date and a schedule that binds one are then
// talking about the same strings.
const DateLayout = "2006-01-02"

// maxParams bounds a script's parameter list. A signature past this is a
// configuration table, and a table belongs in a queried source.
const maxParams = 32

// Number base and bit size used when coercing a supplied string to a number.
const (
	decimalBase = 10
	bitSize64   = 64
)

// validParamNamePattern matches the identifier form a parameter name must take
// so it can be a key in the frozen run.params dict without surprising an author.
var validParamNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

// Param is one typed parameter of a script: the contract a caller, a schedule,
// or a draft run binds values against.
type Param struct {
	Name        string `json:"name" example:"report_date"`
	Type        string `json:"type" example:"date"`
	Description string `json:"description,omitempty" example:"The business date to report on"`
	Required    bool   `json:"required" example:"true"`
	// Default supplies the value when the caller omits an optional parameter.
	// It is bound through exactly the same coercion and checking as a
	// caller-supplied value, so a default cannot smuggle in a type the
	// parameter does not accept.
	Default any `json:"default,omitempty"`
	// Values enumerates the allowed values of an enum parameter, or of the
	// elements of a list of enum, and is refused on every other type.
	Values []string `json:"values,omitempty" example:"daily,weekly"`

	// Items is a list parameter's element type: string, int, float, date or
	// enum (#1844). MinItems and MaxItems bound its length.
	Items    string `json:"items,omitempty" example:"string"`
	MinItems *int   `json:"min_items,omitempty"`
	MaxItems *int   `json:"max_items,omitempty"`

	// Label is what a form shows as the parameter's name; Description
	// becomes its help text. Order and Group arrange a form: ascending order,
	// then declaration order, within groups (#1844).
	Label string `json:"label,omitempty" example:"Report date"`
	Order int    `json:"order,omitempty"`
	Group string `json:"group,omitempty" example:"Filters"`

	// Min and Max bound a number (int, float) or a date (date, date_range,
	// and a list's number or date elements), in the parameter's own type.
	// Pattern is a regular expression a string, or a list's string elements,
	// must match in full.
	Min     any    `json:"min,omitempty"`
	Max     any    `json:"max,omitempty"`
	Pattern string `json:"pattern,omitempty"`
	// PatternHelp says in words what the pattern asks for: a form shows it at
	// the field, and a refused value is answered with it (#3407).
	PatternHelp string `json:"pattern_help,omitempty" example:"An order number is ORD- and 5 digits"`

	// Bind takes the parameter's value from the authenticated caller rather
	// than from the request: "caller.<claim>" reads that claim, which for an
	// API key is one of its attributes (#1846). A value for it in a request is
	// refused, a caller without the claim cannot run the script, and a
	// schedule, which has no caller, cannot fire it.
	Bind string `json:"bind,omitempty" example:"caller.tenant"`

	// UI is an opaque hint for whatever builds a form from the contract, e.g.
	// {"widget": "location-picker"}. The platform stores and returns it and
	// never interprets it.
	UI map[string]any `json:"ui,omitempty"`
}

// ParamsEqual reports whether two parameter contracts are identical. Param
// carries an untyped Default and a value list, so it is not a comparable type
// and slices.Equal cannot be used on a []Param; this is the one definition of
// parameter-contract equality, shared by the edit funnel and the diff surface.
func ParamsEqual(a, b []Param) bool {
	return slices.EqualFunc(a, b, func(x, y Param) bool {
		return reflect.DeepEqual(x, y)
	})
}

// ValidateParams checks a parameter list is a well-formed contract: known
// types, unique identifier-shaped names, enums that enumerate something, and
// defaults that satisfy their own declared type.
func ValidateParams(params []Param) error {
	if len(params) > maxParams {
		return fmt.Errorf("too many parameters: %d (max %d)", len(params), maxParams)
	}
	seen := make(map[string]bool, len(params))
	for _, p := range params {
		if !validParamNamePattern.MatchString(p.Name) {
			return fmt.Errorf("parameter name %q must start with a lowercase letter and contain only lowercase letters, digits, and underscores", p.Name)
		}
		if seen[p.Name] {
			return fmt.Errorf("duplicate parameter %q", p.Name)
		}
		seen[p.Name] = true
		if err := validateParamShape(p); err != nil {
			return err
		}
	}
	return nil
}

// validateParamShape checks one parameter's type, enum values, and default.
func validateParamShape(p Param) error {
	if !validParamTypes[p.Type] {
		return fmt.Errorf("parameter %q has invalid type %q: must be string, int, float, bool, date, enum, connection, list or date_range", p.Name, p.Type)
	}
	if err := validateEnumValues(p); err != nil {
		return err
	}
	if err := validateFormShape(p); err != nil {
		return err
	}
	if p.Default == nil {
		// An omitted optional parameter binds to a typed zero so a script never
		// branches on absence, but "" is not a member of an enum's value set and
		// is not a date, so those two would hand the script a value outside the
		// contract they just declared. Requiring a default is the honest fix:
		// the author states what the parameter means when it is not supplied,
		// and the failure lands at authoring time rather than mid-run.
		if !p.Required && requiresDefault(p.Type) {
			return fmt.Errorf("optional %s parameter %q must declare a default; there is no meaningful empty %s", p.Type, p.Name, p.Type)
		}
		return nil
	}
	if _, err := coerceParam(p, p.Default); err != nil {
		return fmt.Errorf("default for parameter %q: %w", p.Name, err)
	}
	return nil
}

// requiresDefault reports whether a type has no meaningful empty value, so an
// optional parameter of it must state what it means when nobody supplies one.
// A connection joins the list for the same reason a date does: "" is not a
// connection, and a query that names none resolves to whichever connection the
// deployment defaults, which is not what a typed parameter meant.
func requiresDefault(paramType string) bool {
	switch paramType {
	case ParamTypeEnum, ParamTypeDate, ParamTypeConnection, ParamTypeDateRange:
		return true
	default:
		return false
	}
}

// validateEnumValues checks that an enum enumerates something and that nothing
// else carries a value list.
func validateEnumValues(p Param) error {
	enum := p.Type == ParamTypeEnum || (p.Type == ParamTypeList && p.Items == ParamTypeEnum)
	if enum && len(p.Values) == 0 {
		return fmt.Errorf("enum parameter %q must list its allowed values", p.Name)
	}
	if !enum && len(p.Values) > 0 {
		return fmt.Errorf("parameter %q is of type %s; only an enum parameter, or a list of enum, carries values", p.Name, p.Type)
	}
	return nil
}

// ErrUnknownParam marks a bind rejected because the caller supplied a name the
// script does not declare. It is a distinct error because the corrective action
// differs from a bad value: the caller is passing something the script will
// never read, which is nearly always a typo.
var ErrUnknownParam = errors.New("unknown parameter")

// BindParams checks caller-supplied values against the declared contract and
// returns the bound set: every declared parameter present exactly once, with
// defaults applied and each value coerced to its declared type. Undeclared
// names are refused rather than passed through, so a typo never reaches the
// script as a silently ignored argument.
//
// The result is what becomes the frozen run.params dict, which is why binding
// happens here — in the domain, once, before any interpreter is involved —
// rather than inside the engine.
func BindParams(defs []Param, values map[string]any) (map[string]any, error) {
	declared := make(map[string]bool, len(defs))
	for _, p := range defs {
		declared[p.Name] = true
	}
	for name := range values {
		if !declared[name] {
			return nil, fmt.Errorf("this script has no parameter %q (%w); it declares %s", name, ErrUnknownParam, paramNameList(defs))
		}
	}

	bound := make(map[string]any, len(defs))
	for _, p := range defs {
		v, err := bindOne(p, values)
		if err != nil {
			return nil, err
		}
		bound[p.Name] = v
	}
	return bound, nil
}

// bindOne resolves one declared parameter against the supplied values: the
// caller's value, else the declared default, else the typed zero for an
// optional parameter that has neither.
func bindOne(p Param, values map[string]any) (any, error) {
	raw, supplied := values[p.Name]
	if !supplied || raw == nil {
		switch {
		case p.Default != nil:
			raw = p.Default
		case p.Required:
			return nil, fmt.Errorf("parameter %q is required", p.Name)
		default:
			return zeroParam(p), nil
		}
	}
	v, err := coerceParam(p, raw)
	if err != nil {
		return nil, fmt.Errorf("parameter %q: %w", p.Name, err)
	}
	return v, nil
}

// paramNameList renders the declared parameter names for an error message.
func paramNameList(defs []Param) string {
	if len(defs) == 0 {
		return "no parameters"
	}
	names := make([]string, 0, len(defs))
	for _, p := range defs {
		names = append(names, strconv.Quote(p.Name))
	}
	return "parameters " + strings.Join(names, ", ")
}

// zeroParam is the value an optional parameter takes when the caller supplies
// nothing and the script declares no default. It is typed rather than None so
// a script never has to branch on absence: an omitted int reads as 0, an
// omitted string as "".
func zeroParam(p Param) any {
	switch p.Type {
	case ParamTypeInt:
		return int64(0)
	case ParamTypeFloat:
		return float64(0)
	case ParamTypeBool:
		return false
	case ParamTypeList:
		return []any{}
	default:
		return ""
	}
}

// coerceParam converts one supplied value to its declared type, accepting the
// forms JSON decoding actually produces (numbers arrive as float64, and a
// JSON-encoded schedule binding may carry a scalar as a string) and refusing
// everything else.
func coerceParam(p Param, raw any) (any, error) {
	switch p.Type {
	case ParamTypeList:
		return coerceList(p, raw)
	case ParamTypeDateRange:
		return coerceDateRange(p, raw)
	case ParamTypeBool:
		return coerceBool(raw)
	case ParamTypeConnection:
		return coerceConnection(raw)
	default:
		return coerceScalar(p, p.Type, raw)
	}
}

// coerceScalar converts one value of a scalar type, applying the parameter's
// constraints. It is the element check of a list as well as the check of a
// scalar parameter, so both answer the same way.
func coerceScalar(p Param, typ string, raw any) (any, error) {
	var (
		v   any
		err error
	)
	switch typ {
	case ParamTypeString:
		v, err = coerceString(raw)
	case ParamTypeEnum:
		v, err = coerceEnum(p, raw)
	case ParamTypeInt:
		v, err = coerceInt(raw)
	case ParamTypeFloat:
		v, err = coerceFloat(raw)
	case ParamTypeDate:
		v, err = coerceDate(raw)
	default:
		return nil, fmt.Errorf("invalid type %q", typ)
	}
	if err != nil {
		return nil, err
	}
	return v, checkConstraints(p, typ, v)
}

// coerceConnection accepts a non-empty connection name. Emptiness is refused
// while somebody is still looking at the form: "" would resolve to a default
// the parameter never meant.
func coerceConnection(raw any) (any, error) {
	s, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("expected a connection name, got %T", raw)
	}
	if s == "" {
		return nil, errors.New("a connection name cannot be empty")
	}
	return s, nil
}

// coerceString accepts only a string; a number or bool spelled as a string
// parameter is a contract mismatch worth reporting.
func coerceString(raw any) (any, error) {
	s, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("expected a string, got %T", raw)
	}
	return s, nil
}

// coerceEnum accepts one of the declared values.
func coerceEnum(p Param, raw any) (any, error) {
	s, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("expected one of %v, got %T", p.Values, raw)
	}
	if !slices.Contains(p.Values, s) {
		return nil, fmt.Errorf("value %q is not one of %v", s, p.Values)
	}
	return s, nil
}

// coerceInt accepts an integer, a float that is exactly an integer (JSON
// decodes every number as float64), or a decimal string.
func coerceInt(raw any) (any, error) {
	switch v := raw.(type) {
	case int:
		return int64(v), nil
	case int64:
		return v, nil
	case float64:
		if v != float64(int64(v)) {
			return nil, fmt.Errorf("expected a whole number, got %v", v)
		}
		return int64(v), nil
	case string:
		n, err := strconv.ParseInt(v, decimalBase, bitSize64)
		if err != nil {
			return nil, fmt.Errorf("value %q is not a whole number", v)
		}
		return n, nil
	default:
		return nil, fmt.Errorf("expected a whole number, got %T", raw)
	}
}

// coerceFloat accepts any numeric form or a numeric string.
func coerceFloat(raw any) (any, error) {
	switch v := raw.(type) {
	case float64:
		return v, nil
	case int:
		return float64(v), nil
	case int64:
		return float64(v), nil
	case string:
		f, err := strconv.ParseFloat(v, bitSize64)
		if err != nil {
			return nil, fmt.Errorf("value %q is not a number", v)
		}
		return f, nil
	default:
		return nil, fmt.Errorf("expected a number, got %T", raw)
	}
}

// coerceBool accepts a bool or the canonical string spellings.
func coerceBool(raw any) (any, error) {
	switch v := raw.(type) {
	case bool:
		return v, nil
	case string:
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("value %q is not true or false", v)
		}
		return b, nil
	default:
		return nil, fmt.Errorf("expected true or false, got %T", raw)
	}
}

// coerceDate accepts a YYYY-MM-DD string and returns it normalized, so a date
// that reaches a script is always in the one layout the date module reads.
func coerceDate(raw any) (any, error) {
	s, ok := raw.(string)
	if !ok {
		return nil, fmt.Errorf("expected a date as YYYY-MM-DD, got %T", raw)
	}
	t, err := time.Parse(DateLayout, s)
	if err != nil {
		return nil, fmt.Errorf("value %q is not a date in YYYY-MM-DD form", s)
	}
	return t.Format(DateLayout), nil
}
