package apibrowse

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

// ErrNotThere is an operation or a shape that does not exist, or that the
// caller may not use: the two answer alike.
var ErrNotThere = errors.New("this operation is not here any more")

// Reader reads one connection or one catalog for the caller of ctx.
type Reader interface {
	Service(ctx context.Context) (Service, error)
	Detail(ctx context.Context, id, spec string) (*Detail, error)
	Shapes(ctx context.Context, id, spec, name string) (Shapes, error)
}

// REST reads a connection of the API gateway.
type REST struct {
	Kit  *apigateway.Toolkit
	Name string
}

// Service implements Reader.
func (c REST) Service(ctx context.Context) (Service, error) {
	b, err := c.Kit.Browse(ctx, c.Name)
	if err != nil {
		return Service{}, fmt.Errorf("reading the operations of a connection: %w", err)
	}
	return Service{Ops: fromREST(b.Operations), More: b.More, Unread: partsOf(b.Unread, "")}, nil
}

func partsOf(names []string, reason string) []Part {
	out := make([]Part, len(names))
	for i, n := range names {
		out[i] = Part{Name: n, Reason: reason}
	}
	return out
}

// Detail implements Reader.
func (c REST) Detail(ctx context.Context, id, spec string) (*Detail, error) {
	src, err := c.source(ctx, id, spec)
	if err != nil {
		return nil, err
	}
	out := OfREST(src)
	known, err := c.Kit.BrowseOperation(ctx, c.Name, id, spec)
	if err != nil {
		return nil, notThere(err)
	}
	out.Saved = saved(known.SavedExamples, out.Op)
	return out, nil
}

func (c REST) source(ctx context.Context, id, spec string) (*apigateway.OperationSource, error) {
	src, err := c.Kit.BrowseSource(ctx, c.Name, id, spec)
	return src, notThere(err)
}

// notThere keeps an id that several parts have as it is: its message names
// them.
func notThere(err error) error {
	if errors.Is(err, apigateway.ErrOperationNotFound) || errors.Is(err, apigateway.ErrConnectionNotFound) {
		return ErrNotThere
	}
	return err
}

// Shapes implements Reader.
func (c REST) Shapes(ctx context.Context, id, spec, name string) (Shapes, error) {
	src, err := c.source(ctx, id, spec)
	if err != nil {
		return nil, err
	}
	return shapesFrom(src, name)
}

func shapesFrom(src *apigateway.OperationSource, name string) (Shapes, error) {
	out := ShapesOf(src.Document, name)
	if out == nil {
		return nil, ErrNotThere
	}
	return out, nil
}

// GraphQL reads a GraphQL connection.
type GraphQL struct {
	Kit  *graphql.Toolkit
	Name string
}

// Service implements Reader.
func (c GraphQL) Service(ctx context.Context) (Service, error) {
	b, err := c.Kit.Browse(ctx, c.Name)
	if err != nil {
		return Service{}, fmt.Errorf("reading the operations of a connection: %w", err)
	}
	return Service{Ops: fromGraphQL(b.Operations, ""), More: b.More}, nil
}

func (c GraphQL) lookup(ctx context.Context, id string) (*gqlschema.Schema, gqlschema.Operation, error) {
	b, err := c.Kit.Browse(ctx, c.Name)
	if err != nil {
		return nil, gqlschema.Operation{}, ErrNotThere
	}
	op, ok := gqlschema.Lookup(b.Operations, id)
	if !ok {
		return nil, op, ErrNotThere
	}
	return b.Schema, op, nil
}

// Detail implements Reader.
func (c GraphQL) Detail(ctx context.Context, id, _ string) (*Detail, error) {
	schema, op, err := c.lookup(ctx, id)
	if err != nil {
		return nil, err
	}
	return ofGraphQL(schema, op, "")
}

// Shapes implements Reader.
func (c GraphQL) Shapes(ctx context.Context, id, _, name string) (Shapes, error) {
	schema, _, err := c.lookup(ctx, id)
	if err != nil {
		return nil, err
	}
	return namedShapes(schema, name)
}

func namedShapes(schema *gqlschema.Schema, name string) (Shapes, error) {
	out := graphShapes(schema, []string{name})
	if len(out) == 0 {
		return nil, ErrNotThere
	}
	return out, nil
}

// Catalogs reads the descriptions of API catalogs, for administrators.
type Catalogs struct {
	Store interface {
		GetCatalog(ctx context.Context, id string) (*catalog.Catalog, error)
		ListSpecs(ctx context.Context, id string) ([]catalog.SpecEntry, error)
	}

	mu   sync.Mutex
	kept []*parsed
}

// parsed is a description that was read, kept while people look through it.
type parsed struct {
	catalog, spec string
	at            time.Time
	rest          []apigateway.OperationSource
	schema        *gqlschema.Schema
	ops           []gqlschema.Operation
	err           error
}

// keepParsed is how many descriptions stay in memory.
const keepParsed = 12

func (c *Catalogs) parse(id string, e catalog.SpecEntry) *parsed {
	c.mu.Lock()
	i := slices.IndexFunc(c.kept, func(p *parsed) bool { return p.catalog == id && p.spec == e.SpecName })
	if i >= 0 && c.kept[i].at.Equal(e.UpdatedAt) {
		p := c.kept[i]
		c.kept = append(slices.Delete(c.kept, i, i+1), p)
		c.mu.Unlock()
		return p
	}
	c.mu.Unlock()

	p := &parsed{catalog: id, spec: e.SpecName, at: e.UpdatedAt}
	if e.ServesOpenAPI() {
		p.rest, p.err = apigateway.SpecSources(e.Effective(), e.SpecName, e.BasePath)
	} else if p.schema, p.err = gqlschema.Load(e.Effective()); p.err == nil {
		p.ops = gqlschema.Operations(p.schema, gqlschema.DefaultNamespaceDepth)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.kept = append(slices.DeleteFunc(c.kept, func(k *parsed) bool { return k.catalog == id && k.spec == e.SpecName }), p)
	c.kept = c.kept[max(0, len(c.kept)-keepParsed):]
	return p
}

// Open is the reader of one catalog, ErrNotThere for one that does not exist.
func (c *Catalogs) Open(ctx context.Context, id string) (Reader, error) {
	if _, err := c.Store.GetCatalog(ctx, id); errors.Is(err, catalog.ErrNotFound) {
		return nil, ErrNotThere
	} else if err != nil {
		return nil, fmt.Errorf("reading the catalog: %w", err)
	}
	specs, err := c.Store.ListSpecs(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading the descriptions of the catalog: %w", err)
	}
	out := make(described, len(specs))
	for i, e := range specs {
		out[i] = c.parse(id, e)
	}
	return out, nil
}

// described is a catalog with its descriptions read.
type described []*parsed

// Service implements Reader.
func (d described) Service(context.Context) (Service, error) {
	out := Service{}
	for _, p := range d {
		switch {
		case p.err != nil:
			out.Unread = append(out.Unread, Part{Name: p.spec, Reason: "It is not a valid description of an API."})
		case p.schema != nil:
			out.Ops = append(out.Ops, fromGraphQL(p.ops, p.spec)...)
		default:
			for i := range p.rest {
				out.Ops = append(out.Ops, fromREST([]apigateway.BrowsedOperation{p.rest[i].BrowsedOperation})...)
			}
		}
	}
	return out, nil
}

// foundOp is an operation and the part it is in: rest for one of an OpenAPI
// description, graph for one of a GraphQL schema.
type foundOp struct {
	in    *parsed
	rest  *apigateway.OperationSource
	graph gqlschema.Operation
}

// find is the operation, in the one part that has it when spec is empty.
func (d described) find(id, spec string) (foundOp, error) {
	for _, p := range d {
		if spec != "" && p.spec != spec {
			continue
		}
		if i := slices.IndexFunc(p.rest, func(s apigateway.OperationSource) bool { return s.OperationID == id }); i >= 0 {
			return foundOp{in: p, rest: &p.rest[i]}, nil
		}
		if op, ok := gqlschema.Lookup(p.ops, id); ok {
			return foundOp{in: p, graph: op}, nil
		}
	}
	return foundOp{}, ErrNotThere
}

// Detail implements Reader.
func (d described) Detail(_ context.Context, id, spec string) (*Detail, error) {
	op, err := d.find(id, spec)
	switch {
	case err != nil:
		return nil, err
	case op.rest != nil:
		return OfREST(op.rest), nil
	}
	return ofGraphQL(op.in.schema, op.graph, op.in.spec)
}

// Shapes implements Reader.
func (d described) Shapes(_ context.Context, id, spec, name string) (Shapes, error) {
	op, err := d.find(id, spec)
	switch {
	case err != nil:
		return nil, err
	case op.rest != nil:
		return shapesFrom(op.rest, name)
	}
	return namedShapes(op.in.schema, name)
}
