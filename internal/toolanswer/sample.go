package toolanswer

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// Sample is an answer to a call to tool whose selecting argument is action
// that the tool's contract holds (#3115): every field the tool always
// answers, each the empty value of its type (the first of an enumeration),
// and nothing else. A test declares it with testing.answer and changes only
// the fields it reads, instead of learning the contract from refusals.
//
// action is the value of the argument the contract selects calls by (a
// manage_asset action, trino_execute's format); "" for a tool whose contract
// covers every call. An unknown tool or action is refused naming the ones
// that declare an answer.
func (s *Set) Sample(tool, action string) (map[string]any, error) {
	if s == nil || len(s.byTool[tool]) == 0 {
		return nil, fmt.Errorf("tool %s declares no answer to start from; the tools that do are %s",
			quoteOr(tool), strings.Join(s.tools(), ", "))
	}
	for _, c := range s.byTool[tool] {
		if c.Arg == "" || slices.Contains(c.Values, action) {
			out, _ := sample(c.Schema).(map[string]any)
			if out == nil {
				out = map[string]any{}
			}
			return out, nil
		}
	}
	return nil, fmt.Errorf("tool %s declares an answer for %s %s, not %s",
		tool, s.byTool[tool][0].Arg, strings.Join(s.values(tool), ", "), quoteOr(action))
}

// tools is every tool the set holds a contract for, sorted.
func (s *Set) tools() []string {
	if s == nil {
		return []string{}
	}
	out := make([]string, 0, len(s.byTool))
	for t := range s.byTool {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

// values is every value of tool's selecting argument some contract covers,
// in the order declared, "" written as (none).
func (s *Set) values(tool string) []string {
	var out []string
	for _, c := range s.byTool[tool] {
		for _, v := range c.Values {
			out = append(out, quoteOr(v))
		}
	}
	return out
}

// quoteOr is v as a refusal names it, (none) for the empty value.
func quoteOr(v string) string {
	if v == "" {
		return "(none)"
	}
	return v
}

// sample is the least value s holds: an object with each required property
// sampled, an empty array, the first enumerated or constant value, or the
// empty value of the first type that is not null. A reference is not
// followed (problems does not check one), so it samples as an empty object.
func sample(s *jsonschema.Schema) any {
	if s == nil || s.Ref != "" {
		return map[string]any{}
	}
	if s.Const != nil {
		return *s.Const
	}
	if len(s.Enum) > 0 {
		return s.Enum[0]
	}
	kind := firstType(s)
	if kind == "object" || kind == "" {
		out := map[string]any{}
		for _, name := range s.Required {
			out[name] = sample(s.Properties[name])
		}
		return out
	}
	return emptyOf[kind]
}

// emptyOf is the empty value of each JSON type but object: what a sample
// sets a field of that type to. A null field and a type not listed are nil.
var emptyOf = map[string]any{
	"array": []any{}, "string": "", typeInteger: float64(0), "number": float64(0), "boolean": false,
}

// firstType is the first type s names that is not null, or null when that is
// all it names.
func firstType(s *jsonschema.Schema) string {
	kinds := typesOf(s)
	for _, k := range kinds {
		if k != typeNull {
			return k
		}
	}
	if len(kinds) > 0 {
		return typeNull
	}
	return ""
}

// Sample is Set.Sample over the registry's toolkits now and Extra.
func (l Live) Sample(tool, action string) (map[string]any, error) {
	return l.set().Sample(tool, action)
}

// set is the contracts the registry's toolkits declare now, with Extra's.
func (l Live) set() *Set {
	var kits []registry.Toolkit
	if l.Kits != nil {
		kits = l.Kits.All()
	}
	all := slices.Clone(l.Extra)
	for _, k := range kits {
		if c, ok := k.(toolkit.AnswerContractor); ok {
			all = append(all, c.AnswerContracts()...)
		}
	}
	return New(all...)
}
