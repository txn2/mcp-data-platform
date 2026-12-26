//nolint:revive // max-public-structs: one cohesive record of a catalog's vendor knowledge (its settings and source, each import's change and report, the items it made and the vendor automations), not a heap of unrelated types.
package apiknowledge

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// ErrNotFound is a catalog with no knowledge URL, or a template or change
// that does not exist.
var ErrNotFound = errors.New("not found")

// Results a check records.
const (
	ResultUnchanged = "unchanged"
	ResultApplied   = "applied"
	ResultHeld      = "held"
	ResultFailed    = "failed"
	ResultUntrusted = "untrusted"
)

// Item statuses.
const (
	StatusServing = "serving"
	StatusHeld    = "held"
	StatusSkipped = "skipped"
)

// Automation kinds.
const (
	KindTemplate = "template"
	KindLibrary  = "library"
)

// Source is where a catalog's archive is and how its last check went. URL
// is the knowledge URL as written; nothing outside the admin catalog routes
// reads it.
type Source struct {
	Catalog       string     `json:"catalog"`
	URL           string     `json:"-"`
	Hold          bool       `json:"hold"`
	Interval      int        `json:"refresh_interval_seconds"`
	ETag          string     `json:"-"`
	Vendor        string     `json:"vendor"`
	Entry         string     `json:"entry"`
	NextCheckAt   *time.Time `json:"next_check_at,omitempty"`
	LastCheckedAt *time.Time `json:"last_checked_at,omitempty"`
	LastResult    string     `json:"last_result"`
	LastError     string     `json:"last_error,omitempty"`
	LastAppliedAt *time.Time `json:"last_applied_at,omitempty"`
	UpdatedBy     string     `json:"updated_by"`
	UpdatedAt     time.Time  `json:"updated_at"`
}

// Item is what the last import made of one page or automation.
type Item struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// Change is one update of a catalog's archive and what became of it.
type Change struct {
	ID        string     `json:"id"`
	Catalog   string     `json:"catalog"`
	Status    string     `json:"status"`
	Trigger   string     `json:"trigger"`
	Report    Report     `json:"report"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	DecidedBy string     `json:"decided_by,omitempty"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	// Held and HeldETag are a pending update's archive and the ETag it was
	// fetched with, read by Pending alone and never served.
	Held     *Archive `json:"-"`
	HeldETag string   `json:"-"`
}

// Report is what an update changes: each page and automation added,
// changed or removed, and the items held or skipped.
type Report struct {
	Pages       []ItemChange `json:"pages"`
	Automations []ItemChange `json:"automations"`
	Held        []Finding    `json:"held"`
	Skipped     []Finding    `json:"skipped"`
	First       bool         `json:"first,omitempty"`
}

// ItemChange is one page or automation an update adds, changes or removes.
// Before and After are a page's bodies, for the diff a held update shows.
type ItemChange struct {
	Name string `json:"name"`
	// Title is a page's, empty for one of an update before #3459.
	Title string `json:"title,omitempty"`
	// Kind is an automation's: template or library. Empty for a page.
	Kind    string `json:"kind,omitempty"`
	Change  string `json:"change"`
	Version int    `json:"version,omitempty"`
	From    int    `json:"from,omitempty"`
	Before  string `json:"before,omitempty"`
	After   string `json:"after,omitempty"`
}

// Empty reports whether the update changes nothing.
func (r Report) Empty() bool { return len(r.Pages) == 0 && len(r.Automations) == 0 }

// VendorAutomation is one version of a vendor's template or library.
type VendorAutomation struct {
	Catalog     string            `json:"catalog"`
	Name        string            `json:"name"`
	Version     int               `json:"version"`
	Kind        string            `json:"kind"`
	Description string            `json:"description"`
	Source      string            `json:"source,omitempty"`
	Params      []script.Param    `json:"params"`
	Recordings  map[string][]byte `json:"-"`
	Current     bool              `json:"current"`
	CreatedAt   time.Time         `json:"created_at"`
}

const (
	errRecording         = "recording the update: %w"
	errSavingAutomation  = "saving a vendor automation: %w"
	errReadingAutomation = "reading a vendor automation: %w"
)

// commit commits tx, naming what it was doing when it fails.
func commit(tx *sql.Tx, what string) error {
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("knowledge store, %s: %w", what, err)
	}
	return nil
}

// rowsDone is the error a finished row scan met, naming what it was reading.
func rowsDone(rows *sql.Rows, what string) error {
	if err := rows.Err(); err != nil {
		return fmt.Errorf("knowledge store, %s: %w", what, err)
	}
	return nil
}

// Store is the knowledge tables of migration 000278.
type Store struct{ DB *sql.DB }

const sourceColumns = `catalog_id, url, hold_changes, refresh_interval_seconds, etag, vendor_name, entry_slug,
	next_check_at, last_checked_at, last_result, last_error, last_applied_at, updated_by, updated_at`

func scanSource(row interface{ Scan(...any) error }) (*Source, error) {
	var s Source
	var checked, applied sql.NullTime
	if err := row.Scan(&s.Catalog, &s.URL, &s.Hold, &s.Interval, &s.ETag, &s.Vendor, &s.Entry,
		&s.NextCheckAt, &checked, &s.LastResult, &s.LastError, &applied, &s.UpdatedBy, &s.UpdatedAt); err != nil {
		return nil, fmt.Errorf("reading the knowledge settings: %w", err)
	}
	if checked.Valid {
		s.LastCheckedAt = &checked.Time
	}
	if applied.Valid {
		s.LastAppliedAt = &applied.Time
	}
	if s.Interval == 0 {
		s.NextCheckAt = nil
	}
	return &s, nil
}

// Get is the catalog's knowledge source, or ErrNotFound.
func (s *Store) Get(ctx context.Context, catalog string) (*Source, error) {
	src, err := scanSource(s.DB.QueryRowContext(ctx,
		`SELECT `+sourceColumns+` FROM api_catalog_knowledge WHERE catalog_id = $1`, catalog))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading the knowledge source: %w", err)
	}
	return src, nil
}

// Sources is every catalog with a knowledge URL.
func (s *Store) Sources(ctx context.Context) ([]Source, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+sourceColumns+` FROM api_catalog_knowledge ORDER BY catalog_id`)
	if err != nil {
		return nil, fmt.Errorf("listing knowledge sources: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	out := []Source{}
	for rows.Next() {
		src, err := scanSource(rows)
		if err != nil {
			return nil, fmt.Errorf("reading a knowledge source: %w", err)
		}
		out = append(out, *src)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("listing knowledge sources: %w", err)
	}
	return out, nil
}

// Settings is what an administrator sets on a catalog's knowledge. A nil
// URL keeps the one stored: the URL is written, never read back.
type Settings struct {
	URL      *string
	Hold     bool
	Interval int
}

// Put saves the catalog's knowledge settings. A changed URL forgets the
// stored ETag and makes the catalog due at once.
func (s *Store) Put(ctx context.Context, catalog string, set Settings, by string) error {
	const q = `INSERT INTO api_catalog_knowledge (catalog_id, url, hold_changes, refresh_interval_seconds, updated_by, next_check_at)
		VALUES ($1, COALESCE($2, ''), $3, $4, $5, NOW())
		ON CONFLICT (catalog_id) DO UPDATE SET
			url = COALESCE($2, api_catalog_knowledge.url),
			etag = CASE WHEN $2 IS NULL OR $2 = api_catalog_knowledge.url THEN api_catalog_knowledge.etag ELSE '' END,
			next_check_at = CASE WHEN $2 IS NOT NULL AND $2 <> api_catalog_knowledge.url THEN NOW()
				WHEN EXCLUDED.refresh_interval_seconds <> api_catalog_knowledge.refresh_interval_seconds
				THEN COALESCE(api_catalog_knowledge.last_checked_at + make_interval(secs => EXCLUDED.refresh_interval_seconds), NOW())
				ELSE api_catalog_knowledge.next_check_at END,
			hold_changes = $3, refresh_interval_seconds = $4, updated_by = $5, updated_at = NOW()`
	var url sql.NullString
	if set.URL != nil {
		url = sql.NullString{String: *set.URL, Valid: true}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("saving the knowledge settings: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := unchanged(ctx, tx, catalog); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, q, catalog, url, set.Hold, set.Interval, by); err != nil {
		return fmt.Errorf("saving the knowledge settings: %w", err)
	}
	return commit(tx, "saving the settings")
}

// Revision tells two states of the settings apart.
func (s Source) Revision() string { return strconv.FormatInt(s.UpdatedAt.UnixMicro(), 10) }

// unchanged refuses a change of settings somebody changed since the page was
// read, and keeps a second change out until tx is done (#3459).
func unchanged(ctx context.Context, tx *sql.Tx, catalog string) error {
	var was Source
	err := tx.QueryRowContext(ctx, `SELECT updated_by, updated_at FROM api_catalog_knowledge WHERE catalog_id = $1 FOR UPDATE`, catalog).
		Scan(&was.UpdatedBy, &was.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return basedon.Check(ctx, "", "", time.Time{})
	}
	if err != nil {
		return fmt.Errorf("reading the knowledge settings: %w", err)
	}
	return basedon.Check(ctx, was.Revision(), was.UpdatedBy, was.UpdatedAt)
}

// Update is one update of the catalog, or ErrNotFound.
func (s *Store) Update(ctx context.Context, catalog, id string) (*Change, error) {
	c, err := scanChange(s.DB.QueryRowContext(ctx, `SELECT `+changeColumns+` FROM api_catalog_knowledge_changes
		WHERE catalog_id = $1 AND id = $2`, catalog, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading an update: %w", err)
	}
	return c, nil
}

// Delete removes the catalog's knowledge URL with its items, held change and
// current automations; the versions a script loads are kept.
func (s *Store) Delete(ctx context.Context, catalog string) (bool, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, fmt.Errorf("removing the knowledge URL: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // commit below on success
	if err := unchanged(ctx, tx, catalog); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM api_catalog_knowledge WHERE catalog_id = $1`, catalog)
	if err != nil {
		return false, fmt.Errorf("removing the knowledge URL: %w", err)
	}
	for _, q := range []string{
		`DELETE FROM api_catalog_knowledge_items WHERE catalog_id = $1`,
		`UPDATE api_catalog_knowledge_changes SET status = 'discarded', pending = NULL WHERE catalog_id = $1 AND status = 'pending'`,
		`UPDATE vendor_automations SET current = FALSE WHERE catalog_id = $1 AND current`,
	} {
		if _, err := tx.ExecContext(ctx, q, catalog); err != nil {
			return false, fmt.Errorf("removing the knowledge URL: %w", err)
		}
	}
	n, _ := res.RowsAffected()
	return n > 0, commit(tx, "removing the knowledge settings")
}

// Due is every catalog whose next check is due.
func (s *Store) Due(ctx context.Context, now time.Time) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT catalog_id FROM api_catalog_knowledge
		WHERE refresh_interval_seconds > 0 AND (next_check_at IS NULL OR next_check_at <= $1) ORDER BY catalog_id`, now)
	if err != nil {
		return nil, fmt.Errorf("listing due knowledge checks: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("reading a due knowledge check: %w", err)
		}
		out = append(out, id)
	}
	return out, rowsDone(rows, "listing the catalogs due")
}

// Outcome is what one check records on the source.
type Outcome struct {
	Result  string
	Error   string
	ETag    *string
	Vendor  string
	Entry   string
	Applied bool
}

// Record writes a check's outcome and schedules the next one.
func (s *Store) Record(ctx context.Context, catalog string, o Outcome) error {
	const q = `UPDATE api_catalog_knowledge SET last_checked_at = NOW(), last_result = $2, last_error = $3,
		etag = COALESCE($4, etag),
		vendor_name = CASE WHEN $5 = '' THEN vendor_name ELSE $5 END,
		entry_slug = CASE WHEN $6 = '' THEN entry_slug ELSE $6 END,
		last_applied_at = CASE WHEN $7 THEN NOW() ELSE last_applied_at END,
		next_check_at = CASE WHEN refresh_interval_seconds > 0
			THEN NOW() + make_interval(secs => refresh_interval_seconds) END
		WHERE catalog_id = $1`
	var etag sql.NullString
	if o.ETag != nil {
		etag = sql.NullString{String: *o.ETag, Valid: true}
	}
	if _, err := s.DB.ExecContext(ctx, q, catalog, o.Result, o.Error, etag, o.Vendor, o.Entry, o.Applied); err != nil {
		return fmt.Errorf("recording the knowledge check: %w", err)
	}
	return nil
}

// ReplaceItems makes items the catalog's item list.
func (s *Store) ReplaceItems(ctx context.Context, catalog string, items []Item) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("saving the knowledge items: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // commit below on success
	if _, err := tx.ExecContext(ctx, `DELETE FROM api_catalog_knowledge_items WHERE catalog_id = $1`, catalog); err != nil {
		return fmt.Errorf("saving the knowledge items: %w", err)
	}
	for _, it := range items {
		if _, err := tx.ExecContext(ctx, `INSERT INTO api_catalog_knowledge_items (catalog_id, kind, name, status, reason)
			VALUES ($1, $2, $3, $4, $5)`, catalog, it.Kind, it.Name, it.Status, it.Reason); err != nil {
			return fmt.Errorf("saving the knowledge items: %w", err)
		}
	}
	return commit(tx, "recording the items")
}

// Items is the catalog's item list.
func (s *Store) Items(ctx context.Context, catalog string) ([]Item, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT kind, name, status, reason FROM api_catalog_knowledge_items
		WHERE catalog_id = $1 ORDER BY kind, name`, catalog)
	if err != nil {
		return nil, fmt.Errorf("listing the knowledge items: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	out := []Item{}
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.Kind, &it.Name, &it.Status, &it.Reason); err != nil {
			return nil, fmt.Errorf("reading a knowledge item: %w", err)
		}
		out = append(out, it)
	}
	return out, rowsDone(rows, "reading the items")
}

// AddChange records an update. A pending one carries the checked archive
// and supersedes the catalog's earlier pending update.
func (s *Store) AddChange(ctx context.Context, c Change, pending *Archive, etag string) (string, error) {
	report, err := json.Marshal(c.Report)
	if err != nil {
		return "", fmt.Errorf(errRecording, err)
	}
	var archive []byte
	if pending != nil {
		if archive, err = json.Marshal(pending); err != nil {
			return "", fmt.Errorf(errRecording, err)
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", fmt.Errorf(errRecording, err)
	}
	defer tx.Rollback() //nolint:errcheck // commit below on success
	if _, err := tx.ExecContext(ctx, `UPDATE api_catalog_knowledge_changes SET status = 'superseded', pending = NULL
		WHERE catalog_id = $1 AND status = 'pending'`, c.Catalog); err != nil {
		return "", fmt.Errorf(errRecording, err)
	}
	id := "kc_" + uuid.NewString()
	if _, err := tx.ExecContext(ctx, `INSERT INTO api_catalog_knowledge_changes
		(id, catalog_id, status, trigger_kind, report, pending, pending_etag, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		id, c.Catalog, c.Status, c.Trigger, report, nullJSON(archive), etag, c.CreatedBy); err != nil {
		return "", fmt.Errorf(errRecording, err)
	}
	return id, commit(tx, "recording the update")
}

func nullJSON(b []byte) any {
	if b == nil {
		return nil
	}
	return b
}

const changeColumns = `id, catalog_id, status, trigger_kind, report, created_by, created_at, decided_by, decided_at`

func scanChange(row interface{ Scan(...any) error }) (*Change, error) {
	var c Change
	var report []byte
	var decided sql.NullTime
	if err := row.Scan(&c.ID, &c.Catalog, &c.Status, &c.Trigger, &report, &c.CreatedBy, &c.CreatedAt,
		&c.DecidedBy, &decided); err != nil {
		return nil, fmt.Errorf("reading an update: %w", err)
	}
	if err := json.Unmarshal(report, &c.Report); err != nil {
		return nil, fmt.Errorf("reading the update's report: %w", err)
	}
	if decided.Valid {
		c.DecidedAt = &decided.Time
	}
	return &c, nil
}

// History is the catalog's updates, newest first.
func (s *Store) History(ctx context.Context, catalog string, limit int) ([]Change, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+changeColumns+` FROM api_catalog_knowledge_changes
		WHERE catalog_id = $1 ORDER BY created_at DESC LIMIT $2`, catalog, limit)
	if err != nil {
		return nil, fmt.Errorf("listing the knowledge history: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	out := []Change{}
	for rows.Next() {
		c, err := scanChange(rows)
		if err != nil {
			return nil, fmt.Errorf("reading a knowledge update: %w", err)
		}
		out = append(out, *c)
	}
	return out, rowsDone(rows, "reading the history")
}

// Pending is the catalog's update waiting for an administrator, with the
// archive it holds, or ErrNotFound.
func (s *Store) Pending(ctx context.Context, catalog string) (*Change, error) {
	return pending(s.DB.QueryRowContext(ctx, pendingSQL, catalog))
}

const pendingSQL = `SELECT ` + changeColumns + `, pending, pending_etag FROM api_catalog_knowledge_changes
		WHERE catalog_id = $1 AND status = 'pending'`

func pending(row *sql.Row) (*Change, error) {
	var archive []byte
	var etag string
	c, err := scanChange(scanTail{row: row, extra: []any{&archive, &etag}})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading the held update: %w", err)
	}
	var a Archive
	if err := json.Unmarshal(archive, &a); err != nil {
		return nil, fmt.Errorf("reading the held update: %w", err)
	}
	c.Held, c.HeldETag = &a, etag
	return c, nil
}

// scanTail scans a row's leading columns into what the caller passes and
// its trailing ones into extra.
type scanTail struct {
	row   interface{ Scan(...any) error }
	extra []any
}

// Scan scans the row into dest followed by extra; scanChange wraps its error.
func (t scanTail) Scan(dest ...any) error { return t.row.Scan(append(dest, t.extra...)...) }

// Decide marks the catalog's pending update applied or discarded by an
// administrator, once apply, which may be nil, has carried it out. change is
// the update they looked at: when another one waits, or none, it is refused
// with a StaleError; "" decides on the one that waits. The update is locked
// until apply is done, so that a second decision or a new update waits for it.
func (s *Store) Decide(ctx context.Context, catalog, change string, d Verdict, apply func(c *Change) error) error {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf(errDeciding, err)
	}
	defer func() { _ = tx.Rollback() }()
	c, err := pending(tx.QueryRowContext(ctx, pendingSQL+` FOR UPDATE`, catalog))
	other := errors.Is(err, ErrNotFound) || err == nil && c.ID != change
	if change != "" && other {
		return s.decided(ctx, catalog, change, c)
	}
	if err != nil {
		return err
	}
	if apply != nil {
		if err := apply(c); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE api_catalog_knowledge_changes SET status = $2, pending = NULL,
		decided_by = $3, decided_at = NOW() WHERE id = $1`, c.ID, d.Status, d.By); err != nil {
		return fmt.Errorf(errDeciding, err)
	}
	return commit(tx, "deciding the held update")
}

const errDeciding = "deciding the held update: %w"

// Verdict is what an administrator makes of an update.
type Verdict struct{ Status, By string }

// decided is why change no longer waits: who decided on it, and the update
// that waits now, nil for none.
func (s *Store) decided(ctx context.Context, catalog, change string, now *Change) error {
	was, err := s.Update(ctx, catalog, change)
	if err != nil {
		return err
	}
	stale := &basedon.StaleError{By: was.DecidedBy, Asked: change}
	if was.DecidedAt != nil {
		stale.At = *was.DecidedAt
	}
	if now != nil {
		stale.Current = now.ID
	}
	return stale
}

// SourceHash is the hash an automation's version is compared by.
func SourceHash(source string) string {
	sum := sha256.Sum256([]byte(source))
	return hex.EncodeToString(sum[:])
}

const automationColumns = `catalog_id, name, version, kind, description, source, params, recordings, current, created_at`

func scanAutomation(row interface{ Scan(...any) error }) (*VendorAutomation, error) {
	var a VendorAutomation
	var params, recs []byte
	if err := row.Scan(&a.Catalog, &a.Name, &a.Version, &a.Kind, &a.Description, &a.Source, &params, &recs,
		&a.Current, &a.CreatedAt); err != nil {
		return nil, fmt.Errorf("reading a vendor automation: %w", err)
	}
	if err := json.Unmarshal(params, &a.Params); err != nil {
		return nil, fmt.Errorf("reading an automation's parameters: %w", err)
	}
	if err := json.Unmarshal(recs, &a.Recordings); err != nil {
		return nil, fmt.Errorf("reading an automation's recordings: %w", err)
	}
	if a.Params == nil {
		a.Params = []script.Param{}
	}
	return &a, nil
}

// CurrentAutomations is the current version of each automation of the
// catalogs, by catalog then name.
func (s *Store) CurrentAutomations(ctx context.Context, catalogs []string) ([]VendorAutomation, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+automationColumns+` FROM vendor_automations
		WHERE current AND catalog_id = ANY($1) ORDER BY catalog_id, name`, pq.Array(catalogs))
	if err != nil {
		return nil, fmt.Errorf("listing vendor automations: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	out := []VendorAutomation{}
	for rows.Next() {
		a, err := scanAutomation(rows)
		if err != nil {
			return nil, fmt.Errorf(errReadingAutomation, err)
		}
		out = append(out, *a)
	}
	return out, rowsDone(rows, "reading vendor automations")
}

// Automation is one version of a vendor automation; version 0 is the
// current one.
func (s *Store) Automation(ctx context.Context, catalog, name string, version int) (*VendorAutomation, error) {
	var row *sql.Row
	if version > 0 {
		row = s.DB.QueryRowContext(ctx, `SELECT `+automationColumns+` FROM vendor_automations
			WHERE catalog_id = $1 AND name = $2 AND version = $3`, catalog, name, version)
	} else {
		row = s.DB.QueryRowContext(ctx, `SELECT `+automationColumns+` FROM vendor_automations
			WHERE catalog_id = $1 AND name = $2 AND current`, catalog, name)
	}
	a, err := scanAutomation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf(errReadingAutomation, err)
	}
	return a, nil
}

// PutAutomation makes a the catalog's current version of its name: the
// version it names when it is new, the current one untouched when its
// source is unchanged.
func (s *Store) PutAutomation(ctx context.Context, a VendorAutomation) error {
	params, err := json.Marshal(a.Params)
	if err != nil {
		return fmt.Errorf(errSavingAutomation, err)
	}
	recs, err := json.Marshal(a.Recordings)
	if err != nil {
		return fmt.Errorf(errSavingAutomation, err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf(errSavingAutomation, err)
	}
	defer tx.Rollback() //nolint:errcheck // commit below on success
	if _, err := tx.ExecContext(ctx, `UPDATE vendor_automations SET current = FALSE
		WHERE catalog_id = $1 AND name = $2 AND current AND version <> $3`, a.Catalog, a.Name, a.Version); err != nil {
		return fmt.Errorf(errSavingAutomation, err)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO vendor_automations
		(catalog_id, name, version, kind, description, source, source_hash, params, recordings, current)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, TRUE)
		ON CONFLICT (catalog_id, name, version) DO UPDATE SET current = TRUE, description = EXCLUDED.description,
			params = EXCLUDED.params, recordings = EXCLUDED.recordings`,
		a.Catalog, a.Name, a.Version, a.Kind, a.Description, a.Source, SourceHash(a.Source), params, recs); err != nil {
		return fmt.Errorf(errSavingAutomation, err)
	}
	return commit(tx, "saving a vendor automation")
}

// RetireAutomations takes the current version away from each of the
// catalog's automations not in kept; every version stays loadable.
func (s *Store) RetireAutomations(ctx context.Context, catalog string, kept []string) error {
	if _, err := s.DB.ExecContext(ctx, `UPDATE vendor_automations SET current = FALSE
		WHERE catalog_id = $1 AND current AND name <> ALL($2)`, catalog, pq.Array(kept)); err != nil {
		return fmt.Errorf("retiring vendor automations: %w", err)
	}
	return nil
}

// VersionHash is the source hash a version was published with, "" when it
// was not.
func (s *Store) VersionHash(ctx context.Context, catalog, name string, version int) (string, error) {
	var h string
	err := s.DB.QueryRowContext(ctx, `SELECT source_hash FROM vendor_automations
		WHERE catalog_id = $1 AND name = $2 AND version = $3`, catalog, name, version).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf(errReadingAutomation, err)
	}
	return h, nil
}

// LatestVersion is the highest version of the automation, 0 for none.
func (s *Store) LatestVersion(ctx context.Context, catalog, name string) (int, error) {
	var v sql.NullInt64
	if err := s.DB.QueryRowContext(ctx, `SELECT MAX(version) FROM vendor_automations
		WHERE catalog_id = $1 AND name = $2`, catalog, name).Scan(&v); err != nil {
		return 0, fmt.Errorf(errReadingAutomation, err)
	}
	return int(v.Int64), nil
}

// Loaders counts the scripts whose current source loads each version of
// the library, by version.
func (s *Store) Loaders(ctx context.Context, catalog, name string) (map[int]int, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT split_part(l, '@', 2)::int, COUNT(*)
		FROM scripts, unnest(library_loads) AS l
		WHERE split_part(l, '@', 1) = $1 GROUP BY 1`, catalog+"/"+name)
	if err != nil {
		return nil, fmt.Errorf("counting the scripts loading a vendor library: %w", err)
	}
	defer rows.Close() //nolint:errcheck // best-effort cleanup
	out := map[int]int{}
	for rows.Next() {
		var v, n int
		if err := rows.Scan(&v, &n); err != nil {
			return nil, fmt.Errorf("counting the scripts loading a vendor library: %w", err)
		}
		out[v] = n
	}
	return out, rowsDone(rows, "reading the loaders")
}
