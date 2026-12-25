package enrichwire

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/gateway/enrichment"
)

func emptyPlatform(t *testing.T, toolkits map[string]any) *platform.Platform {
	t.Helper()
	p, err := platform.New(platform.WithConfig(&platform.Config{
		Server:   platform.ServerConfig{Name: "test"},
		Semantic: platform.SemanticConfig{Provider: "noop"},
		Query:    platform.QueryConfig{Provider: "noop"},
		Toolkits: toolkits,
	}))
	require.NoError(t, err)
	return p
}

// trinoPlatform has a trino toolkit that never connects, so the wiring takes
// its real path without a live server.
func trinoPlatform(t *testing.T) *platform.Platform {
	t.Helper()
	return emptyPlatform(t, map[string]any{"trino": map[string]any{
		"enabled": true,
		"instances": map[string]any{
			"primary": map[string]any{"host": "trino.example.com", "port": 443, "catalog": "iceberg", "user": "u"},
		},
	}})
}

// TestBuildTrinoQueryFunc asserts the closure's error contract. Both failure
// paths return an error, so the observable contract is WHICH stage the failure
// is attributed to: an unknown connection never reaches the query, and must be
// reported as a manager fault rather than as a query fault. Callers surface
// these strings, so conflating them would misdirect an operator to the query
// engine when the real fault is a missing connection name.
func TestBuildTrinoQueryFunc(t *testing.T) {
	p := trinoPlatform(t)
	defer func() { _ = p.Close() }()

	exec := buildTrinoQueryFunc(p)
	if exec == nil {
		t.Fatal("expected non-nil TrinoQueryFunc with a trino toolkit registered")
	}

	t.Run("unknown connection is a manager fault", func(t *testing.T) {
		rows, err := exec(context.Background(), "missing", "SELECT 1")
		if err == nil {
			t.Fatal("expected an error for an unregistered connection name")
		}
		if !strings.Contains(err.Error(), "resolving trino connection:") {
			t.Errorf("error %q missing the connection-lookup stage prefix", err.Error())
		}
		if strings.Contains(err.Error(), "trino query:") {
			t.Errorf("error %q attributes a connection-lookup failure to the query stage", err.Error())
		}
		if rows != nil {
			t.Errorf("expected nil rows on error, got %v", rows)
		}
	})

	t.Run("resolved connection reaches the query stage", func(t *testing.T) {
		// The host is unroutable, so the query fails — but it fails AFTER the
		// manager resolved "primary", which is what distinguishes this branch.
		// The Trino client retries an unreachable coordinator for two minutes;
		// the deadline ends the attempt, which is all this subtest needs.
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		rows, err := exec(ctx, "primary", "SELECT 1")
		if err == nil {
			t.Fatal("expected an error against an unreachable trino host")
		}
		if !strings.Contains(err.Error(), "trino query:") {
			t.Errorf("error %q missing the 'trino query:' stage prefix, so the manager lookup did not succeed", err.Error())
		}
		if rows != nil {
			t.Errorf("expected nil rows on error, got %v", rows)
		}
	})
}

// TestBuildTrinoQueryFunc_NoToolkit covers the nil return when no trino toolkit
// is registered.
func TestBuildTrinoQueryFunc_NoToolkit(t *testing.T) {
	p := emptyPlatform(t, nil)
	defer func() { _ = p.Close() }()
	if buildTrinoQueryFunc(p) != nil {
		t.Error("expected nil TrinoQueryFunc without a trino toolkit")
	}
}

// TestRegisterEnrichmentSources asserts that a live trino toolkit lands in the
// registry under the name enrichment rules reference it by. Registering under
// any other name makes every rule that names the source fail at evaluation time
// with "source not registered". The catalog source needs a database, which this
// platform has none of.
func TestRegisterEnrichmentSources(t *testing.T) {
	p := trinoPlatform(t)
	defer func() { _ = p.Close() }()

	reg := enrichment.NewSourceRegistry()
	registerEnrichmentSources(p, reg)

	for _, name := range []string{enrichment.SourceTrino} {
		src, ok := reg.Get(name)
		if !ok {
			t.Errorf("source %q not registered; rules naming it would fail at evaluation", name)
			continue
		}
		if src.Name() != name {
			t.Errorf("source registered under %q reports Name() = %q", name, src.Name())
		}
	}
}

// TestRegisterEnrichmentSources_NoToolkits asserts the documented behavior when
// the toolkits are absent: no source is registered, rather than a source that
// fails on dispatch.
func TestRegisterEnrichmentSources_NoToolkits(t *testing.T) {
	p := emptyPlatform(t, nil)
	defer func() { _ = p.Close() }()

	reg := enrichment.NewSourceRegistry()
	registerEnrichmentSources(p, reg)

	for _, name := range []string{enrichment.SourceTrino, enrichment.SourceCatalog} {
		if _, ok := reg.Get(name); ok {
			t.Errorf("source %q registered without its toolkit", name)
		}
	}
}

// TestEngine_NoStore covers the nil return when no enrichment
// store is available (memory mode).
func TestEngine_NoStore(t *testing.T) {
	p := trinoPlatform(t)
	defer func() { _ = p.Close() }()
	if Engine(p) != nil {
		t.Error("expected nil engine without an enrichment store")
	}
}
