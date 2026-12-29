package toolsurface

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// What a release takes away from the one before it (#2715). A client written
// against the last release calls the tools, parameters, verbs and routes that
// release advertised, so one that is gone, or a parameter that is newly
// required, breaks it. Removals names each in one line, the form
// removed-surface.txt lists the intended ones in.

const (
	// fieldSep joins an object to its field in a parameter's path.
	fieldSep = "."
	// listedFields is how many fields a line of removed-surface.txt has, and
	// versionNumbers how many numbers a release has.
	listedFields   = 3
	versionNumbers = 3
)

// The kinds of removal, the first word of each line.
const (
	KindTool           = "tool"
	KindToolParameter  = "tool-parameter"
	KindToolRequired   = "tool-required"
	KindToolValue      = "tool-value"
	KindRoute          = "route"
	KindRouteParameter = "route-parameter"
	KindRouteRequired  = "route-required"
	KindRouteValue     = "route-value"
	KindConfigKey      = "config-key"
)

// ToolKinds and SourceKinds are the kinds each gate reads: the upgrade test
// reads two running releases' tools/list, and surface-check reads the files a
// release was built from.
var (
	ToolKinds   = []string{KindTool, KindToolParameter, KindToolRequired, KindToolValue}
	SourceKinds = []string{KindRoute, KindRouteParameter, KindRouteRequired, KindRouteValue, KindConfigKey}
)

// Operation is what one tool or route takes: each parameter by its path, with
// whether it is required, and the values each enumerated one admits.
type Operation struct {
	Parameters map[string]bool
	Values     map[string][]string
}

func newOperation() Operation {
	return Operation{Parameters: map[string]bool{}, Values: map[string][]string{}}
}

// Surface is a release's operations by name.
type Surface map[string]Operation

// schema is what a removal is read from, in JSON Schema and Swagger 2.0 alike.
type schema struct {
	Ref                  string             `json:"$ref"`
	Properties           map[string]*schema `json:"properties"`
	Required             []string           `json:"required"`
	Enum                 []any              `json:"enum"`
	Items                *schema            `json:"items"`
	AdditionalProperties *schema            `json:"additionalProperties"`
	AllOf                []*schema          `json:"allOf"`
	AnyOf                []*schema          `json:"anyOf"`
	OneOf                []*schema          `json:"oneOf"`
	Defs                 map[string]*schema `json:"$defs"`
}

// UnmarshalJSON reads a schema, or the boolean that may stand for one, which
// names nothing.
func (s *schema) UnmarshalJSON(raw []byte) error {
	var either bool
	if json.Unmarshal(raw, &either) == nil {
		return nil
	}
	type plain schema
	return json.Unmarshal(raw, (*plain)(s)) //nolint:wrapcheck // the caller names the document
}

// reader walks one operation's schemas into it. refs resolves a $ref, and
// open holds the ones being read, so a type that contains itself ends.
type reader struct {
	op   Operation
	refs map[string]*schema
	open map[string]bool
}

func (r *reader) read(path string, s *schema) {
	if s == nil {
		return
	}
	if s.Ref != "" {
		if r.open[s.Ref] {
			return
		}
		r.open[s.Ref] = true
		defer delete(r.open, s.Ref)
		r.read(path, r.refs[s.Ref])
	}
	for _, v := range s.Enum {
		r.op.Values[path] = append(r.op.Values[path], fmt.Sprint(v))
	}
	for name, p := range s.Properties {
		at := join(path, name)
		r.op.Parameters[at] = r.op.Parameters[at] || slices.Contains(s.Required, name)
		r.read(at, p)
	}
	r.read(path+"[]", s.Items)
	r.read(join(path, "*"), s.AdditionalProperties)
	for _, group := range [][]*schema{s.AllOf, s.AnyOf, s.OneOf} {
		for _, one := range group {
			r.read(path, one)
		}
	}
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + fieldSep + name
}

// OfTools is the surface of a tools/list: the platform's own tools, since a
// gateway tool is the upstream's to change.
func OfTools(tools []*mcp.Tool) (Surface, error) {
	out := Surface{}
	for _, tool := range Native(tools) {
		raw, err := json.Marshal(tool.InputSchema)
		if err != nil {
			return nil, fmt.Errorf("encoding the schema of %s: %w", tool.Name, err)
		}
		var s schema
		if err := json.Unmarshal(raw, &s); err != nil {
			return nil, fmt.Errorf("reading the schema of %s: %w", tool.Name, err)
		}
		r := reader{op: newOperation(), refs: map[string]*schema{}, open: map[string]bool{}}
		for name, def := range s.Defs {
			r.refs["#/$defs/"+name] = def
		}
		r.read("", &s)
		out[tool.Name] = r.op
	}
	return out, nil
}

// swaggerParameter is one parameter of a route. Its name in a path is not part
// of the surface: a caller fills the position, not the name.
type swaggerParameter struct {
	Name     string  `json:"name"`
	In       string  `json:"in"`
	Required bool    `json:"required"`
	Enum     []any   `json:"enum"`
	Schema   *schema `json:"schema"`
}

// OfSwagger is the surface of a swagger.json: every route by method and path.
func OfSwagger(doc []byte) (Surface, error) {
	var d struct {
		Paths map[string]map[string]struct {
			Parameters []swaggerParameter `json:"parameters"`
		} `json:"paths"`
		Definitions map[string]*schema `json:"definitions"`
	}
	if err := json.Unmarshal(doc, &d); err != nil {
		return nil, fmt.Errorf("reading swagger.json: %w", err)
	}
	if len(d.Paths) == 0 {
		return nil, errors.New("swagger.json names no route")
	}
	refs := make(map[string]*schema, len(d.Definitions))
	for name, def := range d.Definitions {
		refs["#/definitions/"+name] = def
	}
	out := Surface{}
	for path, methods := range d.Paths {
		for method, route := range methods {
			r := reader{op: newOperation(), refs: refs, open: map[string]bool{}}
			for _, p := range route.Parameters {
				r.parameter(p)
			}
			out[strings.ToUpper(method)+" "+anonymous(path)] = r.op
		}
	}
	return out, nil
}

func (r *reader) parameter(p swaggerParameter) {
	if p.In == "path" {
		return
	}
	if p.In == "body" {
		r.read("body", p.Schema)
		return
	}
	at := p.In + fieldSep + p.Name
	r.op.Parameters[at] = p.Required
	r.read(at, &schema{Enum: p.Enum})
}

// anonymous is a route's path with each {name} emptied.
func anonymous(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if strings.HasPrefix(p, "{") {
			parts[i] = "{}"
		}
	}
	return strings.Join(parts, "/")
}

// ToolRemovals and RouteRemovals are what next takes away from prev, sorted.
func ToolRemovals(prev, next Surface) []string { return removals(prev, next, ToolKinds) }

// RouteRemovals is ToolRemovals for routes.
func RouteRemovals(prev, next Surface) []string {
	return removals(prev, next, SourceKinds[:4])
}

// removals compares two surfaces, naming what is gone with kinds: the
// operation, its parameter, its newly required parameter, its value.
func removals(prev, next Surface, kinds []string) []string {
	var out []string
	for name, was := range prev {
		is, ok := next[name]
		if !ok {
			out = append(out, kinds[0]+" "+name)
			continue
		}
		for _, p := range gone(was.Parameters, is.Parameters) {
			out = append(out, kinds[1]+" "+name+" "+p)
		}
		for _, p := range newlyRequired(was.Parameters, is.Parameters) {
			out = append(out, kinds[2]+" "+name+" "+p)
		}
		for _, v := range goneValues(was.Values, is.Values) {
			out = append(out, kinds[3]+" "+name+" "+v)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// goneValues is each enumerated value of was that is no longer admits, as
// path=value.
func goneValues(was, is map[string][]string) []string {
	var out []string
	for path, values := range was {
		now := is[path]
		if len(now) == 0 {
			continue // any value is admitted now, or the parameter is gone and named already
		}
		for _, v := range values {
			if !slices.Contains(now, v) {
				out = append(out, path+"="+v)
			}
		}
	}
	return out
}

// gone is each parameter of was that is lacks, without those under one already
// named.
func gone(was, is map[string]bool) []string {
	var out []string
	for _, p := range slices.Sorted(maps.Keys(was)) {
		if _, ok := is[p]; !ok && !slices.ContainsFunc(out, func(parent string) bool { return under(p, parent) }) {
			out = append(out, p)
		}
	}
	return out
}

// newlyRequired is each parameter is requires that was did not, in an object
// was already had: a new object's own required fields bind only its callers.
func newlyRequired(was, is map[string]bool) []string {
	var out []string
	for _, p := range slices.Sorted(maps.Keys(is)) {
		if is[p] && !was[p] && held(was, p) {
			out = append(out, p)
		}
	}
	return out
}

// held reports whether the object p is a field of was there before.
func held(was map[string]bool, p string) bool {
	if _, ok := was[p]; ok {
		return true
	}
	parent, _, nested := strings.CutLast(p, fieldSep)
	if !nested {
		return true
	}
	if parent == "body" || parent == "query" || parent == "header" || parent == "formData" {
		return true
	}
	for q := range was {
		if under(q, parent) {
			return true
		}
	}
	return false
}

func under(p, parent string) bool {
	return strings.HasPrefix(p, parent+fieldSep) || strings.HasPrefix(p, parent+"[]")
}

// Listed is one intended removal of removed-surface.txt.
type Listed struct {
	Release string
	Removal string
	Reason  string
}

// ParseList reads removed-surface.txt: one removal a line, as
//
//	v1.195.0 | tool old_name | what replaces it
//
// A # line is a comment.
func ParseList(text string) ([]Listed, error) {
	var out []Listed
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.SplitN(line, "|", listedFields)
		if len(parts) != listedFields {
			return nil, fmt.Errorf("line %d: want `release | removal | what replaces it`", i+1)
		}
		l := Listed{Release: strings.TrimSpace(parts[0]), Removal: strings.TrimSpace(parts[1]), Reason: strings.TrimSpace(parts[2])}
		kind, _, _ := strings.Cut(l.Removal, partSep)
		switch {
		case release(l.Release) == nil:
			return nil, fmt.Errorf("line %d: %q is not a release vX.Y.Z", i+1, l.Release)
		case !slices.Contains(slices.Concat(ToolKinds, SourceKinds), kind):
			return nil, fmt.Errorf("line %d: %q is not a kind of removal", i+1, kind)
		case l.Reason == "":
			return nil, fmt.Errorf("line %d: say what replaces it", i+1)
		}
		out = append(out, l)
	}
	return out, nil
}

// release is a final release's version numbers, nil when tag is not one.
func release(tag string) []int {
	parts := strings.Split(strings.TrimPrefix(tag, "v"), ".")
	if !strings.HasPrefix(tag, "v") || len(parts) != versionNumbers {
		return nil
	}
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return nil
		}
		out = append(out, n)
	}
	return out
}

// Unlisted is what is wrong between the removals found since the release prev
// and the list, for the kinds read: a removal the list does not name, and a
// line for a later release that names something still there. Lines of prev and
// before are the history of releases already made. A candidate has what its
// final release is to have. there says whether what a line names is still taken,
// so that a line for something added and removed since prev is not at fault; nil
// is for a prev that is the last release, which had all that is listed after it.
func Unlisted(found []string, list []Listed, prev string, kinds []string, there func(removal string) bool) []string {
	var out []string
	since, _, _ := strings.Cut(prev, "-rc")
	named := map[string]bool{}
	for _, l := range list {
		kind, _, _ := strings.Cut(l.Removal, partSep)
		if !slices.Contains(kinds, kind) || slices.Compare(release(l.Release), release(since)) <= 0 {
			continue
		}
		named[l.Removal] = true
		if !slices.Contains(found, l.Removal) && (there == nil || there(l.Removal)) {
			out = append(out, "listed as removed, and still there: "+l.Removal)
		}
	}
	for _, f := range found {
		if !named[f] {
			out = append(out, "removed since "+prev+" and not listed: "+f)
		}
	}
	return out
}

// partSep is between the parts of a removal.
const partSep = " "

// StillTakes reports whether the tools of s take what a removal names: the
// tool, its parameter, the call without a parameter said to be required, or the
// value.
func (s Surface) StillTakes(removal string) bool {
	kind, rest, _ := strings.Cut(removal, partSep)
	name, what, _ := strings.Cut(rest, partSep)
	op, ok := s[name]
	switch kind {
	case KindTool:
		return ok
	case KindToolParameter:
		_, ok = op.Parameters[what]
		return ok
	case KindToolRequired:
		return ok && !op.Parameters[what]
	default:
		path, value, _ := strings.Cut(what, "=")
		if values := op.Values[path]; len(values) > 0 {
			return slices.Contains(values, value)
		}
		// A parameter that lists no values takes any.
		_, ok = op.Parameters[strings.TrimRight(path, "[]")]
		return ok
	}
}
