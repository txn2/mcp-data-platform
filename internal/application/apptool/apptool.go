// Package apptool is the manage_application MCP tool (#2411, #2412): an
// application's record, parts, releases, rollbacks, and its export and
// import between deployments, over the one service the portal routes use.
package apptool

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/applisting"
	"github.com/txn2/mcp-data-platform/internal/application/apprename"
	"github.com/txn2/mcp-data-platform/internal/application/appsvc"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/releasepolicy"
	"github.com/txn2/mcp-data-platform/internal/runrefusal"
	"github.com/txn2/mcp-data-platform/internal/wirejson"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// ToolName is the tool's name.
const ToolName = "manage_application"

// The commands.
const (
	CmdCreate     = "create"
	CmdGet        = "get"
	CmdList       = "list"
	CmdUpdate     = "update"
	CmdDelete     = "delete"
	CmdAddPart    = "add_part"
	CmdRemovePart = "remove_part"
	CmdSetPart    = "set_part"
	CmdRelease    = "release"
	CmdRollback   = "rollback"
	CmdReleases   = "releases"
	CmdExport     = "export"
	CmdImport     = "import"
	// Environments and variables (#2696).
	CmdPromote           = "promote"
	CmdAddEnvironment    = "add_environment"
	CmdRemoveEnvironment = "remove_environment"
	CmdSetEnvironment    = "set_environment"
	CmdVariables         = "variables"
	CmdSetVariable       = "set_variable"
	CmdDeleteVariable    = "delete_variable"
	// CmdPrepare shows, and with save saves, what an application needs
	// before it runs in environments of their own (#2709).
	CmdPrepare = "prepare"
)

// Commands is every command, in the order the schema lists them.
var Commands = []string{
	CmdCreate, CmdGet, CmdList, CmdUpdate, CmdDelete, CmdAddPart, CmdRemovePart, CmdSetPart,
	CmdRelease, CmdRollback, CmdReleases, CmdExport, CmdImport,
	CmdPromote, CmdAddEnvironment, CmdRemoveEnvironment, CmdSetEnvironment, CmdVariables, CmdSetVariable, CmdDeleteVariable,
	CmdPrepare, CmdIdentityProviders, CmdSetIdentityProvider, CmdRemoveIdentityProvider, CmdSessions, CmdEndSessions,
}

// Input is the tool's arguments.
type Input struct {
	Command string `json:"command"`
	// Filter narrows list to a project (#2990).
	linkfilter.Filter
	Application string `json:"application,omitempty"`
	Name        string `json:"name,omitempty"`
	// Description is create's and update's; update leaves it as it is when
	// omitted.
	Description *string `json:"description,omitempty"`
	Connection  string  `json:"connection,omitempty"`
	Schema      string  `json:"schema,omitempty"`
	OwnerEmail  string  `json:"owner_email,omitempty"`
	Kind        string  `json:"kind,omitempty"`
	PartID      string  `json:"part_id,omitempty"`
	Note        string  `json:"note,omitempty"`
	ToRelease   int     `json:"to_release,omitempty"`
	Release     int     `json:"release,omitempty"`
	// Bundle is the managed resource an import reads, by id or URI.
	Bundle string `json:"bundle,omitempty"`
	// Map names, for each connection and secret the bundle names, the one on
	// this deployment it becomes.
	Map map[string]string `json:"map,omitempty"`
	// ReleaseMode is a site part's: linked or coupled (#2679).
	ReleaseMode string `json:"release_mode,omitempty"`
	// ContractVersion is what update sets the application's contract to.
	ContractVersion *int `json:"contract_version,omitempty"`
	// Contract is the contract version a release declares.
	Contract *int `json:"contract,omitempty"`
	// MoveSites are the site parts a release moves besides the coupled ones.
	MoveSites []string `json:"move_sites,omitempty"`
	// Force releases over a site part that does not accept the contract.
	Force bool `json:"force,omitempty"`
	// Environment is the environment promote moves from, rollback moves
	// back, and a variable belongs to ("" its default); After is where
	// add_environment puts one (#2696).
	Environment string `json:"environment,omitempty"`
	After       string `json:"after,omitempty"`
	// WhoMayRelease is who releases into the environment, and ReleasedOnly
	// whether it runs only what its release holds (#2938).
	WhoMayRelease string `json:"who_may_release,omitempty"`
	ReleasedOnly  *bool  `json:"released_only,omitempty"`
	// OwnSchema moves an environment sharing its schema onto one of its own
	// (#3151).
	OwnSchema *bool `json:"own_schema,omitempty"`
	// Variable and Value are set_variable's NAME=value.
	Variable string `json:"variable,omitempty"`
	Value    string `json:"value,omitempty"`
	// Save saves what prepare shows (#2709).
	Save bool `json:"save,omitempty"`
	// RenameTo is the name update renames the application to (#2875).
	RenameTo string `json:"rename_to,omitempty"`
	IdentityInput
}

// Bundles exports and imports applications; nil on a deployment that cannot.
type Bundles interface {
	Export(ctx context.Context, actor application.Actor, ref string, release int) (any, error)
	Import(ctx context.Context, actor application.Actor, bundle string, mapping map[string]string) (any, error)
}

// Tool is the registered tool.
type Tool struct {
	Service *appsvc.Service
	Bundles Bundles
	// Renamer renames applications (#2875); nil refuses a rename.
	Renamer *apprename.Renamer
	// PortalURL is the portal's public address, which a filed approval
	// request's address is under (#3174); "" leaves it out.
	PortalURL string
}

// Register adds manage_application to the server.
func (t *Tool) Register(server *mcp.Server) {
	if t == nil || t.Service == nil || server == nil {
		return
	}
	toolkit.AddTool(server, &mcp.Tool{
		Name:        ToolName,
		Title:       "Manage Applications",
		Description: description + identityDescription + renameDescription + moveDescription,
		InputSchema: schema(),
		Annotations: toolkit.WriteAnnotations(true),
	}, func(ctx context.Context, req *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, any, error) {
		return t.HandleRequest(ctx, req, in)
	})
}

const description = "Applications: one record naming what a system built on the platform is made of — an " +
	"application database schema with its migrations, managed scripts (an endpoint or a form is its script's " +
	"binding), webhook sources and site environments for its pages — released together as a pinned set (portal assets " +
	"added before v1.200.0 stay parts; a new one is refused, its pages belong in a site). A release applies the " +
	"pending migrations and pins each script's and asset's newest version: from then on endpoints, schedules, " +
	"events and runs execute the pinned script version and the portal serves the pinned asset version, so saving " +
	"a script or an asset changes nothing live until the next release. AN AUTOMATION NEVER RELEASES: a script changes " +
	"rows or a mounted file. A release whose migration fails changes " +
	"nothing. rollback restores an earlier release's pins and reverts the migrations since when each has a down " +
	"migration. A part belongs to one application. The application database schema is a part too (kind schema), " +
	"added at any time, also to an application that grew from scratch tables or files: add_part kind schema " +
	"part_id \"<connection>/<schema>\" on an existing appdb connection you reach. A schema is migrated only " +
	"inside the application holding it (manage_schema refuses one no application holds), migrations applied " +
	"before it was added are adopted, and its scripts' statements run as a database role the platform creates " +
	"for the application, so only the application's own scripts read and write its schema. Everyone signed in " +
	"reads an application; its owner and " +
	"administrators edit it and add parts they own; administrators release, roll back, export and import, and " +
	"alone take out a part the current release pins or delete a released application. THE OWNER (#3753), not an " +
	"administrator, has the FIRST environment of an application with two or more: they release into it and roll it back, " +
	"and promote out of it files a request in Approvals that an administrator decides (APPROVAL_REQUIRED); after the approval call promote " +
	"again with the same release. The owner of an application with one environment adds one before it (add_environment with no after), " +
	"then releases into that. Their migrations change and read nothing outside that environment's schema. " +
	"export writes a release as a bundle (a managed resource) carrying no secret value, credential, data row or " +
	"run history, and names the connections and secrets it uses; import reads a bundle, maps each name to one on " +
	"this deployment (map), and creates or releases the application. Read the application-building knowledge " +
	"page (fetch mcp:knowledge_page:platform-applications) before building one. " +
	"SITE PARTS (#2679): a site environment part (kind site, part_id \"<site>/<environment>\") is linked or coupled (release_mode). " +
	"Both get the application's /endpoints/, cookies and viewer on the site's own address. A linked part moves only by manage_site " +
	"promote and rollback; a release moves it only when move_sites names it, and a rollback returns it only when the rolled-back " +
	"release moved it. A coupled part moves one step with every release and returns with every rollback. New parts are linked. " +
	"CONTRACT: the application declares contract_version (update, or contract on release), raised when a release breaks what its " +
	"front ends call; a site release's _application file declares the range it works with ({\"application\": \"store\", " +
	"\"contract\": \">=2 <4\"}). A release whose contract a site part's release excludes is refused naming it unless force is set " +
	"(administrator, recorded), and manage_site promote refuses a release that excludes the application's contract. " +
	"ENVIRONMENTS (#2696, #2709). An application runs in ordered environments, dev first and prod last (one, prod, when " +
	"created; add_environment environment=dev with no after puts dev first). Each has its own release, its own variables and " +
	"ALWAYS its own schema (add_environment schema=, default <schema>_<environment>, built from the last environment's " +
	"structure with no rows). SQL: write table names unqualified (invoices, never orders.invoices); a run's search path is its " +
	"environment's schema and its role reaches no other, and a schema-qualified name is refused when a script or migration is " +
	"saved; migrations name no role, the platform grants each environment's. Connections, base URLs, modes and keys come from " +
	"variables: platform.env(\"PAYMENTS_CONNECTION\"); never hard-code a connection name; give a variable a value per " +
	"environment where dev must not touch prod, one default where both may use the same service. A site environment calls the " +
	"application environment of the same name: shop-web/dev calls dev. release lands in the first environment; promote " +
	"environment=<name> moves a release one step and applies its migrations to that environment's schema; rows and variables " +
	"never move. rollback environment=<name> moves one back (the last when omitted). An application built before environments " +
	"names its schema: run prepare and save its change (save=true) before add_environment. The last environment is what " +
	"/endpoints/<name> and handlers with no environment run; another answers at /environments/<env>/endpoints/<name>, and a " +
	"schedule or webhook handler names one with manage_script handler_environment. Where who_may_release is people, an " +
	"agent's release, promote or rollback into the environment is refused, however the agent calls: a person does it on the application's page. " +
	"Where released_only is true, the environment runs only the script versions its release holds. " +
	"Before building or changing an application, read mcp:knowledge_page:platform-application-environments. " +
	"VARIABLES: set_variable variable=NAME value=... environment=<name> (omit for the application-wide default); scripts read " +
	"platform.env(\"NAME\") and platform.environment(). A value is plain text; to use a stored secret write {{secret:<name>}}, " +
	"filled only when a request carrying it is sent through a connection the secret allows. variables lists them (owner and administrators)."

// The argument and result keys environments and variables are named by.
const (
	keyApplication = "application"
	keyEnvironment = "environment"
	keyVariable    = "variable"
)

// JSON Schema words the input schema is written in.
const (
	keyType   = "type"
	keyDesc   = "description"
	keyEnum   = "enum"
	typString = "string"
	typBool   = "boolean"
)

func schema() map[string]any {
	out := baseSchema()
	props, _ := out["properties"].(map[string]any)
	maps.Copy(props, identityProperties())
	maps.Copy(props, linkfilter.Properties("update", "applications (list)"))
	return out
}

func baseSchema() map[string]any {
	str := func(desc string) map[string]any { return map[string]any{keyType: typString, keyDesc: desc} }
	num := func(desc string) map[string]any { return map[string]any{keyType: "integer", keyDesc: desc} }
	return map[string]any{
		keyType:    "object",
		"required": []string{"command"},
		"properties": map[string]any{
			"command":     map[string]any{keyType: typString, keyEnum: Commands, keyDesc: "The operation."},
			"application": str("The application, by name or id (every command but create, list and import)."),
			"name":        str("create: the application's name, a lowercase slug."),
			keyDesc:       str("create, update: what the application is. update leaves it as it is when omitted."),
			"rename_to":   str("update: the application's new name, a lowercase slug no other application or site holds (owner and administrators). The result's changes say what moved with it."),
			"connection":  str("create: the application database connection its schema is on (with schema). Same as add_part kind schema afterwards."),
			"schema": str("create: the schema whose migrations a release applies (with connection). Same as add_part kind schema afterwards. " +
				"add_environment: the schema the new environment runs in, created from the last environment's structure; <schema>_<environment> when omitted."),
			"save":        map[string]any{keyType: typBool, keyDesc: "prepare: save the changes prepare shows as new versions (administrators); omitted shows them."},
			"owner_email": str("update: move the application to another owner (administrators)."),
			"kind":        map[string]any{keyType: typString, keyEnum: application.Kinds, keyDesc: "add_part, remove_part: the kind of part."},
			"part_id":     str("add_part, remove_part, set_part: the script's id, the webhook source's name, for kind site \"<site>/<environment>\" (remove_part also takes an asset's id), or for kind schema \"<connection>/<schema>\" (the schema alone when you reach one application database connection)."),
			"note":        str("release: what the release is for."),
			"release_mode": map[string]any{
				keyType: typString, keyEnum: []string{application.ModeLinked, application.ModeCoupled},
				keyDesc: "add_part (kind site, default linked) and set_part: linked serves the site environment as a front end of the application " +
					"(its /endpoints/, cookies and viewer) and leaves it to the site's own promote and rollback; coupled also moves it one step " +
					"with every release and returns it with every rollback. Parts added before v1.163.0 are coupled.",
			},
			"contract_version": num("update: the contract version the application declares, a whole number raised by hand when a release breaks what " +
				"its front ends call; 0 declares none."),
			"contract": num("release: the contract version this release declares, saved once the release is recorded."),
			"move_sites": map[string]any{
				keyType: "array", "items": map[string]any{keyType: typString},
				keyDesc: "release: site parts (\"<site>/<environment>\") to move one step in this release, linked or not; a rollback of the release returns them.",
			},
			"force":      map[string]any{keyType: typBool, keyDesc: "release: release over a site part whose release does not accept the contract (administrator); the release records each one."},
			"to_release": num("rollback: the release whose pins to restore; the one before the release that runs when omitted. Right after a rollback name it, or release."),
			keyEnvironment: str("promote: the environment whose release moves to the next. rollback: the environment moved back (the last when omitted). " +
				"add_environment, remove_environment, set_environment: the environment. set_variable, delete_variable: the environment the variable " +
				"belongs to, omitted for the application-wide default."),
			"after":           str("add_environment: the environment the new one follows; omitted puts it first. It cannot follow the last."),
			releasepolicy.Key: map[string]any{keyType: typString, keyEnum: releasepolicy.Choices(), keyDesc: "add_environment (anyone when omitted), set_environment: " + releasepolicy.Description},
			"released_only":   map[string]any{keyType: typBool, keyDesc: "add_environment, set_environment: only the script versions its release holds run there, on a schedule, at an endpoint or by hand. An agent does not turn it off where who_may_release is people."},
			"own_schema":      map[string]any{keyType: typBool, keyDesc: "set_environment (true): move an environment that shares its schema onto <schema>_<env> of its own, built from the migrations with no rows; the rows stay with the last environment, which never moves. Refused while a job of the environment runs."},
			keyVariable:       str("set_variable, delete_variable: the variable's NAME (uppercase letters, digits and underscores)."),
			"value":           str("set_variable: the value, plain text up to 8 KiB; {{secret:<name>}} references a stored secret."),
			"release": num("export: the release to export; the current release when omitted. promote: the release environment ran when you looked; when it runs another one now, nothing is promoted and the answer names both, except for one an administrator approved. " +
				"rollback: the release environment runs and you take back; the same call sent twice then goes back once."),
			"bundle": str("import: the managed resource holding the bundle, by id or mcp:// URI. An import approves nothing: " +
				"forms_waiting in the answer names each form for people without a sign-in whose version waits for an administrator to read and approve it."),
			"map": map[string]any{
				keyType: "object", "additionalProperties": map[string]any{keyType: typString},
				keyDesc: "import: for each connection and secret name the bundle names, the name on this deployment it becomes.",
			},
		},
	}
}

// actorOf is who is calling.
func actorOf(ctx context.Context) application.Actor {
	pc := middleware.GetPlatformContext(ctx)
	if pc == nil {
		return application.Actor{}
	}
	email, subject := pc.ActingPerson()
	return application.Actor{Email: email, Admin: pc.IsAdmin, Subject: subject, Roles: pc.Roles, Agent: true}
}

// insideRun reports whether a managed-script run made the call.
func insideRun(ctx context.Context) bool {
	pc := middleware.GetPlatformContext(ctx)
	return pc != nil && pc.Source == middleware.SourceScript
}

// Handle runs one command with no request to ask the person through: a
// rename that waits on them is filed in Approvals.
func (t *Tool) Handle(ctx context.Context, in Input) (*mcp.CallToolResult, any, error) {
	return t.HandleRequest(ctx, nil, in)
}

// HandleRequest runs one command. A rename that waits on the person asks
// them through their client, or files a request (#2875).
func (t *Tool) HandleRequest(ctx context.Context, req *mcp.CallToolRequest, in Input) (*mcp.CallToolResult, any, error) {
	if why := runrefusal.Command(ToolName, in.Command); why != "" && insideRun(ctx) {
		return errorResult(why)
	}
	if in.Command == CmdUpdate && in.RenameTo != "" {
		return t.update(ctx, req, actorOf(ctx), in), nil, nil
	}
	if movesRelease(in.Command) {
		return t.move(ctx, req, actorOf(ctx), in), nil, nil
	}
	v, err := t.run(ctx, actorOf(ctx), in)
	if err != nil {
		return errorResult(message(err))
	}
	return jsonResult(v)
}

// handler carries out one command.
type handler func(ctx context.Context, actor application.Actor, in Input) (any, error)

// handlers is the dispatch table. The service's errors are the caller's
// message (message reads them), so they are returned as they are.
func (t *Tool) handlers() map[string]handler {
	s := t.Service
	return map[string]handler{
		CmdCreate: func(ctx context.Context, actor application.Actor, in Input) (any, error) {
			return s.Create(ctx, actor, application.Application{
				Name: in.Name, Description: deref(in.Description), Connection: in.Connection, Schema: in.Schema,
			})
		},
		CmdGet: func(ctx context.Context, _ application.Actor, in Input) (any, error) {
			st, err := s.StatusOf(ctx, in.Application)
			if err != nil {
				return nil, err
			}
			return opened{Status: st, Attributes: linkfilter.HeldBy(ctx, linkfilter.KindApplication, st.Application.Name)}, nil
		},
		CmdList: func(ctx context.Context, _ application.Actor, in Input) (any, error) {
			ids, narrows, err := in.IDs(ctx, linkfilter.KindApplication)
			if err != nil {
				return nil, err
			}
			apps, err := s.List(ctx)
			apps = slices.DeleteFunc(apps, func(a applisting.Listed) bool { return !linkfilter.Keep(ids, narrows, a.Name) })
			return listResult(apps, err)
		},
		CmdUpdate: func(ctx context.Context, actor application.Actor, in Input) (any, error) {
			a, err := t.updateRecord(ctx, actor, in.Application, in)
			if err != nil || !in.SetsAttributes() {
				return a, err
			}
			return updated{Application: a, Attributes: linkfilter.HeldBy(ctx, linkfilter.KindApplication, a.Name)}, nil
		},
		CmdDelete: func(ctx context.Context, actor application.Actor, in Input) (any, error) {
			if err := s.Delete(ctx, actor, in.Application); err != nil {
				return nil, err
			}
			return map[string]any{"deleted": in.Application}, nil
		},
		CmdAddPart: func(ctx context.Context, actor application.Actor, in Input) (any, error) {
			return s.AddPartMode(ctx, actor, in.Application, application.Part{Kind: in.Kind, ID: in.PartID, ReleaseMode: in.ReleaseMode})
		},
		CmdRemovePart: func(ctx context.Context, actor application.Actor, in Input) (any, error) {
			return s.RemovePart(ctx, actor, in.Application, in.Kind, in.PartID)
		},
		CmdSetPart: func(ctx context.Context, actor application.Actor, in Input) (any, error) {
			return s.SetPartMode(ctx, actor, in.Application, in.PartID, in.ReleaseMode)
		},
		CmdRelease: func(ctx context.Context, actor application.Actor, in Input) (any, error) {
			return s.ReleaseWith(ctx, actor, in.Application, appsvc.ReleaseOptions{
				Note: in.Note, MoveSites: in.MoveSites, Contract: in.Contract, Force: in.Force,
			})
		},
		CmdRollback: func(ctx context.Context, actor application.Actor, in Input) (any, error) {
			return s.RollbackShown(ctx, actor, in.Application, in.Environment, application.Back{To: in.ToRelease, Running: in.Release})
		},
		CmdPromote: t.promote,
		CmdPrepare: func(ctx context.Context, actor application.Actor, in Input) (any, error) {
			return s.Prepare(ctx, actor, in.Application, in.Save)
		},
		CmdAddEnvironment:    t.addEnvironment,
		CmdRemoveEnvironment: t.removeEnvironment,
		CmdSetEnvironment:    t.setEnvironment,
		CmdVariables:         t.variables,
		CmdSetVariable:       t.setVariable,
		CmdDeleteVariable:    t.deleteVariable,
		CmdReleases: func(ctx context.Context, _ application.Actor, in Input) (any, error) {
			return t.releases(ctx, in.Application)
		},
		CmdExport: t.bundle,
		CmdImport: t.bundle,
	}
}

func (t *Tool) run(ctx context.Context, actor application.Actor, in Input) (any, error) {
	h, ok := t.handlers()[in.Command]
	if !ok {
		h, ok = t.identityHandlers()[in.Command]
	}
	if !ok {
		return nil, &appsvc.RefusedError{Msg: fmt.Sprintf("unknown command %q", in.Command)}
	}
	return h(ctx, actor, in)
}

// opened is what get answers: where the application stands, and its
// attributes as the caller sees them (#3157).
type opened struct {
	*appsvc.Status
	Attributes linkfilter.Held `json:"attributes"`
}

// updated is an application an update set attributes on.
type updated struct {
	*application.Application
	Attributes linkfilter.Held `json:"attributes"`
}

// listed is what list answers.
type listed struct {
	Applications []applisting.Listed `json:"applications"`
	Total        int                 `json:"total"`
}

func listResult(apps []applisting.Listed, err error) (any, error) {
	if err != nil {
		return nil, fmt.Errorf("listing applications: %w", err)
	}
	total := len(apps)
	return listed{Applications: apps, Total: total}, nil
}

func (t *Tool) releases(ctx context.Context, ref string) (any, error) {
	a, err := t.Service.Find(ctx, ref)
	if err != nil {
		return nil, err
	}
	rels, err := t.Service.Store.Releases(ctx, a.ID)
	if err != nil {
		return nil, fmt.Errorf("listing releases: %w", err)
	}
	return map[string]any{"application": a.Name, "current_release": a.CurrentRelease, "releases": rels}, nil
}

func (t *Tool) bundle(ctx context.Context, actor application.Actor, in Input) (any, error) {
	if t.Bundles == nil {
		return nil, &appsvc.RefusedError{Msg: "this deployment cannot export or import applications: it has no managed resources"}
	}
	if in.Command == CmdExport {
		return t.Bundles.Export(ctx, actor, in.Application, in.Release)
	}
	return t.Bundles.Import(ctx, actor, in.Bundle, in.Map)
}

// message is the caller-facing text of an error.
func message(err error) string {
	switch {
	case errors.Is(err, application.ErrNotFound):
		return "no such application: " + err.Error()
	case errors.Is(err, application.ErrNameTaken), errors.Is(err, application.ErrSchemaHeld),
		errors.Is(err, application.ErrPartTaken), errors.Is(err, application.ErrNoPart),
		errors.Is(err, application.ErrNoRelease), errors.Is(err, application.ErrNotAllowed),
		errors.Is(err, application.ErrStale):
		return err.Error()
	}
	if refused, ok := errors.AsType[*appsvc.RefusedError](err); ok {
		return refused.Msg
	}
	return err.Error()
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
