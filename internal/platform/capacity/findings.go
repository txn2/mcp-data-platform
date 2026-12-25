package capacity

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/pkg/portal/s3adapter"
)

// KeptFiles is how many files of each kind are kept for one bucket and purpose.
const KeptFiles = 1000

// FoundFile is a file that nothing uses, or the key of one that is gone, which
// has no size and no time. Only administrators read it: a key holds the ids of
// an owner and an asset, so it is in no log, label or error.
type FoundFile struct {
	Key   string     `json:"key"`
	Bytes int64      `json:"bytes,omitempty"`
	Saved *time.Time `json:"saved_at,omitempty"`
}

// finding is what one listing found for one bucket and purpose.
type finding struct {
	Bucket       string      `json:"bucket"`
	Purpose      string      `json:"purpose"`
	Unused       int64       `json:"unused"`
	Missing      int64       `json:"missing"`
	UnusedFiles  []FoundFile `json:"unused_files"`
	MissingFiles []FoundFile `json:"missing_files"`
}

// findings are by bucket and purpose.
type findings map[usageKey]*finding

func (f findings) of(bucket, purpose string) *finding {
	k := usageKey{bucket, purpose}
	if f[k] == nil {
		f[k] = &finding{Bucket: bucket, Purpose: purpose, UnusedFiles: []FoundFile{}, MissingFiles: []FoundFile{}}
	}
	return f[k]
}

func (f findings) addUnused(bucket, purpose string, o s3adapter.WalkedObject) {
	one := f.of(bucket, purpose)
	one.Unused++
	if len(one.UnusedFiles) == KeptFiles {
		return
	}
	file := FoundFile{Key: o.Key, Bytes: o.Size}
	if !o.LastModified.IsZero() {
		file.Saved = new(o.LastModified.UTC())
	}
	one.UnusedFiles = append(one.UnusedFiles, file)
}

func (f findings) addMissing(bucket, purpose, key string) {
	one := f.of(bucket, purpose)
	one.Missing++
	if len(one.MissingFiles) < KeptFiles {
		one.MissingFiles = append(one.MissingFiles, FoundFile{Key: key})
	}
}

// deleted takes the files a reclaim deleted out again.
func (f findings) deleted(gone map[usageKey]map[string]bool) {
	for k, keys := range gone {
		one := f.of(k.bucket, k.purpose)
		one.Unused = max(one.Unused-int64(len(keys)), 0)
		one.UnusedFiles = slices.DeleteFunc(one.UnusedFiles, func(file FoundFile) bool { return keys[file.Key] })
	}
}

const (
	dropFindingsQuery = `DELETE FROM storage_findings`
	setFindingsQuery  = `INSERT INTO storage_findings (bucket, purpose, unused, missing, unused_files, missing_files)
SELECT bucket, purpose, unused, missing, unused_files, missing_files
FROM jsonb_to_recordset($1::jsonb) AS x(bucket text, purpose text, unused bigint, missing bigint, unused_files jsonb, missing_files jsonb)`
)

// saveFindings replaces what the last listing found. Everything it counted has
// a row, with zeros when it found nothing, so that a missing row reads as not
// counted.
func (r ScanResult) saveFindings(ctx context.Context, tx *sql.Tx) error {
	all := findings{}
	maps.Copy(all, r.found)
	for k := range r.Usage {
		if slices.Contains(reconciled, k.purpose) {
			all.of(k.bucket, k.purpose)
		}
	}
	all.deleted(r.reclaimedKeys)
	rows := make([]*finding, 0, len(all))
	for _, one := range all {
		rows = append(rows, one)
	}
	doc, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("writing what the listing found: %w", err)
	}
	if _, err := tx.ExecContext(ctx, dropFindingsQuery); err != nil {
		return fmt.Errorf("replacing what the listing found: %w", err)
	}
	if _, err := tx.ExecContext(ctx, setFindingsQuery, string(doc)); err != nil {
		return fmt.Errorf("saving what the listing found: %w", err)
	}
	return nil
}
