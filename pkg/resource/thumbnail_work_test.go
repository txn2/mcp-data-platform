package resource

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strings"
	"testing"
	"time"

	sqlmock "github.com/DATA-DOG/go-sqlmock"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/thumbdue"
	"github.com/txn2/mcp-data-platform/internal/thumbtypes"
)

// The statements are held to PostgreSQL by the real-database suite and the SQL
// gate; what is held here is the Go around them.

var errWorkDB = errors.New("db down")

func workStore(t *testing.T, db *sql.DB) *postgresStore {
	t.Helper()
	s, ok := NewPostgresStore(db).(*postgresStore)
	if !ok {
		t.Fatal("NewPostgresStore is not the Postgres store")
	}
	return s
}

var resourceCols = []string{
	"id", "scope", "scope_id", "path", "filename", "display_name", "description",
	"mime_type", "size_bytes", "s3_key", "uri", "tags", "uploader_sub", "uploader_email",
	"created_at", "updated_at", "last_read_at",
	"thumbnail_s3_key", "thumbnail_dark_s3_key",
	"thumbnail_captured_at", "thumbnail_dark_captured_at", "thumbnail_renderer", "thumbnail_failure", "thumbnail_failed_at",
	"index_policy", "index_policy_explicit", "original_filename", "visible_from", "visible_until",
}

// claimCols is what the claim returns: a resource row and the attempts it
// has been charged.
var claimCols = append(append([]string{}, resourceCols...), "thumbnail_attempts")

func TestBuildThumbnailClaim_BindsWhatTheStatementNames(t *testing.T) {
	_, args := buildThumbnailClaim(1, 2*time.Minute, 4)
	if len(args) != 7 {
		t.Fatalf("bound %d values, the statement names $1..$7", len(args))
	}
	if args[0] != 120.0 || args[3] != 1 || args[5] != 4 {
		t.Errorf("lease, renderer and limit bound as %v, %v, %v", args[0], args[3], args[5])
	}
}

func TestClaimThumbnailWork_ReturnsTheClaimedResources(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	rows := sqlmock.NewRows(claimCols).
		AddRow(append(resourceRow("r1", "First"), 1)...).
		AddRow(append(resourceRow("r2", "Second"), 3)...)
	mock.ExpectQuery("UPDATE resources SET thumbnail_claimed_until = now\\(\\) \\+ make_interval\\(secs => \\$1\\),\\s+" +
		"thumbnail_due_at = now\\(\\) \\+ make_interval\\(secs => \\$1\\),\\s+" +
		"thumbnail_attempts = thumbnail_attempts \\+ 1").WillReturnRows(rows)

	got, err := workStore(t, db).ClaimThumbnailWork(context.Background(), 1, time.Minute, 4)
	if err != nil {
		t.Fatalf("ClaimThumbnailWork: %v", err)
	}
	if len(got) != 2 || got[0].ID != "r1" || got[1].ID != "r2" {
		t.Fatalf("claimed %+v", got)
	}
	if got[0].ThumbnailAttempts != 1 || got[1].ThumbnailAttempts != 3 {
		t.Errorf("attempts = %d, %d; the claim returns the count it charged", got[0].ThumbnailAttempts, got[1].ThumbnailAttempts)
	}

	// No room claims nothing and runs nothing.
	if got, err := workStore(t, db).ClaimThumbnailWork(context.Background(), 1, time.Minute, 0); err != nil || got != nil {
		t.Errorf("limit 0 = %v, %v", got, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

func TestClaimThumbnailWork_EachFailureIsReported(t *testing.T) {
	for _, tt := range []struct {
		name   string
		expect func(sqlmock.Sqlmock)
	}{
		{"the claim", func(m sqlmock.Sqlmock) {
			m.ExpectQuery("UPDATE resources").WillReturnError(errWorkDB)
		}},
		{"a row", func(m sqlmock.Sqlmock) {
			m.ExpectQuery("UPDATE resources").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("r1"))
		}},
		{"the cursor", func(m sqlmock.Sqlmock) {
			m.ExpectQuery("UPDATE resources").WillReturnRows(sqlmock.NewRows(claimCols).AddRow(append(resourceRow("r1", "First"), 1)...).RowError(0, errWorkDB))
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = db.Close() }()
			tt.expect(mock)
			if _, err := workStore(t, db).ClaimThumbnailWork(context.Background(), 1, time.Minute, 4); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

// A failure is recorded against the file as it stood and ends the lease.
func TestRecordThumbnailFailure(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	store := workStore(t, db)
	at := time.Now()

	mock.ExpectExec("UPDATE resources\\s+SET thumbnail_failure = \\$1, thumbnail_failed_at = \\$2, thumbnail_claimed_until = NULL,\\s+thumbnail_attempts = 0").
		WithArgs("the image could not be decoded", at, "r1").
		WillReturnResult(sqlmock.NewResult(0, 1))
	if err := store.RecordThumbnailFailure(context.Background(), "r1", "the image could not be decoded", at); err != nil {
		t.Fatalf("RecordThumbnailFailure: %v", err)
	}

	mock.ExpectExec("UPDATE resources").WillReturnResult(sqlmock.NewResult(0, 0))
	if err := store.RecordThumbnailFailure(context.Background(), "gone", "x", at); err == nil {
		t.Error("a resource that is not there must be an error")
	}

	mock.ExpectExec("UPDATE resources").WillReturnError(errWorkDB)
	if err := store.RecordThumbnailFailure(context.Background(), "r1", "x", at); err == nil {
		t.Error("a failed write must be reported")
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

// The source bound is per family: a scanned PDF passes the default bound in a
// couple of pages, and holding it to that would leave most real PDFs with an
// icon (#1794). The statement asks it as a CASE over the type, so one
// predicate covers both bounds and the raise reaches only the family that
// earned it.
func TestBuildThumbnailClaim_BoundsTheSourceSizePerFamily(t *testing.T) {
	stmt, args := buildThumbnailClaim(1, time.Minute, 4)
	want := thumbtypes.SourceLimitWhen("size_bytes", thumbdue.TypeIs("mime_type", "$3"))
	if !strings.Contains(stmt, want) {
		t.Errorf("the claim does not carry the per-family bound %q:\n%s", want, stmt)
	}
	large, err := pq.Array(thumbtypes.Patterns(thumbtypes.LargeSourceFamilies)).Value()
	if err != nil {
		t.Fatal(err)
	}
	valuer, ok := args[2].(driver.Valuer)
	if !ok {
		t.Fatalf("$3 is %T, want the large-source family patterns", args[2])
	}
	got, err := valuer.Value()
	if err != nil {
		t.Fatal(err)
	}
	if got != large {
		t.Errorf("$3 binds %v, want the large-source families %v", got, large)
	}
}

// TestHoldThumbnailWork holds #1868: ending a claim sets the hold and the
// attempts the file carries into the next claim; no hold and no attempts is
// the release after a drawn tile.
func TestHoldThumbnailWork(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	store := workStore(t, db)

	hold := `UPDATE resources\s+SET thumbnail_claimed_until = now\(\) \+ make_interval\(secs => \$1\),\s+` +
		`thumbnail_due_at = now\(\) \+ make_interval\(secs => \$1\),\s+` +
		`thumbnail_attempts = \$2\s+WHERE id = \$3`
	mock.ExpectExec(hold).WithArgs(240.0, 2, "r1").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(hold).WithArgs(0.0, 0, "r2").WillReturnResult(sqlmock.NewResult(0, 1))
	mock.ExpectExec(hold).WillReturnError(errWorkDB)
	if err := store.HoldThumbnailWork(context.Background(), "r1", 4*time.Minute, 2); err != nil {
		t.Fatalf("a held attempt: %v", err)
	}
	if err := store.HoldThumbnailWork(context.Background(), "r2", 0, 0); err != nil {
		t.Fatalf("a release: %v", err)
	}
	if err := store.HoldThumbnailWork(context.Background(), "r3", time.Minute, 1); err == nil || !strings.Contains(err.Error(), "holding thumbnail work") {
		t.Errorf("a failed hold = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

// The clear takes due files owed nothing out of the due set (#2084): its
// predicate is the claim's owed rule negated, bound $1..$5, with the limit
// last, and it reports how many it cleared.
func TestClearThumbnailWork(t *testing.T) {
	stmt, args := buildThumbnailClear(1, 1000)
	if len(args) != 6 || args[2] != 1 || args[5] != 1000 {
		t.Fatalf("bound %v; want the owed values then the limit", args)
	}
	if !strings.Contains(stmt, "NOT COALESCE((") || !strings.Contains(stmt, "thumbnail_due_at <= now()") {
		t.Errorf("the clear does not read due rows the rule owes nothing:\n%s", stmt)
	}

	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	store := workStore(t, db)
	mock.ExpectExec("UPDATE resources SET thumbnail_due_at = NULL").WillReturnResult(sqlmock.NewResult(0, 3))
	mock.ExpectExec("UPDATE resources SET thumbnail_due_at = NULL").WillReturnError(errWorkDB)
	if n, err := store.ClearThumbnailWork(context.Background(), 1, 1000); err != nil || n != 3 {
		t.Errorf("ClearThumbnailWork = %d, %v", n, err)
	}
	if _, err := store.ClearThumbnailWork(context.Background(), 1, 1000); err == nil || !strings.Contains(err.Error(), "clearing thumbnail work") {
		t.Errorf("a failed clear = %v", err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}

// A sweep runs under the resources lock with the rule fingerprinted from the
// owed predicate; a new renderer generation is a different rule.
func TestSweepThumbnailWork(t *testing.T) {
	first, again, next := thumbnailRule(1), thumbnailRule(1), thumbnailRule(2)
	if first != again || first == next {
		t.Error("the rule fingerprint does not follow the renderer generation")
	}
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("pg_try_advisory_lock").WillReturnRows(sqlmock.NewRows([]string{"got"}).AddRow(false))
	if n, err := workStore(t, db).SweepThumbnailWork(context.Background(), 1); err != nil || n != 0 {
		t.Errorf("a sweep another replica holds = %d, %v", n, err)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Error(err)
	}
}
