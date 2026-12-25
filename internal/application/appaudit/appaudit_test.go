package appaudit

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

type kept struct {
	events []middleware.AuditEvent
	err    error
}

func (k *kept) Log(_ context.Context, ev middleware.AuditEvent) error {
	k.events = append(k.events, ev)
	return k.err
}

// An act is recorded as the person's call from the portal, with why it was
// refused when it was.
func TestRecord(t *testing.T) {
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
	act := Act{Request: r, Actor: application.Actor{Email: "jane@example.com"}, Command: "release"}
	Record(nil, act)

	log := &kept{}
	Record(log, act)
	act.Params, act.Err = map[string]any{"application": "orders"}, errors.New("it is not yours")
	log.err = errors.New("the log is down") // which stops no act
	Record(log, act)

	require.Len(t, log.events, 2)
	done, refused := log.events[0], log.events[1]
	assert.True(t, done.Success)
	assert.Equal(t, map[string]any{"command": "release"}, done.Parameters)
	assert.Equal(t, "portal", done.Source)
	assert.Equal(t, "jane@example.com", done.UserEmail)
	assert.False(t, refused.Success)
	assert.Equal(t, "it is not yours", refused.ErrorMessage)
	assert.Equal(t, map[string]any{"command": "release", "application": "orders"}, refused.Parameters)
	assert.NotEqual(t, done.ID, refused.ID)
}
