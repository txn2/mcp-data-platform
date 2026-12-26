package callerof

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

func TestAdminOr(t *testing.T) {
	ctx := context.Background()
	may := []string{"dba"}
	assert.False(t, AdminOr(ctx, may), "a call that names nobody")
	assert.False(t, AdminOr(mcpcontext.WithCaller(ctx, mcpcontext.Caller{UserID: "u"}), may))
	assert.False(t, AdminOr(mcpcontext.WithCaller(ctx, mcpcontext.Caller{IsAdmin: true}), may), "an administrator with no identity")
	assert.True(t, AdminOr(mcpcontext.WithCaller(ctx, mcpcontext.Caller{UserID: "u", IsAdmin: true}), nil))
	assert.True(t, AdminOr(mcpcontext.WithPersona(ctx, "analyst+dba"), may), "one of the personas held")
	assert.False(t, AdminOr(mcpcontext.WithPersona(ctx, "analyst"), may))
	assert.False(t, AdminOr(mcpcontext.WithPersona(ctx, "analyst"), nil), "nobody is named")
}

func TestName(t *testing.T) {
	ctx := context.Background()
	assert.Empty(t, Name(ctx))
	assert.Equal(t, "ann@example.com", Name(mcpcontext.WithCaller(ctx, mcpcontext.Caller{UserID: "u", Email: "ann@example.com"})))
	assert.Equal(t, "u", Name(mcpcontext.WithCaller(ctx, mcpcontext.Caller{UserID: "u"})))
}
