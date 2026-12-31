package pages

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/basedon"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
)

// Where a page stands for the caller who opened its address.
const (
	StateLive = "live"
	// StateTrash is a deleted page that can still be brought back, and
	// StateHidden one that came with the portal or a vendor and was hidden.
	StateTrash  = "trash"
	StateHidden = "hidden"
	// StateClosed is a vendor's page for a caller who does not reach the
	// vendor's connection.
	StateClosed = "closed"
)

const (
	day = 24 * time.Hour
	// agesAfter is how long nobody changed a page, or said it is still right,
	// before its page asks whether it is.
	agesAfter = 365 * day
	// kindConfirmed is the undo of "It is still right".
	kindConfirmed = "knowledge_page_confirmed"
)

// Facts is what a page's own page says about it beside its text.
type Facts struct {
	State string `json:"state" example:"live"`
	ID    string `json:"id,omitempty" example:"kp_01HK7R8Z"`
	Title string `json:"title,omitempty" example:"How we count a sale"`
	// From and Vendor are as in the list.
	From   string `json:"from" example:"here"`
	Vendor string `json:"vendor,omitempty" example:"Vectorline"`
	// Version is what a change sends in If-Match.
	Version   int        `json:"version,omitempty" example:"7"`
	UpdatedAt *time.Time `json:"updated_at,omitempty"`
	UpdatedBy string     `json:"updated_by,omitempty" example:"lena@example.com"`
	// ConfirmedAt and ConfirmedBy are when a writer last said that the page is
	// still right, unless it was changed since.
	ConfirmedAt *time.Time `json:"confirmed_at,omitempty"`
	ConfirmedBy string     `json:"confirmed_by,omitempty" example:"lena@example.com"`
	// Old is a page nobody changed, or said is right, for a year.
	Old          bool `json:"old"`
	OpenFeedback int  `json:"open_feedback" example:"2"`
	// DeletedAt is when it was deleted or hidden, and PurgeAt when a deleted
	// page is removed for good.
	DeletedAt *time.Time `json:"deleted_at,omitempty"`
	PurgeAt   *time.Time `json:"purge_at,omitempty"`
	// MayEdit is whether the caller may change the text and say it is right,
	// and MayDelete whether they may delete or hide the page and bring it back.
	MayEdit   bool `json:"may_edit"`
	MayDelete bool `json:"may_delete"`
}

// found is a page as its address found it.
type found struct {
	Facts
	slug    string
	catalog string
	builtin bool
}

// Reader is who asks.
type Reader struct {
	Email string
	// Writer may write knowledge.
	Writer bool
}

var dollar = sq.StatementBuilder.PlaceholderFormat(sq.Dollar)

// ordinary leaves out epics and work items, and the pages that went with a
// project that was deleted.
const ordinary = "p." + knowledgepage.OrdinaryPages +
	" AND (p.project_id IS NULL OR EXISTS (SELECT 1 FROM projects j WHERE j.id = p.project_id))"

func (s *Store) read(ctx context.Context, who Reader, where, key string) (*found, error) {
	f := &found{}
	var confirmed, deleted sql.NullTime
	var updated time.Time
	var of string
	err := dollar.Select(columnID, "p.title", fromExpr, vendorExpr, "p.current_version", "p.updated_at",
		"CASE WHEN p.builtin THEN '' ELSE p.updated_by END", "p.confirmed_at", "p.confirmed_by", "p.deleted_at",
		feedbackExpr, "COALESCE(p.project_id, '')", "COALESCE(p.slug, '')", "COALESCE(p.vendor_catalog, '')", "p.builtin").
		From("portal_knowledge_pages p").Where(readable(ctx, ordinary)).Where(where, key).
		RunWith(s.DB).QueryRowContext(ctx).
		Scan(&f.ID, &f.Title, &f.From, &f.Vendor, &f.Version, &updated, &f.UpdatedBy, &confirmed, &f.ConfirmedBy, &deleted,
			&f.OpenFeedback, &of, &f.slug, &f.catalog, &f.builtin)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, knowledgepage.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading a knowledge page: %w", err)
	}
	f.MayDelete = who.Writer && knowledgepage.MayChange(ctx, of)
	f.MayEdit = f.MayDelete && !f.builtin
	f.State, f.UpdatedAt = StateLive, &updated
	last := f.confirmedSince(updated, confirmed)
	if deleted.Valid {
		// One of the portal's own that a release took away has no slug, and
		// does not come back.
		if f.builtin && f.slug == "" {
			return nil, knowledgepage.ErrNotFound
		}
		f.goneSince(deleted.Time, s.Retention)
		return f, nil
	}
	f.Old = !f.builtin && time.Since(last) > agesAfter
	return f, nil
}

// confirmedSince keeps a confirmation of the text as it is, and answers when
// somebody last changed or confirmed it.
func (f *found) confirmedSince(updated time.Time, confirmed sql.NullTime) time.Time {
	if confirmed.Valid && confirmed.Time.After(updated) {
		f.ConfirmedAt = &confirmed.Time
		return confirmed.Time
	}
	f.ConfirmedBy = ""
	return updated
}

func (f *found) goneSince(at time.Time, retention time.Duration) {
	f.State, f.DeletedAt = StateHidden, &at
	if !f.builtin {
		until := at.Add(retention)
		f.State, f.PurgeAt = StateTrash, &until
	}
}

const byID = "p.id = ?"

// opens reports whether the caller is answered: a deleted page is only for who
// may bring it back.
func (f *found) opens() bool { return f.DeletedAt == nil || f.MayDelete }

// Text reads one version of a page, of a deleted one for who may bring it back.
func (s *Store) Text(ctx context.Context, who Reader, id string, version int) (*knowledgepage.Version, error) {
	f, err := s.read(ctx, who, byID, id)
	if err != nil {
		return nil, err
	}
	if !f.opens() {
		return nil, knowledgepage.ErrNotFound
	}
	return s.Pages.GetVersion(ctx, id, version)
}

// Facts reads what the page at an address says about itself: the page with that
// id, deleted or not, else the live one with that slug, the order the page
// itself is opened in.
//
// A vendor's page the caller may not read is StateClosed, with the vendor's
// name, when it is asked for by its id: an id cannot be guessed, so the caller
// was given the address. A slug can be, and answers as not there, and so does
// every page of a project the caller does not see.
func (s *Store) Facts(ctx context.Context, who Reader, key string) (*Facts, error) {
	f, err := s.read(ctx, who, byID, key)
	if errors.Is(err, knowledgepage.ErrNotFound) {
		f, err = s.read(ctx, who, "p.deleted_at IS NULL AND p.slug = ?", key)
	}
	if errors.Is(err, knowledgepage.ErrNotFound) {
		return s.closed(ctx, key)
	}
	if err != nil {
		return nil, err
	}
	if !f.opens() {
		return nil, knowledgepage.ErrNotFound
	}
	return &f.Facts, nil
}

func (s *Store) closed(ctx context.Context, id string) (*Facts, error) {
	f := &Facts{State: StateClosed}
	err := s.DB.QueryRowContext(ctx, `SELECT `+fromExpr+`, `+vendorExpr+` FROM portal_knowledge_pages p
		WHERE p.id = $1 AND p.vendor_catalog IS NOT NULL AND p.deleted_at IS NULL`, id).Scan(&f.From, &f.Vendor)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, knowledgepage.ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("reading a knowledge page: %w", err)
	}
	return f, nil
}

// errNotAllowed is a change the caller may read the page of and not make.
var errNotAllowed = errors.New("you can read this page and not change it")

// changeable is a page the caller may change, in the state the change is for.
func (s *Store) changeable(ctx context.Context, who Reader, id string, deleted bool) (*found, error) {
	f, err := s.read(ctx, who, byID, id)
	switch {
	case err != nil:
		return nil, err
	case !f.MayDelete:
		return nil, errNotAllowed
	case (f.DeletedAt != nil) != deleted:
		return nil, knowledgepage.ErrNotFound
	}
	return f, nil
}

// confirming is the error of a page that could not be confirmed.
const confirming = "confirming a knowledge page: %w"

type confirmation struct {
	At *time.Time `json:"at"`
	By string     `json:"by"`
	// Set is when the change that is taken back was made.
	Set time.Time `json:"set"`
}

// Confirm notes that the caller says the page is still right, and answers the
// ticket that takes it back. The page itself is not changed by it. A caller
// who says which version they read (basedon) is refused when another one is
// current: nobody has said of that one that it is right.
func (s *Store) Confirm(ctx context.Context, steps *undo.Steps, who Reader, id string) (*undo.Ticket, error) {
	f, err := s.changeable(ctx, who, id, false)
	if err != nil {
		return nil, err
	}
	if !f.MayEdit {
		return nil, knowledgepage.ErrBuiltinReadOnly
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf(confirming, err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := asRead(ctx, tx, id); err != nil {
		return nil, err
	}
	var was confirmation
	err = tx.QueryRowContext(ctx, `
		UPDATE portal_knowledge_pages p SET confirmed_at = clock_timestamp(), confirmed_by = $2
		FROM (SELECT id, confirmed_at, confirmed_by FROM portal_knowledge_pages WHERE id = $1) was
		WHERE p.id = was.id RETURNING was.confirmed_at, was.confirmed_by, p.confirmed_at`, id, who.Email).Scan(&was.At, &was.By, &was.Set)
	if err != nil {
		return nil, fmt.Errorf(confirming, err)
	}
	ticket, err := steps.Keep(ctx, tx, undo.Step{Kind: kindConfirmed, Subject: id, By: who.Email, Before: was})
	if err != nil {
		return nil, fmt.Errorf(confirming, err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf(confirming, err)
	}
	return ticket, nil
}

// asRead keeps the page as it is until tx is done, and refuses when its text
// changed since the caller read it.
func asRead(ctx context.Context, tx *sql.Tx, id string) error {
	var version int
	var by string
	var at time.Time
	err := tx.QueryRowContext(ctx, `SELECT current_version, updated_by, updated_at FROM portal_knowledge_pages
		WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).Scan(&version, &by, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return knowledgepage.ErrNotFound
	}
	if err != nil {
		return fmt.Errorf(confirming, err)
	}
	if err := basedon.Check(ctx, strconv.Itoa(version), by, at); err != nil {
		return fmt.Errorf(confirming, err)
	}
	return nil
}

// unconfirm puts back what Confirm replaced.
func (s *Store) unconfirm(ctx context.Context, who Reader, id string, before json.RawMessage) error {
	var was confirmation
	if err := json.Unmarshal(before, &was); err != nil {
		return fmt.Errorf("reading what was confirmed: %w", err)
	}
	if _, err := s.changeable(ctx, who, id, false); err != nil {
		return undo.ErrChanged
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE portal_knowledge_pages SET confirmed_at = $2, confirmed_by = $3 WHERE id = $1 AND confirmed_at = $4`,
		id, was.At, was.By, was.Set)
	if err != nil {
		return fmt.Errorf("taking a confirmation back: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return undo.ErrChanged
	}
	return nil
}

// errReplaced is a hidden page whose place another page took.
var errReplaced = errors.New("this page cannot be restored because another page has replaced it")

// bringBack restores a deleted page, or shows a hidden one again. Its last
// change is dated by its last version, not by the restore. A deleted page whose
// slug was taken since comes back without it.
const bringBack = `UPDATE portal_knowledge_pages t SET deleted_at = NULL,
		slug = CASE WHEN taken.it THEN NULL ELSE t.slug END,
		updated_at = COALESCE((SELECT v.created_at FROM portal_knowledge_page_versions v WHERE v.page_id = t.id AND v.version = t.current_version), t.updated_at)
	FROM (SELECT EXISTS (SELECT 1 FROM portal_knowledge_pages l, portal_knowledge_pages m
		WHERE m.id = $1 AND l.slug = m.slug AND l.deleted_at IS NULL) AS it) taken
	WHERE t.id = $1 AND t.deleted_at IS NOT NULL AND NOT (t.builtin AND taken.it)`

// Restore brings a page back from Trash or from hiding, and reports whether it
// is one of the portal's own, whose text the running release then refreshes.
func (s *Store) Restore(ctx context.Context, who Reader, id string) (builtin bool, err error) {
	f, err := s.changeable(ctx, who, id, true)
	if err != nil {
		return false, err
	}
	res, err := s.DB.ExecContext(ctx, bringBack, id)
	if err != nil {
		return false, fmt.Errorf("restoring a knowledge page: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, errReplaced
	}
	return f.builtin && f.catalog == "", nil
}

// Deleted is a page in Trash, or a hidden one.
type Deleted struct {
	ID    string `json:"id" example:"kp_01HK7R8Z"`
	Title string `json:"title" example:"Prices in spring"`
	// Hidden is a page that came with the portal or a vendor: it is kept.
	Hidden    bool       `json:"hidden"`
	From      string     `json:"from" example:"here"`
	Vendor    string     `json:"vendor,omitempty" example:"Vectorline"`
	UpdatedBy string     `json:"updated_by" example:"lena@example.com"`
	DeletedAt time.Time  `json:"deleted_at"`
	PurgeAt   *time.Time `json:"purge_at,omitempty"`
	DaysLeft  *int       `json:"days_left,omitempty" example:"12"`
	// MayRestore is false for a page of a project the caller only reads.
	MayRestore bool `json:"may_restore"`
}

// DeletedPage is a page of the list of deleted and hidden pages.
type DeletedPage struct {
	Items []Deleted `json:"items"`
	listquery.Counts
	RetentionDays int `json:"retention_days" example:"30"`
}

func deletedList(ctx context.Context) listquery.SQL {
	return listquery.SQL{
		From:   "portal_knowledge_pages p",
		Reach:  readable(ctx, ordinary+" AND p.deleted_at IS NOT NULL AND (NOT p.builtin OR p.slug IS NOT NULL)"),
		Search: func(text string) sq.Sqlizer { return listquery.Contains(text, "p.title", "p.summary", "p.tags::text") },
		Named:  []string{"p.title"},
		Filters: map[string]listquery.Filter{
			filterFrom: {Column: fromExpr},
			"state":    {Column: "CASE WHEN p.builtin THEN 'hidden' ELSE 'trash' END"},
			"deleted":  {Time: "p.deleted_at"},
		},
		Sorts:   map[string]string{"title": "lower(p.title)", "deleted": "p.deleted_at", filterFrom: fromExpr},
		Default: "p.deleted_at DESC", Tie: columnID,
	}
}

// Trash lists the deleted and hidden pages the caller could read.
func (s *Store) Trash(ctx context.Context, req listquery.Request) (*DeletedPage, error) {
	l, out := deletedList(ctx), &DeletedPage{Items: []Deleted{}, RetentionDays: int(s.Retention / day)}
	q, err := l.Rows(req, columnID, "p.title", "p.builtin", fromExpr, vendorExpr,
		"CASE WHEN p.builtin THEN '' ELSE p.updated_by END", "p.deleted_at", "COALESCE(p.project_id, '')")
	if err != nil {
		return nil, wrapped(err)
	}
	if out.Counts, err = l.Count(ctx, s.DB, req); err != nil {
		return nil, wrapped(err)
	}
	err = l.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		var d Deleted
		var of string
		if err := rows.Scan(&d.ID, &d.Title, &d.Hidden, &d.From, &d.Vendor, &d.UpdatedBy, &d.DeletedAt, &of); err != nil {
			return wrapped(err)
		}
		if !d.Hidden {
			until := d.DeletedAt.Add(s.Retention)
			left := max(0, int((time.Until(until)+day-1)/day))
			d.PurgeAt, d.DaysLeft = &until, &left
		}
		d.MayRestore = knowledgepage.MayChange(ctx, of)
		out.Items = append(out.Items, d)
		return nil
	})
	if err != nil {
		return nil, wrapped(err)
	}
	return out, s.label(ctx, out.Filters)
}

// Saved is one version of a page in its list, without its text.
type Saved struct {
	Version   int       `json:"version" example:"6"`
	Title     string    `json:"title" example:"How we count a sale"`
	Note      string    `json:"change_summary" example:"Gift cards count when they are used"`
	By        string    `json:"created_by" example:"lena@example.com"`
	At        time.Time `json:"created_at"`
	Assistant bool      `json:"by_agent"`
	// Current is the version people read now.
	Current bool `json:"current"`
}

// Versions lists a page's versions, the newest first. A page the caller may
// not read has none and is not there.
func (s *Store) Versions(ctx context.Context, id string, limit, offset int) ([]Saved, int, error) {
	rows, err := dollar.Select("v.version", "v.title", "v.change_summary", "v.created_by", "v.created_at", "v.by_agent",
		"v.version = p.current_version", "COUNT(*) OVER ()").
		From("portal_knowledge_page_versions v JOIN portal_knowledge_pages p ON p.id = v.page_id").
		Where(readable(ctx, "p.deleted_at IS NULL")).Where("p.id = ?", id).
		OrderBy("v.version DESC").Suffix("LIMIT ? OFFSET ?", limit, offset).RunWith(s.DB).QueryContext(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("listing the versions of a page: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out, total := []Saved{}, 0
	for rows.Next() {
		var v Saved
		if err := rows.Scan(&v.Version, &v.Title, &v.Note, &v.By, &v.At, &v.Assistant, &v.Current, &total); err != nil {
			return nil, 0, fmt.Errorf("listing the versions of a page: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("listing the versions of a page: %w", err)
	}
	if len(out) == 0 && offset == 0 {
		return nil, 0, knowledgepage.ErrNotFound
	}
	return out, total, nil
}

// Similar is a page whose title is near one being typed.
type Similar struct {
	ID        string    `json:"id" example:"kp_01HK7R8Z"`
	Title     string    `json:"title" example:"How we count a sale"`
	Summary   string    `json:"summary" example:"When a sale counts, and when it does not."`
	UpdatedBy string    `json:"updated_by" example:"lena@example.com"`
	UpdatedAt time.Time `json:"updated_at"`
}

// similarAtMost is how many a title is compared with on the page.
const similarAtMost = 3

// Similar finds the pages the caller may read whose titles hold at least half
// of the words of title, the nearest first.
func (s *Store) Similar(ctx context.Context, title, except string) ([]Similar, error) {
	const words = "tsvector_to_array(to_tsvector('english', p.title))"
	const typed = "tsvector_to_array(to_tsvector('english', ?::text))"
	shared := "cardinality(ARRAY(SELECT unnest(" + words + ") INTERSECT SELECT unnest(" + typed + ")))"
	rows, err := dollar.Select(columnID, "p.title", "p.summary", "CASE WHEN p.builtin THEN '' ELSE p.updated_by END", "p.updated_at").
		From("portal_knowledge_pages p").Where(readable(ctx, livePages)).
		Where("p.id <> ?", except).
		Where(shared+" * 2 >= cardinality("+typed+") AND "+shared+" > 0", title, title, title).
		OrderByClause(shared+" DESC, length(p.title), p.id", title).Limit(similarAtMost).RunWith(s.DB).QueryContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("looking for pages with a title like it: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []Similar{}
	for rows.Next() {
		var p Similar
		if err := rows.Scan(&p.ID, &p.Title, &p.Summary, &p.UpdatedBy, &p.UpdatedAt); err != nil {
			return nil, fmt.Errorf("looking for pages with a title like it: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("looking for pages with a title like it: %w", err)
	}
	return out, nil
}
