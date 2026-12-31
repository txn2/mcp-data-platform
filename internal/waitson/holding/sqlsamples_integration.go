//go:build integration

package holding

// SQLSamples renders every statement of this package for each kind, for the
// gate that hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	out := map[string]string{}
	for kind, q := range byKind {
		for name, sql := range map[string]string{
			"states": q.states, "held": q.held, "change": q.change, "history": q.history, "remind": q.remind, "remindOnce": q.remindOnce, "forget": q.forget,
		} {
			out[kind+"/"+name] = sql
		}
	}
	return out
}
