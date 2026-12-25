package operationswire

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/dashboardapi"
	"github.com/txn2/mcp-data-platform/internal/admin/indexapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/outbound"
	"github.com/txn2/mcp-data-platform/internal/platform/apinumbers"
	"github.com/txn2/mcp-data-platform/internal/platform/connreach"
	"github.com/txn2/mcp-data-platform/internal/platform/copies"
	"github.com/txn2/mcp-data-platform/internal/platform/platformstate"
	"github.com/txn2/mcp-data-platform/internal/platform/promread"
	"github.com/txn2/mcp-data-platform/internal/platform/retention"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
)

// dashboard mounts what needs attention, the calls, the requests to connected
// APIs and the health of the platform (#3435 to #3437).
func (of parts) dashboard(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	p, set := of.p, of.p.Config().Observability.Prometheus
	server := &promread.Server{
		URL: set.URL, User: set.BasicAuth.Username, Password: set.BasicAuth.Password, Timeout: set.Timeout,
		Client: outbound.NewClient(outbound.Options{Kind: outbound.KindPromQL}),
	}
	c := &dashboardapi.Config{
		DB: of.db, Calls: of.calls, Copies: &copies.Reader{Server: server},
		Tools:   func(ctx context.Context) int { return len(of.titles(ctx)) },
		APIs:    &apinumbers.Reader{Server: server, Connections: of.apis(), Operations: of.operations, Deleted: of.deleted},
		Depends: func(ctx context.Context) []platformstate.Dependency { return p.State().Dependencies(ctx) },
	}
	if of.db != nil && of.notify != nil {
		c.Deliveries = of.sent()
	}
	if e := p.Endpoints(); e != nil && e.Sites != nil {
		c.Traffic, c.Counting = e.Sites.TrafficStore, func() bool { return e.Sites.Live.Get().Traffic.IsEnabled() }
	}
	dashboardapi.Register(mux, auth, c)
}

// indexing mounts what could not be indexed (#3438).
func (of parts) indexing(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	c := &indexapi.Config{
		DB: of.db, Service: &indexapi.Service{DB: of.db, Provider: of.p.EmbeddingProvider()},
		Trail: adminchange.Trail{Audit: of.p.Audit().Logger()}, Admin: of.admin,
		KeptDays: retention.Days(of.p.Config().APIGateway.EmbedJobs.RetentionDays, indexjobs.DefaultRetentionDays),
	}
	if q := of.p.IndexJobsReporter(); q != nil {
		c.Queue = q
	}
	indexapi.Register(mux, auth, c)
}

// apis lists the connections to an API that are set up.
func (of parts) apis() func(context.Context) []apinumbers.Connection {
	reach := connreach.New(connreach.Deps{Toolkits: of.p.ToolkitRegistry(), Personas: of.p.PersonaRegistry(), Stored: platform.StoredConnections(of.p)})
	return func(ctx context.Context) []apinumbers.Connection {
		var out []apinumbers.Connection
		for _, c := range reach.ForPersona(ctx, "", true) {
			if c.Kind == apigateway.Kind || c.Kind == graphql.Kind {
				out = append(out, apinumbers.Connection{Name: c.Name, Kind: c.Kind, Description: c.Description})
			}
		}
		return out
	}
}

// operations are those of a connection, from its API catalog or its schema.
func (of parts) operations(connection string) []apinumbers.Operation {
	var out []apinumbers.Operation
	for _, tk := range of.p.ToolkitRegistry().All() {
		switch kit := tk.(type) {
		case *apigateway.Toolkit:
			all := kit.CatalogConnections()
			if i := slices.IndexFunc(all, func(c apigateway.CatalogConnection) bool { return c.Name == connection }); i >= 0 {
				for _, op := range all[i].Operations {
					out = append(out, apinumbers.Operation{ID: op.OperationID, Method: op.Method, Path: op.Path})
				}
			}
		case *graphql.Toolkit:
			ops, _, _ := kit.Operations(connection)
			for _, op := range ops {
				out = append(out, apinumbers.Operation{ID: op.Dotted(), Method: string(op.Kind), Path: op.Dotted()})
			}
		}
	}
	return out
}

// deleted is when connections were deleted, as the Change log has it.
func (of parts) deleted(ctx context.Context, names []string) (map[string]time.Time, error) {
	if of.db == nil {
		return map[string]time.Time{}, nil
	}
	out, err := configlog.ConnectionsDeleted(ctx, of.db, []string{apigateway.Kind, graphql.Kind}, names)
	if err != nil {
		return nil, fmt.Errorf("reading the Change log: %w", err)
	}
	return out, nil
}
