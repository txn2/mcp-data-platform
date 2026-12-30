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

// Commands is every command, in the order the schema lists them.
var Commands = []string{
	CmdList, CmdGet, CmdCreate, CmdUpdate, CmdDelete, CmdSetMember, CmdRemoveMember,
	CmdItems, CmdLink, CmdUnlink, CmdRelate, CmdUnrelate, CmdKnowledge, CmdReadPage, CmdAddPage, CmdUpdatePage, CmdAttributes, CmdProjectsOf,
	CmdTimeline,
	CmdEpics, CmdEpicCreate, CmdEpicUpdate, CmdWorkList, CmdWorkCounts, CmdWorkGet, CmdWorkCreate, CmdWorkUpdate, CmdArchive, CmdRestore,
	CmdStanding, CmdMyWork, CmdSetKey,
	logtool.CmdLogs, logtool.CmdAdd, logtool.CmdUpdate, logtool.CmdRemove, logtool.CmdList, logtool.CmdReport,
}

// Input is the tool's arguments.
type Input struct {
	Command     string  `json:"command"`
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
	"(people by email and personas, each a lead, member or viewer), attribute groups an administrator defines (Client project: a " +
	"billing code, a contact; listed by command=attributes, set with attributes={\"client-project\": {\"billing-code\": \"ACME-2041\"}}, " +
	"added to a project with add_group; a list filtered with attributes={\"client-project.billing-code\": \"ACME-2041\"}), a page about it (\"About\" and its name) and other " +
	"knowledge pages, a Resources folder (get returns its scope and scope_id as resources_folder: pass both to manage_resource, an export or a site's media mount to file the project's work there), linked work (sites, " +
	"applications, automations, assets, collections, resource folders, knowledge pages, prompts, connections, webhook " +
	"sources, catalog tables), related " +
	"projects, and sub-projects up to three levels deep. A team on a project is a team on every sub-project below it; a " +
	"sub-project's own entry for someone wins. Linking an item opens it to nobody: each reader sees only the linked items " +
	"its own rules let them open. Viewers read; members link, write pages and the Resources folder and set the " +
	"attributes every reader sees; leads change the team, name, status, parent, attribute groups and managers-only attributes, and delete a project with no sub-projects. " +
	"A project you are on no team of is answered as missing. Never put a credential in an attribute: it is refused. " +
	"get also returns uses: what the linked automations and applications use (webhook sources their handlers name, " +
	"connections their sources call, tables their runs read) that the project does not link, each named only when you " +
	"may open it and counted otherwise, and secrets: the stored secrets the work relies on and why, named to an administrator and " +
	"to an application's owner for what it stores and names, counted otherwise, never a value. Only an administrator links a webhook source or a secret. " +
	"Pages: knowledge lists them, read_page reads one (the first page, which says what the project is about, when no page is named), add_page adds one, update_page " +
	"changes one (body, or edits anchored in the current text as manage_asset patch takes them, with base_version). " +
	"timeline is what happened and when, newest first: the project's own changes and the releases, versions and runs of the " +
	"linked work you may open, with next_cursor for the page after. " +
	"Answers carry portal_url, the address a person opens the project or page at. " +
	workDescription + logtool.Description +
	"Start with list, then get for brief, the page about the project, and the linked work by kind. " +
	"The knowledge page mcp:knowledge_page:platform-projects-and-attributes shows how to write and find values."

// The JSON Schema words the input schema is written in.
const (
	kType        = "type"
	kDescription = "description"
	kEnum        = "enum"
	kMinimum     = "minimum"
	kItems       = CmdItems
	kKind        = "kind"
	kProperties  = "properties"
	tString      = "string"
	tInteger     = "integer"
	tBoolean     = "boolean"
	tArray       = "array"
	tObject      = "object"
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
	props := attrtool.Properties("create, update", "projects (list)")
	// Epics and work items take values and no group of their own (#3711).
	props["attributes"] = attrtool.Properties("create, update, epic_create, epic_update, work_create, work_update",
		"projects (list), epics (epics) or work items (work_list)")["attributes"]
	maps.Copy(props, properties(str))
	maps.Copy(props, timelineProperties(str))
	maps.Copy(props, workProperties(str))
	maps.Copy(props, logtool.Properties())
	return map[string]any{kType: tObject, "required": []string{"command"}, kProperties: props}
}

// properties are the tool's own arguments.
func properties(str func(string) map[string]any) map[string]any {
	return map[string]any{
		"command":    map[string]any{kType: tString, kEnum: Commands, kDescription: "The operation."},
		"project":    str("The project's id (every command but list, create, attributes and projects_of; work_list and work_counts read every project you are on without it; for work_get, work_update, epic_update, standing and the log commands with ref, only to choose between two projects that share a key; my_work takes none. log_add, logs, log_list and report: the project itself, with everything in it and below it where they add up)."),
		"name":       str("create, update: the project's name."),
		kDescription: str("create, update: what the project is for."),
		"status":     map[string]any{kType: tString, kEnum: []string{project.StatusActive, project.StatusArchived, project.StatusAny}, kDescription: "update: archive or reopen (active or archived). list: the status listed (active when omitted, \"any\" for both)."},
		"parent":     str("create, update: the parent project's id; update with \"\" makes it top level. list: only the parent's sub-projects."),
		"email":      str("set_member, remove_member: the person, by email (or persona)."),
		"persona":    str("set_member, remove_member: the persona (or email)."),
		"role":       map[string]any{kType: tString, kEnum: []string{project.RoleLead, project.RoleMember, project.RoleViewer}, kDescription: "set_member: the role (member when omitted)."},
		kKind:        map[string]any{kType: tString, kEnum: append([]string{attribute.KindProject}, project.Kinds...), kDescription: "link, unlink, projects_of: the item's kind. items: only this kind. attributes: only the groups this kind carries."},
		kItem:        str("link, unlink, projects_of: the item. A knowledge_page is unlinked by a Lead, a webhook_source by an administrator. " + itemForms),
		kItems: map[string]any{
			kType: tArray, "maxItems": project.MaxBulkItems,
			kDescription: "link, unlink: many items in one call, in place of kind and item; each is checked and applied as its own call " +
				"would be, and the answer lists applied and skipped, each skipped item with its reason.",
			kItems: map[string]any{
				kType: tObject, "required": []string{kKind, kItem},
				kProperties: map[string]any{
					kKind:      map[string]any{kType: tString, kEnum: project.Kinds},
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
		"label_other":        str("relate: what the other project reads, when it is not the same words: label \"needs\", label_other \"is needed by\"."),
		"query":              str("list: projects whose name or description holds this. items: items whose name or facts hold this. work_list, work_counts: work items with every word of this in their reference, title, text, discussion, project or epic."),
		"page":               str("read_page, update_page: the page's id; the page about the project when omitted. add_page: the parent page's id."),
		"title":              str("add_page: the page's title."),
		"body":               str("add_page: the page's markdown. update_page: the whole new markdown, in place of edits."),
		textpatch.FieldEdits: editsSchema(),
		"base_version": map[string]any{
			kType: tInteger, kMinimum: 1,
			kDescription: "update_page: the version read_page answered; a page saved since is refused and nothing is written. epic_update, work_update: the version work_get answered; a change made since is refused, naming who made it and what. log_update: the version log_list answered.",
		},
		"include_sub_projects": map[string]any{
			kType: tBoolean, kDescription: "items, timeline, work_list, work_counts: also those of every sub-project below, each labeled with its project.",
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
	return out
}

// logCommand runs a command of the logs with the arguments it shares.
func (t *Tool) logCommand(ctx context.Context, a project.Actor, in Input) (any, error) {
	return t.Logs.Run(ctx, a, in.Command, in.Args, logtool.Shared{
		Project: in.Project, Ref: in.Ref, Key: in.Key, From: in.From, To: in.To, Limit: in.Limit, Offset: in.Offset, BaseVersion: in.BaseVersion,
	})
}

// projectView is get's answer: the project and the secrets that relate to it.
type projectView struct {
	*project.View
	Secrets *projectsecret.View `json:"secrets,omitempty"`
	// ResourcesFolder is where the project's files go (#3567).
	ResourcesFolder *Folder `json:"resources_folder,omitempty"`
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
	if msg := cmp.Or(logtool.Message(err), workMessage(err)); msg != "" {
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
