// Package viaportal is the commands of manage_project that do what a route of
// the portal does (#3742): the comments on work and pages, who follows an item,
// and a project's logbooks, attribute groups, pages and dates. Each sends the request
// a person's browser sends, as the caller of the tool, so who may do it, what is
// told to whom and the words of a refusal are the route's own.
package viaportal

import (
	"context"
	"errors"
	"fmt"
	"maps"

	"github.com/txn2/mcp-data-platform/internal/portalcall"
	"github.com/txn2/mcp-data-platform/internal/project"
)

// Portal serves one request of the portal's as the caller of the tool.
type Portal interface {
	Do(ctx context.Context, call portalcall.Call, out any) error
}

// Commands is what these commands need.
type Commands struct {
	// Portal is nil in a process that serves no HTTP API, where they refuse.
	Portal Portal
	// ThreadOf is the conversation a comment is in, "" for none.
	ThreadOf func(ctx context.Context, comment string) (string, error)
	// RemovedEntry is the step that puts back an entry by deleted.
	RemovedEntry func(ctx context.Context, entry, by string) (string, error)
	// Work finds an epic or a work item, and Pages a page, among those the
	// caller opens.
	Work interface {
		KindOf(ctx context.Context, actor project.Actor, ref, in string) (kind, id string, err error)
	}
	Pages interface {
		ReadPage(ctx context.Context, actor project.Actor, id, page string) (*project.Page, error)
	}
	// PortalBase is the portal's public address, "" for none.
	PortalBase string
}

// Given is the arguments only these commands take.
type Given struct {
	Comment string `json:"comment,omitempty"`
	ReplyTo string `json:"reply_to,omitempty"`
	// WithBelow deletes the pages under a page with it.
	WithBelow bool `json:"with_below,omitempty"`
	// Version is the one of a page's versions to read.
	Version int `json:"version,omitempty"`
	// Group is the attribute group turned on or off.
	Group string `json:"group,omitempty"`
	DateArgs
}

// Args is a call of one of them.
type Args struct {
	Given
	Project, Ref, Page string
	Body               string
	Attachments        []string
	BaseVersion        int
	Open               bool
	Limit, Offset      int
	Entry, Log, Kind   string
	// Parent is where a page goes, "" for the top; Before the page it stands
	// before there.
	Parent *string
	Before string
	// Name and Note are a date's, nil for what is not to change.
	Name, Note *string
}

// Handler runs one command.
type Handler func(ctx context.Context, actor project.Actor, in Args) (any, error)

// Handlers is every one of these commands. Without a portal each refuses.
func (c *Commands) Handlers() map[string]Handler {
	out := c.commentHandlers()
	maps.Copy(out, c.settingHandlers())
	maps.Copy(out, c.dateHandlers())
	if c.Portal == nil {
		for command := range out {
			out[command] = func(context.Context, project.Actor, Args) (any, error) { return nil, unserved(command) }
		}
	}
	return out
}

func unserved(command string) error {
	return &project.RefusedError{Msg: fmt.Sprintf("%s needs the platform's HTTP API, which this process does not serve", command)}
}

// Message is what a route said when it refused, "" for any other error.
func Message(err error) string {
	if route, ok := errors.AsType[*portalcall.RefusedError](err); ok {
		return route.Msg
	}
	return ""
}

// keyed is v under key, or err.
func keyed(key string, v any, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return map[string]any{key: v}, nil
}
