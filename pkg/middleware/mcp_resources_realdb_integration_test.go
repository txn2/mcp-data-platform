//go:build integration

package middleware_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// replicaOver is one replica's resources/list over a store: a server and its
// middleware, which share nothing with another's but the database.
func replicaOver(store resource.Store) mcp.MethodHandler {
	return middleware.MCPManagedResourceMiddleware(middleware.ManagedResourceConfig{
		Store: store, URIScheme: "mcp",
		PersonasForRoles: func([]string) []string { return []string{"analyst"} },
	})(func(context.Context, string, mcp.Request) (mcp.Result, error) {
		return &mcp.ListResourcesResult{Resources: []*mcp.Resource{}}, nil
	})
}

// TestManagedList_RealDB_AnyReplicaGivesThePages: more files than fit two pages,
// in every kind of library, read by two replicas in turn while a file is
// renamed and another deleted (#3615).
func TestManagedList_RealDB_AnyReplicaGivesThePages(t *testing.T) {
	db := testdb.New(t)
	ctx := middleware.WithPlatformContext(t.Context(), &middleware.PlatformContext{UserID: "ann"})
	claims := resource.Claims{Sub: "ann", Personas: []string{"analyst"}}
	store := resource.NewPostgresStore(db)
	libraries := []struct {
		scope resource.Scope
		id    string
		mine  bool
	}{
		{resource.ScopeGlobal, "", true}, {resource.ScopeUser, "ann", true}, {resource.ScopePersona, "analyst", true},
		{resource.ScopeUser, "bob", false}, {resource.ScopePersona, "finance", false},
	}
	want := map[string]bool{}
	for i := range 700 {
		l := libraries[i%len(libraries)]
		r := resource.Resource{
			ID: fmt.Sprintf("res_%04d", i), Scope: l.scope, ScopeID: l.id, Path: "samples",
			Filename: "a.csv", DisplayName: "A", Description: "A sample.", MIMEType: "text/csv",
			S3Key: fmt.Sprintf("resources/%d", i), URI: fmt.Sprintf("mcp://%s/%s/samples/%d.csv", l.scope, l.id, i),
			UploaderSub: "zoe", Tags: []string{},
		}
		require.NoError(t, store.Insert(t.Context(), r))
		assert.Equal(t, l.mine, resource.CanAccessResource(claims, &r), "the rule of the store and the rule of one file differ for %s", r.URI)
		if l.mine {
			want[r.URI] = true
		}
	}

	replicas := []mcp.MethodHandler{replicaOver(store), replicaOver(resource.NewPostgresStore(db))}
	given, pages := map[string]int{}, 0
	for cursor := ""; pages == 0 || cursor != ""; pages++ {
		out, err := replicas[pages%2](ctx, "resources/list", &mcp.ServerRequest[*mcp.ListResourcesParams]{Params: &mcp.ListResourcesParams{Cursor: cursor}})
		require.NoError(t, err)
		list, ok := out.(*mcp.ListResourcesResult)
		require.True(t, ok)
		require.LessOrEqual(t, len(list.Resources), resource.MaxListLimit)
		for _, r := range list.Resources {
			given[r.URI]++
		}
		cursor = list.NextCursor
		if pages == 0 {
			// A file given already goes, and one still to come is edited, which
			// changes its place in every order but the id's.
			require.NoError(t, store.Delete(t.Context(), "res_0000"))
			name := "Renamed"
			require.NoError(t, store.Update(t.Context(), "res_0699", resource.Update{DisplayName: &name}))
			require.NoError(t, store.Update(t.Context(), "res_0697", resource.Update{DisplayName: &name}))
		}
	}
	assert.Equal(t, 3, pages)
	assert.Len(t, given, len(want))
	for uri, n := range given {
		assert.True(t, want[uri], "%s is not theirs to open", uri)
		assert.Equal(t, 1, n, uri)
	}
}
