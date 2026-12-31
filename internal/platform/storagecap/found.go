package storagecap

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/capacity"
)

// UnreadView is a place that could not be read, with what it held last.
type UnreadView struct {
	Store string `json:"store" example:"seaweedfs"`
	Kind  string `json:"kind" example:"seaweedfs"`
	Name  string `json:"name" example:"SeaweedFS cluster"`
	// Why is no_answer for a file storage that did not answer, and not_reporting
	// for a server that sent no numbers.
	Why        string    `json:"why" example:"no_answer" enums:"no_answer,not_reporting"`
	UsedBytes  int64     `json:"used_bytes"`
	TotalBytes *int64    `json:"total_bytes"`
	At         time.Time `json:"at"`
}

// unread adds the places a report could not read, from their last samples.
func unread(r *Report, history map[string][]Point) {
	r.Unread = []UnreadView{}
	if points := history[KindSeaweedFS]; r.SeaweedFS != nil && r.SeaweedFS.Error != "" && len(points) > 0 {
		last := points[len(points)-1]
		r.Unread = append(r.Unread, UnreadView{
			Store: KindSeaweedFS, Kind: KindSeaweedFS, Name: "SeaweedFS cluster", Why: "no_answer",
			UsedBytes: last.Used, TotalBytes: last.Total, At: last.At,
		})
	}
	for _, sp := range r.Spools {
		if sp.Reporting || sp.FsTotal == nil || sp.FsFree == nil {
			continue
		}
		r.Unread = append(r.Unread, UnreadView{
			Store: KindSpool + ":" + sp.Replica, Kind: KindSpool, Name: "Webhook spool on " + sp.Replica, Why: "not_reporting",
			UsedBytes: *sp.FsTotal - *sp.FsFree, TotalBytes: positive(*sp.FsTotal), At: sp.UpdatedAt,
		})
	}
}

// addFound adds to each bucket and purpose what the last listing found there.
func (s *Service) addFound(ctx context.Context, r *Report) error {
	rows, err := s.d.DB.QueryContext(ctx, `SELECT bucket, purpose, unused, missing FROM storage_findings`)
	if err != nil {
		return fmt.Errorf("reading what the listing found: %w", err)
	}
	defer func() { _ = rows.Close() }()
	type found struct{ unused, missing int64 }
	by := map[[2]string]*found{}
	for rows.Next() {
		var key [2]string
		one := &found{}
		if err := rows.Scan(&key[0], &key[1], &one.unused, &one.missing); err != nil {
			return fmt.Errorf("reading what the listing found: %w", err)
		}
		by[key] = one
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading what the listing found: %w", err)
	}
	for i := range r.Buckets {
		b := &r.Buckets[i]
		if one := by[[2]string{b.Bucket, b.Purpose}]; one != nil {
			b.Unused, b.Missing = &one.unused, &one.missing
		}
	}
	return nil
}

// HistoryByDay is a store's last sample of each day in a zone, oldest first.
func (s *Service) HistoryByDay(ctx context.Context, store string, days int, zone *time.Location) ([]Point, error) {
	points, err := s.History(ctx, store, days)
	if err != nil {
		return nil, err
	}
	out := points[:0]
	last := ""
	for _, p := range points {
		if on := p.At.In(zone).Format(time.DateOnly); on == last {
			out[len(out)-1] = p
		} else {
			out, last = append(out, p), on
		}
	}
	return out, nil
}

// File is a file nothing uses, or an entry whose file is gone.
type File struct {
	Key string `json:"key" example:"artifacts/3f9a1000/content.html"`
	// Bytes and SavedAt are of a file nothing uses.
	Bytes   int64      `json:"bytes,omitempty" example:"4200900"`
	SavedAt *time.Time `json:"saved_at,omitempty"`
	// Entry is what the file belonged to, for an entry without its file.
	Entry *Entry `json:"entry,omitempty"`
}

// Entry is what a missing file belongs to.
type Entry struct {
	Kind string `json:"kind" example:"asset" enums:"asset,resource,collection,automation,site,table,map"`
	ID   string `json:"id" example:"ast_01"`
	Name string `json:"name" example:"Returns by region"`
	// Part is the content itself, an earlier version, a preview picture, or the
	// converted copy of a table.
	Part string `json:"part" example:"content" enums:"content,version,picture,copy"`
	// Version is the number of an earlier version.
	Version int       `json:"version,omitempty" example:"3"`
	SavedAt time.Time `json:"saved_at"`
	// InTrash is an entry that was deleted and can still be put back.
	InTrash bool `json:"in_trash,omitempty"`
}

// Files are the files of one list.
type Files struct {
	Items []File `json:"items"`
	listquery.Counts
	// Counted is how many the last listing counted. More than 1,000 are not
	// all kept, so Counted can be larger than All.
	Counted int64 `json:"counted" example:"1204"`
	// CountedAt is missing when the files were never counted.
	CountedAt *time.Time `json:"counted_at,omitempty"`
}

// The two lists of files.
const (
	Unused  = "unused"
	Missing = "missing"
)

// FileFields are the sorts of the lists.
func FileFields() listquery.Fields { return fileList("").Fields() }

func fileList(of string) listquery.Memory[File] {
	byName := func(a, b File) int { return cmp.Or(strings.Compare(name(a), name(b)), strings.Compare(a.Key, b.Key)) }
	bySize := func(a, b File) int { return cmp.Compare(a.Bytes, b.Bytes) }
	first := byName
	if of == Unused {
		first = func(a, b File) int { return cmp.Or(bySize(b, a), strings.Compare(a.Key, b.Key)) }
	}
	text := func(f File) []string {
		if f.Entry != nil {
			return []string{f.Entry.Name}
		}
		return []string{f.Key}
	}
	return listquery.Memory[File]{
		Text: text, Name: text,
		Sorts: map[string]func(a, b File) int{
			"name": byName, "size": bySize,
			"at": func(a, b File) int { return saved(a).Compare(saved(b)) },
		},
		Default: first,
	}
}

func name(f File) string {
	if f.Entry != nil {
		return strings.ToLower(f.Entry.Name)
	}
	return f.Key
}

func saved(f File) time.Time {
	switch {
	case f.Entry != nil:
		return f.Entry.SavedAt
	case f.SavedAt != nil:
		return *f.SavedAt
	}
	return time.Time{}
}

// Files are the files nothing uses, or the entries without their file, of one
// bucket and purpose, as the last listing found them. An entry that was
// deleted since, or has another file now, is left out.
func (s *Service) Files(ctx context.Context, of, bucket, purpose string, req listquery.Request) (Files, error) {
	kept, out, err := s.keptFiles(ctx, of, bucket, purpose)
	if err != nil {
		return Files{}, err
	}
	files := make([]File, 0, len(kept))
	if of == Unused {
		for _, f := range kept {
			files = append(files, File{Key: f.Key, Bytes: f.Bytes, SavedAt: f.Saved})
		}
	} else if files, err = s.entries(ctx, bucket, kept); err != nil {
		return Files{}, err
	}
	out.Items, out.Counts = fileList(of).Of(files, req)
	return out, nil
}

func (s *Service) keptFiles(ctx context.Context, of, bucket, purpose string) ([]capacity.FoundFile, Files, error) {
	var out Files
	var doc []byte
	var at sql.NullTime
	err := s.d.DB.QueryRowContext(ctx, `SELECT CASE WHEN $1 THEN unused_files ELSE missing_files END,
		CASE WHEN $1 THEN unused ELSE missing END, (SELECT finished_at FROM storage_scans WHERE id = 1)
		FROM storage_findings WHERE bucket = $2 AND purpose = $3`, of == Unused, bucket, purpose).Scan(&doc, &out.Counted, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, out, nil
	}
	if err != nil {
		return nil, out, fmt.Errorf("reading the files of a bucket: %w", err)
	}
	if at.Valid {
		out.CountedAt = new(at.Time.UTC())
	}
	var kept []capacity.FoundFile
	if err := json.Unmarshal(doc, &kept); err != nil {
		return nil, out, fmt.Errorf("reading the files of a bucket: %w", err)
	}
	return kept, out, nil
}

// entriesQuery names what each key belongs to. It reads the columns that
// capacity compares a listing with; a key can be named by an entry and by one
// of its versions, and then the entry is the answer.
const entriesQuery = `SELECT DISTINCT ON (key) key, kind, id, name, part, version, at, trash FROM (
SELECT 1 AS rank, s3_key AS key, 'asset' AS kind, id, name, 'content' AS part, 0 AS version, updated_at AS at, deleted_at IS NOT NULL AS trash
  FROM portal_assets WHERE s3_bucket IN ('', $2) AND s3_key = ANY($1)
UNION ALL SELECT 2, k, 'asset', id, name, 'picture', 0, updated_at, deleted_at IS NOT NULL
  FROM portal_assets, LATERAL (VALUES (thumbnail_s3_key), (thumbnail_dark_s3_key)) AS t(k) WHERE s3_bucket IN ('', $2) AND k = ANY($1)
UNION ALL SELECT 3, v.s3_key, 'asset', a.id, a.name, 'version', v.version, v.created_at, a.deleted_at IS NOT NULL
  FROM portal_asset_versions v JOIN portal_assets a ON a.id = v.asset_id WHERE COALESCE(v.s3_bucket, '') IN ('', $2) AND v.s3_key = ANY($1)
UNION ALL SELECT 2, thumbnail_s3_key, 'collection', id, name, 'picture', 0, updated_at, deleted_at IS NOT NULL
  FROM portal_collections WHERE thumbnail_s3_key = ANY($1)
UNION ALL SELECT 2, t.s3_key, 'automation', s.id::text, s.name, 'picture', 0, t.updated_at, FALSE
  FROM script_tiles t JOIN scripts s ON s.id = t.script_id WHERE t.s3_key = ANY($1)
UNION ALL SELECT 2, t.tile_key, 'site', s.id, s.name, 'picture', 0, COALESCE(t.drawn_at, s.created_at), FALSE
  FROM site_tiles t JOIN sites s ON s.id = t.site_id WHERE t.tile_key = ANY($1)
UNION ALL SELECT 3, t.tile_key, 'site', s.id, s.name, 'picture', t.release_number, t.drawn_at, FALSE
  FROM site_release_pictures t JOIN sites s ON s.id = t.site_id WHERE t.tile_key = ANY($1)
UNION ALL SELECT 1, converted_key, 'table', id, table_name, 'copy', 0, COALESCE(conversion_at, registered_at), FALSE
  FROM table_registrations WHERE converted_key = ANY($1)
UNION ALL SELECT 1, s3_key, 'resource', id, display_name, 'content', 0, updated_at, deleted_at IS NOT NULL
  FROM resources WHERE s3_key = ANY($1)
UNION ALL SELECT 2, k, 'resource', id, display_name, 'picture', 0, updated_at, deleted_at IS NOT NULL
  FROM resources, LATERAL (VALUES (thumbnail_s3_key), (thumbnail_dark_s3_key)) AS t(k) WHERE k = ANY($1)
UNION ALL SELECT 3, v.s3_key, 'resource', r.id, r.display_name, 'version', v.version, v.created_at, r.deleted_at IS NOT NULL
  FROM resource_versions v JOIN resources r ON r.id = v.resource_id WHERE v.s3_key = ANY($1)
UNION ALL SELECT 1, archive_key, 'map', id, name, 'content', 0, COALESCE(archive_ready_at, created_at), FALSE
  FROM map_regions WHERE COALESCE(archive_bucket, '') IN ('', $2) AND archive_key = ANY($1)
) AS named ORDER BY key, rank, version DESC`

func (s *Service) entries(ctx context.Context, bucket string, kept []capacity.FoundFile) ([]File, error) {
	if len(kept) == 0 {
		return []File{}, nil
	}
	keys := make([]string, 0, len(kept))
	for _, f := range kept {
		keys = append(keys, f.Key)
	}
	rows, err := s.d.DB.QueryContext(ctx, entriesQuery, pq.Array(keys), bucket)
	if err != nil {
		return nil, fmt.Errorf("reading the entries without their file: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := []File{}
	for rows.Next() {
		f, e := File{}, &Entry{}
		if err := rows.Scan(&f.Key, &e.Kind, &e.ID, &e.Name, &e.Part, &e.Version, &e.SavedAt, &e.InTrash); err != nil {
			return nil, fmt.Errorf("reading the entries without their file: %w", err)
		}
		f.Entry = e
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the entries without their file: %w", err)
	}
	return out, nil
}
