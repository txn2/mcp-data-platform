// Package consentwire gives the page that asks whether an application may act
// for a person (#3532) the deployment it is from, and what the person's
// personas would let that application do.
package consentwire

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/httpserver/outsidebrand"
	"github.com/txn2/mcp-data-platform/internal/httpserver/personaaccesswire"
	"github.com/txn2/mcp-data-platform/internal/oauthconsent"
	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Wire gives the OAuth server its pages.
func Wire(p *platform.Platform) {
	if p == nil || p.OAuthServer() == nil {
		return
	}
	cfg := p.Config()
	of := outsidebrand.Of(p, outsidebrand.Name(p))
	if p.PersonaRegistry() == nil || p.ToolkitRegistry() == nil {
		p.OAuthServer().SetConsentPages(of, nil)
		return
	}
	r := reader{
		claims:   auth.ClaimsExtractor{RoleClaimPath: cfg.Auth.OIDC.RoleClaimPath, RolePrefix: cfg.Auth.OIDC.RolePrefix},
		personas: p.PersonaRegistry(), serves: personaaccesswire.Callable(p),
	}
	p.OAuthServer().SetConsentPages(of, r.reach)
}

// reader reads what a person may do, by the rules their calls are decided
// with.
type reader struct {
	claims   auth.ClaimsExtractor
	personas *persona.Registry
	serves   func(ctx context.Context) personaaccess.Inventory
}

func (r reader) reach(ctx context.Context, claims map[string]any) oauthconsent.Reach {
	out := oauthconsent.Reach{Known: true}
	// The token the application gets carries the same claims, read the same
	// way (pkg/auth's OAuth authenticator).
	who, err := r.claims.Extract(claims)
	if err != nil {
		return out
	}
	p, ok := r.personas.GetForRoles(who.Roles)
	if !ok {
		return out
	}
	inv := r.serves(ctx)
	return reachOf(personaaccess.Evaluate(personaaccess.Subject{Persona: p}, inv), inv.Connections)
}

// The tools that change what a connection holds. Every other tool of these
// kinds reads; the tools of any other kind are an upstream's own, which may do
// either.
var (
	readers = []string{"trino", "postgres", "s3", "api", "graphql"}
	writers = []string{"trino_execute", "s3_object", "api_invoke_endpoint", "graphql_query"}
	own     = []string{"manage_asset", "manage_resource", "manage_project"}
	acts    = []string{"run_script", "notify", "manage_chat"}
)

func reachOf(report personaaccess.Report, connections []personaaccess.Connection) oauthconsent.Reach {
	out := oauthconsent.Reach{Known: true}
	out.Own, out.Act = does(report.Tools.Items)
	reads, changes := through(report.Tools.Items)
	listed, writes := operations(report.APIOperations.Items)
	for _, c := range connections {
		if reads[c.Name] {
			out.Read = append(out.Read, c.Name)
		}
		if changes[c.Name] && !c.ReadOnly && (!listed[c.Name] || writes[c.Name]) {
			out.Change = append(out.Change, c.Name)
		}
	}
	return out
}

// does tells whether a tool that may be called works on the person's own
// things, and whether one acts for them.
func does(tools []personaaccess.ToolItem) (owns, act bool) {
	for _, t := range tools {
		owns = owns || t.Callable && slices.Contains(own, t.Name)
		act = act || t.Callable && slices.Contains(acts, t.Name)
	}
	return owns, act
}

// through tells the connections that a tool which may be called reads, and
// those that one changes.
func through(tools []personaaccess.ToolItem) (reads, changes map[string]bool) {
	reads, changes = map[string]bool{}, map[string]bool{}
	for _, t := range tools {
		if !t.Callable {
			continue
		}
		writes := slices.Contains(writers, t.Name) || !slices.Contains(readers, t.Kind)
		for _, c := range t.Connections {
			reads[c.Name] = reads[c.Name] || c.Allowed
			changes[c.Name] = changes[c.Name] || c.Allowed && writes
		}
	}
	return reads, changes
}

// operations tell the connections whose operations are known, and those of
// which one that changes something may be called.
func operations(items []personaaccess.OpItem) (listed, writes map[string]bool) {
	listed, writes = map[string]bool{}, map[string]bool{}
	reading := []string{http.MethodGet, http.MethodHead, http.MethodOptions, "QUERY", "SUBSCRIPTION"}
	for _, op := range items {
		listed[op.Connection] = true
		writes[op.Connection] = writes[op.Connection] || op.Callable && !slices.Contains(reading, strings.ToUpper(op.Method))
	}
	return listed, writes
}
