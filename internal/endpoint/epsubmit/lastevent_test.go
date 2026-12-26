package epsubmit

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// The last event is given as the code gets it, read from one window, without a
// form's encrypted answers.
func TestLastEvent(t *testing.T) {
	r, store, _ := hours(t)
	start := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
	form := &whsource.Source{Name: "form-holiday-hours", Connection: "store-database", Config: whsource.Config{Input: whsource.InputForm}}
	store.rows = []map[string]any{{
		"event_id": "e1", "event_type": "form_submission", "key": "dana@example.com", "received_at": "2026-12-24 09:12:30.500000", "size": int64(80),
		"payload": `{"values": {"store": "n1", "tax_id": "enc:abc"}, "sensitive": ["tax_id", "gone"], "submitter": {"email": "dana@example.com"}}`,
	}}
	got, err := r.LastEvent(t.Context(), form, start)
	require.NoError(t, err)
	assert.Equal(t, []string{"tax_id"}, got.Encrypted)
	assert.Equal(t, map[string]any{
		"id": "e1", "type": "form_submission", "key": "dana@example.com", "received_at": "2026-12-24T09:12:30.5Z", "source": "form-holiday-hours",
		"payload": map[string]any{
			"values": map[string]any{"store": "n1", "tax_id": nil}, "sensitive": []any{"tax_id", "gone"}, "submitter": map[string]any{"email": "dana@example.com"},
		},
	}, got.Event)
	sql := store.asked[len(store.asked)-1]
	assert.Contains(t, sql, `WHERE "dt" = '2026-12-24' AND "hour" = '09' AND "minute" = '00' ORDER BY received_at DESC LIMIT 1`)

	store.rows[0]["size"] = int64(maxEvent + 1)
	store.rows[0]["payload"] = `{"cut": "of`
	got, err = r.LastEvent(t.Context(), form, start)
	require.NoError(t, err)
	assert.True(t, got.TooLarge)
	assert.Nil(t, got.Event["payload"])

	store.rows = nil
	_, err = r.LastEvent(t.Context(), form, start)
	require.ErrorIs(t, err, ErrNoEvent)
	store.err = errors.New("down")
	_, err = r.LastEvent(t.Context(), form, start)
	var away *UnreachableError
	require.ErrorAs(t, err, &away)
}
