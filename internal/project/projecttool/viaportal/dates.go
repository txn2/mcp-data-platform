package viaportal

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// The dates of a project (#3592).
const (
	CmdDates      = "dates"
	CmdDateSet    = "date_set"
	CmdDateRemove = "date_remove"
)

const (
	partDates = "dates"
	// comingShown is how many of the coming dates get answers.
	comingShown = 20
)

// DateArgs is the arguments only the commands of dates take.
type DateArgs struct {
	Date  string  `json:"date,omitempty"`
	First *string `json:"first,omitempty"`
	Last  *string `json:"last,omitempty"`
	Link  *string `json:"link,omitempty"`
}

func (c *Commands) dateHandlers() map[string]Handler {
	return map[string]Handler{
		CmdDates: func(ctx context.Context, _ project.Actor, in Args) (any, error) {
			out, err := c.datesOf(ctx, in.Project)
			if err != nil {
				return nil, err
			}
			out.PortalURL = c.detailsOf(in.Project)
			return out, nil
		},
		CmdDateSet:    c.dateSet,
		CmdDateRemove: c.dateRemove,
	}
}

// ProjectDates is the dates of a project as the route answers them.
type ProjectDates struct {
	Dates     []map[string]any `json:"dates"`
	CanWrite  bool             `json:"can_write"`
	PortalURL string           `json:"portal_url,omitempty"`
}

func (c *Commands) datesOf(ctx context.Context, projectID string) (*ProjectDates, error) {
	if err := need("project", projectID); err != nil {
		return nil, err
	}
	out := &ProjectDates{}
	return out, c.Portal.Do(ctx, portalcall.Call{Method: http.MethodGet, Path: under(projectID, partDates)}, out)
}

// detailsOf is where the portal has a project's dates.
func (c *Commands) detailsOf(projectID string) string {
	if c.PortalBase == "" {
		return ""
	}
	return strings.TrimRight(c.PortalBase, "/") + "/portal/projects/" + url.PathEscape(projectID) + "/details"
}

// dateSet adds a date, or changes the one named: what is left out stays. One the
// caller deleted a moment ago is put back by the same request, so one that is
// refused leaves it deleted.
func (c *Commands) dateSet(ctx context.Context, _ project.Actor, in Args) (any, error) {
	if err := need("project", in.Project); err != nil {
		return nil, err
	}
	body := dateIn(&in)
	if in.Date == "" {
		return c.asked(ctx, portalcall.Call{Method: http.MethodPost, Path: under(in.Project, partDates), Body: body})
	}
	if in.BaseVersion > 0 {
		body["base_version"] = in.BaseVersion
	}
	body["restore"] = true
	return c.asked(ctx, portalcall.Call{Method: http.MethodPatch, Path: under(in.Project, partDates, in.Date), Body: body})
}

// dateIn is what a command says of a date.
func dateIn(in *Args) map[string]any {
	body := map[string]any{}
	for name, v := range map[string]*string{"name": in.Name, "first": in.First, "last": in.Last, "note": in.Note, "link": in.Link} {
		if v != nil {
			body[name] = *v
		}
	}
	return body
}

func (c *Commands) dateRemove(ctx context.Context, _ project.Actor, in Args) (any, error) {
	if err := need("project", in.Project); err != nil {
		return nil, err
	}
	if err := need("date", in.Date); err != nil {
		return nil, err
	}
	if _, err := c.asked(ctx, portalcall.Call{Method: http.MethodDelete, Path: under(in.Project, partDates, in.Date)}); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "note": "date_set with this date puts it back for ten minutes"}, nil
}

// Coming is the dates of a project that are not over, the next first.
type Coming struct {
	Coming []map[string]any `json:"coming"`
	// More is how many later ones the command dates answers.
	More int `json:"more,omitempty"`
	// Unread says that they could not be read this time.
	Unread string `json:"unread,omitempty"`
}

// ComingDates is what an agent that plans work has to know of a project's dates,
// nil when none is to come.
func (c *Commands) ComingDates(ctx context.Context, projectID string) *Coming {
	if c.Portal == nil {
		return nil
	}
	found, err := c.datesOf(ctx, projectID)
	if err != nil {
		return &Coming{Coming: []map[string]any{}, Unread: "the dates could not be read; try " + CmdDates}
	}
	today, out := time.Now().UTC().Format(time.DateOnly), &Coming{}
	for _, d := range found.Dates {
		if endOf(d) < today {
			continue
		}
		if len(out.Coming) == comingShown {
			out.More++
			continue
		}
		out.Coming = append(out.Coming, d)
	}
	if len(out.Coming) == 0 {
		return nil
	}
	return out
}

// endOf is the last day of a date.
func endOf(d map[string]any) string {
	if last, ok := d["last"].(string); ok && last != "" {
		return last
	}
	first, _ := d["first"].(string)
	return first
}
