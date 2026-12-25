//go:build integration

package deliveryapi

import (
	"time"

	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	return map[string]string{
		"deliveries": deliveries().Sample(columns...), "waitingSQL": waitingSQL, "notSent": listquery.Render(notSent(time.Now())),
		"reasonCounts": listquery.Render(failedByReason()), "cameOf": listquery.Render(cameOf("b")),
		"chosenByReason": listquery.Render(chosen(ResendRequest{Reason: "no_answer"})),
		"chosenByID":     listquery.Render(chosen(ResendRequest{IDs: []string{"1"}})),
	}
}
