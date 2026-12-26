package trino

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	trinoclient "github.com/txn2/mcp-trino/pkg/client"

	"github.com/txn2/mcp-data-platform/internal/secretref"
)

// tlsCoordinator answers every statement with one row over TLS, the only way
// the client sends a password, and records the password each came with.
type tlsCoordinator struct {
	host string
	port int

	mu   sync.Mutex
	sent []string
}

func newTLSCoordinator(t *testing.T) *tlsCoordinator {
	t.Helper()
	c := &tlsCoordinator{}
	mux := http.NewServeMux()
	srv := httptest.NewTLSServer(mux)
	// The client verifies every coordinator, on the default transport.
	prev := http.DefaultTransport
	http.DefaultTransport = srv.Client().Transport
	t.Cleanup(func() {
		http.DefaultTransport = prev
		srv.Close()
	})
	mux.HandleFunc("POST /v1/statement", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		user, password, _ := r.BasicAuth()
		c.mu.Lock()
		c.sent = append(c.sent, user+":"+password)
		c.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"q1","infoUri":"%s/ui/q1","columns":[{"name":"c","type":"varchar","typeSignature":{"rawType":"varchar","arguments":[]}}],"data":[["1"]],"stats":{"state":"FINISHED"}}`, srv.URL)
	})
	u, err := url.Parse(srv.URL)
	require.NoError(t, err)
	c.host = u.Hostname()
	c.port, err = strconv.Atoi(u.Port())
	require.NoError(t, err)
	return c
}

func (c *tlsCoordinator) passwords() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.sent
	c.sent = nil
	return out
}

// instance is a connection to the coordinator, as the configuration writes it.
func (c *tlsCoordinator) instance(password string) map[string]any {
	return map[string]any{"host": c.host, "port": c.port, "user": "svc", "password": password, "ssl": true}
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
	require.NoError(t, mc.Validate())
	tk, err := NewMulti(mc)
	require.NoError(t, err)
	t.Cleanup(func() { _ = tk.Close() })
	return tk
}

const wantRefused = "%s was not called: its secret wh-key has no value yet. An administrator enters it under Admin, Secrets."

func selectOne(tk *Toolkit, connection string) error {
	_, err := tk.Query(context.Background(), connection, "SELECT 1", trinoclient.QueryOptions{})
	return err
}

func names(tk *Toolkit) []string {
	held := tk.ListConnections()
	out := make([]string, 0, len(held))
	for _, d := range held {
		out = append(out, d.Name)
	}
	return out
}

// TestAWaitingConnectionIsRefusedThenServed: a connection whose password names
// a secret with no value has no client, every call to it is refused before
// anything is sent, and adding it again once the value is entered serves it
// with that value (#3199).
func TestAWaitingConnectionIsRefusedThenServed(t *testing.T) {
	co, values := newTLSCoordinator(t), secretValues(t)
	values["wh-key"], values["known"] = "", "known-pw"
	tk := startMulti(t, "main", map[string]map[string]any{
		"main": co.instance("{{secret:known}}"), "warehouse": co.instance("{{secret:wh-key}}"),
	})
	call := newExecCaller(t, tk)

	want := fmt.Sprintf(wantRefused, "warehouse")
	require.EqualError(t, tk.WaitingConnection("warehouse"), want)
	require.NoError(t, tk.WaitingConnection("main"))
	assert.False(t, tk.HasConnection("warehouse"))
	assert.Equal(t, []string{"main"}, names(tk))
	require.EqualError(t, selectOne(tk, "warehouse"), want)
	assert.Contains(t, call("warehouse", "SELECT 1"), want)
	assert.Contains(t, call("WAREHOUSE", "SELECT 1"), "WAREHOUSE")
	require.Error(t, tk.AddConnection("warehouse", co.instance("{{secret:wh-key}}")))
	assert.Empty(t, co.passwords(), "nothing was sent")
	require.NoError(t, selectOne(tk, ""), "the default is served")
	assert.Equal(t, []string{"svc:known-pw"}, co.passwords())

	values["wh-key"] = "entered-pw"
	require.NoError(t, tk.AddConnection("warehouse", co.instance("{{secret:wh-key}}")))
	require.NoError(t, tk.WaitingConnection("warehouse"))
	assert.Equal(t, []string{"main", "warehouse"}, names(tk))
	require.NoError(t, selectOne(tk, "warehouse"))
	assert.Equal(t, []string{"svc:entered-pw"}, co.passwords())

	// Changed to name a secret with no value, it is taken out of service: the
	// password it held is no longer its own.
	values["next-key"] = ""
	err := tk.UpdateConnection("warehouse", co.instance("{{secret:next-key}}"))
	require.Error(t, secretref.Waiting(err))
	assert.False(t, tk.HasConnection("warehouse"))
	require.ErrorContains(t, selectOne(tk, "warehouse"), "its secret next-key has no value yet")
	assert.Empty(t, co.passwords())

	// Deleted while it waits, it is forgotten.
	require.NoError(t, tk.RemoveConnection("warehouse"))
	require.NoError(t, tk.WaitingConnection("warehouse"))
	require.ErrorContains(t, selectOne(tk, "warehouse"), "unknown connection")
}

// TestAWaitingDefaultDoesNotStopTheRest: a platform whose default connection
// waits starts, serves the connections that have their own password with what
// they inherit from the default, refuses the default and those that would
// take its password, and serves both once the value is entered.
func TestAWaitingDefaultDoesNotStopTheRest(t *testing.T) {
	co, values := newTLSCoordinator(t), secretValues(t)
	values["wh-key"] = ""
	main := co.instance("{{secret:wh-key}}")
	at := func(keys map[string]any) map[string]any {
		keys["host"], keys["port"], keys["ssl"] = co.host, co.port, true
		return keys
	}
	lake := at(map[string]any{"user": "lake", "password": "lake-pw"})
	mart := at(map[string]any{"user": "mart"})
	tk := startMulti(t, "main", map[string]map[string]any{"main": main, "lake": lake, "mart": mart})
	call := newExecCaller(t, tk)

	assert.Equal(t, []string{"lake"}, names(tk))
	require.NoError(t, selectOne(tk, "lake"), "it has its own password")
	assert.Equal(t, []string{"lake:lake-pw"}, co.passwords())
	for _, name := range []string{"main", "mart"} {
		want := fmt.Sprintf(wantRefused, name)
		require.EqualError(t, selectOne(tk, name), want)
		assert.Contains(t, call(name, "SELECT 1"), want)
	}
	require.EqualError(t, selectOne(tk, ""), fmt.Sprintf(wantRefused, "main"))
	assert.Contains(t, call("", "SELECT 1"), "was not called")
	// One saved now that would take the default's password waits with it.
	require.Error(t, secretref.Waiting(tk.AddConnection("later", at(map[string]any{"catalog": "later"}))))
	require.NoError(t, tk.ValidateConnection("later", at(map[string]any{"catalog": "later"})), "and it can be saved")
	require.NoError(t, tk.AddConnection("own", at(map[string]any{"password": "own-pw"})))
	require.NoError(t, selectOne(tk, "own"))
	assert.Equal(t, []string{"svc:own-pw"}, co.passwords(), "its user is the default's, and nothing was sent for those that wait")

	values["wh-key"] = "entered-pw"
	require.NoError(t, tk.AddConnection("main", main))
	require.NoError(t, tk.AddConnection("mart", mart))
	for _, name := range []string{"main", "", "mart"} {
		require.NoError(t, selectOne(tk, name), name)
	}
	assert.Equal(t, []string{"svc:entered-pw", "svc:entered-pw", "mart:entered-pw"}, co.passwords())
	assert.NotContains(t, call("main", "SELECT 1"), "was not called")
	assert.NotContains(t, call("", "SELECT 1"), "was not called")
	infos := tk.ConnectionInfos()
	require.Len(t, infos, 4)
	for _, info := range infos {
		assert.Equal(t, info.Name == "main", info.IsDefault, info.Name)
	}

	// Changing the default of such a platform needs no restart.
	require.NoError(t, tk.UpdateConnection("main", co.instance("changed-pw")))
	co.passwords()
	require.NoError(t, selectOne(tk, "main"))
	assert.Equal(t, []string{"svc:changed-pw"}, co.passwords())
}

// TestADefaultThatCannotBeReadIsNotReplaced: a default whose secret is gone
// rather than waiting is reported as that, and the rest still serves.
func TestADefaultThatCannotBeReadIsNotReplaced(t *testing.T) {
	co := newTLSCoordinator(t)
	secretValues(t)
	tk := startMulti(t, "", map[string]map[string]any{
		"alpha": co.instance("{{secret:gone}}"), "lake": co.instance("lake-pw"),
		"mart": {"host": co.host, "port": co.port, "user": "mart", "ssl": true},
	})
	require.NoError(t, tk.WaitingConnection("alpha"), "a missing secret is not one waiting for its value")
	require.NoError(t, selectOne(tk, "lake"))
	assert.Equal(t, []string{"svc:lake-pw"}, co.passwords())
	for _, name := range []string{"alpha", "", "mart"} {
		require.Error(t, selectOne(tk, name), name)
	}
	require.ErrorContains(t, tk.AddConnection("mart", map[string]any{"host": co.host, "port": co.port, "ssl": true}), `takes its password from the default connection "alpha"`)
	assert.Empty(t, co.passwords())
}

// TestTheManagersDefaultWaitsWithoutBeingReplaced: the client manager never
// replaces the default it was built with, so a running default that comes to
// name a secret with no value is refused rather than served by the password
// it no longer has.
func TestTheManagersDefaultWaitsWithoutBeingReplaced(t *testing.T) {
	co, values := newTLSCoordinator(t), secretValues(t)
	values["wh-key"] = ""
	tk := startMulti(t, "main", map[string]map[string]any{"main": co.instance("first-pw"), "lake": co.instance("lake-pw")})
	require.NoError(t, selectOne(tk, "main"))
	co.passwords()

	require.Error(t, secretref.Waiting(tk.UpdateConnection("main", co.instance("{{secret:wh-key}}"))))
	for _, name := range []string{"main", ""} {
		require.EqualError(t, selectOne(tk, name), fmt.Sprintf(wantRefused, "main"))
	}
	assert.Equal(t, []string{"lake"}, names(tk))
	assert.Empty(t, co.passwords())
}

// TestNoPlaceholderIsHeldAsAPassword: what an instance that could not be read
// is held as has no password at all.
func TestNoPlaceholderIsHeldAsAPassword(t *testing.T) {
	values := secretValues(t)
	values["wh-key"] = ""
	mc, err := ParseMultiConfig("main", map[string]map[string]any{
		"main": {"host": "trino.example.com", "user": "svc", "password": "{{secret:wh-key}}", "ssl": true},
		"http": {"host": "trino.example.com", "user": "svc", "password": "{{secret:wh-key}}", "ssl": false},
	})
	require.NoError(t, err)
	assert.Empty(t, mc.Instances)
	require.Len(t, mc.Unread, 2)
	assert.Empty(t, mc.Unread["main"].Config.Password)
	assert.NotContains(t, fmt.Sprintf("%+v", mc.Unread["main"].Config), "{{secret")
	refused := mc.Refused()
	assert.NoError(t, refused["main"])
	require.Error(t, refused["http"], "a password over plain HTTP is refused before it is known")
	assert.NotContains(t, refused["http"].Error(), base64.StdEncoding.EncodeToString([]byte("svc:")))

	missing := MultiConfig{DefaultConnection: "none", Unread: mc.Unread}
	assert.ErrorContains(t, missing.Refused()["none"], "not found")
	_, err = NewMulti(missing)
	require.ErrorContains(t, err, "not found in instances")
	assert.True(t, strings.Contains(inheritedError("a", "b", errors.New("down")).Error(), "down"))
}

// A connection without a password takes the default one's at that one's address
// alone, and a save elsewhere is told so (#3470).
func TestLentPassword(t *testing.T) {
	yes := true
	start := func(password string) *Toolkit {
		tk, err := NewMulti(MultiConfig{DefaultConnection: "main", Instances: map[string]Config{
			"main": {Host: "trino.example.com", Port: 443, User: "svc", Password: password, SSL: &yes},
		}})
		require.NoError(t, err)
		t.Cleanup(func() { _ = tk.Close() })
		return tk
	}
	tk := start("p")
	for name, tc := range map[string]struct {
		config map[string]any
		lent   string
	}{
		"nothing of its own": {map[string]any{}, ""},
		"another catalog":    {map[string]any{"host": "TRINO.example.com", "catalog": "lake"}, ""},
		"another host":       {map[string]any{"host": "trino2.example.com"}, "main"},
		"another port":       {map[string]any{"port": 8443}, "main"},
		"no TLS":             {map[string]any{"ssl": false}, "main"},
		"unchecked TLS":      {map[string]any{"ssl_verify": false}, "main"},
		"its own password":   {map[string]any{"host": "trino2.example.com", "password": "own"}, ""},
		"standalone":         {map[string]any{"host": "trino2.example.com", "standalone": true}, ""},
	} {
		assert.Equal(t, tc.lent, tk.LentPassword("lake", tc.config), name)
	}
	assert.Empty(t, tk.LentPassword("main", map[string]any{"host": "trino2.example.com"}), "the default one itself")
	assert.Empty(t, start("").LentPassword("lake", map[string]any{"host": "trino2.example.com"}), "there is none to lend")
}

// Which connections the default one's password would newly reach elsewhere.
func TestWouldLend(t *testing.T) {
	yes := true
	start := func(password string) *Toolkit {
		tk, err := NewMulti(MultiConfig{DefaultConnection: "main", Instances: map[string]Config{
			"main":  {Host: "a.example.com", Port: 443, User: "svc", Password: password, SSL: &yes},
			"older": {Host: "b.example.com", SSL: &yes, User: "svc"},
			"own":   {Host: "b.example.com", SSL: &yes, User: "svc", Password: "own"},
			"alone": {Host: "b.example.com", SSL: &yes, User: "svc", Standalone: true},
		}})
		require.NoError(t, err)
		t.Cleanup(func() { _ = tk.Close() })
		return tk
	}
	stored := func() map[string]map[string]any {
		return map[string]map[string]any{"lake": {"host": "a.example.com", "ssl": true, "port": 443}, "older": {}, "main": {"host": "z.example.com"}}
	}
	would := func(tk *Toolkit, name, host, password string, moved bool) []string {
		out, err := tk.WouldLend(name, map[string]any{"host": host, "port": 443, "user": "svc", "password": password, "ssl": true}, moved, stored)
		require.NoError(t, err)
		return out
	}
	tk := start("p")
	assert.Empty(t, would(tk, "main", "a.example.com", "p2", false), "an older one that has it already is left as it is")
	assert.Equal(t, []string{"lake"}, would(tk, "main", "b.example.com", "p2", true))
	assert.Equal(t, []string{"lake", "older"}, would(tk, "main", "c.example.com", "p2", true))
	assert.Empty(t, would(tk, "main", "c.example.com", "", true), "there is none to lend")
	assert.Empty(t, would(tk, "lake", "c.example.com", "p2", true), "another one lends nothing")
	assert.Equal(t, []string{"older"}, would(start(""), "main", "a.example.com", "p2", false), "the first password reaches it anew")
	_, err := tk.WouldLend("main", map[string]any{}, true, stored)
	require.Error(t, err)
}

// A stored connection without a password of its own whose address is not the
// default one's is named when the platform starts.
func TestAStartNamesWhoBorrowsElsewhere(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	yes := true
	tk, err := NewMulti(MultiConfig{DefaultConnection: "main", Instances: map[string]Config{
		"main": {Host: "a.example.com", User: "svc", Password: "hidden-1", SSL: &yes},
		"same": {Host: "a.example.com", User: "svc", SSL: &yes}, "older": {Host: "b.example.com", User: "svc", SSL: &yes},
	}})
	require.NoError(t, err)
	t.Cleanup(func() { _ = tk.Close() })
	assert.Contains(t, log.String(), "connection=older default=main")
	assert.NotContains(t, log.String(), "connection=same")
	assert.NotContains(t, log.String(), "hidden-1")
}
