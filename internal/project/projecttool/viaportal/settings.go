package viaportal

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// The commands of a project's pages, logbooks and attribute groups that the
// portal has and that are served by its routes (#3742).
const (
	CmdPageRemove   = "page_remove"
	CmdPageMove     = "page_move"
	CmdPageVersions = "page_versions"
	CmdLogOn        = "log_on"
	CmdLogOff       = "log_off"
	CmdLogHistory   = "log_history"
	CmdLogRestore   = "log_restore"
	CmdGroupOn      = "group_on"
	CmdGroupOff     = "group_off"
)

const (
	portalRoute   = "/api/v1/portal"
	projectsRoute = portalRoute + "/projects/"
)

// under is a route of a project.
func under(projectID string, parts ...string) string {
	path := make([]string, 0, len(parts))
	for _, p := range parts {
		path = append(path, "/"+url.PathEscape(p))
	}
	return projectsRoute + url.PathEscape(projectID) + strings.Join(path, "")
}

// asked serves one request and answers what the route did.
func (c *Commands) asked(ctx context.Context, call portalcall.Call) (any, error) {
	var out map[string]any
	if err := c.Portal.Do(ctx, call, &out); err != nil {
		return nil, err
	}
	// Taking a change back is a person's own, in the portal.
	delete(out, "undo")
	return out, nil
}

// need refuses a call that leaves out an argument its route has in its address.
func need(name, value string) error {
	if value == "" {
		return &project.RefusedError{Msg: name + " is required"}
	}
	return nil
}

// settingHandlers are these commands.
func (c *Commands) settingHandlers() map[string]Handler {
	return map[string]Handler{
		CmdPageRemove:   c.pageRemove,
		CmdPageMove:     c.pageMove,
		CmdPageVersions: c.pageVersions,
		CmdLogOn:        c.turnLog(true),
		CmdLogOff:       c.turnLog(false),
		CmdLogHistory: func(ctx context.Context, _ project.Actor, in Args) (any, error) {
			if err := need("entry", in.Entry); err != nil {
				return nil, err
			}
			return c.asked(ctx, portalcall.Call{Method: http.MethodGet, Path: portalRoute + "/log-entries/" + url.PathEscape(in.Entry) + "/history"})
		},
		CmdLogRestore: c.logRestore,
		CmdGroupOn:    c.turnGroup(true),
		CmdGroupOff:   c.turnGroup(false),
	}
}

func (c *Commands) pageRemove(ctx context.Context, _ project.Actor, in Args) (any, error) {
	if err := need("page", in.Page); err != nil {
		return nil, err
	}
	path := under(in.Project, "pages", in.Page)
	if in.WithBelow {
		path += "?below=delete"
	}
	return c.asked(ctx, portalcall.Call{Method: http.MethodDelete, Path: path})
}

// pageMove answers nothing: the tool lists the pages as they stand after it.
func (c *Commands) pageMove(ctx context.Context, _ project.Actor, in Args) (any, error) {
	if err := need("page", in.Page); err != nil {
		return nil, err
	}
	if in.Parent == nil {
		return nil, &project.RefusedError{Msg: `parent is required: the page it goes under, or "" for the top`}
	}
	err := c.Portal.Do(ctx, portalcall.Call{
		Method: http.MethodPost, Path: under(in.Project, "pages", in.Page, "move"), Body: map[string]string{"under": *in.Parent, "before": in.Before},
	}, nil)
	return nil, err
}

func (c *Commands) pageVersions(ctx context.Context, _ project.Actor, in Args) (any, error) {
	if err := need("page", in.Page); err != nil {
		return nil, err
	}
	path := under(in.Project, "pages", in.Page, "versions", "list") + "?offset=" + strconv.Itoa(max(in.Offset, 0))
	if in.Version > 0 {
		path = under(in.Project, "pages", in.Page, "versions", strconv.Itoa(in.Version))
	}
	return c.asked(ctx, portalcall.Call{Method: http.MethodGet, Path: path})
}

func (c *Commands) turnLog(on bool) Handler {
	return func(ctx context.Context, _ project.Actor, in Args) (any, error) {
		if err := need("log", in.Log); err != nil {
			return nil, err
		}
		return c.asked(ctx, portalcall.Call{Method: http.MethodPut, Path: under(in.Project, "logs", in.Log), Body: map[string]bool{"on": on}})
	}
}

func (c *Commands) turnGroup(on bool) Handler {
	return func(ctx context.Context, _ project.Actor, in Args) (any, error) {
		if err := need("group", in.Group); err != nil {
			return nil, err
		}
		return c.asked(ctx, portalcall.Call{
			Method: http.MethodPut, Path: under(in.Project, "attribute-groups", in.Group), Body: map[string]any{"kind": in.Kind, "on": on},
		})
	}
}

// logRestore puts back an entry the caller deleted in the last minutes.
func (c *Commands) logRestore(ctx context.Context, a project.Actor, in Args) (any, error) {
	if err := need("entry", in.Entry); err != nil {
		return nil, err
	}
	step, err := c.RemovedEntry(ctx, in.Entry, a.Email)
	if err != nil {
		return nil, err
	}
	return c.asked(ctx, portalcall.Call{Method: http.MethodPost, Path: portalRoute + "/undo/" + url.PathEscape(step)})
}

// ArchiveClosed archives every work item of a project closed before a day: as
// many as there are when it is asked.
func (c *Commands) ArchiveClosed(ctx context.Context, projectID, before string) (any, error) {
	if c.Portal == nil {
		return nil, unserved("closed_before")
	}
	var found struct {
		Count int `json:"count"`
	}
	path := under(projectID, "work-archive", "closed-before")
	if err := c.Portal.Do(ctx, portalcall.Call{Method: http.MethodGet, Path: path + "?date=" + url.QueryEscape(before)}, &found); err != nil {
		return nil, err
	}
	if found.Count == 0 {
		return map[string]any{"closed_before": before, "count": 0, "archived": false}, nil
	}
	return c.asked(ctx, portalcall.Call{Method: http.MethodPost, Path: path, Body: map[string]any{"date": before, "count": found.Count}})
}
