package projecttool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
)

// CmdTimeline is a project's history (#3159).
const CmdTimeline = "timeline"

// names is a list of words as a caller sends it: an array, a string holding the
// array as JSON, or one word.
type names []string

// UnmarshalJSON reads any of the three.
func (n *names) UnmarshalJSON(raw []byte) error {
	var one string
	if json.Unmarshal(raw, &one) != nil {
		return n.list(raw)
	}
	if s := strings.TrimSpace(one); strings.HasPrefix(s, "[") {
		return n.list([]byte(s))
	} else if s != "" {
		*n = names{s}
	}
	return nil
}

func (n *names) list(raw []byte) error {
	if err := json.Unmarshal(raw, (*[]string)(n)); err != nil {
		return fmt.Errorf("a list of words: %w", err)
	}
	return nil
}

// History is timeline's own arguments.
type History struct {
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
	Kinds   names  `json:"kinds,omitempty"`
	Actions names  `json:"actions,omitempty"`
	Person  string `json:"actor,omitempty"`
	Limit   int    `json:"limit,omitempty"`
	Cursor  string `json:"cursor,omitempty"`
}

// Timeline reads a project's history as one reader is shown it.
type Timeline interface {
	List(ctx context.Context, actor project.Actor, q timeline.Query) (*timeline.Page, error)
}

// timelineCommand is one page of the project's history, each entry with the
// address a person opens it at.
func (t *Tool) timelineCommand(ctx context.Context, a project.Actor, in Input) (any, error) {
	from, to, err := timeline.Range(in.From, in.To, time.UTC)
	if err != nil {
		return nil, err
	}
	page, err := t.Timeline.List(ctx, a, timeline.Query{
		Project: in.Project, From: from, To: to, Kinds: in.Kinds, Actions: in.Actions, Actor: in.Person,
		IncludeSubProjects: in.IncludeSubProjects, Limit: in.Limit, Cursor: in.Cursor,
	})
	if err != nil {
		return nil, err
	}
	if portal := strings.TrimRight(t.PortalBase, "/"); portal != "" {
		for i := range page.Entries {
			if e := &page.Entries[i]; e.Path != "" {
				e.PortalURL = portal + e.Path
			}
		}
	}
	return page, nil
}
