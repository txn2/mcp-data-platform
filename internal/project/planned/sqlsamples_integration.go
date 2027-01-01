//go:build integration

package planned

// SQLSamples renders every statement this package assembles, with each filter
// in force, for the gate that hands store SQL to a real PostgreSQL to parse and
// plan (#1512).
func SQLSamples() map[string]string {
	a := &Ask{First: "2026-12-01", Last: "2027-01-31"}
	out := map[string]string{}
	for name, in := range map[string]*within{"": {}, "/mine": {own: "dana@example.com"}} {
		out["itemsSQL"+name], _ = itemsSQL(in, a)
		out["epicsSQL"+name], _ = epicsSQL(in, a, []string{"kp_1"})
		out["lastDaySQL"+name], _ = lastDaySQL(in, "2026-12-31")
	}
	out["undatedSQL"], _ = undatedSQL([]string{"prj_1"})
	return out
}
