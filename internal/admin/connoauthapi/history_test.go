package connoauthapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/authevents"
)

func TestSignInHistory(t *testing.T) {
	store := authevents.NewMemoryStore()
	begin := time.Now().UTC().Add(-48 * time.Hour)
	insert := func(minutes int, kind authevents.Type, actor, detail string) {
		require.NoError(t, store.Insert(context.Background(), authevents.Event{
			Kind: "mcp", Name: "chat", Type: kind, Actor: actor, IDPHost: "login.example.com", OccurredAt: begin.Add(time.Duration(minutes) * time.Minute), Detail: json.RawMessage(detail),
		}))
	}
	insert(0, authevents.TypeConnectCompleted, "dana@example.com", `{}`)
	for i := 1; i <= 40; i++ {
		insert(i, authevents.TypeRefreshSucceeded, authevents.SystemBackgroundRefresh, `{}`)
	}
	insert(41, authevents.TypeRefreshFailedRevoked, authevents.SystemToolCall, `{"idp_error_code":"invalid_grant"}`)

	mux := http.NewServeMux()
	(&handler{cfg: Config{AuthEventStore: store}}).registerConnectionOAuthRoutes(mux, http.NewServeMux())
	get := func(path string) (History, int) {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/api/v1/admin/connections/mcp/"+path, http.NoBody))
		var out History
		if w.Code == http.StatusOK {
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &out))
		}
		return out, w.Code
	}
	all, _ := get("chat/sign-in-history")
	require.Len(t, all.Items, 3)
	assert.True(t, all.Whole)
	ended, renewed, signedIn := all.Items[0], all.Items[1], all.Items[2]
	assert.Equal(t, "ended", ended.Kind)
	assert.Equal(t, "invalid_grant", ended.Reason)
	assert.Empty(t, ended.By)
	assert.Equal(t, 40, renewed.Count)
	require.NotNil(t, renewed.Since)
	assert.Equal(t, 39*time.Minute, renewed.At.Sub(*renewed.Since))
	assert.Equal(t, "dana@example.com", signedIn.By)

	one, _ := get("chat/sign-in-history?f.kind=signed_in")
	assert.Len(t, one.Items, 1)
	assert.Equal(t, 3, one.All)
	none, _ := get("other/sign-in-history")
	assert.Empty(t, none.Items)
	_, code := get("chat/sign-in-history?f.what=x")
	assert.Equal(t, http.StatusBadRequest, code)
}
