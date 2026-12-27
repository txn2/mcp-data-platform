package filelist

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/itembulk"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// What can be done to several files, besides sharing, adding to a project and
// Trash.
const (
	ActionMove       = "move"
	ActionAddTags    = "add_tags"
	ActionRemoveTags = "remove_tags"
)

// file is where the routes of one file are, on the API agents and programs use.
const file = "/api/v1/resources/"

// BulkArgs is what an action needs.
type BulkArgs struct {
	itembulk.Args
	// Library and Path are where move puts the files.
	Library string `json:"library,omitempty" example:"persona:analyst"`
	Path    string `json:"path,omitempty" example:"reports/weekly"`
	// Tags are what add_tags adds and remove_tags takes away.
	Tags []string `json:"tags,omitempty" example:"weekly"`
}

// BulkRequest is an action on up to 500 files.
type BulkRequest struct {
	Action string   `json:"action" enums:"share,add_to_project,trash,move,add_tags,remove_tags" example:"move" validate:"required"`
	IDs    []string `json:"ids" validate:"required"`
	Args   BulkArgs `json:"args"`
}

type bulk struct {
	cfg Config
	// put takes back a move and a change of tags, which hold only while the
	// file is where and what the action made it; added takes back the rest.
	put, added bulkroute.Undoer
}

func newBulk(cfg Config) *bulk {
	b := &bulk{cfg: cfg, added: itembulk.Added(linkfilter.KindResource, base+"/bulk", cfg.Undo, cfg.Store.DB, cfg.Routes)}
	b.put = bulkroute.Undoer{Steps: cfg.Undo, DB: cfg.Store.DB, Kind: "bulk.resource", Path: base + "/bulk", Routes: cfg.Routes, Now: func(ctx context.Context, ids []string) (map[string]string, error) {
		return cfg.Store.pairs(ctx, whereSQL, pq.Array(ids))
	}}
	b.put.Register()
	return b
}

// whereSQL reads where files are and their tags, as an undo compares them.
const whereSQL = "SELECT id, jsonb_build_array(scope, scope_id, path, to_jsonb(tags))::text FROM resources WHERE deleted_at IS NULL AND id = ANY($1::text[])"

// serve handles POST /api/v1/portal/resources/bulk.
//
// @Summary      Change several files
// @Description  share, add_to_project, trash, move, add_tags or remove_tags for up to 500 files from any libraries, each as its own route would for the caller (#3349). args.shares names people and personas, who are sent no message; args.library and args.path are where move puts the files. applied and skipped say what became of each. undo.id takes the change back for ten minutes; Trash gives deleted files back.
// @Tags         Resources
// @Accept       json
// @Produce      json
// @Param        body  body  BulkRequest  true  "The action"
// @Success      200  {object}  itembulk.Done
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      401  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /portal/resources/bulk [post]
func (b *bulk) serve(w http.ResponseWriter, r *http.Request) {
	a := &api{cfg: b.cfg}
	c, ok := a.caller(w, r)
	if !ok {
		return
	}
	var in BulkRequest
	if err := httpjson.DecodeBody(w, r, &in, httpjson.MaxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	in.IDs = itembulk.Distinct(in.IDs)
	if len(in.IDs) == 0 || len(in.IDs) > bulkroute.MaxItems {
		httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("ids names from 1 to %d files", bulkroute.MaxItems))
		return
	}
	act, err := b.action(r.Context(), c, in)
	switch {
	case errors.Is(err, ErrNoLibrary):
		httpjson.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, errRead):
		refuse(w, r, err)
	case err != nil:
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
	default:
		httpjson.WriteJSON(w, http.StatusOK, b.run(r, in, act))
	}
}

// action is what is asked of each file, how an answer is taken back, and who
// takes it back.
type action struct {
	calls func(id string) []bulkroute.Call
	back  func(id string, done bulkroute.Call, answer []byte) []bulkroute.Call
	undo  bulkroute.Undoer
}

func noWayBack(string, bulkroute.Call, []byte) []bulkroute.Call { return nil }

// errRead is a failure to read, rather than a request that cannot be met.
var errRead = errors.New("reading the files")

func readFailed(err error) error { return fmt.Errorf("changing several files: %w: %w", errRead, err) }

func (b *bulk) action(ctx context.Context, c Caller, in BulkRequest) (action, error) {
	switch in.Action {
	case itembulk.ActionShare:
		return action{func(id string) []bulkroute.Call { return shareCalls(id, in.Args.Shares) }, itembulk.UnshareFile, b.added}, checkShares(in.Args.Shares)
	case itembulk.ActionAddToProject:
		if err := itembulk.CheckProjects(in.Args.ProjectIDs); err != nil {
			return action{}, err
		}
		links, err := itembulk.LinksOf(ctx, b.cfg.Store.DB, linkfilter.KindResource, in.IDs, in.Args.ProjectIDs)
		if err != nil {
			return action{}, readFailed(err)
		}
		return action{
			func(id string) []bulkroute.Call {
				return itembulk.Link(linkfilter.KindResource, id, in.Args.ProjectIDs)
			},
			func(id string, done bulkroute.Call, _ []byte) []bulkroute.Call {
				return links.Unlink(linkfilter.KindResource, id, in.Args.ProjectIDs, done)
			}, b.added,
		}, nil
	case itembulk.ActionTrash:
		return action{func(id string) []bulkroute.Call {
			return []bulkroute.Call{{Method: http.MethodDelete, Path: file + url.PathEscape(id)}}
		}, noWayBack, b.added}, nil
	case ActionMove, ActionAddTags, ActionRemoveTags:
		return b.patch(ctx, c, in)
	}
	return action{}, fmt.Errorf("unknown action %q: use share, add_to_project, trash, move, add_tags or remove_tags", in.Action)
}

func checkShares(all []itembulk.ShareSpec) error {
	for _, s := range all {
		if s.SharedWithUserID != "" {
			return errors.New("a file is shared with an address or a persona")
		}
	}
	return itembulk.CheckShares(all)
}

func shareCalls(id string, all []itembulk.ShareSpec) []bulkroute.Call {
	calls := make([]bulkroute.Call, len(all))
	for i, s := range all {
		calls[i] = bulkroute.Call{Method: http.MethodPost, Path: file + url.PathEscape(id) + "/shares", Body: map[string]any{
			"shared_with_email": s.SharedWithEmail, "shared_with_persona": s.SharedWithPersona, "permission": s.Permission, "notify": false,
		}}
	}
	return calls
}

// patch is a move or a change of tags, which goes through the update of a file.
func (b *bulk) patch(ctx context.Context, c Caller, in BulkRequest) (action, error) {
	var to map[string]any
	var err error
	if in.Action == ActionMove {
		to, err = b.target(ctx, c, in.Args)
	} else if in.Args.Tags = itembulk.Distinct(in.Args.Tags); len(in.Args.Tags) == 0 {
		err = errors.New(in.Action + " needs tags")
	}
	if err != nil {
		return action{}, err
	}
	was, err := b.cfg.Store.byID(ctx, c, in.IDs)
	if err != nil {
		return action{}, readFailed(err)
	}
	return action{
		calls: func(id string) []bulkroute.Call {
			f, ok := was[id]
			if !ok {
				return nil
			}
			body := to
			if body == nil {
				body = map[string]any{"tags": f.tags(in.Action, in.Args.Tags)}
			}
			return []bulkroute.Call{{Method: http.MethodPatch, Path: file + url.PathEscape(id), Body: body}}
		},
		back: func(id string, done bulkroute.Call, _ []byte) []bulkroute.Call {
			f := was[id]
			body := map[string]any{"tags": f.Tags}
			if in.Action == ActionMove {
				body = map[string]any{"scope": f.Scope, "scope_id": f.ScopeID, "path": f.Path}
			}
			return []bulkroute.Call{{Method: http.MethodPatch, Path: done.Path, Body: body}}
		},
		undo: b.put,
	}, nil
}

// target is where a move goes, as the update of a file takes it.
func (b *bulk) target(ctx context.Context, c Caller, to BulkArgs) (map[string]any, error) {
	path := strings.Trim(to.Path, "/")
	if err := libscope.CheckFilePath(path, resource.ValidatePath); err != nil {
		return nil, fmt.Errorf("move needs the path of a folder, or none for the top level: %w", err)
	}
	kind, id, _ := strings.Cut(to.Library, ":")
	switch to.Library {
	case Global:
		kind = string(resource.ScopeGlobal)
	case Mine:
		kind, id = string(resource.ScopeUser), c.own()[0]
	}
	lib := resource.ScopeFilter{Scope: resource.Scope(kind), ScopeID: id}
	if lib.Scope == resource.ScopeUser && to.Library != Mine {
		ids, err := idsOf(ctx, b.cfg.Store.DB, id)
		if err != nil {
			return nil, readFailed(err)
		}
		// Somebody who has signed in has their files under their id.
		if i := slices.IndexFunc(ids, func(one string) bool { return !strings.Contains(one, "@") }); i >= 0 {
			lib.ScopeID = ids[i]
		}
	}
	if resource.ValidateScope(lib.Scope, lib.ScopeID) != nil || !c.opens(lib) {
		return nil, ErrNoLibrary
	}
	return map[string]any{"scope": lib.Scope, "scope_id": lib.ScopeID, "path": path}, nil
}

// kept is a file as it was before an action.
type kept struct {
	Scope   string
	ScopeID string
	Path    string
	Tags    []string
}

func (k kept) tags(action string, named []string) []string {
	is := func(tag string) func(string) bool { return func(t string) bool { return strings.EqualFold(t, tag) } }
	out := slices.Clone(k.Tags)
	for _, tag := range named {
		switch {
		case action == ActionRemoveTags:
			out = slices.DeleteFunc(out, is(tag))
		case !slices.ContainsFunc(out, is(tag)):
			out = append(out, tag)
		}
	}
	return out
}

// among is where each file of ids that c can open is, with its tags.
func (c Caller) among(ids []string) sq.SelectBuilder {
	return statement(fileID, "resources.scope", "COALESCE(resources.scope_id, '')", "resources.path", "resources.tags").
		From(files).JoinClause(c.withShares()).Where(live).Where("resources.id = ANY(?::text[])", pq.Array(ids)).
		Where(sq.Or{c.libraries(files), sq.Expr(isShared)})
}

// byID reads the files among ids c can open.
func (s *Store) byID(ctx context.Context, c Caller, ids []string) (map[string]kept, error) {
	rows, err := c.among(ids).RunWith(s.DB).QueryContext(ctx)
	if err != nil {
		return nil, wrapped(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]kept{}
	for rows.Next() {
		var id string
		k := kept{Tags: []string{}}
		if err := rows.Scan(&id, &k.Scope, &k.ScopeID, &k.Path, pq.Array(&k.Tags)); err != nil {
			return nil, wrapped(err)
		}
		out[id] = k
	}
	return out, wrapped(rows.Err())
}

func (b *bulk) run(r *http.Request, in BulkRequest, act action) itembulk.Done {
	out := itembulk.Done{Action: in.Action, Requested: len(in.IDs), Applied: []string{}, Skipped: []bulkroute.Skipped{}}
	reasons, backs := itembulk.Run(r, b.cfg.Routes, in.IDs, act.calls, act.back)
	for i, id := range in.IDs {
		if reasons[i] == "" {
			out.Applied = append(out.Applied, id)
			continue
		}
		out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: id, Reason: worded(reasons[i])})
	}
	if user := access.GetUser(r.Context()); user != nil {
		out.Undo = act.undo.Keep(r.Context(), user.Email, backs)
	}
	return out
}

// worded is a refusal of the resources API in words for a person.
func worded(reason string) string {
	if reason == "insufficient permissions" {
		return "You do not have permission to edit this file"
	}
	return reason
}
