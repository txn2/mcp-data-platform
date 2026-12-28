package appdbwatch

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/appdbhealth"
)

// The state on a connection's pages comes from a sample and the status of the
// Health page from a report: one database is the same in both, and the status
// is the level of the report's worst finding (#3584).
func TestAReportAndItsSampleStandAlike(t *testing.T) {
	for name, tc := range map[string]struct {
		change func(*appdbhealth.Report)
		want   string
	}{
		"nothing past a limit": {func(*appdbhealth.Report) {}, appdbhealth.StatusHealthy},
		"idle in a transaction": {func(r *appdbhealth.Report) {
			r.Sessions = []appdbhealth.Session{{PID: 4, State: "idle in transaction", StateSeconds: 14 * 60}, {PID: 5, State: "active", Seconds: 9000}}
		}, appdbhealth.StatusWarning},
		"an invalid index": {func(r *appdbhealth.Report) {
			r.Indexes.Invalid = []appdbhealth.IndexRef{{Schema: "public", Table: "orders", Name: "orders_idx"}}
		}, appdbhealth.StatusWarning},
		"dead rows":                 {func(r *appdbhealth.Report) { r.Dead = deadFor(0.3) }, appdbhealth.StatusWarning},
		"dead rows of a moment ago": {func(r *appdbhealth.Report) { r.Tables[0].DeadRatio, r.Dead = 0.6, deadFor(0) }, appdbhealth.StatusHealthy},
		"drift": {func(r *appdbhealth.Report) {
			r.Drift = &appdbhealth.DriftState{Differences: 2, Schemas: []string{"orders"}}
		}, appdbhealth.StatusWarning},
		"every connection in use": {func(r *appdbhealth.Report) { r.Connections.Total = 200 }, appdbhealth.StatusCritical},
		"an old transaction id":   {func(r *appdbhealth.Report) { r.Server.TransactionIDAge = 2_000_000_000 }, appdbhealth.StatusCritical},
	} {
		t.Run(name, func(t *testing.T) {
			r := report()
			tc.change(r)
			drift := 0
			if r.Drift != nil {
				drift = r.Drift.Differences
			}
			sample := Sample{Summary: appdbhealth.Summarize(r), Reachable: true, DriftObjects: drift}
			Assess(r, Defaults())
			assert.Equal(t, tc.want, r.Status)
			assert.Equal(t, r.Status, statusOf(sample.Summary, sample.DriftObjects, Defaults()))
			worst := appdbhealth.StatusHealthy
			if len(r.Findings) > 0 && r.Findings[0].Level != appdbhealth.LevelInfo {
				worst = r.Findings[0].Level
			}
			assert.Equal(t, worst, r.Status, "the worst finding")
		})
	}
}
