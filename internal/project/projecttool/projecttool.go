// Package projecttool is the manage_project MCP tool (#2892): a project's
// record, team, field values, linked work, related projects and knowledge
// pages, over the one service the portal routes use.
package projecttool

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/project"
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
	CmdFields       = "fields"
	CmdProjectsOf   = "projects_of"
)

// Commands is every command, in the order the schema lists them.
var Commands = []string{
	CmdList, CmdGet, CmdCreate, CmdUpdate, CmdDelete, CmdSetMember, CmdRemoveMember,
	CmdItems, CmdLink, CmdUnlink, CmdRelate, CmdUnrelate, CmdKnowledge, CmdReadPage, CmdAddPage, CmdUpdatePage, CmdFields, CmdProjectsOf,
}

// Input is the tool's arguments.
type Input struct {
	Command     string            `json:"command"`
	Project     string            `json:"project,omitempty"`
	Name        *string           `json:"name,omitempty"`
	Description *string           `json:"description,omitempty"`
	Status      *string           `json:"status,omitempty"`
	Parent      *string           `json:"parent,omitempty"`
	Fields      map[string]string `json:"fields,omitempty"`
	Email       string            `json:"email,omitempty"`
	Persona     string            `json:"persona,omitempty"`
	Role        string            `json:"role,omitempty"`
	Kind        string            `json:"kind,omitempty"`
	Item        string            `json:"item,omitempty"`
	Other       string            `json:"other,omitempty"`
	Label       string            `json:"label,omitempty"`
	Query       string            `json:"query,omitempty"`
	Page        string            `json:"page,omitempty"`
	Title       string            `json:"title,omitempty"`
	Body        string            `json:"body,omitempty"`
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
	// PortalBase is the deployment's public portal address; "" answers no
	// portal_url (#3143).
	PortalBase string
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

const description = "Projects: a team's place for a piece of work and everything made for it. A project has a team " +
	"(people by email and personas, each a lead, member or viewer), the fields an administrator defines for every project " +
	"(a client, a cost center: set with fields={\"<field id>\": \"value\"}, listed by command=fields), a brief and other " +
	"knowledge pages, a Resources folder (manage_resource scope=project scope_id=<project id>), linked work (sites, " +
	"applications, automations, assets, collections, resource folders, knowledge pages, prompts, connections, webhook " +
	"sources, catalog tables), related " +
	"projects, and sub-projects up to three levels deep. A team on a project is a team on every sub-project below it; a " +
	"sub-project's own entry for someone wins. Linking an item opens it to nobody: each reader sees only the linked items " +
	"its own rules let them open. Viewers read; members link, write pages and the Resources folder and set team-visible " +
	"fields; leads change the team, name, status, parent and leads-only fields, and delete a project with no sub-projects. " +
	"A project you are on no team of is answered as missing. Never put a credential in a field: it is refused. " +
	"get also returns uses: what the linked automations and applications use (webhook sources their handlers name, " +
	"connections their sources call, tables their runs read) that the project does not link, each named only when you " +
	"may open it and counted otherwise. Only an administrator links a webhook source. " +
	"Pages: knowledge lists them, read_page reads one (the brief when no page is named), add_page adds one, update_page " +
	"changes one (body, or edits anchored in the current text as manage_asset patch takes them, with base_version). " +
	"Answers carry portal_url, the address a person opens the project or page at. " +
	"Start with list, then get for the brief and the linked work by kind."

// The JSON Schema words the input schema is written in.
const (
	kType        = "type"
	kDescription = "description"
	kEnum        = "enum"
	tString      = "string"
)

// editsSchema is update_page's edits: the textpatch grammar manage_asset patch
// takes, described for this command.
func editsSchema() map[string]any {
	e := map[string]any{}
	if base, ok := textpatch.PropertiesMap()[textpatch.FieldEdits].(map[string]any); ok {
		maps.Copy(e, base)
	}
	e[kDescription] = "update_page: anchored changes to the page's current markdown, in place of body, in the grammar manage_asset patch takes. Every edit resolves or nothing is written."
	return e
}

func schema() map[string]any {
	str := func(desc string) map[string]any { return map[string]any{kType: tString, kDescription: desc} }
	return map[string]any{
		kType:      "object",
		"required": []string{"command"},
		"properties": map[string]any{
			"command":    map[string]any{kType: tString, kEnum: Commands, kDescription: "The operation."},
			"project":    str("The project's id (every command but list, create, fields and projects_of)."),
			"name":       str("create, update: the project's name."),
			kDescription: str("create, update: what the project is for."),
			"status":     map[string]any{kType: tString, kEnum: []string{project.StatusActive, project.StatusArchived, project.StatusAny}, kDescription: "update: archive or reopen (active or archived). list: the status listed (active when omitted, \"any\" for both)."},
			"parent":     str("create, update: the parent project's id; update with \"\" makes it top level. list: only the parent's sub-projects."),
			"fields": map[string]any{
				kType: "object", "additionalProperties": map[string]any{kType: tString},
				kDescription: "create, update: field values by field id (command=fields lists them); \"\" clears one.",
			},
			"email":   str("set_member, remove_member: the person, by email (or persona)."),
			"persona": str("set_member, remove_member: the persona (or email)."),
			"role":    map[string]any{kType: tString, kEnum: []string{project.RoleLead, project.RoleMember, project.RoleViewer}, kDescription: "set_member: the role (member when omitted)."},
			"kind":    map[string]any{kType: tString, kEnum: project.Kinds, kDescription: "link, unlink, projects_of: the item's kind. items: only this kind."},
			kItem:     str("link, unlink, projects_of: the item. " + itemForms),
			"items": map[string]any{
				kType: "array", "maxItems": project.MaxBulkItems,
				kDescription: "link, unlink: many items in one call, in place of kind and item; each is checked and applied as its own call " +
					"would be, and the answer lists applied and skipped, each skipped item with its reason.",
				"items": map[string]any{
					kType: "object", "required": []string{"kind", kItem},
					"properties": map[string]any{
						"kind":     map[string]any{kType: tString, kEnum: project.Kinds},
						kItem:      str("The item, in the form its kind takes (see item)."),
						"scope":    map[string]any{kType: tString, kEnum: folderScopes, kDescription: "resource_folder: the library of a plain path."},
						"scope_id": str("resource_folder: the persona's name or user's id of that library."),
					},
				},
			},
			"scope":              map[string]any{kType: tString, kEnum: folderScopes, kDescription: "link, unlink with kind=resource_folder: the library item's plain path is in, as manage_resource takes it."},
			"scope_id":           str("link, unlink with kind=resource_folder: the persona's name (scope=persona) or user's id (scope=user)."),
			"other":              str("relate, unrelate: the other project's id."),
			"label":              str("relate: how the projects are related, e.g. \"same client\"."),
			"query":              str("list: projects whose name or description holds this. items: items whose name or facts hold this."),
			"page":               str("read_page, update_page: the page's id; the brief when omitted. add_page: the parent page's id."),
			"title":              str("add_page: the page's title."),
			"body":               str("add_page: the page's markdown. update_page: the whole new markdown, in place of edits."),
			textpatch.FieldEdits: editsSchema(),
			"base_version": map[string]any{
				kType: "integer", "minimum": 1,
				kDescription: "update_page: the version read_page answered; a page saved since is refused and nothing is written.",
			},
			"include_sub_projects": map[string]any{
				kType: "boolean", kDescription: "items: also the items linked to every sub-project below, each labeled with its project.",
			},
		},
	}
}

// Handle runs one command.
func (t *Tool) Handle(ctx context.Context, in Input) (*mcp.CallToolResult, any, error) {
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
	return map[string]handler{
		CmdList: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			list, err := s.List(ctx, a, project.ListFilter{Query: in.Query, Status: deref(in.Status), Parent: deref(in.Parent)})
			return keyed("projects", list, err)
		},
		CmdGet: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return s.GetWithUses(ctx, a, in.Project)
		},
		CmdCreate: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return s.Create(ctx, a, project.CreateInput{Name: deref(in.Name), Description: deref(in.Description), Parent: deref(in.Parent), Values: in.Fields})
		},
		CmdUpdate: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return s.Update(ctx, a, in.Project, project.Patch{Name: in.Name, Description: in.Description, Status: in.Status, Parent: in.Parent, Values: in.Fields})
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
				return keyed("items", items, err)
			}
			items, err := s.ItemsOf(ctx, a, in.Project, in.Kind, in.Query)
			return keyed("items", items, err)
		},
		CmdLink: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return linkCommand(ctx, s, a, in, false)
		},
		CmdUnlink: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return linkCommand(ctx, s, a, in, true)
		},
		CmdRelate: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			return done(s.Relate(ctx, a, in.Project, in.Other, in.Label))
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
		CmdFields: func(ctx context.Context, _ project.Actor, _ Input) (any, error) {
			f, err := s.Fields(ctx)
			return keyed("fields", f, err)
		},
		CmdProjectsOf: func(ctx context.Context, a project.Actor, in Input) (any, error) {
			list, err := s.ProjectsOf(ctx, a, in.Kind, in.Item)
			return keyed("projects", list, err)
		},
	}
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
	switch {
	case errors.As(err, &r):
		return r.Msg
	case errors.Is(err, project.ErrNotFound):
		return fmt.Sprintf("no project %q that you are on the team of", id)
	case errors.Is(err, project.ErrNotAllowed):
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
