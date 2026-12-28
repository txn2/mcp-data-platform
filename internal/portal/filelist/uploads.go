package filelist

import (
	"context"
	"database/sql"
	"slices"
	"time"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// Uploads is the list of the newest files in which what one person put into one
// folder within an hour is one row (#3670).
const Uploads = "uploads"

const (
	// oneUpload is how far apart the files of one upload are at most.
	oneUpload = time.Hour
	// newestAtOnce is how many files are read at a time to find the rows.
	newestAtOnce = 200
)

// Upload is the files that one row stands for.
type Upload struct {
	// Files is how many, the file of the row among them.
	Files int `json:"files" example:"42"`
}

// upload is a row of the list by upload: its newest file, and who changed what
// where. id alone is set for a file that is only shared with the caller, who is
// not told its folder.
type upload struct {
	id, by, scope, scopeID, path string
	at                           time.Time
	files                        int
}

// folder is whose files of which folder it holds.
func (u upload) folder() folderOf { return folderOf{u.by, u.scope, u.scopeID, u.path} }

type folderOf struct{ by, scope, scopeID, path string }

func checkUploads(in Asked) error {
	switch {
	case in.Sort != filterChanged || !in.Desc:
		return &listquery.RefusedError{Msg: "group=uploads needs sort=-changed"}
	case in.Page > 1:
		return &listquery.RefusedError{Msg: "group=uploads answers the first page alone"}
	}
	return nil
}

// uploads reads the newest rows, and whether others follow them.
func (s *Store) uploads(ctx context.Context, c Caller, p *prepared, out *Page) error {
	found, err := s.newest(ctx, p)
	if err != nil {
		return err
	}
	if found, out.Counts = listquery.Cut(found, p.req); len(found) == 0 {
		return nil
	}
	if err := s.countUploads(ctx, p, found); err != nil {
		return err
	}
	ids, sizes := make([]string, len(found)), map[string]int{}
	for i, u := range found {
		ids[i], sizes[u.id] = u.id, u.files
	}
	if out.Items, err = s.described(ctx, c, p, ids); err != nil {
		return err
	}
	for i := range out.Items {
		if n := sizes[out.Items[i].ID]; n > 1 {
			out.Items[i].Upload = &Upload{Files: n}
		}
	}
	return nil
}

// newest is the uploads of the page and one more. A round reads the newest
// files that belong to none found so far, so each round finds one at least, and
// an upload of any size is passed over by the next.
func (s *Store) newest(ctx context.Context, p *prepared) ([]upload, error) {
	var found []upload
	for len(found) <= p.req.PerPage {
		read, err := s.newestFiles(ctx, p, found)
		if err != nil {
			return nil, err
		}
		found = joined(found, read)
		if len(read) < newestAtOnce {
			break
		}
	}
	return found[:min(len(found), p.req.PerPage+1)], nil
}

// joined adds files, the newest first, to the uploads they belong to.
func joined(found, files []upload) []upload {
	last := map[folderOf]time.Time{}
	for _, f := range files {
		if f.scope == "" {
			found = append(found, f)
			continue
		}
		if at, ok := last[f.folder()]; ok && at.Sub(f.at) < oneUpload {
			continue
		}
		last[f.folder()] = f.at
		found = append(found, f)
	}
	return found
}

const ofUpload = "LOWER(" + changedBy + ") = u.changed_by AND resources.scope = u.scope AND COALESCE(resources.scope_id, '') = u.scope_id" +
	" AND resources.path = u.path AND resources.updated_at <= u.at AND resources.updated_at > u.at - INTERVAL '1 hour'"

// asTable is the uploads as a table u, in their order.
func asTable(of []upload) sq.Sqlizer {
	n := len(of)
	by, scope, scopeID, path, at := make([]string, n), make([]string, n), make([]string, n), make([]string, n), make([]string, n)
	for i, u := range of {
		by[i], scope[i], scopeID[i], path[i], at[i] = u.by, u.scope, u.scopeID, u.path, u.at.Format(time.RFC3339Nano)
	}
	return sq.Expr("unnest(?::text[], ?::text[], ?::text[], ?::text[], ?::timestamptz[]) WITH ORDINALITY u(changed_by, scope, scope_id, path, at, place)",
		pq.Array(by), pq.Array(scope), pq.Array(scopeID), pq.Array(path), pq.Array(at))
}

// newestFiles reads the newest files that belong to none of found.
func (s *Store) newestFiles(ctx context.Context, p *prepared, found []upload) ([]upload, error) {
	q, err := newestQuery(p, found)
	if err != nil {
		return nil, wrapped(err)
	}
	var out []upload
	err = p.list.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		var u upload
		var told bool
		if err := rows.Scan(&u.id, &u.by, &u.scope, &u.scopeID, &u.path, &u.at, &told); err != nil {
			return wrapped(err)
		}
		if !told {
			u = upload{id: u.id, at: u.at, files: 1}
		}
		out = append(out, u)
		return nil
	})
	return out, wrapped(err)
}

func newestQuery(p *prepared, found []upload) (sq.SelectBuilder, error) {
	req := p.req
	req.Page, req.PerPage = 1, newestAtOnce
	q, err := p.list.Rows(req, fileID, "LOWER("+changedBy+")", "resources.scope", "COALESCE(resources.scope_id, '')", "resources.path", updatedAt, "seen.library")
	if err != nil || len(found) == 0 {
		return q, wrapped(err)
	}
	alone := []string{} // and not nil, which would be NULL and match nothing
	for _, u := range found {
		if u.scope == "" {
			alone = append(alone, u.id)
		}
	}
	grouped := slices.DeleteFunc(slices.Clone(found), func(u upload) bool { return u.scope == "" })
	return q.Where(sq.Expr("NOT (resources.id = ANY(?::text[]))", pq.Array(alone))).
		Where(sq.Expr("NOT EXISTS (SELECT 1 FROM ? WHERE "+ofUpload+")", asTable(grouped))), nil
}

// countUploads counts the files of each upload that the list holds.
func (s *Store) countUploads(ctx context.Context, p *prepared, found []upload) error {
	q, err := countQuery(p, found)
	if err != nil {
		return wrapped(err)
	}
	return wrapped(p.list.Read(ctx, s.DB, q, func(rows *sql.Rows) error {
		var place, n int
		if err := rows.Scan(&place, &n); err != nil {
			return wrapped(err)
		}
		found[place-1].files = n
		return nil
	}))
}

func countQuery(p *prepared, found []upload) (sq.SelectBuilder, error) {
	mine, err := p.list.Items(p.req, sq.Expr("1"))
	if err != nil {
		return mine, wrapped(err)
	}
	// Those only shared with the caller are counted already.
	mine = mine.Where(ofUpload).Where("seen.library")
	return statement("u.place").Column(sq.ConcatExpr("(SELECT count(*) FROM (", mine, ") f)")).
		From("(SELECT) one").JoinClause(sq.ConcatExpr("CROSS JOIN ", asTable(found))).Where("u.scope <> ''"), nil
}
