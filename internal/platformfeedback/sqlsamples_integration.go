//go:build integration

package platformfeedback

// SQLSamples renders the statement this package assembles at run time, the
// list in each of its orders, for the gate that hands store SQL to a real
// PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	return map[string]string{
		"listQuery(newest)": listQuery(false),
		"listQuery(ranked)": listQuery(true),
	}
}
