// Package toolwrite answers one question about one platform tool call: does it
// persist something that outlives the call?
//
// The question has one caller today — the write barrier a managed script's
// draft run puts in front of platform.call (#1664) — and one property that
// makes it worth its own package: it is decided by a declared table rather than
// inferred, so what a draft will and will not do is readable in one file.
//
// # Deny by default
//
// A tool no rule here names is reported as writing. The alternative fails in
// the one direction that matters: a classifier that guesses "read" on a tool it
// has never seen lets a draft land data, which is the defect this exists to
// close. Guessing "write" costs an author a refusal that names the tool and
// tells them how to proceed.
//
// # Why a table and not the MCP annotations
//
// MCP carries ReadOnlyHint, and where a toolkit sets it the value here agrees
// with it. It cannot be the source, for two reasons. Most of the platform's
// tools set no annotation at all, so reading them would classify most of the
// surface as unknown. And the platform's management surface is action-based —
// one tool name covering manage_resource create and manage_table list — so a
// hint attached to a tool cannot separate the half that writes from the half
// that does not. The unit of classification is the call, not the tool.
//
// TestEveryRegisteredToolIsClassified (test/structure) refuses a tool the
// platform registers that no rule here names, so the table cannot quietly go
// stale behind a new toolkit.
//
// # What "writes" means
//
// A call writes when it changes what a later reader of the platform sees: a
// stored record, a registration, a file, an upstream resource. The machinery
// every call produces — an audit row, a session's discovery state, a metric —
// is not a write in this sense. It is produced by refused calls too, and a
// deployment that counted it would have no read-only surface at all.
package toolwrite

import (
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/gqlschema"
	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// Decision is what the classifier concluded about one call.
type Decision struct {
	// Writes reports whether the call may persist something that outlives it.
	Writes bool
	// Call names the call the way a refusal names it: the tool, plus the
	// action or command that decided it where the tool has one.
	Call string
	// Declared reports whether this call's class was actually decided, rather
	// than fallen back to. A caller distinguishes them because the two
	// refusals ask for different things: a declared write asks whether the
	// author meant to persist, an undeclared one says the platform cannot tell.
	// It is false both for a tool no rule names and for a call whose rule could
	// not read the argument it decides on.
	Declared bool
	// post is the api operation a refused POST sends, which an administrator
	// may mark as only reading (#2921); nil for every other call.
	post *operation
}

// operation is an api operation as a script addressed it: a method and path,
// or an operation id.
type operation struct{ connection, path, id string }

// String names the operation to mark, as the script gave it.
func (o operation) String() string {
	named := "POST " + o.path
	if o.path == "" {
		named = fmt.Sprintf("POST operation %q", o.id)
	}
	return fmt.Sprintf("%s on connection %q", named, o.connection)
}

// ReadOnlyMark says what lets a draft make a POST that only reads without
// allow_writes (#2921). The refusal, manage_script help and
// docs/server/api-gateway.md all say it in these words.
const ReadOnlyMark = "An administrator can mark a POST that only reads under \"Operations that only read\" " +
	"on its connection, and a draft then makes it as it does a GET."

// Refusal states why a draft did not make this call, in the words the author
// needs to act on it.
//
// A tool the platform classifies and a tool it does not get different sentences,
// because the author's next move differs: the first is a decision about whether
// this draft should persist, the second is the platform saying it cannot tell,
// which a reader must not mistake for a judgment about the tool.
func (decision Decision) Refusal() string {
	if decision.Declared {
		return fmt.Sprintf(
			"%s persists outside this run, and a draft run does not write. "+
				"Run the draft with allow_writes to let it write for real, and it will report what it wrote.",
			decision.Call)
	}
	return fmt.Sprintf(
		"the platform cannot tell whether %s persists, so a draft run does not make it. "+
			"Run the draft with allow_writes to let it write for real, and it will report what it wrote.",
		decision.Call)
}

// RefusedError is a call a write barrier stopped. Its text (Decision.Refusal)
// may repeat what the script wrote, such as a method or an action no rule
// knows; ForAuthor adds what only the script's author reads, and Named is what
// may be shown to somebody else.
type RefusedError struct {
	// Tool is the tool the script called, as it named it.
	Tool string
	// Method is the HTTP method an api_invoke_endpoint call would have sent,
	// empty for another tool and for a call whose method could not be read.
	Method string

	decision Decision
}

// Refused is the error of a call to tool the barrier stopped on this decision.
func (decision Decision) Refused(tool string) *RefusedError {
	e := &RefusedError{Tool: strings.TrimSpace(tool), decision: decision}
	if method, ok := strings.CutPrefix(decision.Call, ToolInvokeEndpoint+" "); ok && httpMethods[method] {
		e.Method = method
	}
	return e
}

// Error is the refusal, as the records of a run keep it.
func (e *RefusedError) Error() string { return e.decision.Refusal() }

// ForAuthor is the refusal as the person drafting the script reads it. For an
// api POST it also says an administrator can mark an operation that only reads
// (#3182), and names the one to mark unless stored: a path can carry a value,
// so an answer that is kept leaves it out.
func (e *RefusedError) ForAuthor(stored bool) string {
	switch {
	case e.decision.post == nil:
		return e.Error()
	case stored:
		return e.Error() + " " + ReadOnlyMark
	}
	return e.Error() + " " + ReadOnlyMark + " The operation to mark is " + e.decision.post.String() + "."
}

// Named is the refused call in the platform's own words: the tool, and the
// method of an api call. It holds nothing a script can put a value in, so a
// tool no rule names, whose name is the script's text, is not repeated.
func (e *RefusedError) Named() string {
	switch {
	case !Classified(e.Tool):
		return "a tool the platform cannot classify"
	case e.Method != "":
		return e.Tool + " " + e.Method
	}
	return e.Tool
}

// httpMethods are the methods a refusal names: HTTP's and WebDAV's.
var httpMethods = set("GET", "HEAD", "OPTIONS", "POST", "PUT", "PATCH", "DELETE",
	"PROPFIND", "PROPPATCH", "REPORT", "MKCOL", "MKCALENDAR", "MOVE", "COPY", "LOCK", "UNLOCK")

// MethodResolver reports the HTTP method an api_invoke_endpoint operation_id is
// invoked with. The api gateway holds the parsed specs that answer it, so the
// composition root supplies this; a caller with none leaves the operation_id
// form unresolved, and it is then classified as a write like anything else the
// table cannot read.
type MethodResolver func(connection, spec, operationID string) (method string, ok bool)

// Classifier decides one call's class. The zero value works: it classifies the
// operation_id form of an api gateway call, and every tool no rule here names,
// as a write. A MethodResolver is how a caller holding the live api connections
// narrows the first of those.
type Classifier struct {
	// ResolveMethod resolves an api_invoke_endpoint operation_id to its method.
	ResolveMethod MethodResolver
	// OnlyReads reports whether an api_invoke_endpoint call is an operation an
	// administrator marked as only reading (#2921). Nil marks none.
	OnlyReads func(args map[string]any) bool
}

// Classify reports whether calling tool with args persists anything.
func (c Classifier) Classify(tool string, args map[string]any) Decision {
	name := strings.TrimSpace(tool)
	if readOnlyTools[name] {
		return Decision{Call: name, Declared: true}
	}
	if writeTools[name] {
		return Decision{Writes: true, Call: name, Declared: true}
	}
	if rule, ok := actionTools[name]; ok {
		return rule.classify(name, args)
	}
	switch name {
	case ToolInvokeEndpoint:
		return c.classifyInvoke(name, args)
	case ToolGraphQLQuery:
		return classifyGraphQL(name, args)
	}
	return Decision{Writes: true, Call: name}
}

// Tool names this package rules on by something other than a fixed action set.
// They are literals rather than imports because a classifier that pulled in a
// toolkit to read one constant would depend on the whole toolkit, and the
// structural gate already fails when a registered name has no rule.
const (
	// ToolInvokeEndpoint is the api gateway's HTTP call, classified by the
	// method it sends.
	ToolInvokeEndpoint = "api_invoke_endpoint"
	// ToolGraphQLQuery is the graphql kind's document call, classified by
	// whether the operation that will execute is a mutation.
	ToolGraphQLQuery = "graphql_query"
)

// readOnlyTools is every tool whose every call persists nothing.
//
// The list is deliberately literal. Each entry is a promise about a specific
// tool, and a pattern would extend that promise to names nobody has read.
var readOnlyTools = map[string]bool{
	// The platform's own orientation surface.
	"platform_info":    true,
	"list_connections": true,
	// Discovery.
	"search": true,
	"fetch":  true,
	// Trino. trino_execute and trino_export are absent: the first is the DDL
	// and DML tool, the second lands an asset.
	"trino_query":          true,
	"trino_browse":         true,
	"trino_describe_table": true,
	// Object storage. s3_object is action-based and ruled on below.
	"s3_list": true,
	// The two catalog reads. Their siblings api_invoke_endpoint and
	// graphql_query are ruled on by what they send.
	"api_discover":     true,
	"graphql_discover": true,
	// platform.query on an application database: one statement in a READ
	// ONLY transaction that is always rolled back, so nothing it does persists
	// (#2428). It is a host call, not a tool.
	"appdb.query": true,
	// platform.read_resource (#2616): a managed resource's bytes, read through
	// the run's resources/read. It is a host call, not a tool.
	"resource.read": true,
	// platform.require_approved (#2439): whether a version of a file is
	// approved. The request a run files for one that is not is the run's own,
	// after it has stopped. It is a host call, not a tool.
	"approval.require": true,
	// platform.transaction's steps that write nothing themselves (#2402):
	// opening the transaction, a read in it, and ending it. A write in it is
	// appdb.tx_execute, which the barrier refuses in a draft, so a commit
	// commits only what the draft was allowed to write.
	"appdb.begin":    true,
	"appdb.tx_query": true,
	"appdb.commit":   true,
	"appdb.rollback": true,
	// A savepoint writes nothing of its own (#2452); the statements inside
	// it are classified as they run.
	"appdb.savepoint":   true,
	"appdb.release":     true,
	"appdb.rollback_to": true,
	// query_iter's cursor (#2454): a query read in pages, in a READ ONLY
	// transaction of its own or in the run's, where a write is tx.execute.
	"appdb.cursor_open":  true,
	"appdb.cursor_fetch": true,
	"appdb.cursor_close": true,
	// copy_out reads a query in a READ ONLY transaction (#2453); the output
	// it writes is an export, which a draft previews.
	"appdb.copy_out": true,
}

// writeTools is every tool whose every call persists something. They are named
// rather than left to the fallback so a refusal can say the platform knows what
// this call does, which is a different sentence from the one an unrecognized
// tool gets.
var writeTools = map[string]bool{
	// The asset library's write half.
	"save_asset": true,
	// The knowledge loop's two writes: an insight applied to a sink, and a
	// record captured into memory.
	"apply_knowledge": true,
	"memory_capture":  true,
	// Executing a saved script is the write everything else here guards: it
	// runs the platform version, with its own outputs and its own state.
	"run_script": true,
	// Trino's DDL and DML tool, and the three export tools, each of which
	// lands an asset or an object.
	"trino_execute":  true,
	"trino_export":   true,
	"api_export":     true,
	"graphql_export": true,
	// platform.execute on an application database: one statement committed
	// in a transaction of its own (#2428). It is a host call, not a tool.
	"appdb.execute": true,
	// A write in a script's transaction, and a batch, in a transaction of its
	// own or in the script's (#2402). A batch is a write whatever its
	// statements are: it is sent as one, and its SQL is not read here.
	"appdb.tx_execute": true,
	"appdb.tx_batch":   true,
	"appdb.batch":      true,
	"appdb.copy_in":    true,
	// platform.maintain: ANALYZE, VACUUM or REINDEX (#2410).
	"appdb.maintain": true,
}

// actionRule classifies one tool by the value of one argument.
type actionRule struct {
	// arg is the argument carrying the action or command.
	arg string
	// reads is the value set that persists nothing. Every other value —
	// including an absent, empty or non-string one — writes, which is the
	// deny-by-default rule applied within a tool.
	reads map[string]bool
	// writes is the value set that persists. It does not change what Classify
	// answers: a value in neither set writes as well. It exists so that every
	// verb a tool's schema admits is named here by someone who read it, and
	// TestEveryActionVerbIsClassified (test/structure) fails on a verb in
	// neither set (#1827).
	writes map[string]bool
	// split names the verbs that read or write by a second argument, and the
	// rule that argument is classified by (#1821). manage_script command=state
	// reads the state or sets it depending on state_action, so the command
	// alone cannot answer. A verb listed here is classified by its rule
	// instead of by reads.
	split map[string]actionRule
	// writesWith names the read verbs that write when a second argument is
	// given at all, whatever its value: manage_asset capture draws and stores
	// nothing, and with resource it files the picture (#3131).
	writesWith map[string]string
}

// HelpVerb is the command or action internal/toolhelp answers on every tool
// that chooses its operation by one (#2815): the tool's parameters, read from
// its schema. It reads, on every action tool, before the tool's own table is
// consulted, because it is in no tool's advertised enum and so in no table
// (#2827). TestEveryHelpAnswerIsARead (test/structure) holds the two together.
const HelpVerb = "help"

// classify applies one action rule.
func (r actionRule) classify(tool string, args map[string]any) Decision {
	action := argValue(args, r.arg)
	call := tool
	if action != "" {
		call = tool + " " + r.arg + "=" + action
	}
	if strings.EqualFold(action, HelpVerb) {
		return Decision{Call: call, Declared: true}
	}
	if sub, ok := r.split[action]; ok {
		return sub.classify(call, args)
	}
	if arg, ok := r.writesWith[action]; ok && args[arg] != nil {
		return Decision{Writes: true, Call: call + " " + arg, Declared: true}
	}
	return Decision{Writes: !r.reads[action], Call: call, Declared: true}
}

// argValue reads one argument as the trimmed string a rule matches on; a
// missing or non-string argument is the empty string.
func argValue(args map[string]any, arg string) string {
	v, _ := args[arg].(string)
	return strings.TrimSpace(v)
}

// actionTools is the platform's action-based surface: one tool name covering a
// set of verbs, of which some read.
//
// Each entry names every verb its tool's schema admits, as a read or as a
// write. A verb in neither set is still classified as a write, which is the
// same default the package as a whole takes, applied one level down, and it is
// why a new manage_asset action cannot silently start persisting inside
// drafts. It is not left at that default, though: a read verb nobody named is
// one a draft refuses, silently, until somebody notices, which happened twice
// (#1821, and manage_resource get and list). TestEveryActionVerbIsClassified
// (test/structure) reads each tool's advertised verb enum and fails on a verb
// named in neither set (#1827).
var actionTools = map[string]actionRule{
	// manage_asset: the asset library's content, versions, shares and
	// collections. Its content verbs (locate, get_content, outline, stats,
	// diff) read; patch writes.
	"manage_asset": {arg: "action", reads: set(
		"list", "get", "list_versions", "search", "provenance",
		"locate", "get_content", "outline", "stats", "diff",
		"list_shares", "list_collections", "get_collection",
		"list_recents", "list_favorites", "list_trash", "list_views", "run_view",
		// capture draws the asset and stores nothing (#2980), unless it is
		// given a resource to file the picture in (#3131): writesWith.
		"capture",
	), writes: set(
		"update", "delete", "revert", "patch", "share", "revoke_share",
		"create_collection", "update_collection", "delete_collection", "set_sections",
		"restore", "verify", "unverify", "publish_version", "unpublish",
		// export files the asset as a managed resource (#3001).
		"export",
	), writesWith: map[string]string{"capture": "resource"}},
	// manage_table: the tables registered over a managed file.
	"manage_table": {arg: "action", reads: set("list", "check"), writes: set("register", "unregister")},
	// manage_resource: get reads what is filed at an address and list reports
	// a folder. extract writes a file per archive member.
	// manage_resource: download_link stores nothing (a signed link; a single
	// download is recorded when it is fetched, not when it is made, #2847).
	"manage_resource": {arg: "action", reads: set("get", "list", "download_link",
		// The text of a file (#3692).
		"outline", "locate", "get_content", "stats", "diff"), writes: set(
		"create", "replace_content", "patch", "update", "copy", "move", "delete", "extract", "upload_link",
	)},
	// manage_feedback: create, reply, resolve, the two validation verbs,
	// edit and delete of one message (#2514), a change to a topic (#3597), and
	// a report to the platform's operator (#2891) write.
	"manage_feedback": {arg: "action", reads: set("list", "get"), writes: set(
		"create", "reply", "resolve", "request_validation", "respond_validation", "edit", "update", "delete", "report",
	)},
	// memory_manage: the three listings read. An empty command renders the
	// tool's help, which persists nothing.
	"memory_manage": {arg: "command", reads: set(
		"list", "review_stale", "review_duplicates", "",
	), writes: set("update", "forget", "consolidate")},
	// manage_schema (#2404): plan runs the pending migrations and rolls them
	// back, so it persists nothing; add keeps a migration, and apply and down
	// change the application's schema.
	"manage_schema": {arg: "command", reads: set(
		"status", "plan", "history", "describe",
	), writes: set("add", "apply", "down")},
	// manage_application (#2411, #2412): release and rollback move what an
	// application serves, export writes a bundle resource, import creates or
	// releases an application.
	"manage_application": {arg: "command", reads: set(
		"get", "list", "releases", "variables", "identity_providers", "sessions",
	), writes: set("create", "update", "delete", "add_part", "remove_part", "set_part", "release", "rollback", "export", "import",
		"promote", "add_environment", "remove_environment", "set_environment", "set_variable", "delete_variable",
		// prepare saves new versions when save is set (#2709).
		"prepare",
		// An environment's own identity provider and its sessions (#2878).
		"set_identity_provider", "remove_identity_provider", "end_sessions")},
	// manage_project (#2892): every change to a project's record, team,
	// links, relations and pages persists, and so does every change to its
	// epics, work items and work key (#3259), its comments, following,
	// logbooks, attribute groups (#3742) and dates (#3592).
	"manage_project": {arg: "command", reads: set(
		"list", "get", "items", "knowledge", "read_page", "attributes", "projects_of", "timeline",
		"epics", "work_list", "work_counts", "work_get", "standing", "my_work", "logs", "log_list", "report", "reports",
		"help", "page_versions", "comments", "log_history", "dates",
	), writes: set(
		"create", "update", "delete", "set_member", "remove_member", "link", "unlink", "relate", "unrelate", "add_page", "update_page",
		"epic_create", "epic_update", "work_create", "work_update", "work_archive", "work_restore", "set_key",
		"log_add", "log_update", "log_remove", "log_restore", "log_on", "log_off", "log_close", "log_open", "group_on", "group_off", "page_move", "page_remove", "report_save", "report_remove",
		"comment_add", "comment_update", "comment_remove", "comment_resolve", "comment_reopen", "follow", "unfollow",
		"date_set", "date_remove",
	)},
	// manage_chat (#3605): reading marks nothing as read.
	"manage_chat": {arg: "command", reads: set("list", "read", "search", "about", "read_file"), writes: set(
		"send", "edit", "delete", "react", "mark_read",
	)},
	// manage_site (#2518): publish writes a release, promote and rollback
	// move what an environment serves, crawl publishes a copied site, and
	// set_domain changes who a domain answers (#2619). typecheck queues a
	// stored check of a release (#2793), and capture may file its picture as a
	// managed resource (#2949), as export files a release's zip (#3093).
	"manage_site": {
		arg: "command", reads: set(
			"get", "list", "releases", "deployments", "domains", "imports", "build_report", "symbolicate",
			// A branch compared with its original (#2893).
			"branch_check",
			// What each of a list of paths gets on an environment (#3150).
			"check_paths",
			// What changed in what two releases serve (#3571).
			"compare",
			// The text of a site's files (#3692).
			"outline", "locate", "get_content", "stats", "diff",
		), writes: set("create", "update", "delete", "set_environment", "publish", "patch", "promote", "rollback", "release_branch", "close_branch",
			"add_domain", "set_domain", "remove_domain", "crawl", "grant", "revoke", "remove_environment", "typecheck", "capture", "export"),
		// domains lists; with hostname it checks that domain's certificate
		// again and stores what it found (#3114).
		writesWith: map[string]string{"domains": "hostname"},
	},
	// manage_approval (#2437, #2494): submit files a request and decide
	// decides one; list and get read.
	"manage_approval": {arg: "command", reads: set("list", "get"), writes: set("submit", "decide")},
	// manage_prompt: use renders a stored prompt and writes nothing.
	"manage_prompt": {arg: "command", reads: set(
		"list", "get", "use", "locate", "get_content", "outline", "stats", "diff",
	), writes: set("create", "update", "delete", "patch", "attach_script", "detach_script")},
	// manage_script: authoring and scheduling write. test and recording
	// read: a test answers from a recording and writes nothing. state reads unless its
	// state_action sets or clears, and an absent state_action is a get, as
	// scriptlayer treats it. run_draft is a write because a draft may write
	// when asked to, and a run may not start another run at all, which
	// scriptlayer refuses on its own before this rule is consulted.
	"manage_script": {arg: "command", reads: set(
		"get", "list", "validate", "help",
		"locate", "get_content", "outline", "stats", "diff",
		"versions", "runs", "get_run", "test", "recording", "handler_list", "handler_get", "handler_test",
	), writes: set(
		"create", "update", "delete", "patch", "run_draft", "cancel_run", "mark_looked_at", "form_preview",
		"handler_set", "handler_enable", "handler_disable", "handler_delete", "handler_environment", "handler_call",
	), split: map[string]actionRule{
		"state": {arg: "state_action", reads: set("", "get"), writes: set("set", "clear")},
	}},
	// s3_object: a GET presign mints a download URL and stores nothing. A PUT
	// presign mints an upload URL, a bearer credential that writes the key
	// until it expires, so it is a write (#2533); an absent method is GET, as
	// the handler reads it.
	"s3_object": {arg: "action", reads: set("get", "metadata"), writes: set("put", "copy", "delete"), split: map[string]actionRule{
		"presign": {arg: "method", reads: set("", "GET", "get"), writes: set("PUT", "put")},
	}},
	// notify: list reads. send and publish leave a message in somebody else's
	// chat client or inbox, which nothing can take back -- the most literal
	// write on this list, whatever it does to the platform's own tables.
	"notify": {arg: "action", reads: set("list"), writes: set("send", "publish")},
}

// ActionTools names every tool classified by the value of an action argument,
// sorted. It is what the verb-coverage gate iterates.
func ActionTools() []string {
	return sortedKeys(actionTools)
}

// UnclassifiedVerbs reports what an action tool's schema admits that its rule
// does not name, one sentence per problem (#1827).
//
// enumOf answers the values the tool's advertised input schema admits for one
// argument, and ok=false when the schema carries no enum for it: a verb
// argument described only in prose cannot be checked, which is a problem in
// its own right. A split verb's second argument is checked the same way.
// A tool with no rule here reports that.
func UnclassifiedVerbs(tool string, enumOf func(arg string) ([]string, bool)) []string {
	rule, ok := actionTools[strings.TrimSpace(tool)]
	if !ok {
		return []string{tool + " has no action rule in internal/toolwrite"}
	}
	problems := rule.unclassified(tool, enumOf)
	for _, verb := range sortedKeys(rule.split) {
		problems = append(problems, rule.split[verb].unclassified(tool+" "+rule.arg+"="+verb, enumOf)...)
	}
	return problems
}

// unclassified checks one rule's argument against the values the schema
// admits for it.
func (r actionRule) unclassified(subject string, enumOf func(arg string) ([]string, bool)) []string {
	values, ok := enumOf(r.arg)
	if !ok {
		return []string{subject + ": the schema gives " + r.arg + " no enum, so its verbs cannot be checked"}
	}
	var problems []string
	for _, v := range values {
		if r.reads[v] || r.writes[v] {
			continue
		}
		if _, isSplit := r.split[v]; isSplit {
			continue
		}
		problems = append(problems, fmt.Sprintf("%s: %s=%q is named in neither its reads nor its writes", subject, r.arg, v))
	}
	return problems
}

// sortedKeys returns a table's keys in order, so what is read off one is
// reported deterministically.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// The built-in util connection's fetch_url (internal/platform/utilconn): a
// POST that reads a public URL through the egress guard and writes nothing
// (#2976). Literals, for the reason the tool names above are.
const (
	utilConnection  = "util"
	utilFetchMethod = "POST"
	utilFetchPath   = "/util/fetch"
	utilFetchOpID   = "fetch_url"
)

// builtinRead reports whether a call is the util connection's fetch_url,
// addressed by method and path or by operation id: a read every deployment
// has, so no administrator has to mark it. A call that asks its upstream to
// act on another method is not.
func builtinRead(args map[string]any) bool {
	if strings.TrimSpace(str(args["connection"])) != utilConnection || overridesMethod(args) {
		return false
	}
	if id := strings.TrimSpace(str(args["operation_id"])); id != "" {
		return id == utilFetchOpID && str(args["method"]) == "" && str(args["path"]) == ""
	}
	path, _, _ := strings.Cut(strings.TrimSpace(str(args["path"])), "?")
	return strings.EqualFold(strings.TrimSpace(str(args["method"])), utilFetchMethod) && strings.TrimRight(path, "/") == utilFetchPath
}

// readMethods are the HTTP methods that read. PROPFIND and REPORT are WebDAV's
// reads (RFC 3253 defines REPORT as safe; CalDAV's calendar-query and
// calendar-multiget are REPORTs), and belong here for the same reason GET does;
// MKCOL, MOVE and COPY are its writes and are absent.
var readMethods = map[string]bool{"GET": true, "HEAD": true, "PROPFIND": true, "REPORT": true}

// classifyInvoke classifies an api gateway call by the method it sends.
//
// A call addressed by method+path carries its own answer. One addressed by
// operation_id carries an id whose method lives in the connection's parsed
// spec, which is why a resolver exists: without one the call is a write, and an
// author drafting a read-only pull would be refused for addressing it the way
// api_discover told them to.
func (c Classifier) classifyInvoke(tool string, args map[string]any) Decision {
	if builtinRead(args) {
		return Decision{Call: tool + " " + utilFetchMethod, Declared: true}
	}
	method := c.methodOf(args)
	if method == "" {
		// The addressing named an operation nothing here could resolve to a
		// method. That is not a judgment about the call, so it is reported the
		// way an unrecognized tool is: the platform cannot tell.
		return Decision{Writes: true, Call: tool}
	}
	reads, overridden := readMethods[method] || (c.OnlyReads != nil && c.OnlyReads(args)), overridesMethod(args)
	decision := Decision{Writes: !reads || overridden, Call: tool + " " + method, Declared: true}
	if decision.Writes && method == http.MethodPost && !overridden {
		decision.post = postOf(args)
	}
	return decision
}

// methodOf is the method a call sends: the one it names, or its operation's;
// "" when neither can be read.
func (c Classifier) methodOf(args map[string]any) string {
	if method := strings.TrimSpace(str(args["method"])); method != "" {
		return strings.ToUpper(method)
	}
	id := strings.TrimSpace(str(args["operation_id"]))
	if id == "" || c.ResolveMethod == nil {
		return ""
	}
	method, ok := c.ResolveMethod(str(args["connection"]), str(args["spec"]), id)
	if !ok {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(method))
}

// postOf is the operation a POST addresses, its path without the query, which
// a mark does not name.
func postOf(args map[string]any) *operation {
	path, _, _ := strings.Cut(strings.TrimSpace(str(args["path"])), "?")
	return &operation{
		connection: strings.TrimSpace(str(args["connection"])), path: path,
		id: strings.TrimSpace(str(args["operation_id"])),
	}
}

// overridesMethod reports whether a call asks its upstream to act on another
// method than the one it is sent with, as many do on a header or a query
// parameter: what is sent as a read is then whatever that names. A query
// written in path is read by its names, as query_params is.
func overridesMethod(args map[string]any) bool {
	headers, _ := args["headers"].(map[string]any)
	query, _ := args["query_params"].(map[string]any)
	inPath := pathtemplate.QueryValues(pathtemplate.ReadAddress(str(args["path"])).Query)
	return slices.ContainsFunc([]map[string]any{headers, query, inPath}, func(given map[string]any) bool {
		for name := range given {
			if namesMethod(name) {
				return true
			}
		}
		return false
	})
}

// namesMethod reports whether a header or a query parameter of this name says
// which method a request stands for.
func namesMethod(name string) bool {
	name = strings.TrimSpace(name)
	switch strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(name)) {
	case "xhttpmethodoverride", "xhttpmethod", "xmethodoverride":
		return true
	case "method":
		return strings.HasPrefix(name, "_")
	}
	return false
}

// classifyGraphQL classifies a graphql call by the operation that will execute.
//
// A document the platform cannot parse is a write: graphql_query would refuse
// it too, and a barrier that let an unparseable document through on the grounds
// that it could not read it would be classifying by its own failure.
func classifyGraphQL(tool string, args map[string]any) Decision {
	doc, err := gqlschema.Parse(str(args["query"]), strings.TrimSpace(str(args["operation_name"])))
	if err != nil {
		return Decision{Writes: true, Call: tool, Declared: true}
	}
	kind := doc.Kind()
	return Decision{
		Writes:   kind == gqlschema.OperationMutation,
		Call:     tool + " " + string(kind),
		Declared: true,
	}
}

// str reads a string argument, yielding "" for an absent or differently typed
// one. A tool call's arguments arrive as JSON, so a caller can put anything
// under a key; a non-string where a string belongs is not this package's
// refusal to write, it is the tool's.
func str(v any) string {
	s, _ := v.(string)
	return s
}

// set builds a lookup from its arguments.
func set(values ...string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, v := range values {
		out[v] = true
	}
	return out
}

// ReadOnly reports whether EVERY call to a tool persists nothing, which is
// what an MCP client reads readOnlyHint to learn. It is the per-tool half of
// this package's per-call question: a tool whose actions split (manage_asset,
// s3_object) is not read-only however the one call in hand is classified,
// because the annotation describes the tool and not the call (#1692).
//
// The registration sites advertise the hint and a structural gate holds the two
// together, so a tool classified here and annotated otherwise fails the build
// rather than telling a client the opposite of what a draft run believes.
func ReadOnly(tool string) bool {
	return readOnlyTools[strings.TrimSpace(tool)]
}

// Classified reports whether any rule here names the tool, whatever it decides
// about a given call. The structural gate asks this of every tool the platform
// registers; a caller deciding one call asks Classify.
func Classified(tool string) bool {
	name := strings.TrimSpace(tool)
	if readOnlyTools[name] {
		return true
	}
	if writeTools[name] {
		return true
	}
	if _, ok := actionTools[name]; ok {
		return true
	}
	return name == ToolInvokeEndpoint || name == ToolGraphQLQuery
}

// Names is every name a rule here classifies, sorted: the platform's tools and
// the host calls a script's application database members make.
func Names() []string {
	names := slices.Concat([]string{ToolInvokeEndpoint, ToolGraphQLQuery},
		sortedKeys(actionTools), sortedKeys(readOnlyTools), sortedKeys(writeTools))
	sort.Strings(names)
	return names
}
