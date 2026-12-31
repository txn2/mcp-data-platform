// Package scripthandler is what starts a managed script (#2441, #2434,
// #2435): its handlers. A handler is one of a list of kinds, each keeping its
// own table: an endpoint (script_endpoints), a schedule (script_schedules), a
// webhook source (script_webhook_handlers) and a data event, each new version
// of a file (script_data_handlers, #2439). A script may hold several handlers
// of each kind, and the read-only view script_handlers lists them all. The manage_script handler_* commands and the portal's handler routes
// carry out the same Service, so who may do what to which kind is decided in
// one place.
//
// Form is not a kind: an endpoint whose script defines form_spec(req) and
// form_submit(req, values) is a form, and the view reports its type as form.
package scripthandler

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epbinding"
	"github.com/txn2/mcp-data-platform/internal/endpoint/epform"
	"github.com/txn2/mcp-data-platform/internal/platform/callhandler"
	"github.com/txn2/mcp-data-platform/internal/platform/integration"
	"github.com/txn2/mcp-data-platform/internal/platform/scripthandler/scriptfind"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// The kinds of handler.
const (
	KindEndpoint = "endpoint"
	KindSchedule = "schedule"
	KindWebhook  = "webhook"
	// KindData is a data event: each new version of a stored file (#2439).
	KindData = "data"
	// KindProject is what happens in a project (#3740).
	KindProject = "project"
	// The tool-call kinds (#2436, #2634, #2635): bound by an administrator
	// to a connection's calls, kept in call_handlers.
	KindPolicy    = callhandler.KindPolicy
	KindTransform = callhandler.KindTransform
	KindWatch     = callhandler.KindWatch
	// KindIntegration is an operation's script (#2659), chosen by an
	// administrator in Admin > Settings > Integrations, kept in
	// integration_bindings.
	KindIntegration = "integration"
)

// integrationCreator is where an integration's script is chosen.
const integrationCreator = "an administrator, in Admin > Settings > Integrations"

// settingArgs is the setting a schedule's and a tool-call handler's
// arguments to its script are named by.
const settingArgs = "args"

// callSettings are the manage_script arguments every tool-call kind reads.
var callSettings = []string{
	fieldConnection, "operations", "personas", "users", "everyone", "conditions", settingArgs, "timeout_ms", "on_failure", "order", "approve",
}

// callCreator is who may create a tool-call handler.
const callCreator = "an administrator"

// The types a handler list filters on: every kind, form (an endpoint on a
// form script), and none (a script with no handler).
const (
	TypeForm = "form"
	TypeNone = "none"
)

// MaxPerKind is how many handlers of one kind a script may hold. Every
// handler can start runs, so the bound is what keeps one script from
// multiplying its own load: fifty schedules are fifty runs a minute.
const MaxPerKind = 20

// Kind is one kind of handler as the platform registers it.
type Kind struct {
	// Name is the kind's name: the kind argument and the view's kind column.
	Name string
	// Contract is the functions a script defines to hold a handler of this
	// kind, as a refusal names them.
	Contract string
	// Check refuses a source a handler of this kind could not run, nil when
	// it could. The save gate asks it of every handler the script holds.
	Check func(source string) error
	// Settings are the manage_script arguments the kind reads.
	Settings []string
	// Creator is who may create a handler of this kind.
	Creator string
}

// kinds is every kind the platform registers, in the order lists show them.
// A structure test holds it to the kinds the script_handlers view names.
var kinds = []Kind{
	{
		Name:     KindEndpoint,
		Contract: "handle(req), or form_spec(req) and form_submit(req, values) on a form",
		Check:    epbinding.Callable,
		Settings: []string{
			"endpoint", "methods", "path", "auth_mode", "callers", "bot_check", "checked_methods",
			"timeout_seconds", "max_memory_bytes", "max_body_bytes", "allowed_origins", "rate_limit",
			"caller_rate_limit", "ip_rate_limit", "response_mode", "page_cdns", "page_frame_origins",
			"page_connect_origins", "page_form_origins", fieldConnection, "decrypt_personas",
		},
		Creator: "an administrator; a form's owner on their own form",
	},
	{
		Name:     KindSchedule,
		Contract: "main()",
		Settings: []string{"cron", "timezone", settingArgs, fieldEndsOn},
		Creator:  "the script's owner or an administrator",
	},
	{
		Name:     KindWebhook,
		Contract: "main()",
		Settings: []string{"event_source"},
		Creator:  "the script's owner or an administrator; anyone but an administrator only for the source of a form they own",
	},
	{
		Name:     KindData,
		Contract: "main()",
		Settings: []string{"file", "approvers"},
		Creator:  "the script's owner or an administrator; anyone but an administrator only for a file they own",
	},
	{
		Name:     KindProject,
		Contract: "main()",
		Settings: []string{"project", "sub_projects", "events", "only_when"},
		Creator:  "the script's owner or an administrator; anyone but an administrator only for a project they lead",
	},
	{
		Name:     KindPolicy,
		Contract: callhandler.Contract(callhandler.KindPolicy),
		Check:    callhandler.CheckPolicy,
		Settings: append(append([]string{}, callSettings...), "items_path", "writes", "plan", "plan_margin"),
		Creator:  callCreator,
	},
	{
		Name:     KindTransform,
		Contract: callhandler.Contract(callhandler.KindTransform),
		Check:    callhandler.CheckTransform,
		Settings: append(append([]string{}, callSettings...), "protected"),
		Creator:  callCreator,
	},
	{
		Name:     KindWatch,
		Contract: callhandler.Contract(callhandler.KindWatch),
		Check:    callhandler.CheckWatch,
		Settings: callSettings,
		Creator:  callCreator,
	},
	{
		Name:     KindIntegration,
		Contract: integration.Contracts(),
		Check:    integration.Check,
		Settings: []string{},
		Creator:  integrationCreator,
	},
}

// Kinds is the name of every registered kind, in list order.
func Kinds() []string {
	out := make([]string, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, k.Name)
	}
	return out
}

// Types is every type a handler list filters on, in list order.
func Types() []string {
	return []string{KindEndpoint, TypeForm, KindSchedule, KindWebhook, KindData, KindProject, KindPolicy, KindTransform, KindWatch, KindIntegration, TypeNone}
}

// KindOf is the registered kind with the name.
func KindOf(name string) (Kind, bool) {
	for _, k := range kinds {
		if k.Name == name {
			return k, true
		}
	}
	return Kind{}, false
}

// ErrUnknownKind is a kind the platform does not register.
var ErrUnknownKind = errors.New("unknown handler kind")

// checkKind refuses a kind the platform does not register, naming the ones
// it does.
func checkKind(name string) (Kind, error) {
	if name == "" {
		return Kind{}, fmt.Errorf("kind is required: one of %s: %w", strings.Join(Kinds(), ", "), ErrInvalid)
	}
	k, ok := KindOf(name)
	if !ok {
		return Kind{}, &kindError{err: fmt.Errorf("unknown handler kind %q: one of %s", name, strings.Join(Kinds(), ", ")), kind: ErrUnknownKind}
	}
	return k, nil
}

// CheckTypes refuses a type a list cannot filter on.
func CheckTypes(types []string) error {
	for _, t := range types {
		if !slices.Contains(Types(), t) {
			return fmt.Errorf("unknown handler type %q: one of %s: %w", t, strings.Join(Types(), ", "), ErrInvalid)
		}
	}
	return nil
}

// isForm reports whether a source defines a form.
func isForm(source string) bool { return epform.DefinesSource(source) }

// handlerScriptsListed is the most scripts HandlerScripts names.
const handlerScriptsListed = 50

// HandlerScriptChoice is one script a tool-call handler of a kind can run.
type HandlerScriptChoice struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	DisplayName string `json:"display_name"`
	// Description is its first line.
	Description string `json:"description" example:"Refunds over a limit need an approval"`
	OwnerEmail  string `json:"owner_email"`
	// Projects are the names of the caller's projects that hold it.
	Projects []string `json:"projects" example:"Customer service"`
	// Version is the latest version, which defines the kind's entry.
	Version int `json:"version"`
	// Running is the version approved for handlers, 0 for none, and
	// RunningDefines whether it defines the entry too.
	Running        int  `json:"running_version"`
	RunningDefines bool `json:"running_defines"`
	// Parameters are the values its code asks for.
	Parameters []script.Param `json:"parameters"`
	// Full is that it holds the most handlers of the kind a script may.
	Full bool `json:"full"`
}

// HandlerScripts is what the Add handler dialog lists for a kind (#2650).
type HandlerScripts struct {
	Kind    string                `json:"kind"`
	Entry   string                `json:"entry"`
	Scripts []HandlerScriptChoice `json:"scripts"`
	// More says that more than the ones listed fit the search.
	More bool `json:"more"`
	// Others are found by the search and are not written for the kind (#3463).
	Others []HandlerScriptChoice `json:"others"`
	// Looked is how many scripts were read to find them.
	Looked int `json:"looked"`
}

// mainEntry is what a watch calls.
const mainEntry = "main()"

// entryNames are what each tool-call kind calls, as the dialog names it.
var entryNames = map[string]string{
	KindPolicy: "decide(call)", KindTransform: "transform(call, result)", KindWatch: mainEntry,
}

// maxScriptsLooked bounds the scripts read to find the ones a kind can run.
const maxScriptsLooked = 1000

// HandlerScripts is the scripts a policy, transform or watch can be bound to:
// those that run (not libraries) whose latest version defines the kind's
// entry, at most 50, with the version each would run as handlers, and apart
// from them the ones that match and do not. Every word of search is in the
// name, the first line, the owner or a project. An administrator's.
func (s *Service) HandlerScripts(ctx context.Context, kind, search string, c Caller) (HandlerScripts, error) {
	if !c.Admin {
		return HandlerScripts{}, errCallAdmin(kind)
	}
	k, ok := KindOf(kind)
	if !ok || k.Check == nil || !callhandler.IsKind(kind) {
		return HandlerScripts{}, fmt.Errorf("kind %q is not a tool-call handler: one of policy, transform, watch: %w", kind, ErrInvalid)
	}
	out := HandlerScripts{Kind: kind, Entry: entryNames[kind], Scripts: []HandlerScriptChoice{}, Others: []HandlerScriptChoice{}}
	lister, ok := s.Scripts.(interface {
		List(ctx context.Context, f script.ListFilter) ([]script.Script, error)
	})
	if !ok {
		return out, nil
	}
	notLibrary := false
	all, err := lister.List(ctx, script.ListFilter{Library: &notLibrary, Limit: maxScriptsLooked})
	if err != nil {
		return HandlerScripts{}, storeErr(err)
	}
	out.Looked = len(all)
	all, projects, err := scriptfind.Matching(ctx, all, search)
	if err != nil {
		return HandlerScripts{}, storeErr(err)
	}
	held, err := s.heldBy(ctx, kind)
	if err != nil {
		return HandlerScripts{}, err
	}
	s.sort(ctx, &out, all, k, projects)
	for i := range out.Scripts {
		out.Scripts[i].Full = held[out.Scripts[i].ID] >= MaxPerKind
	}
	return out, nil
}

// sort puts the scripts the kind can run apart from the others.
func (s *Service) sort(ctx context.Context, out *HandlerScripts, all []script.Script, k Kind, projects map[string][]string) {
	var fitting []*script.Script
	for i := range all {
		switch {
		case k.Check(all[i].Source) == nil:
			fitting = append(fitting, &all[i])
		case len(out.Others) < handlerScriptsListed:
			out.Others = append(out.Others, plainChoice(&all[i], projects))
		}
	}
	if len(fitting) > handlerScriptsListed {
		fitting, out.More = fitting[:handlerScriptsListed], true
	}
	out.Scripts = s.choices(ctx, fitting, k, projects)
}

// heldBy counts the handlers of a kind each script holds.
func (s *Service) heldBy(ctx context.Context, kind string) (map[string]int, error) {
	store, ok := s.Calls.(ConnectionStore)
	if s.Calls == nil || !ok {
		return map[string]int{}, nil
	}
	all, err := store.All(ctx)
	if err != nil {
		return nil, storeErr(err)
	}
	out := map[string]int{}
	for _, h := range all {
		if h.Kind == kind {
			out[h.ScriptID]++
		}
	}
	return out, nil
}

func plainChoice(sc *script.Script, projects map[string][]string) HandlerScriptChoice {
	out := HandlerScriptChoice{
		ID: sc.ID, Name: sc.Name, DisplayName: sc.DisplayName, Description: scriptfind.FirstLine(sc.Description), OwnerEmail: sc.OwnerEmail,
		Version: sc.Version, Projects: projects[sc.ID], Parameters: sc.Params,
	}
	if out.Projects == nil {
		out.Projects = []string{}
	}
	if out.Parameters == nil {
		out.Parameters = []script.Param{}
	}
	return out
}

// choices is each script as the dialog offers it for k: its latest version, the
// one approved for handlers, and whether that one defines k's entry too.
func (s *Service) choices(ctx context.Context, all []*script.Script, k Kind, projects map[string][]string) []HandlerScriptChoice {
	out := make([]HandlerScriptChoice, len(all))
	var g errgroup.Group
	g.SetLimit(rowsAtOnce)
	for i, sc := range all {
		g.Go(func() error {
			out[i] = plainChoice(sc, projects)
			s.approvedOf(ctx, sc, k, &out[i])
			return nil
		})
	}
	_ = g.Wait()
	return out
}

func (s *Service) approvedOf(ctx context.Context, sc *script.Script, k Kind, choice *HandlerScriptChoice) {
	if s.Versions == nil {
		return
	}
	choice.Running, _, _ = s.Versions.State(ctx, sc)
	choice.RunningDefines = choice.Running == sc.Version
	if choice.Running > 0 && choice.Running != sc.Version {
		src, ok := s.Versions.Source(ctx, sc, choice.Running)
		choice.RunningDefines = ok && k.Check(src) == nil
	}
}
