package connsave

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/connprobe"
	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/connstate"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/sessionlogin"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	apigatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
	graphqlkit "github.com/txn2/mcp-data-platform/pkg/toolkits/graphql"
	postgreskit "github.com/txn2/mcp-data-platform/pkg/toolkits/postgres"
	s3kit "github.com/txn2/mcp-data-platform/pkg/toolkits/s3"
	trinokit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// What trying a connection's settings can end in.
const (
	Works = "works"
	// Refused is an answer that refused the user, key or password.
	Refused = "refused"
	Down    = "down"
	// EnterAgain is a try that was not made: a secret was kept, and the
	// settings send it to another place than the one it was saved for.
	EnterAgain = "enter_again"
	// Waiting is a try that was not made: a stored secret has no value yet.
	Waiting = "waiting"
	// SignIn is a connection a person signs in to, which is possible once it
	// is saved.
	SignIn = "sign_in"
)

// tryTimeout bounds one try, sign-in included.
const tryTimeout = 30 * time.Second

// Outcome is what trying settings found.
type Outcome struct {
	State string `json:"state" example:"works" enums:"works,refused,down,enter_again,waiting,sign_in"`
	// Detail is what answered, or what to do; Error is what the other system
	// or the way to it said.
	Detail string `json:"detail,omitempty" example:"the query engine answered SELECT 1"`
	Error  string `json:"error,omitempty" example:"no such host"`
	// Fields are the settings to enter again.
	Fields []string `json:"fields,omitempty" example:"password"`
	// WaitingFor names the stored secrets that have no value yet.
	WaitingFor []string `json:"waiting_for,omitempty" example:"warehouse-password"`
	// Tools are an MCP server's, with their names in the portal.
	Tools []gatewaykit.ProbeTool `json:"tools,omitempty"`
	// Names are what the settings reach: the catalogs of Trino, the schemas of
	// the catalog that is set, and the buckets of a file store.
	Names *Names `json:"names,omitempty"`
	// Warnings are what a save of these settings says too.
	Warnings []string  `json:"warnings,omitempty"`
	At       time.Time `json:"at"`
}

// Names are what can be chosen from.
type Names struct {
	Catalogs []string `json:"catalogs,omitempty" example:"lake"`
	Schemas  []string `json:"schemas,omitempty" example:"shop"`
	Buckets  []string `json:"buckets,omitempty" example:"reports"`
	// Error is why they could not be read, with the connection working.
	Error string `json:"error,omitempty"`
}

// Try asks the other system once with settings that are not saved (#3470). It
// goes the way a saved connection does, the rules of where the platform may
// connect to among them, and stores nothing.
func (s Service) Try(ctx context.Context, kind, name string, config map[string]any, platformDB *sql.DB) (Outcome, error) {
	ctx, cancel := context.WithTimeout(ctx, tryTimeout)
	defer cancel()
	ready, early, err := s.mayTry(ctx, kind, name, config)
	if err != nil || early != nil {
		return orZero(early), err
	}
	if signsInByPerson(kind, ready.Config) {
		return Outcome{State: SignIn, At: time.Now().UTC(), Detail: "A person signs in to it. Save it and sign in; it can be tested then."}, nil
	}
	trial := connstate.TrialPrefix + connsecretref.FilledFor(kind, name, ready.Config)
	settings := maps.Clone(ready.Config)
	if _, named := settings[keyConnectionName]; named {
		settings[keyConnectionName] = trial
	}
	connstate.Forget(kind, trial)
	defer connstate.Forget(kind, trial)
	out := s.ask(ctx, kind, trial, settings, platformDB)
	if seen, ok := connstate.Observed(kind, trial); out.State == Down && ok && seen.State == connstate.AuthFailed {
		out.State = Refused
	}
	return tidy(out, ready.Config, trial), nil
}

const keyConnectionName = "connection_name"

func orZero(o *Outcome) Outcome {
	if o == nil {
		return Outcome{}
	}
	return *o
}

// mayTry judges the settings as a save does and answers for the ones that are
// not tried.
func (s Service) mayTry(ctx context.Context, kind, name string, config map[string]any) (Prepared, *Outcome, error) {
	config, err := Normalize(config)
	if err != nil {
		return Prepared{}, nil, err
	}
	ready, err := s.Prepare(ctx, kind, name, config)
	if no, ok := errors.AsType[*RefusedError](err); ok && len(no.Fields) > 0 {
		return ready, &Outcome{State: EnterAgain, Fields: no.Fields, At: time.Now().UTC(), Detail: no.Text}, nil
	}
	if err != nil {
		return ready, nil, err
	}
	references := connsecretref.Paths(ready.Config)
	switch {
	case (len(ready.Moved) > 0 || ready.stored == nil) && len(references) > 0:
		return ready, &Outcome{
			State: EnterAgain, Fields: references, At: time.Now().UTC(),
			Detail: "A stored secret is only sent to an address that was saved. Save the connection and test it, or enter the secret here to try it.",
		}, nil
	case len(ready.WaitingFor) > 0:
		return ready, &Outcome{
			State: Waiting, WaitingFor: ready.WaitingFor, At: time.Now().UTC(),
			Detail: connsecretref.NotTested(ready.WaitingFor),
		}, nil
	}
	return ready, nil, nil
}

func signsInByPerson(kind string, config map[string]any) bool {
	if kind == gatewaykit.Kind {
		config = gatewaykit.FlattenOAuth(config)
	}
	return config["auth_mode"] == "oauth" && (config[connoauth.ConfigKeyGrant] == connoauth.GrantAuthorizationCode || connoauth.Automatic(config))
}

// ask tries the settings with a client of their own, which is closed again.
func (Service) ask(ctx context.Context, kind, trial string, config map[string]any, platformDB *sql.DB) Outcome {
	switch kind {
	case "trino":
		return askTrino(ctx, trial, config)
	case "s3":
		return askS3(ctx, trial, config)
	case gatewaykit.Kind:
		return askMCP(ctx, trial, config)
	case postgreskit.Kind:
		tk := postgreskit.NewMulti(postgreskit.MultiConfig{})
		tk.SetConnectGuard(postgreskit.OwnDatabaseGuard(platformDB))
		return askOne(ctx, tk, trial, config)
	case graphqlkit.Kind:
		tk := graphqlkit.NewMulti(graphqlkit.MultiConfig{})
		tk.SetConnectionSecrets(secretref.ConnectionValue)
		return askOne(ctx, tk, trial, config)
	default:
		tk := apigatewaykit.NewMulti(apigatewaykit.MultiConfig{})
		tk.SetConnectionSecrets(secretref.ConnectionValue)
		return askOne(ctx, tk, trial, config)
	}
}

// single is a toolkit that serves the tried settings alone.
type single interface {
	connprobe.Prober
	AddConnection(name string, config map[string]any) error
	Close() error
}

func askOne(ctx context.Context, tk single, trial string, config map[string]any) Outcome {
	defer func() { _ = tk.Close() }()
	if err := tk.AddConnection(trial, config); err != nil {
		return notOpened(err)
	}
	return found(tk.ProbeConnection(ctx, trial))
}

func notOpened(err error) Outcome {
	return found(connprobe.Failure("it could not be opened", err))
}

func found(r connprobe.Result) Outcome {
	return Outcome{State: map[bool]string{true: Works, false: Down}[r.OK], Detail: r.Detail, Error: r.Error, At: time.Now().UTC()}
}

func askMCP(ctx context.Context, trial string, config map[string]any) Outcome {
	tk := gatewaykit.NewMulti(gatewaykit.MultiConfig{})
	defer func() { _ = tk.Close() }()
	if err := tk.AddConnection(trial, config); err != nil {
		return found(connprobe.Failure("it did not list its tools", err))
	}
	tools, err := tk.TestLiveConnection(ctx, trial)
	if err != nil {
		return found(connprobe.Failure("it did not list its tools", err))
	}
	for i := range tools {
		tools[i].LocalName = strings.TrimPrefix(tools[i].LocalName, connstate.TrialPrefix)
	}
	out := found(connprobe.Success(fmt.Sprintf("it answered and has %d tools", len(tools))))
	out.Tools = tools
	return out
}

func askTrino(ctx context.Context, trial string, config map[string]any) Outcome {
	multi, err := trinokit.ParseMultiConfig(trial, map[string]map[string]any{trial: config})
	if err != nil {
		return notOpened(err)
	}
	tk, err := trinokit.NewMulti(multi)
	if err != nil {
		return notOpened(err)
	}
	defer func() { _ = tk.Close() }()
	out := found(tk.ProbeConnection(ctx, trial))
	if out.State == Works {
		out.Names = trinoNames(ctx, tk, trial, config)
	}
	return out
}

// trinoNames are the catalogs, and the schemas of the one that is set.
func trinoNames(ctx context.Context, tk *trinokit.Toolkit, trial string, config map[string]any) *Names {
	client, err := tk.Manager().Client(trial)
	if err != nil {
		return &Names{Error: err.Error()}
	}
	out := &Names{}
	if out.Catalogs, err = client.ListCatalogs(ctx); err != nil {
		return &Names{Error: err.Error()}
	}
	if catalog, _ := config["catalog"].(string); slices.Contains(out.Catalogs, catalog) {
		if out.Schemas, err = client.ListSchemas(ctx, catalog); err != nil {
			out.Error = err.Error()
		}
	}
	return out
}

func askS3(ctx context.Context, trial string, config map[string]any) Outcome {
	config = maps.Clone(config)
	config[keyConnectionName] = trial
	delete(config, "bucket_prefix") // the page shows which ones the start of the name fits
	multi, err := s3kit.ParseMultiConfig(trial, map[string]map[string]any{trial: config})
	if err != nil {
		return notOpened(err)
	}
	tk, err := s3kit.NewMulti(multi)
	if err != nil {
		return notOpened(err)
	}
	defer func() { _ = tk.Close() }()
	names, err := tk.BucketNames(ctx, trial)
	if err != nil {
		return found(connprobe.Failure("the buckets could not be listed", err))
	}
	names = slices.DeleteFunc(names, func(bucket string) bool {
		_, own := s3kit.IsReserved(bucket)
		return own // no connection serves the platform's own
	})
	out := found(connprobe.Success(fmt.Sprintf("it answered and has %d buckets", len(names))))
	out.Names = &Names{Buckets: names}
	return out
}

// tidy takes the trial's name and every secret of the settings out of what is
// said.
func tidy(out Outcome, config map[string]any, trial string) Outcome {
	hide := slices.Collect(maps.Values(secrets(config)))
	clean := func(text string) string {
		return without(strings.ReplaceAll(text, trial, strings.TrimPrefix(trial, connstate.TrialPrefix)), hide)
	}
	out.Detail, out.Error = clean(out.Detail), clean(out.Error)
	if out.Names != nil {
		out.Names.Error = clean(connprobe.Failure("", errors.New(out.Names.Error)).Error)
	}
	return out
}

// TrySignIn signs in once with the settings of a connection that signs in for
// a session, and says where the values of the answer are (#3471). It is held
// to what Try is.
func (s Service) TrySignIn(ctx context.Context, kind, name string, config map[string]any) (Outcome, []sessionlogin.Place, error) {
	ctx, cancel := context.WithTimeout(ctx, tryTimeout)
	defer cancel()
	if kind != apigatewaykit.Kind && kind != graphqlkit.Kind {
		return Outcome{}, nil, refuse(http.StatusBadRequest, "Only an API and a GraphQL connection sign in for a session.")
	}
	tried := maps.Clone(config)
	if place, _ := tried[keySessionToken].(string); place == "" {
		tried[keySessionToken] = placeNotChosen // finding it is what this is for
	}
	ready, early, err := s.mayTry(ctx, kind, name, tried)
	if err != nil || early != nil {
		return orZero(early), nil, err
	}
	settings := maps.Clone(ready.Config)
	if settings[keySessionToken] == placeNotChosen {
		delete(settings, keySessionToken)
	}
	base, _ := settings["base_url"].(string)
	endpoint, _ := settings["endpoint_url"].(string)
	places, err := trySession(ctx, kind, name, cmp.Or(base, endpoint), settings)
	out := Outcome{State: Works, At: time.Now().UTC()}
	if err != nil {
		out = found(connprobe.Failure("", err))
		if _, refused := errors.AsType[*sessionlogin.RefusedError](err); refused {
			out.State = Refused
		}
	}
	return tidy(out, ready.Config, connstate.TrialPrefix+name), places, nil
}

const (
	keySessionToken = "session_token_source"
	// placeNotChosen stands for the place of a token that nobody has chosen yet.
	placeNotChosen = "header:X-Not-Chosen"
)
