package ownership

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// Kind is what changes hands.
type Kind string

// What an administrator can give to someone else.
const (
	Asset      Kind = "asset"
	Collection Kind = "collection"
)

// scriptPrefix starts the id of a managed script that owns what its runs
// made. A run finds its output by that id, so on an asset it stays and the
// address moves, which is what a person is matched on.
const scriptPrefix = "script:"

// Person is a new owner.
type Person struct{ Email, Subject string }

// ErrNobody is for an address that cannot own anything here.
var ErrNobody = errors.New("choose a person who has signed in at least once and still has access")

// statements are the ones that differ by kind.
type statements struct{ hold, give, share, mine string }

const (
	liveShare = `NOT ps.revoked AND (ps.expires_at IS NULL OR ps.expires_at > NOW())`
	// givenShare is one that does not end with a link somebody signed in on.
	givenShare = liveShare + ` AND ps.origin <> 'public_link_login'`
)

var perKind = map[Kind]statements{
	Asset: {
		hold: `SELECT a.owner_id, a.owner_email, ` + "%s" + ` FROM portal_assets a WHERE a.id = $1 AND a.deleted_at IS NULL FOR UPDATE OF a`,
		give: `UPDATE portal_assets SET owner_id = $2, owner_email = $3, updated_by = $4, updated_at = NOW() WHERE id = $1`,
		share: `INSERT INTO portal_shares (id, asset_id, token, created_by, shared_with_email, permission)
			SELECT $1, $2, $3, $4, $5, 'viewer' WHERE NOT EXISTS (SELECT 1 FROM portal_shares ps
				WHERE ps.asset_id = $2 AND LOWER(ps.shared_with_email) = LOWER($5) AND ` + givenShare + `)`,
		mine: `UPDATE portal_shares ps SET revoked = TRUE, revoked_at = NOW(), revoked_by = $4
			WHERE ps.asset_id = $1 AND (LOWER(ps.shared_with_email) = LOWER($2) OR ps.shared_with_user_id = $3) AND ` + liveShare + ` RETURNING ps.id`,
	},
	Collection: {
		hold: `SELECT a.owner_id, a.owner_email, ` + "%s" + ` FROM portal_collections a WHERE a.id = $1 AND a.deleted_at IS NULL FOR UPDATE OF a`,
		give: `UPDATE portal_collections SET owner_id = $2, owner_email = $3, updated_by = $4, updated_at = NOW() WHERE id = $1`,
		share: `INSERT INTO portal_shares (id, collection_id, token, created_by, shared_with_email, permission)
			SELECT $1, $2, $3, $4, $5, 'viewer' WHERE NOT EXISTS (SELECT 1 FROM portal_shares ps
				WHERE ps.collection_id = $2 AND LOWER(ps.shared_with_email) = LOWER($5) AND ` + givenShare + `)`,
		mine: `UPDATE portal_shares ps SET revoked = TRUE, revoked_at = NOW(), revoked_by = $4
			WHERE ps.collection_id = $1 AND (LOWER(ps.shared_with_email) = LOWER($2) OR ps.shared_with_user_id = $3) AND ` + liveShare + ` RETURNING ps.id`,
	},
}

// insideSQL is the live assets of a collection that its new owner neither owns
// nor was given.
const insideSQL = `SELECT DISTINCT a.id FROM portal_collection_sections cs JOIN portal_collection_items ci ON ci.section_id = cs.id
	JOIN portal_assets a ON a.id = ci.asset_id AND a.deleted_at IS NULL
	WHERE cs.collection_id = $1 AND LOWER(a.owner_email) <> LOWER($2) AND a.owner_id <> $3
	AND NOT EXISTS (SELECT 1 FROM portal_shares ps WHERE ps.asset_id = a.id
		AND (LOWER(ps.shared_with_email) = LOWER($2) OR ps.shared_with_user_id = $3) AND ` + givenShare + `)`

// moved is what a change of owner replaced, as it is taken back.
type moved struct {
	ID      string   `json:"id"`
	OwnerID string   `json:"owner_id"`
	Email   string   `json:"owner_email"`
	NewID   string   `json:"new_id"`
	To      string   `json:"to"`
	Made    []string `json:"made"`
	Ended   []string `json:"ended"`
	// state is what the earlier owner is.
	state string
}

// giving is a change of owner under way.
type giving struct {
	tx   *sql.Tx
	kind Kind
	to   Person
	by   string
}

// Service gives assets and collections to someone else.
type Service struct {
	DB    *sql.DB
	Steps *undo.Steps
	// External reports whether an address is an external person's, who can
	// view what is shared with them and own nothing.
	External func(ctx context.Context, email string) bool
}

func undoKind(k Kind) string { return "owner." + string(k) }

// Register makes a change of owner one that can be taken
// back by whoever passes door.
func (s *Service) Register(door undo.Door) {
	for _, k := range []Kind{Asset, Collection} {
		s.Steps.Register(undoKind(k), door, undo.TheirOwn, func(ctx context.Context, by, _ string, before json.RawMessage) error {
			return s.restore(ctx, k, by, before)
		})
	}
}

// Find is the person with this address, or another address of theirs, who can
// own something.
func (s *Service) Find(ctx context.Context, email string) (Person, error) {
	var p Person
	err := s.DB.QueryRowContext(ctx, `SELECT u.email, si.subject FROM users u JOIN identity_subjects si ON si.address = u.email
		WHERE NOT u.no_access AND (u.email = $1 OR u.email IN (SELECT al.email FROM user_aliases al WHERE al.alias = $1))
		ORDER BY u.email <> $1 LIMIT 1`, strings.ToLower(strings.TrimSpace(email))).Scan(&p.Email, &p.Subject)
	if errors.Is(err, sql.ErrNoRows) {
		return Person{}, ErrNobody
	}
	if err != nil {
		return Person{}, fmt.Errorf("reading the new owner: %w", err)
	}
	if strings.HasPrefix(p.Subject, keyPrefix) || s.External != nil && s.External(ctx, p.Email) {
		return Person{}, ErrNobody
	}
	return p, nil
}

// Change gives each item of in to a person. The present owner stays able to
// open it when in keeps their access, unless they have left or are an API key.
// The result says what became of each, and the ticket takes the change back.
func (s *Service) Change(ctx context.Context, kind Kind, in Request, to Person, by string) (bulkroute.Result, *undo.Ticket, error) {
	out := bulkroute.Result{Action: "owner", Requested: len(in.IDs), Applied: []string{}, Skipped: []bulkroute.Skipped{}}
	var back []moved
	for _, id := range in.IDs {
		m, refused, err := s.one(ctx, giving{kind: kind, to: to, by: by}, id, in.keeps())
		switch {
		case err != nil && ctx.Err() != nil:
			return out, nil, fmt.Errorf("changing the owner: %w", ctx.Err())
		case err != nil:
			slog.ErrorContext(ctx, "changing an owner failed", "error", logsan.SanitizeForLog(err.Error()))
			out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: id, Reason: "the owner could not be changed; try again"})
		case refused != "":
			out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: id, Reason: refused})
		default:
			out.Applied, back = append(out.Applied, id), append(back, m)
		}
	}
	if len(back) == 0 {
		return out, nil, nil
	}
	t, err := s.Steps.Keep(ctx, s.DB, undo.Step{Kind: undoKind(kind), Subject: back[0].ID, By: by, Before: back})
	if err != nil {
		// The items have their owner by now, so this is no failure of the change.
		slog.WarnContext(ctx, "a change of owner cannot be undone", "error", logsan.SanitizeForLog(err.Error()))
	}
	return out, t, nil
}

// one gives one item to a person in a transaction of its own.
func (s *Service) one(ctx context.Context, g giving, id string, keep bool) (m moved, refused string, err error) {
	if g.tx, err = s.DB.BeginTx(ctx, nil); err != nil {
		return m, "", fmt.Errorf("beginning a change of owner: %w", err)
	}
	defer func() { _ = g.tx.Rollback() }()
	if m, refused, err = g.give(ctx, id); err != nil || refused != "" {
		return m, refused, err
	}
	if err := g.shares(ctx, &m, keep); err != nil {
		return m, "", err
	}
	if err := g.tx.Commit(); err != nil {
		return m, "", fmt.Errorf("saving a change of owner: %w", err)
	}
	return m, "", nil
}

// give holds the item and makes the person its owner, or says why not.
func (g giving) give(ctx context.Context, id string) (m moved, refused string, err error) {
	m = moved{ID: id, To: g.to.Email, NewID: g.to.Subject}
	err = g.tx.QueryRowContext(ctx, fmt.Sprintf(perKind[g.kind].hold, State("a")), id).Scan(&m.OwnerID, &m.Email, &m.state)
	if errors.Is(err, sql.ErrNoRows) {
		return m, "the item no longer exists", nil
	}
	if err != nil {
		return m, "", fmt.Errorf("reading an owner: %w", err)
	}
	if strings.EqualFold(m.Email, g.to.Email) || m.OwnerID == g.to.Subject {
		return m, "already has this owner", nil
	}
	if g.kind == Asset && strings.HasPrefix(m.OwnerID, scriptPrefix) {
		m.NewID = m.OwnerID
	}
	if _, err := g.tx.ExecContext(ctx, perKind[g.kind].give, id, m.NewID, g.to.Email, g.by); err != nil {
		if clashes(err) {
			return m, "the new owner already has an asset with the same key", nil
		}
		return m, "", fmt.Errorf("changing an owner: %w", err)
	}
	return m, "", nil
}

// clashes reports whether an item has the key of another one of its new owner.
func clashes(err error) bool {
	pg, ok := errors.AsType[*pq.Error](err)
	return ok && pg.Code.Name() == "unique_violation"
}

// shares ends the new owner's own shares, keeps the earlier owner's way in when
// asked, and lets the new owner of a collection view what it holds.
func (g giving) shares(ctx context.Context, m *moved, keep bool) (err error) {
	if m.Ended, err = texts(ctx, g.tx, perKind[g.kind].mine, m.ID, g.to.Email, g.to.Subject, g.by); err != nil {
		return err
	}
	if keep && m.state == SignsIn && m.Email != "" {
		if err := g.share(ctx, m, g.kind, m.ID, m.Email); err != nil {
			return err
		}
	}
	if g.kind == Collection {
		return g.inside(ctx, m)
	}
	return nil
}

// inside lets the new owner of a collection view what it holds. The assets
// keep their owners.
func (g giving) inside(ctx context.Context, m *moved) error {
	assets, err := texts(ctx, g.tx, insideSQL, m.ID, g.to.Email, g.to.Subject)
	if err != nil {
		return err
	}
	for _, asset := range assets {
		if err := g.share(ctx, m, Asset, asset, g.to.Email); err != nil {
			return err
		}
	}
	return nil
}

// share lets a person view an item, and notes the share in m when it is new.
func (g giving) share(ctx context.Context, m *moved, kind Kind, item, with string) error {
	id := uuid.NewString()
	res, err := g.tx.ExecContext(ctx, perKind[kind].share, id, item, uuid.NewString()+uuid.NewString(), g.by, with)
	if err != nil {
		return fmt.Errorf("sharing after a change of owner: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n > 0 {
		m.Made = append(m.Made, id)
	}
	return nil
}

// texts runs a statement that answers one text a row.
func texts(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("reading shares: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, fmt.Errorf("reading shares: %w", err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading shares: %w", err)
	}
	return out, nil
}

// restore gives each item back to its earlier owner, with the shares as they
// were. An item with another owner by now stays as it is, and so does one whose
// earlier owner has another under its key since; the answer counts them.
func (s *Service) restore(ctx context.Context, kind Kind, by string, before json.RawMessage) error {
	var items []moved
	if err := json.Unmarshal(before, &items); err != nil {
		return fmt.Errorf("reading the earlier owners: %w", err)
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("giving items back: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	done := 0
	slices.SortFunc(items, func(a, b moved) int { return strings.Compare(a.ID, b.ID) })
	for _, m := range items {
		given, err := back(ctx, tx, kind, m, by)
		if err != nil {
			return err
		}
		if given {
			done++
		}
	}
	if done == 0 {
		return undo.ErrChanged
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("giving items back: %w", err)
	}
	if left := len(items) - done; left > 0 {
		return &undo.PartError{Left: left}
	}
	return nil
}

// back gives one item back, unless it has another owner by now or its earlier
// owner has another under its key.
func back(ctx context.Context, tx *sql.Tx, kind Kind, m moved, by string) (bool, error) {
	if stands, err := m.stands(ctx, tx, kind); err != nil || !stands {
		return false, err
	}
	if given, err := m.giveBack(ctx, tx, kind, by); err != nil || !given {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM portal_shares WHERE id = ANY($1)`, pq.Array(m.Made)); err != nil {
		return false, fmt.Errorf("ending shares again: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE portal_shares SET revoked = FALSE, revoked_at = NULL, revoked_by = '' WHERE id = ANY($1)`, pq.Array(m.Ended)); err != nil {
		return false, fmt.Errorf("bringing shares back: %w", err)
	}
	return true, nil
}

// stands holds the item and reports whether it still has the owner it was given.
func (m *moved) stands(ctx context.Context, tx *sql.Tx, kind Kind) (bool, error) {
	var id, email, state string
	err := tx.QueryRowContext(ctx, fmt.Sprintf(perKind[kind].hold, State("a")), m.ID).Scan(&id, &email, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("reading an owner: %w", err)
	}
	return id == m.NewID && email == m.To, nil
}

// giveBack makes the earlier owner the owner again, unless they have another
// item under its key.
func (m *moved) giveBack(ctx context.Context, tx *sql.Tx, kind Kind, by string) (bool, error) {
	if _, err := tx.ExecContext(ctx, "SAVEPOINT item"); err != nil {
		return false, fmt.Errorf("giving an item back: %w", err)
	}
	_, err := tx.ExecContext(ctx, perKind[kind].give, m.ID, m.OwnerID, m.Email, by)
	if clashes(err) {
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT item"); err != nil {
			return false, fmt.Errorf("leaving an item as it is: %w", err)
		}
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("giving an item back: %w", err)
	}
	return true, nil
}
