package s3

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// signedStore is an object store that lists one bucket and records the access
// key each request was signed with.
type signedStore struct {
	*httptest.Server
	mu   sync.Mutex
	keys []string
}

func newSignedStore(t *testing.T) *signedStore {
	t.Helper()
	s := &signedStore{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, credential, _ := strings.Cut(r.Header.Get("Authorization"), "Credential=")
		key, _, _ := strings.Cut(credential, "/")
		s.mu.Lock()
		s.keys = append(s.keys, key)
		s.mu.Unlock()
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<ListAllMyBucketsResult><Buckets><Bucket><Name>lake</Name></Bucket></Buckets></ListAllMyBucketsResult>`))
	}))
	t.Cleanup(s.Close)
	return s
}

func (s *signedStore) signedWith() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.keys
	s.keys = nil
	return out
}

func (s *signedStore) instance(id, key string) map[string]any {
	return map[string]any{"endpoint": s.URL, "region": "us-east-1", "use_path_style": true, "access_key_id": id, "secret_access_key": key}
}

// secretValues installs a source of stored secrets that refuses one with no
// value as the store does.
func secretValues(t *testing.T) map[string]string {
	t.Helper()
	values := map[string]string{}
	prev := secretref.SetConnectionSource(func(_ context.Context, name, connection string) (string, error) {
		v, ok := values[name]
		switch {
		case !ok:
			return "", fmt.Errorf("secret %q does not exist", name)
		case v == "":
			return "", &secretref.WaitingError{Secret: name, Connection: connection}
		}
		return v, nil
	})
	t.Cleanup(func() { secretref.SetConnectionSource(prev) })
	return values
}

func startMulti(t *testing.T, defaultName string, instances map[string]map[string]any) *Toolkit {
	t.Helper()
	mc, err := ParseMultiConfig(defaultName, instances)
	require.NoError(t, err)
	tk, err := NewMulti(mc)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tk.Close() })
	return tk
}

func waitsFor(connection, secret string) string {
	return connection + " was not called: its secret " + secret + " has no value yet. An administrator enters it under Admin, Secrets."
}

func served(tk *Toolkit) []string {
	held := tk.ListConnections()
	out := make([]string, 0, len(held))
	for _, d := range held {
		out = append(out, d.Name)
	}
	return out
}

// TestAWaitingConnectionIsRefusedThenServed: a connection whose keys name
// secrets with no value has no client, so it is never opened on whatever
// credentials the host has; every use is refused naming the secret, and adding
// it again once both values are entered serves it with them (#3199).
func TestAWaitingConnectionIsRefusedThenServed(t *testing.T) {
	t.Setenv("AWS_ACCESS_KEY_ID", "the-hosts-own")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "the-hosts-own-secret")
	store, values := newSignedStore(t), secretValues(t)
	values["id"], values["key"] = "", ""
	lake := store.instance("{{secret:id}}", "{{secret:key}}")
	tk := startMulti(t, "main", map[string]map[string]any{"main": store.instance("main-id", "main-key"), "lake": lake})
	rt := newRoundTrip(t, tk)
	ctx := context.Background()

	require.EqualError(t, tk.WaitingConnection("lake"), waitsFor("lake", "id"))
	assert.False(t, tk.HasConnection("lake"))
	assert.Equal(t, []string{"main"}, served(tk))
	_, text := rt.call("s3_list", map[string]any{"connection": "lake"})
	assert.Equal(t, "Error: "+waitsFor("lake", "id"), text)
	_, text = rt.call("s3_object", map[string]any{"connection": "lake", "action": "get", "bucket": "lake", "key": "a"})
	assert.Equal(t, "Error: "+waitsFor("lake", "id"), text)
	_, err := tk.ReadClient("lake", "lake")
	require.EqualError(t, err, waitsFor("lake", "id"))
	_, err = tk.BucketNames(ctx, "lake")
	require.EqualError(t, err, waitsFor("lake", "id"))
	assert.False(t, tk.ProbeConnection(ctx, "lake").OK)

	values["id"] = "entered-id"
	require.Error(t, secretref.Waiting(tk.AddConnection("lake", lake)))
	require.EqualError(t, tk.WaitingConnection("lake"), waitsFor("lake", "key"), "one of two is not enough")
	assert.Empty(t, store.signedWith(), "nothing was sent")

	values["key"] = "entered-key"
	require.NoError(t, tk.AddConnection("lake", lake))
	require.NoError(t, tk.WaitingConnection("lake"))
	_, text = rt.call("s3_list", map[string]any{"connection": "lake"})
	require.Empty(t, text)
	assert.Equal(t, []string{"entered-id"}, store.signedWith())
	assert.True(t, tk.HoldsConfig("lake", lake))

	// Changed to name a secret with no value, it is taken out of service.
	values["next"] = ""
	next := store.instance("entered-id", "{{secret:next}}")
	require.Error(t, secretref.Waiting(tk.UpdateConnection("lake", next)))
	assert.False(t, tk.HasConnection("lake"))
	assert.Equal(t, []string{"main"}, served(tk))
	_, text = rt.call("s3_list", map[string]any{"connection": "lake"})
	assert.Equal(t, "Error: "+waitsFor("lake", "next"), text)
	assert.Empty(t, store.signedWith())

	// Deleted while it waits, it is forgotten.
	require.NoError(t, tk.RemoveConnection("lake"))
	require.NoError(t, tk.WaitingConnection("lake"))
	_, err = tk.ReadClient("lake", "lake")
	require.EqualError(t, err, `no S3 connection named "lake"`)
	require.ErrorContains(t, tk.UpdateConnection("", next), "must not be empty")
}

// TestAWaitingDefaultDoesNotStopTheRest: a platform whose default connection
// waits starts and serves the rest; the default is refused by name and
// unnamed, and both serve it once its value is entered.
func TestAWaitingDefaultDoesNotStopTheRest(t *testing.T) {
	store, values := newSignedStore(t), secretValues(t)
	values["key"] = ""
	main := store.instance("main-id", "{{secret:key}}")
	main["connection_name"] = "primary"
	tk := startMulti(t, "main", map[string]map[string]any{"main": main, "lake": store.instance("lake-id", "lake-key")})
	rt := newRoundTrip(t, tk)

	assert.Equal(t, "primary", tk.Connection())
	assert.Nil(t, tk.Client(), "the default has no client yet")
	assert.Empty(t, tk.Config().SecretAccessKey, "no placeholder is held as a key")
	for _, args := range []map[string]any{{}, {"connection": "primary"}} {
		_, text := rt.call("s3_list", args)
		assert.Equal(t, "Error: "+waitsFor("main", "key"), text)
	}
	_, text := rt.call("s3_list", map[string]any{"connection": "lake"})
	require.Empty(t, text)
	assert.Equal(t, []string{"lake-id"}, store.signedWith())

	values["key"] = "entered-key"
	require.NoError(t, tk.AddConnection("main", main))
	for _, args := range []map[string]any{{}, {"connection": "primary"}, {"connection": "main"}} {
		_, text := rt.call("s3_list", args)
		require.Empty(t, text, args)
	}
	assert.Equal(t, []string{"main-id", "main-id", "main-id"}, store.signedWith())
	assert.NotNil(t, tk.Client())

	// The default changes in place, and waits in place.
	require.NoError(t, tk.UpdateConnection("primary", store.instance("changed-id", "changed-key")))
	_, text = rt.call("s3_list", map[string]any{})
	require.Empty(t, text)
	assert.Equal(t, []string{"changed-id"}, store.signedWith())
	values["key"] = ""
	require.Error(t, secretref.Waiting(tk.UpdateConnection("primary", main)))
	_, text = rt.call("s3_list", map[string]any{})
	assert.Equal(t, "Error: "+waitsFor("primary", "key"), text)
	assert.Empty(t, store.signedWith())
}
