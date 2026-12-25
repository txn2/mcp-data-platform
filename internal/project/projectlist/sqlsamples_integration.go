//go:build integration

package projectlist

// SQLSamples renders every statement this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	return map[string]string{"factsSQL": factsSQL(), "workCounts": workCounts()}
}
