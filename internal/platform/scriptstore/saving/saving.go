// Package saving is what a save of an automation reads before it writes: the
// version the change began from, and what the store keeps about the code.
package saving

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptindex"
	"github.com/txn2/mcp-data-platform/internal/testreport"
	"github.com/txn2/mcp-data-platform/pkg/indexjobs"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// TextHash is the hash of the text search reads of a script.
func TextHash(sc *script.Script) []byte { return indexjobs.TextHash(scriptindex.Corpus(sc)) }

// TestsColumn is a version's test report as the tests column stores it: NULL
// when the save carried none.
func TestsColumn(r *testreport.Report) (sql.NullString, error) {
	if r == nil {
		return sql.NullString{}, nil
	}
	b, err := json.Marshal(r)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("marshal version tests: %w", err)
	}
	return sql.NullString{String: string(b), Valid: true}, nil
}

// CheckBase refuses a save made from an older version than now has, naming who
// saved in between (#3406, #3419). A save that names none is not checked.
func CheckBase(ctx context.Context, tx *sql.Tx, now *script.Script) error {
	if _, asked := basedon.Version(ctx); !asked {
		return nil
	}
	var by sql.NullString
	var at sql.NullTime
	err := tx.QueryRowContext(ctx, `SELECT author, created_at FROM script_versions WHERE script_id = $1 ORDER BY version DESC LIMIT 1`, now.ID).Scan(&by, &at)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("reading who saved last: %w", err)
	}
	if err := basedon.Check(ctx, strconv.Itoa(now.Version), by.String, at.Time); err != nil {
		return fmt.Errorf("saving the script: %w", err)
	}
	return nil
}
