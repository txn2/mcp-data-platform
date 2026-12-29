package scripthandler

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epcmd"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
)

// Every kind of handler set with enabled=false is stored off; naming it with
// enabled alone changes only that, and a set that leaves enabled out keeps it
// (#3688).
func TestSet_Enabled(t *testing.T) {
	ctx := context.Background()
	w := newWorld()
	sc := w.add("s1", "daily", "jane@example.com", policySource)
	svc := w.service()
	file := w.data.file(approval.FileAsset, "a1", "Store map", "jane@example.com")
	kinds := map[string]SetRequest{
		KindSchedule: {Cron: "@daily"},
		KindWebhook:  {EventSource: "orders"},
		KindData:     {File: file},
		KindEndpoint: {Endpoint: epcmd.Input{Endpoint: "daily-api", Methods: []string{"GET"}, AuthMode: "authenticated"}},
		KindPolicy:   {Call: callhandler.Patch{Connection: new("billing-api"), Operations: new([]string{"addSubscribers"}), Users: new([]string{"jo@example.com"})}},
	}
	for kind, req := range kinds {
		t.Run(kind, func(t *testing.T) {
			sc := sc
			if kind == KindEndpoint {
				sc = w.add("s2", "daily-api", "jane@example.com", endpointSource)
			}
			req.Caller, req.Script, req.Kind = admin, sc, kind
			req.Enabled = new(false)
			out, err := svc.Set(ctx, req)
			require.NoError(t, err)
			require.Equal(t, false, out[fieldEnabled], "a new one set off")
			id := handlerID(t, out)

			got, err := svc.Set(ctx, SetRequest{Caller: admin, Script: sc, Kind: kind, Handler: id, Enabled: new(true)})
			require.NoError(t, err)
			assert.Equal(t, true, got[fieldEnabled], "enabled alone")
			before, err := svc.Get(ctx, id, admin)
			require.NoError(t, err)

			req.Handler = id
			out, err = svc.Set(ctx, req)
			require.NoError(t, err)
			assert.Equal(t, false, out[fieldEnabled], "with its settings, in the same write")
			req.Enabled = nil
			out, err = svc.Set(ctx, req)
			require.NoError(t, err)
			assert.Equal(t, false, out[fieldEnabled], "left out, it is kept")
			after, err := svc.Get(ctx, id, admin)
			require.NoError(t, err)
			assert.Equal(t, before["target"], after["target"])
		})
	}
}
