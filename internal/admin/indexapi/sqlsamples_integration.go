//go:build integration

package indexapi

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{
		"failures": failures().Sample(failureColumns...), "runs": runs().Sample(runColumns...), "newestSQL": newestSQL, "endedSQL": endedSQL,
	}
	for _, action := range []string{doRetry, doRemove} {
		out[action+"ByKey"], _ = changeSQL(BulkRequest{Action: action, Keys: []string{"scripts/1"}}, []string{"scripts"})
		out[action+"ByReason"], _ = changeSQL(BulkRequest{Action: action, Reason: "too_slow"}, []string{"scripts"})
	}
	return out
}
