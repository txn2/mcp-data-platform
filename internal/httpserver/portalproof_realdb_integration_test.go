//go:build integration

package httpserver

import (
	"context"
	"encoding/base64"
	"net"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site/portalproof"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// The listener, as it is served, answers a replica of the same deployment and
// nobody else (#3517).
func TestThePortalRecognizesItself_RealDB(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	_, dsn := testdb.NewWithDSN(t)
	cfg := &platform.Config{
		Server: platform.ServerConfig{Name: "test", SlowRequestThreshold: time.Hour}, Semantic: platform.SemanticConfig{Provider: "noop"},
		Query: platform.QueryConfig{Provider: "noop"}, Database: platform.DatabaseConfig{DSN: dsn}, Portal: platform.PortalConfig{Enabled: ptr(true)},
	}
	cfg.Auth.BrowserSession.Enabled, cfg.Auth.BrowserSession.SigningKey = true, base64.StdEncoding.EncodeToString(key)
	p, err := platform.New(platform.WithConfig(cfg))
	require.NoError(t, err)
	t.Cleanup(func() { _ = p.Close() })
	addr, errCh := freeAddr(t), make(chan error, 1)
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		errCh <- Serve(ctx, mcp.NewServer(&mcp.Implementation{Name: "test", Version: "0.1.0"}, nil), p, addr)
	}()
	t.Cleanup(func() { cancel(); require.NoError(t, <-errCh) })
	awaitListener(t, "http://"+addr+"/healthz")

	host, port, err := net.SplitHostPort(addr)
	require.NoError(t, err)
	for want, master := range map[portalproof.Outcome][]byte{portalproof.This: key, portalproof.Another: []byte("the key of another portal")} {
		got, err := portalproof.New(master).Ask(ctx, "http", host, port, []string{host})
		require.NoError(t, err)
		assert.Equal(t, want, got)
	}
}
