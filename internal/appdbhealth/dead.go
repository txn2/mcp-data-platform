package appdbhealth

import "time"

// What dead rows have to be before they are a condition (#3642).
const (
	// MinTuplesForRatio is how many rows a table holds before its dead tuple
	// ratio means anything: a table of ten rows with five deleted is not a
	// design problem.
	MinTuplesForRatio = 1000
	// MinDeadBytes is how much space the dead rows take before they matter,
	// whatever their share: a table of a few megabytes costs nothing.
	MinDeadBytes = 10 << 20
	// behindNaptimes is for how many of autovacuum's rounds dead rows stay
	// before autovacuum is behind. It visits a database once a round.
	behindNaptimes = 5
	// defaultNaptime is PostgreSQL's own default of autovacuum_naptime.
	defaultNaptime = time.Minute
)

// DeadTable is a table whose dead rows take space worth looking at, as one
// reading found it. The samples keep it, so that the next reading, on whichever
// replica takes it, can tell whether these rows were removed in between.
type DeadTable struct {
	Table     string `json:"table" example:"public.sessions"`
	Live      int64  `json:"live" example:"400000"`
	Dead      int64  `json:"dead" example:"410000"`
	SizeBytes int64  `json:"size_bytes" example:"209715200"`
	// Replaced counts the rows updated or deleted, and Vacuums the times the
	// table was vacuumed, by hand or by autovacuum, since the statistics began.
	Replaced int64 `json:"replaced" example:"9000000"`
	Vacuums  int64 `json:"vacuums" example:"31"`
	// LastAutovacuum is empty when autovacuum never finished the table.
	LastAutovacuum string `json:"last_autovacuum,omitempty" example:"2026-12-27T09:15:00Z"`
	// BehindRatio is the lowest share of dead rows the table had over the
	// readings since autovacuum should have removed them, none of them having
	// been removed. It is what the thresholds are held to, and 0 for a table
	// autovacuum keeps up with.
	BehindRatio float64 `json:"behind_ratio" example:"0.5"`
	// Unjudged is that the readings do not go back far enough to say.
	Unjudged bool `json:"unjudged,omitempty"`
}

// Ratio is the share of the table's rows that are dead.
func (d DeadTable) Ratio() float64 { return deadRatio(d.Live, d.Dead) }

func deadRatio(live, dead int64) float64 {
	if live+dead <= 0 {
		return 0
	}
	return float64(dead) / float64(live+dead)
}

// DeadReading is what one earlier sample found.
type DeadReading struct {
	At     time.Time
	Tables []DeadTable
}

func (r DeadReading) table(name string) (DeadTable, bool) {
	for _, t := range r.Tables {
		if t.Table == name {
			return t, true
		}
	}
	return DeadTable{}, false
}

// FindDead writes the tables whose dead rows take space worth looking at into
// r.Dead, none of them judged yet, and reports whether there is one. A report
// whose tables could not be read keeps a nil list: nothing is known of them.
func (r *Report) FindDead() bool {
	r.Dead = nil
	for _, e := range r.Errors {
		if e.Section == SectionTables || e.Section == SectionServer {
			return false
		}
	}
	r.Dead = []DeadTable{}
	for _, t := range r.Tables {
		if t.LiveTuples+t.DeadTuples < MinTuplesForRatio || float64(t.SizeBytes)*t.DeadRatio < MinDeadBytes {
			continue
		}
		r.Dead = append(r.Dead, DeadTable{
			Table: t.Schema + "." + t.Name, Live: t.LiveTuples, Dead: t.DeadTuples, SizeBytes: t.SizeBytes,
			Replaced: t.Replaced, Vacuums: t.Vacuums, LastAutovacuum: t.LastAutovacuum, Unjudged: true,
		})
	}
	return len(r.Dead) > 0
}

// BehindAfter is how long dead rows stay before autovacuum is behind.
func (r *Report) BehindAfter() time.Duration {
	if r.Naptime <= 0 {
		return behindNaptimes * defaultNaptime
	}
	return behindNaptimes * r.Naptime
}

// JudgeDead tells the tables autovacuum is behind on from those it has not
// come to yet (#3642). This is the one place that decides it: the alerts, the
// health page, the state of a connection, the settings and manage_schema all
// hold BehindRatio to their thresholds. at is when r was read, and earlier the
// readings before it, the newest first.
func (r *Report) JudgeDead(at time.Time, earlier []DeadReading) {
	since := at.Add(-r.BehindAfter())
	for i := range r.Dead {
		r.Dead[i].BehindRatio, r.Dead[i].Unjudged = behind(r.Dead[i], since, earlier)
	}
}

// behind walks back from now to the first reading at or before since. A
// reading in which the table was not worth looking at, or after which its dead
// rows were removed, ends the walk: autovacuum did its work.
func behind(now DeadTable, since time.Time, earlier []DeadReading) (ratio float64, unjudged bool) {
	ratio = now.Ratio()
	for _, e := range earlier {
		then, ok := e.table(now.Table)
		if !ok || removed(then, now) {
			return 0, false
		}
		ratio = min(ratio, then.Ratio())
		if !e.At.After(since) {
			return ratio, false
		}
		now = then
	}
	return 0, true
}

// removed reports whether most of the dead rows of then are gone in now. That a
// vacuum finished is not enough: one that a long transaction holds back removes
// nothing. The dead rows made in between tell the two apart: a table replaced
// after a vacuum has as many as before, and all of them are new.
func removed(then, now DeadTable) bool {
	made := now.Replaced - then.Replaced
	if made < 0 || now.Vacuums < then.Vacuums {
		return true // the statistics began again
	}
	if now.Vacuums == then.Vacuums {
		return false
	}
	gone := then.Dead + made - now.Dead
	return 2*gone > then.Dead
}
