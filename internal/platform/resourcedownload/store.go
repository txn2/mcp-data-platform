package resourcedownload

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// postgresUses records single downloads in resource_download_uses.
type postgresUses struct {
	DB *sql.DB
}

// NewUses is the record over db, nil (an empty Uses, so New hands out no
// links) without one.
func NewUses(db *sql.DB) Uses {
	if db == nil {
		return nil
	}
	return &postgresUses{DB: db}
}

// claim implements Uses: one statement records the download, so two
// downloads racing for one link cannot both have it. Rows long past their
// link's expiry are swept first.
func (u *postgresUses) claim(ctx context.Context, id, resourceID string, expires, now time.Time) (bool, error) {
	if _, err := u.DB.ExecContext(ctx, `DELETE FROM resource_download_uses WHERE expires_at < $1`,
		now.Add(-keptAfterExpiry).UTC()); err != nil {
		return false, fmt.Errorf("sweeping used download links: %w", err)
	}
	res, err := u.DB.ExecContext(ctx,
		`INSERT INTO resource_download_uses (link_id, resource_id, used_at, expires_at) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (link_id) DO NOTHING`, id, resourceID, now.UTC(), expires.UTC())
	if err != nil {
		return false, fmt.Errorf("recording a download: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("recording a download: %w", err)
	}
	return n == 1, nil
}

// postgresZipLinks keeps each zip link's files in resource_zip_links (#3089).
type postgresZipLinks struct {
	DB *sql.DB
}

// NewZipLinks is the zip links kept in db, nil (so MintZip mints none)
// without one.
func NewZipLinks(db *sql.DB) ZipLinks {
	if db == nil {
		return nil
	}
	return &postgresZipLinks{DB: db}
}

// save implements ZipLinks: rows whose link has expired are deleted first,
// so a row lives no longer than its link plus the time to the next mint.
func (z *postgresZipLinks) save(ctx context.Context, l zipLink, now time.Time) error {
	if _, err := z.DB.ExecContext(ctx, `DELETE FROM resource_zip_links WHERE expires_at <= $1`, now.UTC()); err != nil {
		return fmt.Errorf("sweeping expired zip links: %w", err)
	}
	files, err := json.Marshal(l.Files)
	if err != nil {
		return fmt.Errorf("encoding a zip link's files: %w", err)
	}
	if _, err := z.DB.ExecContext(ctx,
		`INSERT INTO resource_zip_links (id, name, minted_by, files, created_at, expires_at) VALUES ($1, $2, $3, $4, $5, $6)`,
		l.ID, l.Name, l.By, files, now.UTC(), l.Expires.UTC()); err != nil {
		return fmt.Errorf("recording a zip link: %w", err)
	}
	return nil
}

// load implements ZipLinks: the link id names, false when there is none or
// it has expired.
func (z *postgresZipLinks) load(ctx context.Context, id string, now time.Time) (zipLink, bool, error) {
	l := zipLink{ID: id}
	var files []byte
	err := z.DB.QueryRowContext(ctx,
		`SELECT name, files, expires_at FROM resource_zip_links WHERE id = $1 AND expires_at > $2`,
		id, now.UTC()).Scan(&l.Name, &files, &l.Expires)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return zipLink{}, false, nil
	case err != nil:
		return zipLink{}, false, fmt.Errorf("reading a zip link: %w", err)
	}
	if err := json.Unmarshal(files, &l.Files); err != nil {
		return zipLink{}, false, fmt.Errorf("reading a zip link's files: %w", err)
	}
	return l, true, nil
}
