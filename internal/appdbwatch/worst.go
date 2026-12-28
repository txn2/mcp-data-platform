package appdbwatch

import "github.com/txn2/mcp-data-platform/internal/platform/levelalert"

// Worst is the worst value of each condition over the databases, by the name
// its levels have in the settings (#3509). A database that did not answer is
// not in it.
func Worst(points []Point) levelalert.Readings {
	out := levelalert.Readings{}
	for _, p := range points {
		s := p.Sample
		if !s.Reachable {
			continue
		}
		add := func(name string, value float64, detail string) {
			out.Add(name, levelalert.Reading{Value: value, Of: p.Connection, Detail: detail}, false)
		}
		add("transaction_id_age", float64(s.TransactionIDAge), "")
		add("idle_in_transaction_seconds", s.LongestIdleSeconds, "")
		add("connections_percent", s.ConnectionShare()*percent, "")
		add("invalid_indexes", float64(s.InvalidIndexes), "")
		dead, _ := s.Behind()
		add("dead_tuple_percent", behindPercent(s.Summary), dead.Table)
		for _, d := range s.Drift {
			if d.Checked {
				add("drift_objects", float64(len(d.Differences)), d.Schema)
			}
		}
	}
	return out
}
