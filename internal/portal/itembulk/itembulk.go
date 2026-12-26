// Package itembulk is what assets, collections and files have in common when
// many are changed at once (#3349, #3354, #3360): sharing them with several
// people and personas, and adding them to several projects, each through the
// route of one item, and the requests that take it back.
package itembulk

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/assetshare"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/undo"
)

// MaxTargets is the most recipients or projects one request names.
const MaxTargets = 50

// projects is the path of a project's own routes.
const projects = "/api/v1/portal/projects/"

// ShareSpec names one recipient: a person by address or id, or a persona.
type ShareSpec struct {
	SharedWithEmail   string `json:"shared_with_email,omitempty" example:"colleague@example.com"`
	SharedWithUserID  string `json:"shared_with_user_id,omitempty"`
	SharedWithPersona string `json:"shared_with_persona,omitempty" example:"finance"`
	// Permission is viewer (the default) or editor.
	Permission string `json:"permission,omitempty" example:"viewer"`
}

func (s ShareSpec) recipients() int {
	n := 0
	for _, v := range []string{s.SharedWithEmail, s.SharedWithUserID, s.SharedWithPersona} {
		if strings.TrimSpace(v) != "" {
			n++
		}
	}
	return n
}

// CheckShares refuses a list of recipients that is empty, too long, or holds
// one that names nobody or more than one.
func CheckShares(all []ShareSpec) error {
	if len(all) > MaxTargets {
		return fmt.Errorf("shares names at most %d people and personas", MaxTargets)
	}
	one := len(all) > 0
	for _, s := range all {
		one = one && s.recipients() == 1
	}
	if !one {
		return errors.New("share needs exactly one of share.shared_with_email, shared_with_user_id or shared_with_persona")
	}
	return nil
}

// CheckProjects refuses a list of projects that is empty or too long.
func CheckProjects(ids []string) error {
	if len(ids) == 0 || len(ids) > MaxTargets {
		return fmt.Errorf("add_to_project needs project_ids, from 1 to %d", MaxTargets)
	}
	return nil
}

// Share is the calls that share the item at path, one for each recipient.
// Nobody is sent a message.
func Share(path string, all []ShareSpec) []bulkroute.Call {
	calls := make([]bulkroute.Call, len(all))
	for i, s := range all {
		calls[i] = bulkroute.Call{Method: http.MethodPost, Path: path + "/shares", Body: map[string]any{
			"shared_with_email": s.SharedWithEmail, "shared_with_user_id": s.SharedWithUserID,
			"shared_with_persona": s.SharedWithPersona, "permission": s.Permission, "notify": false,
		}}
	}
	return calls
}

// Unshare is the calls that take back a call of Share, by what it answered: a
// new share is revoked, at revoke and its id, and one that was changed gets
// the permission it had.
func Unshare(done bulkroute.Call, answer []byte, revoke string) []bulkroute.Call {
	var made struct {
		Share   portaldomain.Share           `json:"share"`
		Outcome string                       `json:"outcome"`
		Was     portaldomain.SharePermission `json:"was"`
	}
	if json.Unmarshal(answer, &made) != nil || made.Share.ID == "" {
		return nil
	}
	switch made.Outcome {
	case assetshare.Created:
		return []bulkroute.Call{{Method: http.MethodDelete, Path: revoke + url.PathEscape(made.Share.ID)}}
	case assetshare.Changed:
		body, _ := done.Body.(map[string]any)
		again := map[string]any{}
		maps.Copy(again, body)
		again["permission"] = made.Was
		return []bulkroute.Call{{Method: http.MethodPost, Path: done.Path, Body: again}}
	}
	return nil
}

// UnshareFile is Unshare for a file, whose shares have a route each.
func UnshareFile(_ string, done bulkroute.Call, answer []byte) []bulkroute.Call {
	var made struct {
		ID      string `json:"id"`
		Outcome string `json:"outcome"`
		Was     string `json:"was"`
	}
	if json.Unmarshal(answer, &made) != nil || made.ID == "" {
		return nil
	}
	path := done.Path + "/" + url.PathEscape(made.ID)
	switch made.Outcome {
	case assetshare.Created:
		return []bulkroute.Call{{Method: http.MethodDelete, Path: path}}
	case assetshare.Changed:
		return []bulkroute.Call{{Method: http.MethodPatch, Path: path, Body: map[string]string{"permission": made.Was}}}
	}
	return nil
}

// Link is the calls that add an item to each project.
func Link(kind, id string, to []string) []bulkroute.Call {
	calls := make([]bulkroute.Call, len(to))
	for i, project := range to {
		calls[i] = bulkroute.Call{Method: http.MethodPost, Path: projects + url.PathEscape(project) + "/links", Body: map[string]string{"kind": kind, "item": id}}
	}
	return calls
}

// Links are the projects items are in, by item and project.
type Links map[string]map[string]bool

// LinksOf reads which of the projects the items are in already.
func LinksOf(ctx context.Context, db *sql.DB, kind string, ids, in []string) (Links, error) {
	rows, err := db.QueryContext(ctx, `SELECT item_id, project_id FROM project_links
		WHERE kind = $1 AND item_id = ANY($2) AND project_id = ANY($3)`, kind, pq.Array(ids), pq.Array(in))
	if err != nil {
		return nil, fmt.Errorf("reading the projects of the items: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := Links{}
	for rows.Next() {
		var id, project string
		if err := rows.Scan(&id, &project); err != nil {
			return nil, fmt.Errorf("reading the projects of the items: %w", err)
		}
		if out[id] == nil {
			out[id] = map[string]bool{}
		}
		out[id][project] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the projects of the items: %w", err)
	}
	return out, nil
}

// Unlink is the calls that take back a call of Link, none for an item that was
// in the project before.
func (l Links) Unlink(kind, id string, to []string, done bulkroute.Call) []bulkroute.Call {
	for _, project := range to {
		if done.Path == projects+url.PathEscape(project)+"/links" && !l[id][project] {
			q := url.Values{"kind": {kind}, "item": {id}}
			return []bulkroute.Call{{Method: http.MethodDelete, Path: done.Path + "?" + q.Encode()}}
		}
	}
	return nil
}

// Routes serves the routes of projects from elsewhere, where they are mounted,
// and every other from here.
func Routes(here, elsewhere http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if elsewhere != nil && strings.HasPrefix(r.URL.Path, projects) {
			elsewhere.ServeHTTP(w, r)
			return
		}
		here.ServeHTTP(w, r)
	})
}

// The actions of Bulk.
const (
	ActionShare        = "share"
	ActionAddToProject = "add_to_project"
	ActionTrash        = "trash"
)

// Args are the arguments of Bulk's actions.
type Args struct {
	// Shares are who share shares with, at most 50.
	Shares []ShareSpec `json:"shares,omitempty"`
	// ProjectIDs are where add_to_project puts the items, at most 50.
	ProjectIDs []string `json:"project_ids,omitempty"`
}

// Asked is a request of Bulk.
type Asked struct {
	Action string   `json:"action" enums:"share,add_to_project,trash" example:"share" validate:"required"`
	IDs    []string `json:"ids" validate:"required"`
	Args   Args     `json:"args"`
}

// Done is what became of each item, and how the action is taken back.
type Done struct {
	bulkroute.Result
	Undo *undo.Ticket `json:"undo,omitempty"`
}

// Bulk shares, files and deletes many items of one kind.
type Bulk struct {
	// Kind is the kind of the items as projects name it, and the undo steps.
	Kind string
	// Path is the path an item's own routes start with, and Revoke the path a
	// share of it is revoked at, before the share's id.
	Path   string
	Revoke func(id string) string
	Routes http.Handler
	DB     *sql.DB
	Undo   bulkroute.Undoer
}

// Added takes back shares and links that the route at path added to items of
// kind. An item
// is not read before: a share or a link that is gone refuses by itself.
func Added(kind, path string, steps *undo.Steps, db *sql.DB, routes http.Handler) bulkroute.Undoer {
	u := bulkroute.Undoer{Steps: steps, DB: db, Kind: "bulk.added." + kind, Path: path, Routes: routes, Now: func(context.Context, []string) (map[string]string, error) {
		return map[string]string{}, nil
	}}
	u.Register()
	return u
}

// New builds Bulk over routes, which serves the routes of one item and of
// projects, and registers how it is taken back.
func New(b Bulk, steps *undo.Steps) *Bulk {
	b.Undo = Added(b.Kind, b.Path+"bulk", steps, b.DB, b.Routes)
	return &b
}

// calls is what the action asks of each item, or why it cannot be done.
func (b *Bulk) calls(in *Asked) (func(id string) []bulkroute.Call, error) {
	switch in.Action {
	case ActionShare:
		return func(id string) []bulkroute.Call { return Share(b.Path+url.PathEscape(id), in.Args.Shares) }, CheckShares(in.Args.Shares)
	case ActionAddToProject:
		return func(id string) []bulkroute.Call { return Link(b.Kind, id, in.Args.ProjectIDs) }, CheckProjects(in.Args.ProjectIDs)
	case ActionTrash:
		return func(id string) []bulkroute.Call {
			return []bulkroute.Call{{Method: http.MethodDelete, Path: b.Path + url.PathEscape(id)}}
		}, nil
	default:
		return nil, fmt.Errorf("unknown action %q: use share, add_to_project or trash", in.Action)
	}
}

// ServeHTTP answers a request of Bulk for the person signed in.
func (b *Bulk) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	user := access.GetUser(r.Context())
	if user == nil {
		httpjson.WriteError(w, http.StatusUnauthorized, "authentication required")
		return
	}
	var in Asked
	if err := httpjson.DecodeBody(w, r, &in, httpjson.MaxBody); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	calls, err := b.calls(&in)
	if err == nil {
		in.IDs = Distinct(in.IDs)
		if len(in.IDs) == 0 || len(in.IDs) > bulkroute.MaxItems {
			err = fmt.Errorf("ids names from 1 to %d items", bulkroute.MaxItems)
		}
	}
	if err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, err.Error())
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, b.do(r, user.Email, &in, calls))
}

func (b *Bulk) do(r *http.Request, by string, in *Asked, calls func(id string) []bulkroute.Call) Done {
	links, err := Links{}, error(nil)
	if in.Action == ActionAddToProject {
		links, err = LinksOf(r.Context(), b.DB, b.Kind, in.IDs, in.Args.ProjectIDs)
	}
	back := func(id string, done bulkroute.Call, answer []byte) []bulkroute.Call {
		switch in.Action {
		case ActionShare:
			return Unshare(done, answer, b.Revoke(id))
		case ActionAddToProject:
			return links.Unlink(b.Kind, id, in.Args.ProjectIDs, done)
		default: // Trash gives them back
			return nil
		}
	}
	out := Done{Action: in.Action, Requested: len(in.IDs), Applied: []string{}, Skipped: []bulkroute.Skipped{}}
	reasons, backs := Run(r, b.Routes, in.IDs, calls, back)
	for i, id := range in.IDs {
		if reasons[i] == "" {
			out.Applied = append(out.Applied, id)
			continue
		}
		out.Skipped = append(out.Skipped, bulkroute.Skipped{ID: id, Reason: reasons[i]})
	}
	if err == nil {
		out.Undo = b.Undo.Keep(r.Context(), by, backs)
	}
	return out
}

// Distinct trims the ids and drops blanks and repeats, keeping the first
// occurrence's order.
func Distinct(ids []string) []string {
	out := make([]string, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// Run makes the calls of every item and answers why each item was refused,
// nothing when all its calls were done, and how the done ones are taken back.
// An item without calls is one that is not there.
func Run(r *http.Request, routes http.Handler, ids []string, callsOf func(id string) []bulkroute.Call,
	backOf func(id string, done bulkroute.Call, answer []byte) []bulkroute.Call,
) (reasons []string, backs []bulkroute.Back) {
	calls, of := []bulkroute.Call{}, []int{}
	reasons = make([]string, len(ids))
	for i, id := range ids {
		own := callsOf(id)
		if len(own) == 0 {
			reasons[i] = bulkroute.ReasonHidden
		}
		for _, c := range own {
			calls, of = append(calls, c), append(of, i)
		}
	}
	undone := make([][]bulkroute.Call, len(ids))
	for n, a := range bulkroute.Ask(r, routes, calls) {
		i := of[n]
		if reason := bulkroute.Reason(a.Status, a.Body); reason != "" {
			reasons[i] = reason
			continue
		}
		undone[i] = append(undone[i], backOf(ids[i], calls[n], a.Body)...)
	}
	for i, id := range ids {
		if len(undone[i]) > 0 {
			backs = append(backs, bulkroute.Back{ID: id, Calls: undone[i]})
		}
	}
	return reasons, backs
}
