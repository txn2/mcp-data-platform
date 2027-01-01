// Package projecttool is the manage_project MCP tool (#2892): a project's
// record, team, attributes, linked work, related projects and knowledge
// pages, over the one service the portal routes use.
package projecttool

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrtool"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/projectsecret"
	"github.com/txn2/mcp-data-platform/internal/project/projecttool/viaportal"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtool"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ToolName is the tool's name.
const ToolName = "manage_project"

// The commands.
const (
	CmdList         = "list"
	CmdGet          = "get"
	CmdCreate       = "create"
	CmdUpdate       = "update"
	CmdDelete       = "delete"
	CmdSetMember    = "set_member"
	CmdRemoveMember = "remove_member"
	CmdItems        = "items"
	CmdLink         = "link"
	CmdUnlink       = "unlink"
	CmdRelate       = "relate"
	CmdUnrelate     = "unrelate"
	CmdKnowledge    = "knowledge"
	CmdReadPage     = "read_page"
	CmdAddPage      = "add_page"
	CmdUpdatePage   = "update_page"
	CmdAttributes   = "attributes"
	CmdProjectsOf   = "projects_of"
)

// Input is the tool's arguments.
type Input struct {
	Command string `json:"command"`
	// About is the command or the area help answers about.
	About       string  `json:"about,omitempty"`
	Project     string  `json:"project,omitempty"`
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
	Status      *string `json:"status,omitempty"`
	Parent      *string `json:"parent,omitempty"`
	// Attributes is create and update's values by group and attribute, and
	// list's filter; an object or a string of JSON.
	Attributes json.RawMessage `json:"attributes,omitempty"`
	attrtool.Groups
	Email      string `json:"email,omitempty"`
	Persona    string `json:"persona,omitempty"`
	Role       string `json:"role,omitempty"`
	Kind       string `json:"kind,omitempty"`
	Item       string `json:"item,omitempty"`
	Other      string `json:"other,omitempty"`
	Label      string `json:"label,omitempty"`
	LabelOther string `json:"label_other,omitempty"`
	Query      string `json:"query,omitempty"`
	Page       string `json:"page,omitempty"`
	Title      string `json:"title,omitempty"`
	Body       string `json:"body,omitempty"`
	// Edits and BaseVersion are update_page's anchored changes and the
	// version they were made against (#3128).
	Edits       []textpatch.Edit `json:"edits,omitempty"`
	BaseVersion int              `json:"base_version,omitempty"`
	// IncludeSubProjects lists the items of every sub-project too (#2987).
	IncludeSubProjects bool `json:"include_sub_projects,omitempty"`
	// Items links or unlinks many items in one call (#3002), in place of
	// kind and item; Scope and ScopeID name a resource folder's library.
	Items   []ItemInput `json:"items,omitempty"`
	Scope   string      `json:"scope,omitempty"`
	ScopeID string      `json:"scope_id,omitempty"`
	History
	WorkArgs
	viaportal.Given
	Attachments names `json:"attachments,omitempty"`
	// ClosedBefore is the day before which closed work items are archived.
	ClosedBefore string `json:"closed_before,omitempty"`
	logtool.Args
}

// ItemInput is one item of a bulk link or unlink.
type ItemInput struct {
	Kind    string `json:"kind"`
	Item    string `json:"item"`
	Scope   string `json:"scope,omitempty"`
	ScopeID string `json:"scope_id,omitempty"`
}

// Tool is the registered tool.
type Tool struct {
	Service *project.Service
	// Actor is who is calling.
	Actor func(ctx context.Context) project.Actor
	// External reports whether an address belongs to a person of an external
	// persona, refused on a team; nil refuses none.
	External func(ctx context.Context, email string) bool
	// Secrets works out a project's related secrets, which get answers
	// (#3158); nil answers none.
	Secrets interface {
		Of(ctx context.Context, actor project.Actor, id string, sub bool) (*projectsecret.View, error)
	}
	// Timeline reads a project's history (#3159).
	Timeline Timeline
	// CountFiles counts the files in a project's Resources folder; nil when
	// the deployment has no resource library.
	CountFiles func(ctx context.Context, projectID string) (int, error)
	// PortalBase is the deployment's public portal address; "" answers no
	// portal_url (#3143).
	PortalBase string
	// Work is a project's epics and work items (#3259); nil leaves the work
	// commands out.
	Work *workitem.Service
	// Archive takes work items off the board and puts them back (#3575); nil
	// leaves those two commands out.
	Archive interface {
		Archive(ctx context.Context, actor project.Actor, refs []string, in string) ([]workitem.Changed, error)
		Restore(ctx context.Context, actor project.Actor, refs []string, in string) ([]workitem.Changed, error)
	}
	// Logs is what is recorded on projects and their work (#3712); nil leaves
	// the log commands out.
	Logs *logtool.Tool
	// Via is the commands that do what a route of the portal does (#3742);
	// nil leaves them out.
	Via *viaportal.Commands
}

// Register adds manage_project to the server.
func (t *Tool) Register(server *mcp.Server) {
	if t == nil || t.Service == nil || server == nil {
		return
	}
	toolkit.AddTool(server, &mcp.Tool{
		Name:        ToolName,
		Title:       "Manage Projects",
		Description: description,
		InputSchema: schema(),
		Annotations: toolkit.WriteAnnotations(true),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, any, error) {
		return t.Handle(ctx, in)
	})
}

// Handle runs one command.
func (t *Tool) Handle(ctx context.Context, in Input) (*mcp.CallToolResult, any, error) {
	if in.Command == CmdHelp {
		v, ok := help(in.About)
		if !ok {
			return errorResult("about is a command, or one of the areas " + areaNames())
		}
		return jsonResult(v)
	}
	h, ok := t.handlers()[in.Command]
	if !ok {
		return errorResult(fmt.Sprintf("command is one of %s", strings.Join(Commands, ", ")))
	}
	actor := project.Actor{}
	if t.Actor != nil {
		actor = t.Actor(ctx)
	}
	actor.Agent = true
	v, err := h(ctx, actor, in)
	if err != nil {
		return errorResult(Message(err, in.Project))
	}
	return jsonResult(t.withPortalURLs(in.Project, v))
}

type handler func(ctx context.Context, actor project.Actor, in Input) (any, error)

// keyed is v under key, or err; the service's errors are read by Message.
func keyed(key string, v any, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return map[string]any{key: v}, nil
}

func (t *Tool) handlers() map[string]handler {
	s := t.Service
	done := func(err error) (any, error) {
		if err != nil {
			return nil, err
		}
		return map[string]any{"ok": true}, nil
	}
	out := map[string]handler{
		CmdList: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return listCommand(ctx, s, a, in)
		},
		CmdGet: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return t.get(ctx, a, in.Project)
		},
		CmdCreate: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return s.Create(ctx, a, project.CreateInput{Name: deref(in.Name), Description: deref(in.Description), Parent: deref(in.Parent), Attributes: in.Edit(in.Attributes)})
		},
		CmdUpdate: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return s.Update(ctx, a, in.Project, project.Patch{Name: in.Name, Description: in.Description, Status: in.Status, Parent: in.Parent, Attributes: in.Edit(in.Attributes)})
		},
		CmdDelete: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return done(s.Delete(ctx, a, in.Project))
		},
		CmdSetMember: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return s.SetMember(ctx, a, in.Project, project.MemberInput{Email: in.Email, Persona: in.Persona, Role: in.Role}, t.external(ctx))
		},
		CmdRemoveMember: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return done(s.RemoveMember(ctx, a, in.Project, in.Email, in.Persona))
		},
		CmdItems: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			if in.IncludeSubProjects {
				items, err := s.ItemsWithin(ctx, a, in.Project, in.Kind, in.Query)
				return keyed(kItems, items, err)
			}
			items, err := s.ItemsOf(ctx, a, in.Project, in.Kind, in.Query)
			return keyed(kItems, items, err)
		},
		CmdLink: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return linkCommand(ctx, s, a, in, false)
		},
		CmdUnlink: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return linkCommand(ctx, s, a, in, true)
		},
		CmdRelate: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return done(s.Relate(ctx, a, project.Relation{A: in.Project, B: in.Other, Label: in.Label, LabelOther: in.LabelOther}))
		},
		CmdUnrelate: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return done(s.Unrelate(ctx, a, in.Project, in.Other))
		},
		CmdKnowledge: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			pages, err := s.Knowledge(ctx, a, in.Project)
			return keyed("pages", t.withPortalURLs(in.Project, pages), err)
		},
		CmdReadPage: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return s.ReadPage(ctx, a, in.Project, in.Page)
		},
		CmdAddPage: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			id, err := s.AddPage(ctx, a, in.Project, project.PageInput{Title: in.Title, Body: in.Body, ParentPageID: in.Page})
			return t.addedPage(in.Project, id, err)
		},
		CmdUpdatePage: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return s.UpdatePage(ctx, a, in.Project, in.Page, project.PageEdit{Body: in.Body, Edits: in.Edits, BaseVersion: in.BaseVersion})
		},
		CmdAttributes: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			groups, err := s.AttributeGroups(ctx, a, in.Kind)
			return keyed("groups", groups, err)
		},
		CmdTimeline: t.timelineCommand,
		CmdProjectsOf: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			list, err := s.ProjectsOf(ctx, a, in.Kind, in.Item)
			return keyed("projects", list, err)
		},
	}
	if t.Work != nil {
		maps.Copy(out, t.workHandlers())
	}
	if t.Archive != nil {
		out[CmdArchive], out[CmdRestore] = t.workMove(t.Archive.Archive), t.workMove(t.Archive.Restore)
	}
	if t.Logs != nil {
		for _, command := range logtool.Commands {
			out[command] = t.logCommand
		}
	}
	if t.Via != nil {
		for command, h := range t.Via.Handlers() {
			out[command] = func(ctx context.Context, a project.Actor, in Input) (any, error) { return h(ctx, a, in.via()) }
		}
		out[viaportal.CmdPageMove] = t.pageMove(out[viaportal.CmdPageMove], out[CmdKnowledge])
	}
	return out
}

// via is a call of a command that a route of the portal serves.
func (in *Input) via() viaportal.Args {
	return viaportal.Args{
		Given: in.Given, Project: in.Project, Ref: in.Ref, Page: in.Page, Body: in.Body, Attachments: in.Attachments, BaseVersion: in.BaseVersion,
		Open: in.Open, Limit: in.Limit, Offset: in.Offset, Entry: in.Entry, Log: in.Log, Kind: in.Kind, Parent: in.Parent, Before: in.Before,
		Name: in.Name, Note: in.Note,
	}
}

// pageMove moves a page, then lists the project's pages as they stand.
func (*Tool) pageMove(move, list handler) handler {
	return func(ctx context.Context, a project.Actor, in Input) (any, error) {
		if _, err := move(ctx, a, in); err != nil {
			return nil, err
		}
		return list(ctx, a, in)
	}
}

// logCommand runs a command of the logs with the arguments it shares.
func (t *Tool) logCommand(ctx context.Context, a project.Actor, in Input) (any, error) {
	return t.Logs.Run(ctx, a, in.Command, in.Args, logtool.Shared{
		Name: in.Name, Project: in.Project, Ref: in.Ref, Key: in.Key, From: in.From, To: in.To, Limit: in.Limit, Offset: in.Offset, BaseVersion: in.BaseVersion,
	})
}

// projectView is get's answer: the project and the secrets that relate to it.
type projectView struct {
	*project.View
	Secrets *projectsecret.View `json:"secrets,omitempty"`
	// ResourcesFolder is where the project's files go (#3567).
	ResourcesFolder *Folder `json:"resources_folder,omitempty"`
	// Dates is the coming ones (#3592).
	Dates *viaportal.Coming `json:"dates,omitempty"`
}

// get is a project with what its work uses and the secrets that relate to it,
// each named only to a caller who may see its name (#3158).
func (t *Tool) get(ctx context.Context, a project.Actor, id string) (any, error) {
	v, err := t.Service.GetWithUses(ctx, a, id)
	if err != nil {
		return nil, err
	}
	t.withPortalURLs(id, v)
	out := projectView{View: v}
	if t.Via != nil {
		out.Dates = t.Via.ComingDates(ctx, id)
	}
	if err := t.addFolder(ctx, &out); err != nil {
		return nil, err
	}
	if t.Secrets == nil {
		return out, nil
	}
	if out.Secrets, err = t.Secrets.Of(ctx, a, id, false); err != nil {
		return nil, err
	}
	return out, nil
}

// listCommand lists the projects a caller sees with the values they hold.
func listCommand(ctx context.Context, s *project.Service, a project.Actor, in Input) (any, error) {
	f := project.ListFilter{Query: in.Query, Status: deref(in.Status), Parent: deref(in.Parent)}
	var err error
	if f.Attributes, err = s.AttributeFilter(ctx, a, in.Attributes); err != nil {
		return nil, err
	}
	list, err := s.ListWithAttributes(ctx, a, f)
	return keyed("projects", list, err)
}

func (t *Tool) external(ctx context.Context) func(string) bool {
	if t.External == nil {
		return nil
	}
	return func(email string) bool { return t.External(ctx, email) }
}

// Message is the sentence a caller is shown for a service error.
func Message(err error, id string) string {
	var r *project.RefusedError
	var of *attribute.RefusedError
	if msg := cmp.Or(logtool.Message(err), workMessage(err), viaportal.Message(err)); msg != "" {
		return msg
	}
	switch {
	case errors.As(err, &r):
		return r.Msg
	case errors.As(err, &of):
		return of.Msg
	case errors.Is(err, project.ErrNotFound), errors.Is(err, attribute.ErrNotFound):
		return fmt.Sprintf("no project %q that you are on the team of", id)
	case errors.Is(err, project.ErrNotAllowed), errors.Is(err, attribute.ErrNotAllowed):
		return err.Error()
	}
	return "the project could not be read or changed: " + err.Error()
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func errorResult(msg string) (*mcp.CallToolResult, any, error) {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: msg}}}, nil, nil
}

func jsonResult(v any) (*mcp.CallToolResult, any, error) {
	data, err := wirejson.Marshal(v)
	if err != nil {
		return errorResult("failed to encode the result: " + err.Error())
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(data)}}}, nil, nil
}
