package regrecord

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
)

var now = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

// TestConversion_Now: a running conversion that stopped reporting stopped with
// the replica that ran it, and reads as failed; one that reported recently is
// still running.
func TestConversion_Now(t *testing.T) {
	running := Conversion{State: StateConverting, At: now.Add(-time.Minute)}
	assert.Equal(t, running, running.Now(now))

	stopped := Conversion{State: StateConverting, At: now.Add(-StaleAfter - time.Second)}
	got := stopped.Now(now)
	assert.Equal(t, StateFailed, got.State)
	assert.Contains(t, got.Error, "the platform restarted")

	done := Conversion{}
	assert.Equal(t, done, done.Now(now))
}

// TestSentence is the line every surface shows: the board's progress while a
// first conversion runs, the table kept while a follow's runs, and the reason
// a conversion failed.
func TestSentence(t *testing.T) {
	first := Registration{
		State: StateConverting, ReadBytes: 812_000_000, TotalBytes: 2_100_000_000, At: now,
	}
	assert.Equal(t, "Converting the CSV to Parquet: 38% (812 MB of 2.1 GB). The table appears when the conversion finishes.",
		first.Sentence(now))

	follow := first
	follow.Columns = []tablecsv.Column{{Name: "id", Type: "VARCHAR"}}
	assert.Contains(t, follow.Sentence(now), "reads the version before until the conversion finishes")

	failed := Registration{State: StateFailed, Error: "line 4: not a number"}
	assert.Equal(t, "The conversion to Parquet failed: line 4: not a number", failed.Sentence(now))
	failed.Columns = follow.Columns
	assert.Contains(t, failed.Sentence(now), "still reads the version before")

	assert.Empty(t, Registration{}.Sentence(now))
	assert.Equal(t, "started", Conversion{State: StateConverting}.Progress())
	assert.Equal(t, "100% (12 B of 10 B)", Conversion{ReadBytes: 12, TotalBytes: 10}.Progress())
}

func TestBytes(t *testing.T) {
	for n, want := range map[int64]string{
		999: "999 B", 1500: "1.5 kB", 12_000: "12 kB", 812_000_000: "812 MB", 2_100_000_000: "2.1 GB",
		61_000_000_000: "61.0 GB", 250_000_000_000: "250 GB",
	} {
		assert.Equal(t, want, Bytes(n), "%d", n)
	}
}

func TestOutcomeOf(t *testing.T) {
	reg := Registration{ID: "reg_1", Connection: "scratch", Catalog: "c", Schema: "s", Table: "t"}
	assert.Equal(t, FollowOutcome{RegistrationID: "reg_1", Table: "c.s.t", Connection: "scratch", Version: 3},
		OutcomeOf(reg, 3))
	assert.True(t, reg.Created(), "a record in no conversion state has its table")
	reg.State = StateFailed
	assert.False(t, reg.Created(), "one whose first conversion failed never had one")
	assert.Contains(t, FollowOutcome{Table: "c.s.t", Connection: "scratch", Version: 3, Converting: true}.Sentence(),
		"is being converted to read version 3")
}

func TestWhereARegistrationReads(t *testing.T) {
	assert.Equal(t, "a/b/", DirectoryOf("a/b/content.csv"))
	assert.Empty(t, DirectoryOf("content.csv"))
	assert.Equal(t, "s3://bucket/a/b/", LocationURI("bucket", "a/b/"))

	reg := Registration{Location: "s3://b/d/v1/", Catalog: "c", Schema: "s", Table: "t"}
	assert.Equal(t, "c.s.t", reg.QualifiedName())
	assert.Equal(t, "csv", reg.FormatOrDefault(), "a record from before formats reads as the CSV it was")
	assert.False(t, reg.IsStale("b", "d/v1/content.csv"))
	assert.True(t, reg.IsStale("b", "d/v2/content.csv"))
	assert.True(t, reg.IsStale("b", "content.csv"))
	converted := Registration{Location: "s3://b/d/v1/_tables/reg_1/", Format: "parquet"}
	assert.False(t, converted.IsStale("b", "d/v1/content.csv"), "a converted copy of the head is current")
	assert.Equal(t, "parquet", converted.FormatOrDefault())
	assert.False(t, Registration{SourceKind: KindWebhook}.IsStale("b", "x"))
}

func TestOutcomeSentences(t *testing.T) {
	base := FollowOutcome{Table: "c.s.t", Connection: "scratch", Version: 2}
	followed := base
	followed.Followed, followed.ColumnChanges = true, "added a"
	missing := base
	missing.Missing, missing.Reason = true, "dropped."
	pinned := base
	pinned.Pinned = true
	pinnedWhy := pinned
	pinnedWhy.Reason = "two versions share it."
	behind := base
	behind.Reason, behind.Repaired = "refused.", "Saved version 3."
	changed := base
	changed.Followed, changed.ColumnsChanged = true, true
	lines := Sentences([]FollowOutcome{followed, missing, pinned, pinnedWhy, behind, changed})
	assert.Contains(t, lines[0], "now reads version 2. Its columns changed with the file: added a.")
	assert.Contains(t, lines[1], "no longer exists")
	assert.Contains(t, lines[2], "is pinned to the version")
	assert.Contains(t, lines[3], "two versions share it.")
	assert.Contains(t, lines[4], "could not be moved to version 2: refused. It is behind the file until it is registered again. Saved version 3.")
	assert.Contains(t, lines[5], "Its columns changed with the file.")
	assert.Nil(t, Sentences(nil))

	var none *RepairReport
	assert.Empty(t, none.Summary())
	report := &RepairReport{
		RowsRepaired: 2, FromEncoding: "windows-1252", FromLineEndings: "CR",
		Version: 3, Followed: []FollowOutcome{followed},
	}
	assert.Contains(t, report.Summary(), "Saved version 3 of this file, which rewrote the CR line endings as newlines, put 2 rows back onto one line, and converted the text from windows-1252 to UTF-8.")
	assert.Contains(t, report.Summary(), "now reads version 2")
	assert.Equal(t, "put 1 row back onto one line", RepairSummary(tablecsv.NormalizeReport{RowsRepaired: 1}))
	assert.Equal(t, "rewrote it as a plain UTF-8 CSV", RepairSummary(tablecsv.NormalizeReport{}))
}
