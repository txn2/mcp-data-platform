package autopage

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"strings"
	"time"

	sq "github.com/Masterminds/squirrel"
	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/automation/autolist"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// File is one thing the automation wrote.
type File struct {
	// Kind and ID are what it is, for its link.
	Kind string `json:"kind" example:"asset" enums:"asset,resource,collection"`
	ID   string `json:"id" example:"7d0f4a63-9d5e-1f2a-3b4c-5d6e5b1c4e2a"`
	// Name and Owner are empty for one that was deleted for good.
	Name  string `json:"name" example:"Sales by store.csv"`
	Owner string `json:"owner" example:"jane@example.com"`
	// ContentType is the type of its content, for its picture.
	ContentType string `json:"content_type,omitempty" example:"text/csv"`
	Deleted     bool   `json:"deleted,omitempty"`
	// Others is that it belongs to somebody else than the caller.
	Others bool `json:"others,omitempty"`
	// Created is that the automation made it, and did not only write to it.
	Created   bool      `json:"created"`
	FirstAt   time.Time `json:"first_at"`
	WrittenAt time.Time `json:"written_at"`
	Times     int       `json:"times" example:"41"`
	Version   int       `json:"version,omitempty" example:"41"`
}

// FileList is a page of files.
type FileList struct {
	Items []File `json:"items"`
	listquery.Counts
}

// The values of the filter kind that are not a kind.
const (
	filesOfOthers = "others"
	filesDeleted  = "deleted"
)

const filesFrom = `content_producers p
	LEFT JOIN portal_assets a ON p.target_kind = 'asset' AND a.id = p.target_id
	LEFT JOIN resources r ON p.target_kind = 'resource' AND r.id = p.target_id
	LEFT JOIN portal_collections c ON p.target_kind = 'collection' AND c.id = p.target_id`

const (
	fileName  = "COALESCE(a.name, r.display_name, c.name, '')"
	fileOwner = "COALESCE(a.owner_email, r.uploader_email, c.owner_email, '')"
	fileGone  = "(COALESCE(a.id, r.id, c.id) IS NULL OR COALESCE(a.deleted_at, r.deleted_at, c.deleted_at) IS NOT NULL)"
)

func filesQuery(au *automation, c *autolist.Caller) listquery.SQL {
	others := sq.Expr("NOT "+fileGone+" AND lower("+fileOwner+") <> lower(?)", c.Email)
	return listquery.SQL{
		From:  filesFrom,
		Reach: sq.Eq{"p.producer_kind": "script", "p.producer_id": au.id},
		Search: func(text string) sq.Sqlizer {
			return listquery.Owned(text, []listquery.Owner{{Address: fileOwner}}, fileName)
		},
		Named: []string{fileName},
		Filters: map[string]listquery.Filter{
			"kind": {Fixed: []string{"asset", "resource", "collection", filesOfOthers, filesDeleted}, Match: func(v []string) (sq.Sqlizer, error) {
				or := sq.Or{}
				for _, kind := range v {
					switch kind {
					case filesOfOthers:
						or = append(or, others)
					case filesDeleted:
						or = append(or, sq.Expr(fileGone))
					case "asset", "resource", "collection":
						or = append(or, sq.Expr("NOT "+fileGone+" AND p.target_kind = ?", kind))
					default:
						return nil, &listquery.RefusedError{Msg: "kind is asset, resource, collection, others or deleted"}
					}
				}
				return or, nil
			}},
		},
		Sorts:   map[string]string{"written": "p.last_write_at", "name": "lower(" + fileName + ")", "times": "p.write_count"},
		Default: "p.last_write_at DESC", Tie: "p.target_id",
	}
}

func (a *api) filesOf(ctx context.Context, au *automation, c *autolist.Caller, req listquery.Request) (*FileList, error) {
	list := filesQuery(au, c)
	out := &FileList{Items: []File{}}
	g, ctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { out.Counts, err = list.Count(ctx, a.DB, req); return err })
	g.Go(func() error {
		q, err := list.Rows(req, "p.target_kind", "p.target_id", fileName, fileOwner, "COALESCE(a.content_type, r.mime_type, '')", fileGone,
			"p.created", "p.first_write_at", "p.last_write_at", "p.write_count", "p.last_version")
		if err != nil {
			return fmt.Errorf("asking for the files: %w", err)
		}
		return list.Read(ctx, a.DB, q, func(rows *sql.Rows) error {
			var f File
			if err := rows.Scan(&f.Kind, &f.ID, &f.Name, &f.Owner, &f.ContentType, &f.Deleted, &f.Created, &f.FirstAt, &f.WrittenAt, &f.Times, &f.Version); err != nil {
				return fmt.Errorf("a file: %w", err)
			}
			f.FirstAt, f.WrittenAt = f.FirstAt.UTC(), f.WrittenAt.UTC()
			f.Others = !f.Deleted && !strings.EqualFold(f.Owner, c.Email)
			out.Items = append(out.Items, f)
			return nil
		})
	})
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("listing the files: %w", err)
	}
	return out, nil
}

// files answers a page of what the automation wrote.
//
// @Summary      List the files an automation wrote
// @Description  A page of the assets, resources and collections the automation made or wrote to, for its owner and administrators; anyone else is answered 404. q searches the name and the owner. f.kind (asset, resource, collection, others: files of somebody else, deleted), repeatable. sort: written (the order without one is the newest first), name, times, with - for descending.
// @Tags         Scripts
// @Produce      json
// @Param        id        path   string  true   "Script ID"
// @Param        q         query  string  false  "Search words"
// @Param        sort      query  string  false  "Order, such as name"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Items on a page (50, at most 200)"
// @Success      200  {object}  FileList
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/scripts/{id}/files/list [get]
func (a *api) files(w http.ResponseWriter, r *http.Request) {
	au, c, ok := a.find(w, r)
	if !ok {
		return
	}
	if !au.mine {
		httpjson.WriteError(w, http.StatusNotFound, "script not found")
		return
	}
	req, err := listquery.Read(r, filesQuery(au, c).Fields())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	out, err := a.filesOf(r.Context(), au, c, req)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}
