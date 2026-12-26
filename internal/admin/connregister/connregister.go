// Package connregister registers an mcp connection's OAuth client when an
// administrator saves the connection or asks for a new one (#3249). The
// registration itself is internal/mcpregister's; this package decides when one
// is made, what of it is stored, and what happens to the client and the sign-in
// it replaces.
package connregister

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/admin/connoauthapi"
	"github.com/txn2/mcp-data-platform/internal/connredacted"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/mcpregister"
	"github.com/txn2/mcp-data-platform/pkg/authevents"
	"github.com/txn2/mcp-data-platform/pkg/connoauth"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
)

const (
	keyEndpoint = "endpoint"
	logName     = "name"
	logError    = "error"
	wrapped     = "connregister: %w"
	// deleteTimeout bounds the deletion of a client the platform is done with.
	deleteTimeout = 20 * time.Second
)

// Connections is the part of the connection store a registration uses.
type Connections interface {
	Get(ctx context.Context, kind, name string) (*platform.ConnectionInstance, error)
	Set(ctx context.Context, inst platform.ConnectionInstance) error
}

// Config is what a Service works with.
type Config struct {
	Connections Connections
	// Tokens holds the sign-in a new client makes useless. nil refuses every
	// registration: with nowhere to keep a token nobody could sign in.
	Tokens connoauth.Store
	// AuthEvents records each registration in the connection's history.
	AuthEvents *authevents.Writer
	// ClientName is the deployment's name, shown at sign-in.
	ClientName string
	// PublicBaseURL is portal.public_base_url.
	PublicBaseURL string
}

// Service registers clients. A nil Service registers none and changes no
// config.
type Service struct{ cfg Config }

// New builds a Service.
func New(cfg Config) *Service { return &Service{cfg: cfg} }

// Save is one connection's save, from the config the caller sent to the record
// stored. A nil Save is a connection this package has nothing to do with.
type Save struct {
	s          *Service
	kind, name string
	// before is the stored config when it holds a client the platform
	// registered, nil otherwise.
	before map[string]any
	// needed is whether this save registers a client; after is the config
	// holding it once it has.
	needed bool
	after  map[string]any
	client connoauth.Config
}

// Begin prepares config, an mcp connection's as the caller sent it, and reports
// what the save has to do. It runs before the redaction merge.
func (s *Service) Begin(ctx context.Context, kind, name string, config map[string]any) (map[string]any, *Save) {
	if s == nil || kind != connoauth.KindMCP {
		return config, nil
	}
	flat := gatewaykit.FlattenOAuth(config)
	save := &Save{s: s, kind: kind, name: name, before: s.registered(ctx, kind, name)}
	automatic := connoauth.Automatic(flat)
	if !automatic && save.before == nil {
		return config, nil
	}
	config = maps.Clone(flat)
	if !automatic {
		save.typed(config)
		return config, save
	}
	connoauth.DropRegistered(config)
	if save.before != nil && registeredFor(save.before) == config[keyEndpoint] && sameBundle(save.before, config) {
		connoauth.CarryRegistered(config, save.before)
		return config, nil
	}
	save.needed = true
	return config, save
}

// sameBundle reports whether two configs trust the same servers: with another
// CA the client is registered again, as at another address (#3470).
func sameBundle(a, b map[string]any) bool {
	x, _ := a[gatewaykit.ConfigKeyCABundle].(string)
	y, _ := b[gatewaykit.ConfigKeyCABundle].(string)
	return strings.TrimSpace(x) == strings.TrimSpace(y)
}

// typed takes what the platform registered out of a config whose client an
// administrator enters from now on.
func (*Save) typed(config map[string]any) {
	delete(config, connoauth.ConfigKeyRegistrationDetails)
	delete(config, connoauth.ConfigKeyRegistrationAccess)
	if config[connoauth.ConfigKeyClientSecret] == connredacted.Placeholder {
		delete(config, connoauth.ConfigKeyClientSecret)
	}
}

// registered is the connection's stored config when the platform registered its
// client. One that cannot be read is replaced by the save, so it is nil.
func (s *Service) registered(ctx context.Context, kind, name string) map[string]any {
	inst, err := s.cfg.Connections.Get(ctx, kind, name)
	if err != nil {
		if !errors.Is(err, platform.ErrConnectionNotFound) {
			slog.WarnContext(ctx, "connregister: the stored connection does not open; its client is not deleted",
				logName, logsan.SanitizeForLog(name), logError, logsan.SanitizeForLog(err.Error()))
		}
		return nil
	}
	if inst == nil || registeredFor(inst.Config) == nil {
		return nil
	}
	return inst.Config
}

// registeredFor is the endpoint config's client was registered for, nil when it
// holds none.
func registeredFor(config map[string]any) any {
	reg, err := connoauth.RegistrationOf(config)
	if err != nil || !connoauth.Automatic(config) || !reg.Registered() {
		return nil
	}
	return reg.Endpoint
}

// Complete registers the client the save needs, writes it into config, and
// deletes the sign-in the connection had. It runs once everything else about
// the save has been accepted, and answers w itself when it returns false.
func (v *Save) Complete(w http.ResponseWriter, r *http.Request, config map[string]any, by string) bool {
	if v == nil {
		return true
	}
	if v.needed {
		client, err := v.s.obtain(r, config, by)
		if err != nil {
			refuse(w, err)
			return false
		}
		v.client = client.Config
		v.after = config
	}
	if err := v.s.signOut(r.Context(), v.kind, v.name, by); err != nil {
		v.Settle(r.Context(), false, by)
		httpjson.WriteError(w, http.StatusInternalServerError, "failed to end the connection's sign-in")
		return false
	}
	return true
}

// Settle deletes the client nothing uses once the save is stored or has failed:
// the old one, or the one just registered.
func (v *Save) Settle(ctx context.Context, stored bool, by string) {
	if v == nil {
		return
	}
	unused := v.before
	if !stored {
		unused = v.after
	}
	remove(ctx, unused)
	if stored && v.after != nil {
		v.s.record(ctx, v.kind, v.name, by, v.after)
	}
}

// Leaving returns what to call once the connection is deleted, which deletes
// the client the platform registered for it.
func (s *Service) Leaving(ctx context.Context, kind, name string) func() {
	if s == nil || kind != connoauth.KindMCP {
		return func() {}
	}
	config := s.registered(ctx, kind, name)
	return func() { remove(ctx, config) }
}

// remove deletes the client config holds at its server. The request's own end
// does not stop it: the platform has already forgotten the client.
func remove(ctx context.Context, config map[string]any) {
	if config == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), deleteTimeout)
	defer cancel()
	bundle, _ := config[gatewaykit.ConfigKeyCABundle].(string)
	mcpregister.Delete(ctx, config, bundle)
}

// errNoTokenStore is a deployment with nowhere to keep a sign-in.
var errNoTokenStore = &mcpregister.RefusalError{
	Code: mcpregister.CodeFailed, Message: "Automatic registration is not available because this platform does not store sign-ins.",
}

// errUnusable is a registration whose addresses a connection does not take.
var errUnusable = &mcpregister.RefusalError{
	Code: mcpregister.CodeNotTrusted, Message: "The sign-in service returned addresses that cannot be used. Nothing was saved.",
}

// obtain registers a client for config's endpoint and writes it into config.
func (s *Service) obtain(r *http.Request, config map[string]any, by string) (*mcpregister.Client, error) {
	if s.cfg.Tokens == nil {
		return nil, errNoTokenStore
	}
	endpoint, _ := config[keyEndpoint].(string)
	bundle, _ := config[gatewaykit.ConfigKeyCABundle].(string)
	client, err := mcpregister.Register(r.Context(), mcpregister.Request{
		Endpoint: endpoint, CABundlePEM: bundle, ClientName: s.cfg.ClientName, BaseURL: s.cfg.PublicBaseURL,
		RedirectURI: connoauthapi.CallbackURL(r, s.cfg.PublicBaseURL), By: by,
	})
	if err != nil {
		return nil, fmt.Errorf(wrapped, err)
	}
	connoauth.RegisteredConfig(config, client.Config, client.AccessToken)
	if _, err := gatewaykit.ParseConfig(config); err != nil {
		remove(r.Context(), config)
		slog.WarnContext(r.Context(), "connregister: the registered connection does not open", logError, logsan.SanitizeForLog(err.Error()))
		return nil, errUnusable
	}
	return client, nil
}

// SignOut ends the sign-in of a connection of any kind that is about to be
// saved with another address, and reports whether there was one: its tokens
// are for the address the person signed in for (#3470).
func (s *Service) SignOut(ctx context.Context, kind, name, by string) (ended bool, err error) {
	if s == nil || s.cfg.Tokens == nil {
		return false, nil
	}
	if _, err := s.cfg.Tokens.Get(ctx, connoauth.Key{Kind: kind, Name: name}); errors.Is(err, connoauth.ErrTokenNotFound) {
		return false, nil
	}
	return true, s.signOut(ctx, kind, name, by)
}

// signOut deletes the connection's stored tokens: they are the old client's,
// and the old server's.
func (s *Service) signOut(ctx context.Context, kind, name, by string) error {
	if s.cfg.Tokens == nil {
		return nil
	}
	key := connoauth.Key{Kind: kind, Name: name}
	if _, err := s.cfg.Tokens.Get(ctx, key); err != nil {
		if errors.Is(err, connoauth.ErrTokenNotFound) {
			return nil
		}
		// A row that does not open is deleted like any other.
		slog.WarnContext(ctx, "connregister: the stored sign-in does not open", logName, logsan.SanitizeForLog(name),
			logError, logsan.SanitizeForLog(err.Error()))
	}
	if err := s.cfg.Tokens.Delete(ctx, key); err != nil {
		slog.ErrorContext(ctx, "connregister: the stored sign-in was not deleted", logName, logsan.SanitizeForLog(name),
			logError, logsan.SanitizeForLog(err.Error()))
		return fmt.Errorf(wrapped, err)
	}
	s.cfg.AuthEvents.TokenDeletedAdmin(ctx, kind, name, by)
	return nil
}

func (s *Service) record(ctx context.Context, kind, name, by string, config map[string]any) {
	reg, err := connoauth.RegistrationOf(config)
	if err != nil || reg == nil {
		return
	}
	slog.InfoContext(ctx, "connregister: client registered", logName, logsan.SanitizeForLog(name),
		"method", logsan.SanitizeForLog(reg.Method), "by", logsan.SanitizeForLog(by))
	s.cfg.AuthEvents.ClientRegistered(ctx, kind, name, by, reg.Issuer, reg.Method)
}

// refuse answers with why nothing was registered.
func refuse(w http.ResponseWriter, err error) {
	if refusal, ok := errors.AsType[*mcpregister.RefusalError](err); ok {
		httpjson.WriteErrorCode(w, http.StatusBadRequest, refusal.Code, refusal.Message)
		return
	}
	httpjson.WriteError(w, http.StatusInternalServerError, "failed to register the connection's client")
}
