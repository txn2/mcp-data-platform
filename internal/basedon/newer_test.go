package basedon

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCurrent(t *testing.T) {
	now := NewerError{Of: "ingress-routes", Current: 6, By: "dana@example.com", At: time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)}
	require.NoError(t, Current(0, now), "a caller that never said what it looked at")
	require.NoError(t, Current(6, now))
	for _, asked := range []int{5, 7} {
		newer, ok := errors.AsType[*NewerError](Current(asked, now))
		require.True(t, ok)
		assert.Equal(t, asked, newer.Asked)
	}
	require.EqualError(t, Current(5, now), "ingress-routes has version 6 now, and you looked at version 5. Look at version 6 first. Nothing was changed.")
	require.EqualError(t, Current(2, NewerError{Of: "dev", Noun: "release", Current: 3}), "dev has release 3 now, and you looked at release 2. Look at release 3 first. Nothing was changed.")
	require.EqualError(t, Current(2, NewerError{Current: 3, Says: "Look again."}), "Look again.")
}

// A decision refused after a part of its work was done says what stays, in the
// answer too, which is made of the refusal and not of what wraps it (#3584).
func TestStaying(t *testing.T) {
	refused := Current(2, NewerError{Of: "dev", Noun: "release", Current: 3})
	late, ok := Staying(fmt.Errorf("moving: %w", refused), "Migrations [4] were applied, and that stays.")
	require.True(t, ok)
	w := httptest.NewRecorder()
	require.True(t, Write(w, fmt.Errorf("promoting: %w", late)))
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, w.Body.String(), "Look at release 3 first. Migrations [4] were applied, and that stays.")
	assert.NotContains(t, w.Body.String(), "Nothing was changed")
	assert.Contains(t, refused.Error(), "Nothing was changed.", "the refusal itself is as it was")

	_, ok = Staying(errors.New("down"), "x")
	assert.False(t, ok)
}

func TestWrite_Newer(t *testing.T) {
	answer := func(now NewerError) (int, map[string]any) {
		w := httptest.NewRecorder()
		require.True(t, Write(w, fmt.Errorf("publishing: %w", Current(5, now))))
		out := map[string]any{}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		return w.Code, out
	}
	code, out := answer(NewerError{Of: "Report", Current: 6, By: "dana@example.com", At: time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)})
	assert.Equal(t, http.StatusConflict, code)
	assert.Contains(t, out["type"], CodeNewer)
	assert.Equal(t, []any{5.0, 6.0, "dana@example.com", "2026-12-24T09:00:00Z"}, []any{out["version"], out["latest_version"], out["changed_by"], out["changed_at"]})
	_, out = answer(NewerError{Of: "Report", Current: 6})
	assert.NotContains(t, out, "changed_by")
	assert.NotContains(t, out, "changed_at")
}
