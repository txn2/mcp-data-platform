package notifywire

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/query"
	"github.com/txn2/mcp-data-platform/pkg/semantic"
)

// sinkToolkit is a registered toolkit of the portal kind that records the
// trigger it was handed, as the asset tool does.
type sinkToolkit struct {
	kind string
	got  portal.Notifier
}

func (s *sinkToolkit) Kind() string                               { return s.kind }
func (s *sinkToolkit) Name() string                               { return "sink-" + s.kind }
func (*sinkToolkit) Connection() string                           { return "" }
func (*sinkToolkit) RegisterTools(*mcp.Server)                    {}
func (*sinkToolkit) Tools() []string                              { return nil }
func (*sinkToolkit) SetSemanticProvider(semantic.Provider)        {}
func (*sinkToolkit) SetQueryProvider(query.Provider)              {}
func (*sinkToolkit) Close() error                                 { return nil }
func (s *sinkToolkit) SetFeedbackNotifications(n portal.Notifier) { s.got = n }

// trigger is a portal notifier that does nothing.
type trigger struct{}

func (trigger) NotifyShare(context.Context, *portal.Share, portal.ShareEvent)               {}
func (trigger) NotifyThreadEvent(context.Context, *portal.Thread, string, string, []string) {}

// TestWireFeedbackToolNotifications_HandsThePortalToolkitTheTrigger: the
// asset tool gets the trigger the portal's routes use, so a thread an agent
// changes notifies as one changed in the portal does (#2908); a toolkit of
// another kind is left alone.
func TestWireFeedbackToolNotifications_HandsThePortalToolkitTheTrigger(t *testing.T) {
	p := newTestPlatform(t, &platform.Config{})
	portalKit := &sinkToolkit{kind: PortalToolkitKind}
	other := &sinkToolkit{kind: "trino"}
	for _, tk := range []*sinkToolkit{portalKit, other} {
		if err := p.ToolkitRegistry().Register(tk); err != nil {
			t.Fatalf("registering %s: %v", tk.kind, err)
		}
	}
	wireFeedbackToolNotifications(p, trigger{})
	if portalKit.got == nil {
		t.Error("the portal toolkit was not handed the trigger")
	}
	if other.got != nil {
		t.Error("a toolkit of another kind was handed the trigger")
	}
}
