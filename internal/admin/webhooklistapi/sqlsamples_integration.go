//go:build integration

package webhooklistapi

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	return map[string]string{"refusedList": refusedList.Sample(refusedColumns...)}
}
