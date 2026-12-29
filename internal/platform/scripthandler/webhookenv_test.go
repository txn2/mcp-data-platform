package scripthandler

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// webhookWorld is a service over s1, held by an application whose
// environments are dev and prod, prod the last.
func webhookWorld(t *testing.T) (*Service, *world) {
	t.Helper()
	w := newWorld()
	w.add("s1", "orders-sync", "jane@example.com", mainSource)
	svc := w.service()
	svc.Environments = lastEnvs{}
	svc.Webhooks = webhookEnvs{w.webhooks}
	return svc, w
}

// hook is a handler_set kind=webhook of s1: the handler it names, if any, its
// source and its environment.
type hook struct{ handler, source, env string }

func setWebhook(ctx context.Context, svc *Service, w *world, h hook) (map[string]any, error) {
	return svc.Set(ctx, SetRequest{Caller: admin, Script: w.scripts["s1"], Kind: KindWebhook, EventSource: h.source, Handler: h.handler, Environment: h.env})
}

func handlerID(t *testing.T, out map[string]any) string {
	t.Helper()
	id, ok := out[fieldHandler].(string)
	require.True(t, ok, "the handler's id is reported: %v", out)
	return id
}

// A script in an application holds one webhook handler for each source and
// environment (#3255): dev and prod are two handlers, the last environment
// is kept as "" under either spelling, and setting one again leaves it on or
// off as it is.
func TestWebhook_OneHandlerPerSourceAndEnvironment(t *testing.T) {
	ctx := context.Background()
	svc, w := webhookWorld(t)

	dev, err := setWebhook(ctx, svc, w, hook{"", "orders", "dev"})
	require.NoError(t, err)
	assert.Equal(t, "dev", dev[fieldEnvironment])
	prod, err := setWebhook(ctx, svc, w, hook{"", "orders", "prod"})
	require.NoError(t, err)
	require.NotEqual(t, handlerID(t, dev), handlerID(t, prod), "a second environment is a second handler")
	assert.Equal(t, "", w.webhooks.byID[handlerID(t, prod)].Environment, "the last environment is kept as the empty one")
	assert.Len(t, w.webhooks.byID, 2)

	again, err := setWebhook(ctx, svc, w, hook{"", "orders", ""})
	require.NoError(t, err)
	assert.Equal(t, handlerID(t, prod), handlerID(t, again), "no environment named, with two handlers, means the last's")
	require.NoError(t, svc.Webhooks.EnableHandler(ctx, handlerID(t, dev), false, "admin"))
	back, err := setWebhook(ctx, svc, w, hook{"", "orders", "dev"})
	require.NoError(t, err)
	assert.Equal(t, handlerID(t, dev), handlerID(t, back))
	assert.False(t, w.webhooks.byID[handlerID(t, dev)].Enabled, "setting it again leaves it off")
	assert.Len(t, w.webhooks.byID, 2)
}

// With no environment named and exactly one handler for the source, that
// one is meant, wherever it runs.
func TestWebhook_NoEnvironmentMeansTheOneHandler(t *testing.T) {
	ctx := context.Background()
	svc, w := webhookWorld(t)
	dev, err := setWebhook(ctx, svc, w, hook{"", "orders", "dev"})
	require.NoError(t, err)
	same, err := setWebhook(ctx, svc, w, hook{"", "orders", ""})
	require.NoError(t, err)
	assert.Equal(t, handlerID(t, dev), handlerID(t, same))
	assert.Len(t, w.webhooks.byID, 1)
}

// A handler named by id moves to a free environment; onto one that already
// has a handler for the source it is refused, through handler_set and
// handler_environment alike.
func TestWebhook_MoveRefusedOntoATakenEnvironment(t *testing.T) {
	ctx := context.Background()
	svc, w := webhookWorld(t)
	dev, err := setWebhook(ctx, svc, w, hook{"", "orders", "dev"})
	require.NoError(t, err)
	prod, err := setWebhook(ctx, svc, w, hook{"", "orders", "prod"})
	require.NoError(t, err)

	_, err = setWebhook(ctx, svc, w, hook{handlerID(t, dev), "orders", "prod"})
	require.ErrorIs(t, err, ErrInvalid)
	assert.ErrorContains(t, err, "the handler was not moved: prod already has a handler for orders. Delete or move that one first")
	_, err = svc.SetEnvironment(ctx, handlerID(t, dev), "prod", admin)
	require.ErrorIs(t, err, ErrInvalid)
	assert.ErrorContains(t, err, "the handler was not moved: prod already has a handler for orders")
	assert.Equal(t, "dev", w.webhooks.byID[handlerID(t, dev)].Environment, "a refused move changes nothing")

	require.NoError(t, svc.Webhooks.DeleteHandler(ctx, handlerID(t, prod)))
	moved, err := setWebhook(ctx, svc, w, hook{handlerID(t, dev), "orders", "prod"})
	require.NoError(t, err)
	assert.Equal(t, handlerID(t, dev), handlerID(t, moved), "the handler keeps its id")
	assert.Equal(t, "", w.webhooks.byID[handlerID(t, dev)].Environment)
	out, err := svc.SetEnvironment(ctx, handlerID(t, dev), "dev", admin)
	require.NoError(t, err)
	assert.Equal(t, "dev", out[fieldEnvironment])

	same, err := setWebhook(ctx, svc, w, hook{handlerID(t, dev), "orders", "dev"})
	require.NoError(t, err)
	assert.Contains(t, same["message"], "nothing changed")
	_, err = setWebhook(ctx, svc, w, hook{handlerID(t, dev), "refunds", "dev"})
	require.ErrorContains(t, err, "a handler's source does not change")
}

// Every handler counts toward the most a script may hold, in any
// environment, and an environment the application lacks is refused.
func TestWebhook_EveryHandlerCountsAndEveryEnvironmentIsChecked(t *testing.T) {
	ctx := context.Background()
	svc, w := webhookWorld(t)
	_, err := setWebhook(ctx, svc, w, hook{"", "orders", "qa"})
	require.ErrorIs(t, err, ErrInvalid)
	for i := range MaxPerKind {
		env := "dev"
		if i%2 == 1 {
			env = "prod"
		}
		_, err := setWebhook(ctx, svc, w, hook{"", "src" + string(rune('a'+i/2)), env})
		require.NoError(t, err)
	}
	_, err = setWebhook(ctx, svc, w, hook{"", "srca", "dev"})
	require.NoError(t, err, "turning one on again adds none")
	_, err = setWebhook(ctx, svc, w, hook{"", "other", "dev"})
	require.ErrorIs(t, err, ErrNotAllowed)
}
