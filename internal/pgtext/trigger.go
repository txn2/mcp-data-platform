package pgtext

// Trigger reads a trigger's timing, events and level from its tgtype.
func Trigger(tgtype int) (timing string, events []string, level string) {
	// The bits of pg_trigger.tgtype.
	const (
		tgRow      = 1 << 0
		tgBefore   = 1 << 1
		tgInsert   = 1 << 2
		tgDelete   = 1 << 3
		tgUpdate   = 1 << 4
		tgTruncate = 1 << 5
		tgInstead  = 1 << 6
	)
	switch {
	case tgtype&tgInstead != 0:
		timing = "instead_of"
	case tgtype&tgBefore != 0:
		timing = "before"
	default:
		timing = "after"
	}
	events = []string{}
	for _, e := range []struct {
		bit  int
		name string
	}{{tgInsert, "insert"}, {tgUpdate, "update"}, {tgDelete, "delete"}, {tgTruncate, "truncate"}} {
		if tgtype&e.bit != 0 {
			events = append(events, e.name)
		}
	}
	level = "statement"
	if tgtype&tgRow != 0 {
		level = "row"
	}
	return timing, events, level
}
