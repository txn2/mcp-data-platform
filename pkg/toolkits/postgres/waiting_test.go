package postgres

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/secretref"
)

const ordersWaits = "orders was not called: its secret orders-pw has no value yet. An administrator enters it under Admin, Secrets."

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

// waitingDB is an application database whose password, or whose persona's
// role password, is a stored secret. Nothing listens on its address.
func waitingDB(password string) map[string]any {
	return map[string]any{"host": "127.0.0.1", "port": 1, "database": "orders", "user": "orders_app", "password": password, "sslmode": "disable"}
}

func passwordOf(t *testing.T, tk *Toolkit, name string) string {
	t.Helper()
	c, ok := tk.lookup(name)
	require.True(t, ok)
	return c.pool.Config().ConnConfig.Password
}

// TestAWaitingConnectionIsRefusedThenServed: a connection whose password names
// a secret with no value has no pool; every way in is refused naming the
// secret, and adding it again once the value is entered opens the pool with
// it (#3199).
func TestAWaitingConnectionIsRefusedThenServed(t *testing.T) {
	values := secretValues(t)
	values["orders-pw"] = ""
	orders := waitingDB("{{secret:orders-pw}}")
	mc, err := ParseMultiConfig("main", map[string]map[string]any{"orders": orders, "main": waitingDB("main-pw"), "gone": waitingDB("{{secret:gone}}")})
	require.NoError(t, err)
	tk := NewMulti(mc)
	t.Cleanup(func() { _ = tk.Close() })
	tk.migrations = &memStore{}
	ctx := context.Background()

	require.EqualError(t, tk.WaitingConnection("orders"), ordersWaits)
	require.NoError(t, tk.WaitingConnection("main"))
	require.NoError(t, tk.WaitingConnection("gone"), "a missing secret is not one waiting for its value")
	assert.False(t, tk.HasConnection("orders"))
	assert.True(t, tk.KnowsConnection(ctx, "orders"))
	assert.True(t, tk.KnowsConnection(ctx, "main"))
	assert.False(t, tk.KnowsConnection(ctx, "gone"))
	assert.Len(t, tk.ListConnections(), 1)
	assert.False(t, tk.ProbeConnection(ctx, "orders").OK)

	for name, use := range map[string]func(connection string) error{
		"query": func(c string) error { _, err := tk.Query(ctx, Statement{Connection: c, SQL: "SELECT 1"}); return err },
		"begin": func(c string) error { _, err := tk.Begin(ctx, TxOptions{Connection: c}); return err },
		"batch": func(c string) error { _, err := tk.Batch(ctx, c, []Statement{{SQL: "SELECT 1"}}); return err },
		"copy": func(c string) error {
			_, err := tk.CopyIn(ctx, CopyIn{Connection: c, Table: "a", Columns: []string{"b"}})
			return err
		},
		"schema":   func(c string) error { _, err := tk.schemaConn(c, "public"); return err },
		"tables":   func(c string) error { _, err := tk.MaintainableTables(ctx, c, "public", ""); return err },
		"analyze":  func(c string) error { return tk.RunMaintenance(ctx, c, "ANALYZE a", 0, 0) },
		"tests":    func(c string) error { _, _, err := tk.testPair(c); return err },
		"migrated": func(c string) error { _, err := tk.migratedSchemas(ctx, c); return err },
		"member":   func(c string) error { _, err := tk.IsMember(ctx, c, "a", "b"); return err },
		"listen":   func(c string) error { _, err := tk.Listen(ctx, c, []string{"a"}); return err },
		"outbox":   func(c string) error { _, err := tk.DrainOutbox(ctx, c, "a", 1, nil); return err },
		"checked":  func(c string) error { return tk.CheckOutbox(ctx, c, "a") },
		"queryids": func(c string) error { _, err := tk.PlatformQueryIDs(ctx, c, nil); return err },
	} {
		err := use("orders")
		require.EqualError(t, err, ordersWaits, name)
		if refused, ok := errors.AsType[*RefusedError](err); ok {
			assert.Equal(t, CodeSecretWaiting, refused.Code, name)
		}
		require.Error(t, use("nowhere"), name)
		assert.NotContains(t, use("nowhere").Error(), "has no value yet", name)
	}

	require.Error(t, secretref.Waiting(tk.AddConnection("orders", orders)))
	require.EqualError(t, tk.WaitingConnection("orders"), ordersWaits)
	values["orders-pw"] = "entered-pw"
	require.NoError(t, tk.AddConnection("orders", orders))
	require.NoError(t, tk.WaitingConnection("orders"))
	assert.Equal(t, "entered-pw", passwordOf(t, tk, "orders"))

	// Changed to name a secret with no value, its pool is closed: the
	// password it was opened with is no longer the connection's.
	values["orders-pw"] = ""
	require.EqualError(t, tk.UpdateConnection("orders", orders), ordersWaits)
	assert.False(t, tk.HasConnection("orders"))
	require.EqualError(t, tk.WaitingConnection("orders"), ordersWaits)
	require.EqualError(t, tk.UpdateConnection("orders", orders), ordersWaits, "again, with no pool")
	values["orders-pw"] = "again-pw"
	require.NoError(t, tk.UpdateConnection("orders", orders))
	assert.Equal(t, "again-pw", passwordOf(t, tk, "orders"))

	// Deleted while it waits, it is forgotten.
	values["orders-pw"] = ""
	require.Error(t, tk.UpdateConnection("orders", orders))
	require.NoError(t, tk.RemoveConnection("orders"))
	require.NoError(t, tk.WaitingConnection("orders"))
	require.ErrorIs(t, tk.RemoveConnection("orders"), ErrConnectionNotFound)
}

// TestAWaitingTestConnectionIsNamed: tests of one connection run on another's
// server, which is what waits.
func TestAWaitingTestConnectionIsNamed(t *testing.T) {
	values := secretValues(t)
	values["orders-pw"] = ""
	main := waitingDB("main-pw")
	main["test_connection"] = "orders"
	mc, err := ParseMultiConfig("", map[string]map[string]any{"orders": waitingDB("{{secret:orders-pw}}"), "main": main})
	require.NoError(t, err)
	tk := NewMulti(mc)
	t.Cleanup(func() { _ = tk.Close() })
	tk.migrations = &memStore{}
	_, _, err = tk.testPair("main")
	require.EqualError(t, err, ordersWaits)
}

// TestAWaitingConnectionCanBeSaved: a save is judged on the rest of the
// configuration, without opening the database on a password nobody entered.
func TestAWaitingConnectionCanBeSaved(t *testing.T) {
	values := secretValues(t)
	values["orders-pw"] = ""
	tk := NewMulti(MultiConfig{})
	require.NoError(t, tk.ValidateConnection("orders", waitingDB("{{secret:orders-pw}}")))
	bad := waitingDB("{{secret:orders-pw}}")
	delete(bad, "database")
	require.Error(t, tk.ValidateConnection("orders", bad))
	require.ErrorContains(t, tk.ValidateConnection("orders", waitingDB("{{secret:gone}}")), "does not exist")

	roles := waitingDB("known")
	roles[CfgKeyPersonaRoles] = map[string]any{"analyst": "orders_reader"}
	roles[CfgKeyPersonaRolePasswords] = map[string]any{"analyst": "{{secret:orders-pw}}"}
	require.NoError(t, tk.ValidateConnection("orders", roles))
	require.EqualError(t, secretref.Waiting(tk.AddConnection("orders", roles)), ordersWaits)
}
