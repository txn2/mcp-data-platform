package admin

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// SecretScopes reads a stored secret's scope and which secrets have no value
// yet, never a value. *secretstore.Store satisfies it.
type SecretScopes = connsecretref.Scopes

// errReadWaits is what a route answers with when it cannot tell which
// connections wait for a secret.
const errReadWaits = "failed to read which stored secrets have no value yet"

// connectionDetail is one stored connection and the secrets it waits for.
type connectionDetail struct {
	platform.ConnectionInstance
	// WaitingFor names the stored secrets this connection sends that have no value yet. Every call through it is refused, before anything is sent, until an administrator enters them. Empty when it waits for none.
	WaitingFor []string `json:"waiting_for" example:"acme-shipping-key"`
}

// checkSecretReferences refuses a connection configuration that names a
// stored secret where it would not be filled or may not be used (#2066); see
// connsecretref.Check. A secret that waits for its value is accepted, and is
// among the secrets it returns for config (#3199).
func (h *Handler) checkSecretReferences(ctx context.Context, kind, name string, config map[string]any) ([]string, error) {
	if err := connsecretref.Check(ctx, h.deps.Secrets, kind, name, config); err != nil {
		return nil, err
	}
	waits, err := h.waits(ctx)
	if err != nil {
		return nil, errors.New(errReadWaits)
	}
	return waits.For(config), nil
}

// waits reads the secrets that have no value yet (#3199). A failure is logged
// here and answered with errReadWaits, never as a connection that waits for
// nothing.
func (h *Handler) waits(ctx context.Context) (connsecretref.Waits, error) {
	waits, err := connsecretref.ReadWaits(ctx, h.deps.Secrets)
	if err != nil {
		slog.WarnContext(ctx, "connections: secrets with no value yet", logKeyError, logsan.SanitizeForLog(err.Error()))
		return waits, fmt.Errorf("connections: %w", err)
	}
	return waits, nil
}

// notTested is why a connection is not tested while a secret it names has no
// value (#3199): nothing would be sent, so there is nothing to report on it.
// It is "" for a connection that waits for none.
func (h *Handler) notTested(ctx context.Context, kind, name string) (string, error) {
	waits, err := h.waits(ctx)
	if err != nil {
		return "", err
	}
	return connsecretref.NotTested(waits.For(h.servedConfig(ctx, kind, name))), nil
}

// gatewayTestProblem is what a gateway test answers for err: that nothing was
// tested, for a connection whose secret has no value yet (#3199), and
// otherwise the error itself.
func gatewayTestProblem(err error) string {
	if why := connsecretref.NotTestedFor(err); why != "" {
		return why
	}
	return err.Error()
}

// servedConfig is the configuration a connection runs on: the file's when the
// file declares it, and otherwise the stored one. A connection neither holds,
// or whose row does not open, has none here, and its test says what is wrong.
func (h *Handler) servedConfig(ctx context.Context, kind, name string) map[string]any {
	if h.fileDeclaresConnection(kind, name) {
		return h.lookupToolkitInstanceConfig(kind, name)
	}
	if h.deps.ConnectionStore == nil {
		return nil
	}
	inst, err := h.deps.ConnectionStore.Get(ctx, kind, name)
	if err != nil || inst == nil {
		return nil
	}
	return inst.Config
}
