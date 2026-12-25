package savedat

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

func TestActor(t *testing.T) {
	ctx := context.Background()
	assert.Empty(t, Actor(ctx), "nobody is known")

	call := mcpcontext.WithCaller(ctx, mcpcontext.Caller{UserID: "u1", Email: " Ann@Example.com"})
	assert.Equal(t, "ann@example.com", Actor(call), "a tool call is its caller's")

	from := mcpcontext.WithSource(ctx, mcpcontext.SourceMCP)
	assert.Equal(t, Anonymous, Actor(from), "a tool call nobody signed in for")
	assert.Equal(t, Anonymous, Actor(mcpcontext.WithCaller(from, mcpcontext.Caller{UserID: "apikey:nightly"})), "one of a key with no address")
	assert.Equal(t, "ann@example.com", Actor(mcpcontext.WithCaller(from, mcpcontext.Caller{UserID: "u1", Email: "ann@example.com"})))

	assert.Equal(t, "ben@example.com", Actor(ActingAs(call, "Ben@example.com")), "a request made for a person is theirs")
	assert.Empty(t, Actor(ActingAs(call, "")), "and stays nobody's when the request names nobody")
}
