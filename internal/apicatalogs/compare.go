package apicatalogs

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/txn2/mcp-data-platform/internal/apichange"
	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/untrusted"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// Use is an automation, an endpoint or a prompt that uses operations.
type Use struct {
	Kind string `json:"kind" example:"script" enums:"script,endpoint,prompt"`
	ID   string `json:"id"`
	Name string `json:"name" example:"Weekly returns"`
	// Operations is how many of the operations it uses.
	Operations int `json:"operations" example:"1"`
}

// Uses is what uses the operations of an API description.
type Uses struct {
	Data  []Use `json:"data"`
	Total int   `json:"total" example:"3"`
}

// Difference is what one description would change from the one in use, with
// what uses the operations that are removed, changed or outdated.
type Difference struct {
	apichange.Report
	UsedBy []Use `json:"used_by"`
	// UsedOperations is how many of those operations something uses.
	UsedOperations int `json:"used_operations" example:"2"`
}

// Missing are the operations of a catalog that another does not have.
type Missing struct {
	Total      int            `json:"total" example:"2"`
	Operations []apichange.Op `json:"operations"`
	UsedBy     []Use          `json:"used_by"`
}

// operationsOf are the operations of a description.
func operationsOf(spec apicatalog.SpecEntry) []apichange.Op {
	if spec.ServesOpenAPI() {
		return apichange.NewOperationIndex(spec.Effective()).Ops()
	}
	ops := schemaOf(spec).Operations
	out := make([]apichange.Op, len(ops))
	for i, op := range ops {
		out[i] = fromSchema(op)
	}
	return out
}

func fromSchema(op gqlschema.Operation) apichange.Op {
	return apichange.Op{ID: op.ID, Method: string(op.Kind), Path: op.Dotted(), Summary: cut(untrusted.Line(op.Description), maxTitle)}
}

func schemaOf(spec apicatalog.SpecEntry) gqlschema.Snapshot {
	schema, err := gqlschema.Load(spec.Content)
	if err != nil {
		return gqlschema.Snapshot{}
	}
	return gqlschema.Snapshot{Schema: schema, Operations: gqlschema.Operations(schema, gqlschema.DefaultNamespaceDepth)}
}

// report compares two descriptions. Of an OpenAPI and a GraphQL one nothing is
// the same.
func report(prev, next apicatalog.SpecEntry) (apichange.Report, error) {
	out := apichange.Report{Added: []apichange.Op{}, Removed: []apichange.Op{}, Changed: []apichange.Changed{}, Deprecated: []apichange.Op{}}
	switch {
	case prev.ServesOpenAPI() && next.ServesOpenAPI():
		out, err := apichange.Compare(prev.Effective(), next.Effective())
		if err != nil {
			return out, fmt.Errorf("comparing the descriptions: %w", err)
		}
		return out, nil
	case prev.ServesOpenAPI() != next.ServesOpenAPI():
		out.Removed, out.Added = operationsOf(prev), operationsOf(next)
		return out, nil
	}
	before, after := schemaOf(prev), schemaOf(next)
	if before.Schema == nil || after.Schema == nil {
		out.Removed, out.Added = operationsOf(prev), operationsOf(next)
		return out, nil
	}
	d := gqlschema.Compare(before, after)
	for _, op := range d.Removed {
		out.Removed = append(out.Removed, fromSchema(op))
	}
	for _, op := range d.Added {
		out.Added = append(out.Added, fromSchema(op))
	}
	for _, c := range d.Changed {
		out.Changed = append(out.Changed, apichange.Changed{Op: fromSchema(c.Operation), Parts: c.What})
	}
	return out, nil
}

// callers are what uses each operation of the descriptions through the
// connections of their catalog.
func (s *Service) callers(ctx context.Context, users []apicatalog.UsingConnection, specs ...apicatalog.SpecEntry) (map[string][]apichange.Caller, error) {
	var api []string
	out := map[string][]apichange.Caller{}
	contents, ops := byKind(specs)
	for _, u := range users {
		if u.Kind == "api" {
			api = append(api, u.Name)
			continue
		}
		found, err := s.graphql().Of(ctx, u.Name, ops)
		if err != nil {
			return nil, fmt.Errorf("finding what uses the operations: %w", err)
		}
		for op, list := range found {
			out[op] = append(out[op], list...)
		}
	}
	if len(api) == 0 || len(contents) == 0 {
		return out, nil
	}
	found, err := s.usage().Callers(ctx, api, apichange.NewOperationIndex(contents...))
	if err != nil {
		return nil, fmt.Errorf("finding what uses the operations: %w", err)
	}
	for op, list := range found {
		out[op] = append(out[op], list...)
	}
	return out, nil
}

// byKind is the texts of the OpenAPI descriptions, and the operations of the
// GraphQL schemas.
func byKind(specs []apicatalog.SpecEntry) (contents []string, ops []gqlschema.Operation) {
	for _, spec := range specs {
		if spec.ServesOpenAPI() {
			contents = append(contents, spec.Effective())
		} else {
			ops = append(ops, schemaOf(spec).Operations...)
		}
	}
	return contents, ops
}

// usesOf names each thing that uses some of ops once.
func usesOf(callers map[string][]apichange.Caller, ops []string) []Use {
	type key struct{ kind, id string }
	at := map[key]int{}
	out := []Use{}
	for _, op := range ops {
		seen := map[key]bool{}
		for _, c := range callers[op] {
			k := key{c.Kind, c.ID}
			if seen[k] {
				continue
			}
			seen[k] = true
			i, ok := at[k]
			if !ok {
				i = len(out)
				at[k] = i
				out = append(out, Use{Kind: c.Kind, ID: c.ID, Name: c.Name})
			}
			out[i].Operations++
		}
	}
	slices.SortFunc(out, func(a, b Use) int {
		return cmp.Or(cmp.Compare(b.Kind, a.Kind), cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})
	return out
}

// spec reads one description with its text.
func (s *Service) spec(ctx context.Context, catalog, name string) (apicatalog.SpecEntry, error) {
	all, err := s.specs(ctx, catalog)
	if err != nil {
		return apicatalog.SpecEntry{}, err
	}
	for _, one := range all {
		if one.SpecName == name {
			return one, nil
		}
	}
	return apicatalog.SpecEntry{}, errNoSpec
}

func (s *Service) specs(ctx context.Context, catalog string) ([]apicatalog.SpecEntry, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT spec_name, content, openapi_content, spec_format, source_kind, source_url
		FROM api_catalog_specs WHERE catalog_id = $1 ORDER BY spec_name`, catalog)
	if err != nil {
		return nil, fmt.Errorf("reading the API descriptions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []apicatalog.SpecEntry
	for rows.Next() {
		var e apicatalog.SpecEntry
		if err := rows.Scan(&e.SpecName, &e.Content, &e.OpenAPIContent, &e.SpecFormat, &e.SourceKind, &e.SourceURL); err != nil {
			return nil, fmt.Errorf("reading an API description: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the API descriptions: %w", err)
	}
	return out, nil
}

// UsedBy is what uses the operations of a description.
func (s *Service) UsedBy(ctx context.Context, catalog, name string) (Uses, error) {
	spec, err := s.spec(ctx, catalog, name)
	if err != nil {
		return Uses{}, err
	}
	callers, err := s.callersIn(ctx, catalog, spec)
	if err != nil {
		return Uses{}, err
	}
	ops := make([]string, 0, len(callers))
	for op := range callers {
		ops = append(ops, op)
	}
	out := usesOf(callers, ops)
	return Uses{Data: out, Total: len(out)}, nil
}

func (s *Service) callersIn(ctx context.Context, catalog string, specs ...apicatalog.SpecEntry) (map[string][]apichange.Caller, error) {
	users, err := s.Connections(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading the connections of the catalog: %w", err)
	}
	return s.callers(ctx, users[catalog], specs...)
}

// MissingIn are the operations connections of catalog lose when they move to
// the catalog to.
func (s *Service) MissingIn(ctx context.Context, catalog, to string) (Missing, error) {
	out := Missing{Operations: []apichange.Op{}}
	from, err := s.specs(ctx, catalog)
	if err != nil {
		return out, err
	}
	for _, id := range []string{catalog, to} {
		if err := s.there(ctx, id); err != nil {
			return out, err
		}
	}
	target, err := s.specs(ctx, to)
	if err != nil {
		return out, err
	}
	out.Operations = append(out.Operations, onlyIn(from, target)...)
	callers, err := s.callersIn(ctx, catalog, from...)
	if err != nil {
		return out, err
	}
	ids := make([]string, len(out.Operations))
	for i, op := range out.Operations {
		out.Operations[i].UsedBy, ids[i] = callers[op.ID], op.ID
	}
	const listed = 500
	out.UsedBy, out.Total = usesOf(callers, ids), len(out.Operations)
	out.Operations = out.Operations[:min(listed, len(out.Operations))]
	return out, nil
}

// onlyIn are the operations of from that other does not have, each once.
func onlyIn(from, other []apicatalog.SpecEntry) []apichange.Op {
	has := map[string]bool{}
	for _, spec := range other {
		for _, op := range operationsOf(spec) {
			has[op.ID] = true
		}
	}
	var out []apichange.Op
	for _, spec := range from {
		for _, op := range operationsOf(spec) {
			if !has[op.ID] {
				has[op.ID] = true
				out = append(out, op)
			}
		}
	}
	return out
}

func (s *Service) there(ctx context.Context, id string) error {
	var found bool
	if err := s.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM api_catalogs WHERE id = $1)`, id).Scan(&found); err != nil {
		return fmt.Errorf("looking for the catalog: %w", err)
	}
	if !found {
		return errGone
	}
	return nil
}

// difference is what next changes in the description of catalog that is in use.
func (s *Service) difference(ctx context.Context, catalog string, prev, next apicatalog.SpecEntry) (*Difference, error) {
	rep, err := report(prev, next)
	if err != nil {
		return nil, err
	}
	callers, err := s.callersIn(ctx, catalog, prev, next)
	if err != nil {
		return nil, err
	}
	var touched []string
	for i, op := range rep.Removed {
		rep.Removed[i].UsedBy = callers[op.ID]
		touched = append(touched, op.ID)
	}
	for i, op := range rep.Changed {
		rep.Changed[i].UsedBy = callers[op.ID]
		touched = append(touched, op.ID)
	}
	for i, op := range rep.Deprecated {
		rep.Deprecated[i].UsedBy = callers[op.ID]
		touched = append(touched, op.ID)
	}
	out := &Difference{Report: rep, UsedBy: usesOf(callers, touched)}
	for _, op := range touched {
		if len(callers[op]) > 0 {
			out.UsedOperations++
		}
	}
	return out, nil
}
