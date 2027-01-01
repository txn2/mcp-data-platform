package chatwire

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/filescan"
)

// What the scanner refuses is told to who sends the file, and its failure is not.
func TestTheScannersRefusal(t *testing.T) {
	said := map[error]error{
		&filescan.RefusedError{Verdict: filescan.VerdictInfected, Signature: "Test"}: nil,
		errors.New("the scanner is away"):                                            errors.New("the scanner is away"),
	}
	for given, want := range said {
		got := admits(func(context.Context, string, []byte) error { return given })(t.Context(), "chat", nil)
		if want != nil {
			assert.Equal(t, want, got)
			continue
		}
		var no *chat.RefusedError
		require.ErrorAs(t, got, &no)
		assert.Equal(t, []any{http.StatusUnprocessableEntity, given.Error()}, []any{no.Status, no.Msg})
	}
	assert.NoError(t, admits(func(context.Context, string, []byte) error { return nil })(t.Context(), "chat", nil))
}
