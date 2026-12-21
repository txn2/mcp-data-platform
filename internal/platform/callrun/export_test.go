package callrun

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// Fixture is a server whose one tool is behind the handlers' layer, for a test
// outside this package that runs a script through it.
type Fixture struct {
	f *fixture
	w *world
}

// PolicyFixture binds each policy, by its source, with edit made to it.
func PolicyFixture(t *testing.T, edit func(*callhandler.Handler), sources ...string) *Fixture {
	t.Helper()
	w := newWorld()
	for i, src := range sources {
		w.add(string(rune('a'+i)), callhandler.KindPolicy, src, edit)
	}
	return &Fixture{f: newFixture(t, w), w: w}
}

// Server is the platform the fixture stands for.
func (x *Fixture) Server() *mcp.Server { return x.f.server() }

// Made is every call the tool was given, as it was given it.
func (x *Fixture) Made() []string { return x.f.made }

// Seen is what the layer left on each call sent.
func (x *Fixture) Seen() []*middleware.PlatformContext { return x.f.seen }

// Released is the counts dropped, and Failures what policies that failed left.
func (x *Fixture) Released() []string { return x.w.released }

// Failures is what is stored of the policies that failed.
func (x *Fixture) Failures() []callhandler.Failure { return x.w.failures }

// NotKept marks every call as one whose arguments are not kept.
func (x *Fixture) NotKept() { x.f.kept = callargs.Unreadable() }
