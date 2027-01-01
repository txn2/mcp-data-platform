// Package epwire assembles endpoints (#2170): the binding store, the bot
// check, the runner and manage_script's endpoint commands, from what the
// script wiring already holds. internal/platform/scriptwiring builds it and
// hands the commands to the script layer; the HTTP surface
// (internal/endpoint/ephttp) and the portal routes read the rest through the
// script layer's handle.
package epwire

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application/appsecret"
	"github.com/txn2/mcp-data-platform/internal/secretset"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/appstore"
	"github.com/txn2/mcp-data-platform/internal/platform/integration"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcall"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/endpoint/ephttp"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eppreview"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprefusal"
	"github.com/txn2/mcp-data-platform/internal/endpoint/eprun"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epsent"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epstore"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/outbound"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptres"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsrc"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/portal/assetrefs"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/site/sitewire"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/observability"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Endpoints is the assembled feature.
type Endpoints struct {
	Bindings epbinding.Store
	Checker  *botcheck.Checker
	Runner   *eprun.Runner
	Commands *epcmd.Handler
	// Tokens answers the tokens a script mints and verifies (#2175), in an
	// endpoint request, a run and a draft alike.
	Tokens *scripttoken.Issuer
	// Refusals counts the requests refused before their handler ran
	// (#2208); its flush loop runs with the platform's lifecycle.
	Refusals *eprefusal.Counter
	// Approvals is the Approvals queue (#2437, #2494): a form's version is
	// approved before callers with no session are served it. Its notifier
	// and approvers are set once notifications are assembled.
	Approvals *approval.Service
	// Previews opens a form's preview for its owner (#2494).
	Previews *eppreview.Previews
	// Sites is the static sites and pages feature (#2517, #2518), nil where
	// it cannot run.
	Sites *sitewire.Runtime
	// Integrations binds operations to scripts (#2659), nil where they
	// cannot run.
	Integrations *integration.Service
	// IntegrationRuns runs the integrations' passes, started and stopped with
	// the endpoints.
	IntegrationRuns *integration.Runtime
	// Handler is the HTTP surface, set when its routes are mounted; an
	// application's page origin answers through it.
	Handler *ephttp.Handler
	// PortalCaller is who a portal request is signed in as, set with Handler.
	PortalCaller func(r *http.Request) (*eprun.Caller, error)
	// Calls makes manage_script handler_call's requests (#3171), answered by
	// Handler once it is mounted.
	Calls *epcall.Service
	// CallHandlers is the tool-call handlers' runtime (#2436), set once
	// they are wired; the portal's test panel asks it.
	CallHandlers *callrun.Runtime
	// Identity is application environments' own sign-in (#2878): the sites'
	// gateway, the page origins and application endpoints read it.
	Identity *appidentity.Service
	// IdentityCaller is who an application endpoint runs as, over Identity.
	IdentityCaller ephttp.AppIdentity
	// AppSecrets keeps the secrets applications' scripts store (#3116): it
	// answers platform.secret_put in every run and the application page's
	// Secrets panel.
	AppSecrets *appsecret.Service
}

// Deps is what the script wiring hands over.
type Deps struct {
	DB      *sql.DB
	Server  *mcp.Server
	Audit   middleware.AuditLogger
	Metrics *observability.Metrics
	// Subjects resolves where an author's managed resources land.
	Subjects interface {
		ForRun(ctx context.Context, address, saved string) string
	}
	// Access refuses a request acting for a person set to No access.
	Access interface {
		RunRefusal(address string) string
	}
	Limits       scriptrun.PlatformLimits
	Destinations []script.Destination
	// Sources reads the managed-resource text a version loads.
	Sources *scriptsrc.Reader
	// Classifier tells a request's reads from its writes where it may write
	// nothing (eprun.Runner.Classifier).
	Classifier *toolwrite.Classifier
	// FileScan is the configuration file's file scanner (#3032), in force
	// until an administrator saves another.
	FileScan filescan.Config
	// Key signs proof-of-work challenges (botcheck.Key); nil leaves the
	// deployment unable to issue one.
	Key []byte
	// Encryptor decrypts the stored secret a bot check provider's key is in.
	Encryptor secretstore.Encryptor
	// BaseURL is the deployment's public address.
	BaseURL string
	// Authority resolves a run's roles to the persona a token key's
	// allow_personas is checked against.
	Authority scripttoken.Authority
}

// Build assembles endpoints, or returns nil with no database: there is
// nowhere to keep a binding.
func Build(deps Deps) *Endpoints {
	if deps.DB == nil {
		return nil
	}
	bindings := epstore.New(deps.DB)
	scripts := scriptstore.New(deps.DB)
	secrets := secretstore.NewStore(deps.DB, deps.Encryptor)
	checker := botcheck.NewChecker(deps.DB, deps.Key, func(ctx context.Context, name string) (string, error) {
		return secrets.ConnectionValue(ctx, name, botcheck.SecretUse)
	})
	tokens := &scripttoken.Issuer{
		Keys: func(ctx context.Context, name, persona string, admin bool) (string, error) {
			return secrets.UseValue(ctx, name, scripttoken.SecretUse, persona, admin)
		},
		Uses: scripttoken.NewUses(deps.DB), Authority: deps.Authority,
	}
	runner := &eprun.Runner{
		Bindings: bindings, Scripts: scripts, Server: deps.Server, Audit: deps.Audit, Metrics: deps.Metrics,
		Subjects: deps.Subjects, Access: deps.Access, Limits: deps.Limits, Destinations: deps.Destinations,
		Libraries: libraries(scripts, deps.Sources), Tokens: tokens, FormKey: epform.Key(deps.Key), Sent: epsent.New(deps.DB),
		Classifier: deps.Classifier, Scanner: filescan.New(deps.DB, deps.FileScan),
		// An application endpoint runs in an environment and reads its
		// variables (#2696).
		Environments: appstore.New(deps.DB),
	}
	apps := appstore.New(deps.DB)
	approvalStore := approval.NewPostgresStore(deps.DB)
	approvals := &approval.Service{Store: approvalStore, Scripts: scripts, IsForm: epform.DefinesSource, Allowances: approvalStore}
	previews := &eppreview.Previews{Store: eppreview.NewStore(deps.DB), Versions: scripts, BaseURL: deps.BaseURL}
	commands := &epcmd.Handler{
		Store: bindings, CheckUsable: checker.Usable, BaseURL: deps.BaseURL, Approvals: approvals, Previews: previews,
		MayBind: mayBind(apps),
		ScriptName: func(ctx context.Context, id string) string {
			if sc, err := scripts.GetByID(ctx, id); err == nil && sc != nil {
				return sc.Name
			}
			return ""
		},
	}
	e := &Endpoints{
		Bindings: bindings, Checker: checker, Runner: runner, Commands: commands, Tokens: tokens,
		Refusals: eprefusal.NewCounter(eprefusal.NewStore(deps.DB), 0), Approvals: approvals,
		Previews: previews,
	}
	// An application's own identity provider is reached through the egress
	// guard, admitting only the private ranges the sites settings in force
	// list (#2878).
	// A provider's address is typed by an application's author, so it is
	// never trusted to point inside the network on its own; redirects are
	// refused.
	client := outbound.NewClient(outbound.Options{Kind: outbound.KindOIDC, Timeout: providerTimeout, Base: egressguard.Live(func() []string {
		if e.Sites != nil && e.Sites.Live != nil {
			return e.Sites.Live.Get().Identity.AllowPrivateCIDRs
		}
		return nil
	}, "sites.identity.allow_private_cidrs")})
	e.Identity = appidentity.New(appidentity.NewPostgresStore(deps.DB), secrets, client, strings.HasPrefix(deps.BaseURL, "https://"))
	if u, err := url.Parse(deps.BaseURL); err == nil {
		e.Identity.Port = u.Port()
	}
	e.Calls = &epcall.Service{Apps: apps}
	e.AppSecrets = &appsecret.Service{Apps: apps, Secrets: secrets, Setter: secretset.Setter{Audit: deps.Audit, Source: middleware.SourceScript}} // a script member, never an agent call
	tokens.SetAppSecrets(e.AppSecrets)
	e.IdentityCaller = appidentity.EndpointIdentity{Service: e.Identity, AppName: func(ctx context.Context, id string) string {
		if a, err := apps.Get(ctx, id); err == nil && a != nil {
			return a.Name
		}
		return ""
	}}
	return e
}

// TokenIssuer is the token issuer, nil on nil Endpoints: a deployment with no
// database issues no tokens.
func (e *Endpoints) TokenIssuer() *scripttoken.Issuer {
	if e == nil {
		return nil
	}
	return e.Tokens
}

// FileScanner is the deployment's file scanner (#3032), nil on nil Endpoints,
// which answers as a deployment with none set.
func (e *Endpoints) FileScanner() *filescan.Scanner {
	if e == nil || e.Runner == nil {
		return nil
	}
	return e.Runner.Scanner
}

// libraries is where a version's loads are read from: the library versions,
// and the managed-resource versions the save pinned, as a platform run reads
// them.
func libraries(scripts *scriptstore.Store, sources *scriptsrc.Reader) func(context.Context, *script.Version) (scriptlib.Source, error) {
	return func(ctx context.Context, v *script.Version) (scriptlib.Source, error) {
		pins := map[string]script.ResourcePin{}
		if sources != nil {
			var err error
			if pins, err = scripts.ResourcePins(ctx, v.ID); err != nil {
				return nil, err
			}
		}
		return scriptres.With(scripts, sources, pins, nil), nil
	}
}

// Start runs what runs in the background: the refusal counts' flush loop.
// Nil-safe.
func (e *Endpoints) Start(ctx context.Context) error {
	if e == nil {
		return nil
	}
	_ = e.IntegrationRuns.Start(ctx)
	if e.Refusals == nil {
		return nil
	}
	return e.Refusals.Start(ctx)
}

// Stop ends it, adding what is still counted. Nil-safe.
func (e *Endpoints) Stop(ctx context.Context) error {
	if e == nil {
		return nil
	}
	_ = e.IntegrationRuns.Stop(ctx)
	if e.Refusals == nil {
		return nil
	}
	return e.Refusals.Stop(ctx)
}

// Forms is what an asset's declaration of mcp:form:<endpoint> reads (#2177):
// whether the endpoint serves a form, whether it answers signed-in callers
// only, and who owns its script.
func (e *Endpoints) Forms() assetrefs.Forms {
	if e == nil {
		return nil
	}
	return formTargets{runner: e.Runner}
}

type formTargets struct{ runner *eprun.Runner }

// Form reads the form endpoint serves.
func (f formTargets) Form(ctx context.Context, endpoint string) (assetrefs.Form, error) {
	t, err := f.runner.Resolve(ctx, endpoint)
	if errors.Is(err, epbinding.ErrNotFound) || errors.Is(err, eprun.ErrNoEnvironment) {
		return assetrefs.Form{}, assetrefs.ErrNoForm
	}
	if err != nil {
		return assetrefs.Form{}, fmt.Errorf("reading endpoint %s: %w", endpoint, err)
	}
	return assetrefs.Form{
		Form: t.Form, Authenticated: t.Binding.AuthMode == epbinding.AuthAuthenticated, OwnerEmail: t.Script.OwnerEmail,
	}, nil
}

// providerTimeout bounds one call to an application's identity provider: a
// person is waiting.
const providerTimeout = 15 * time.Second

// mayBind answers epcmd.Handler.MayBind from the application a script is in.
func mayBind(apps application.Holding) func(ctx context.Context, actor string, run bool, scriptID string) (string, error) {
	return func(ctx context.Context, actor string, run bool, scriptID string) (string, error) {
		err := application.MayBind(ctx, apps, application.Actor{Email: actor, Run: run}, scriptID)
		if errors.Is(err, application.ErrNotAllowed) {
			return strings.TrimSuffix(err.Error(), ": "+application.ErrNotAllowed.Error()), nil
		}
		return "", err
	}
}
