package admin

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/connsecretref"
	"github.com/txn2/mcp-data-platform/internal/platform/toolkitcfg"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// SecretScopes reads a stored secret's scope and which secrets have no value
// yet, never a value. *secretstore.Store satisfies it.
type SecretScopes = connsecretref.Scopes

// connectionDetail is one stored connection and the secrets it waits for.
type connectionDetail struct {
	platform.ConnectionInstance
	// WaitingFor names the stored secrets this connection sends that have no value yet. Every call through it is refused, before anything is sent, until an administrator enters them. Empty when it waits for none.
	WaitingFor []string `json:"waiting_for" example:"acme-shipping-key"`
}

// notTested is why a connection is not tested while a secret it names has no
// value (#3199): nothing would be sent, so there is nothing to report on it.
// It is "" for a connection that waits for none.
func (h *Handler) notTested(ctx context.Context, kind, name string) (string, error) {
	waits, err := h.saver().Waits(ctx)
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
		return toolkitcfg.InstanceConfig(h.deps.ToolkitsConfig, kind, name)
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
