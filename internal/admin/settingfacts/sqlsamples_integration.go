//go:build integration

package settingfacts

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	return map[string]string{"scanningSQL": scanningSQL, "activity": activity}
}
