package secretref

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWaitingErrorSaysWhoEntersTheValue(t *testing.T) {
	assert.EqualError(t, &WaitingError{Secret: "ship-key", Connection: "shipping"},
		"shipping was not called: its secret ship-key has no value yet. An administrator enters it under Admin, Secrets.")
	assert.EqualError(t, &WaitingError{Secret: "ship-key"},
		"secret ship-key has no value yet. An administrator enters it under Admin, Secrets.")
}

func TestPlainIsTheRefusalWithoutItsWrapping(t *testing.T) {
	waiting := &WaitingError{Secret: "ship-key", Connection: "shipping"}
	wrapped := fmt.Errorf("get %q: %w", "https://ship.example.com", fmt.Errorf("auth: %w", waiting))
	assert.Equal(t, error(waiting), Waiting(wrapped))
	assert.Equal(t, error(waiting), Plain(wrapped))

	other := errors.New("connection refused")
	require.NoError(t, Waiting(other))
	require.NoError(t, Waiting(nil))
	assert.Equal(t, other, Plain(other))
	require.NoError(t, Plain(nil))
}

func TestWaitingConnections(t *testing.T) {
	var w WaitingConnections
	require.NoError(t, w.Of("shipping"))
	w.Note("shipping", errors.New("no such host"))
	require.NoError(t, w.Of("shipping"), "a connection that fails for another reason does not wait")

	w.Note("shipping", fmt.Errorf("field password: %w", &WaitingError{Secret: "ship-key", Connection: "shipping"}))
	assert.Equal(t, error(&WaitingError{Secret: "ship-key", Connection: "shipping"}), w.Of("shipping"))
	require.NoError(t, w.Of("other"))
	w.Note("shipping", nil)
	require.NoError(t, w.Of("shipping"))
}

// TestAConnectionsFieldsAreNeverFilledWithNothing: a refusal reaches whoever
// fills a connection's configuration, and no field comes back empty or as the
// placeholder it was written as.
func TestAConnectionsFieldsAreNeverFilledWithNothing(t *testing.T) {
	prev := SetConnectionSource(func(_ context.Context, name, connection string) (string, error) {
		return "", &WaitingError{Secret: name, Connection: connection}
	})
	t.Cleanup(func() { SetConnectionSource(prev) })
	cfg := map[string]any{"password": "{{secret:ship-key}}"}
	got, err := FillConfigKeys(context.Background(), "shipping", cfg, "password")
	assert.Nil(t, got)
	assert.Equal(t, error(&WaitingError{Secret: "ship-key", Connection: "shipping"}), Waiting(err))
}
