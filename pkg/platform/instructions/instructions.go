// Package instructions owns the agent-facing instruction text the platform
// presents through platform_info: the platform-owned "how to operate" baseline
// (#646), the full instruction composition (baseline beneath the admin business
// context, persona tuning, and runtime notes), and the platform_info tool's own
// title and description. Concentrating this text and its layering rules in one
// package keeps it out of the pkg/platform orchestration code and lets the
// admin baseline endpoint render the same baseline the agent receives.
package instructions

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/txn2/mcp-data-platform/internal/agentinstructions"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Baseline tool names. The baseline names a tool only when that tool is actually
// available to the caller, so these are the MCP tool names its fragments
// reference, kept here so the baseline text and the gate that includes it cannot
// drift apart.
const (
	toolSearch         = "search"
	toolFetch          = "fetch"
	toolMemoryCapture  = "memory_capture"
	toolMemoryManage   = "memory_manage"
	toolApplyKnowledge = "apply_knowledge"
	toolManagePrompt   = "manage_prompt"
	toolManageFeedback = "manage_feedback"
	toolTrinoQuery     = "trino_query"
	toolTrinoDescribe  = "trino_describe_table"
	toolManageScript   = "manage_script"
	toolManageApp      = "manage_application"
	toolSaveAsset      = "save_asset"
	toolManageProject  = "manage_project"
	toolManageChat     = "manage_chat"
	toolAPIInvoke      = "api_invoke_endpoint"
)

// Build returns the platform-owned "how to operate this platform" instruction
// baseline (#646): the universal operating model that is true for every
// deployment. It is composed beneath the admin-configured business context
// (server.agent_instructions) rather than re-authored per deployment, and it is
// versioned with the binary so upgrading the platform updates it everywhere with
// no per-deployment edits.
//
// It is an index, not a manual (#1586). A tool's own schema and description
// document how to call it; what a schema cannot do is tell an agent that a
// capability exists at all, or that the platform ships written guidance on it.
// So each line names one capability, its entry-point tool, and the judgment the
// agent has to make before reaching for it -- and the depth lives in the
// built-in knowledge pages the second section indexes, which are fetched when
// they are needed rather than carried in every session's first response.
//
// It names a tool only when that tool is in accessibleTools, so the baseline
// never tells an agent to call a tool its persona cannot reach or that the
// deployment did not enable. accessibleTools is the set of tool names available
// to the caller: registered on the platform and, for a per-caller baseline,
// allowed by the caller's persona. A set with none of the baseline's tools
// yields an empty baseline, since there is nothing to say without a tool to name.
func Build(accessibleTools []string) string {
	has := toolSet(accessibleTools)

	bullets := make([]string, 0, len(capabilities))
	for _, c := range capabilities {
		if has[c.tool] {
			bullets = append(bullets, c.line(has))
		}
	}
	if len(bullets) == 0 {
		return ""
	}

	lines := make([]string, 0, len(bullets)+3)
	lines = append(lines, "How to operate this platform:")
	for _, bullet := range bullets {
		lines = append(lines, "- "+bullet)
	}
	if pages := pageIndex(has); pages != "" {
		lines = append(lines, "", pages)
	}
	return strings.Join(lines, "\n")
}

// Rule is one line of the baseline.
type Rule struct {
	// Tool is the one the rule is about. An assistant reads only the rules of
	// tools its persona may use.
	Tool string `json:"tool" example:"search"`
	// Short says it in one sentence, for a person, and Text is what the
	// assistant reads.
	Short string `json:"short" example:"Use again what exists, before making something new."`
	Text  string `json:"text"`
}

// Rules are the lines of the baseline for a set of tools, in their order.
func Rules(accessibleTools []string) []Rule {
	has, out := toolSet(accessibleTools), []Rule{}
	for _, c := range capabilities {
		if has[c.tool] {
			out = append(out, Rule{Tool: c.tool, Short: c.short, Text: c.line(has)})
		}
	}
	return out
}

// capability is one line of the index: the tool that must be reachable for the
// line to appear, and the line itself. Holding them together is what keeps a
// line from naming a tool its own gate does not check.
type capability struct {
	tool string
	// short is the line in one sentence, for a person.
	short string
	line  func(has map[string]bool) string
}

// capabilities is the index, in the order an agent meets them: discover, reuse
// what discovery found, resolve a named procedure, settle repeating work into a
// script, record what was learned, promote it, and the two judgments that are
// made while composing rather than at a tool call.
var capabilities = []capability{
	{tool: toolSearch, short: "Search first. One search covers data, pages, files, prompts, automations and connections.", line: func(map[string]bool) string {
		return "Discover before you act. `search` is the one way in: one query covers the data " +
			"catalog and its governance, context documents, knowledge pages, memory, insights, " +
			"feedback, assets, uploads, prompts, scripts, recorded calls, API endpoints and " +
			"connections. Do not assume a backend or stop at the first result."
	}},
	{tool: toolSearch, short: "Use again what exists, before making something new.", line: func(has map[string]bool) string { return reuseBullet(has[toolFetch]) }},
	{tool: toolManagePrompt, short: "What people call a report or a procedure is a prompt. Find it by its name.", line: func(map[string]bool) string {
		return "Named procedures are prompts. Resolve what the user names -- a report, a " +
			"procedure, a recurring task -- with `manage_prompt` command `use`, which takes the " +
			"name as given. Resolve rather than enumerate."
	}},
	{tool: toolManageScript, short: "Work that repeats becomes an automation.", line: func(map[string]bool) string {
		return "Automations are scripts. Explore with the query tools; once the logic is " +
			"settled and will repeat, or the user asks for an automation or scheduled work, " +
			"build it with `manage_script` (command `help` first), and `handler_set` when it " +
			"should run on its own, so it is re-run rather than re-derived."
	}},
	{tool: toolManageApp, short: "What belongs together is an application: its automations, endpoints, forms and assets.", line: func(map[string]bool) string {
		return "A system built on the platform (an application database schema, scripts with their " +
			"endpoints and forms, webhook sources, portal assets) is grouped and released with " +
			"`manage_application`; read the platform-applications knowledge page before building one, and " +
			"mcp:knowledge_page:platform-application-environments before anything about its dev, prod or other environments. " +
			"A released script runs its release's version, so a saved change goes live at the next release."
	}},
	{tool: toolMemoryCapture, short: "Note what was learned about the data, but never the data itself.", line: func(map[string]bool) string {
		return "Capture facts about the data, never the data: knowledge reaches personas that " +
			"cannot query every source. When a statement is worth running again, name its " +
			"`call_id` as an `mcp:call:<id>` in `memory_capture` `sources`, even when its answer " +
			"only went into the conversation; never record totals, counts, shares, rankings or " +
			"row values (a stable divisor, code or threshold is fine)."
	}},
	{tool: toolMemoryManage, short: "Correct a memory that proved wrong, or forget it.", line: func(map[string]bool) string {
		return "A memory you relied on that proved wrong or outdated: fix it with `memory_manage` command `update`, or retire it with `forget`."
	}},
	{tool: toolApplyKnowledge, short: "Put what holds into the catalog or on a Knowledge page.", line: func(map[string]bool) string {
		return "Promote what holds. `apply_knowledge` drives the review queue captures enter: " +
			"action `bulk_review` with `itemize:true` lists it, a dataset-specific fact promotes " +
			"to the catalog entity it is about (`mcp:dataset:...`) and broader domain knowledge " +
			"to a knowledge page."
	}},
	{tool: toolSaveAsset, short: "Save every result as an asset, not as a local file.", line: func(map[string]bool) string {
		return "Output is an asset, whatever the user calls it: make it with `save_asset`, " +
			"never a local file, an install, a bucket, or your client's artifact or canvas, which " +
			"others cannot reach. A PowerPoint is a presentation, a report " +
			"Markdown or HTML, a spreadsheet CSV; name what you make when it differs."
	}},
	{tool: toolSaveAsset, short: "Name a file in a document, do not copy it into the document.", line: func(map[string]bool) string {
		return "Name a file, do not carry it. When a document you save needs a logo, an image, or " +
			"a data table already in the platform, write its reference where the content loads it " +
			"and declare it in `references` on `save_asset`. A reference is not a link."
	}},
	{tool: toolTrinoQuery, short: "Read the columns of a table before a query names one.", line: readBeforeQuery},
}

// readBeforeQuery is the SQL line: the schema gate's order taught before the
// first query (#2810), since a table's columns are read before SQL names one
// with either tool that counts as the read and SELECT * or count(*) needs
// none, and a short list of outside keys joined inline rather than registered.
func readBeforeQuery(has map[string]bool) string {
	reads := "`" + toolTrinoDescribe + "`"
	if has[toolFetch] {
		reads += " or `" + toolFetch + "` of its `mcp:dataset` reference"
	}
	return "Read a table's columns before SQL names one: " + reads + "; `SELECT *` and `count(*)` need none. " +
		"Join a short key list inline (`VALUES ('a'),('b')` or `IN (...)`); past a few thousand rows, register it as a table."
}

// Built-in knowledge page slugs the baseline indexes. A built-in page's row id
// is generated per deployment at reconcile time, so the slug is the only handle
// the shipped text can name (#1476). They are constants here so
// TestBaselinePagesAreShipped can bind every one to a page the binary actually
// carries; a slug renamed on one side and not the other would otherwise leave
// the baseline pointing an agent at nothing.
const (
	PageWritingManagedScripts = "platform-writing-managed-scripts"
	PageReferenceScript       = "platform-reference-script"
	PageScriptOutputs         = "platform-script-outputs-and-export-identity"
	PageSemiDynamicDashboards = "platform-semi-dynamic-dashboards"
	PageAssetReferences       = "platform-asset-references-and-the-refresh-loop"
	PageProvenanceCapture     = "platform-provenance-and-the-capture-loop"
	PageContentTypes          = "platform-content-types-for-stored-files"
	PageFitAnyScreen          = "platform-documents-that-fit-any-screen"
	PageWhyAssetsLiveHere     = "platform-why-assets-live-in-the-platform"
	PagePresentations         = "platform-presentations"
	PageMaps                  = "platform-maps"
	PageVisualLibraries       = "platform-visual-libraries"
	PageProjects              = "platform-projects-and-attributes"
	PageChat                  = "platform-chat"
	PageAddingConnection      = "platform-adding-a-connection"
	PageIndex                 = "platform-index"
)

// baselinePage is one entry of the page index: the tool whose capability the
// page documents, the page's slug, and what reading it answers.
type baselinePage struct {
	tool  string
	slug  string
	about string
}

// baselinePages is the shipped guidance an agent should know exists. Each is
// gated on the capability it documents, so a persona that cannot write scripts
// is not handed three pages about writing them.
var baselinePages = []baselinePage{
	{
		toolManageScript, PageWritingManagedScripts,
		"the dialect, what a script may call, the draft and test loop",
	},
	{
		toolManageScript, PageReferenceScript,
		"a whole script with the tests a save needs",
	},
	{
		toolManageScript, PageScriptOutputs,
		"a stable output name refreshes, a dated one archives",
	},
	{
		toolManageScript, PageSemiDynamicDashboards,
		"a whole document each run, or a data region a schedule refreshes",
	},
	{
		toolSaveAsset, PageAssetReferences,
		"the two reference forms; who loads a declared file",
	},
	{
		toolMemoryCapture, PageProvenanceCapture,
		"exact provenance; session knowledge into the catalog",
	},
	{
		toolSaveAsset, PageContentTypes,
		"the media type a write must declare",
	},
	{
		toolSaveAsset, PageWhyAssetsLiveHere,
		"why output is saved here",
	},
	{
		toolManageProject, PageProjects,
		"what a project is about, its work and the comments on it; finding work by a billing code, client or date",
	},
	{
		toolManageChat, PageChat,
		"writing to people for somebody, waiting for an answer, what is private",
	},
	{
		toolSaveAsset, PageFitAnyScreen,
		"a document that fits the reader's screen",
	},
	{
		toolSaveAsset, PagePresentations,
		"a deck or PowerPoint: HTML on the served slide runtime",
	},
	{
		toolSaveAsset, PageMaps,
		"a map: HTML on the served map runtime",
	},
	{
		toolSaveAsset, PageVisualLibraries,
		"charts, diagrams, motion: CDN libraries, not hand-drawn SVG",
	},
	{
		toolAPIInvoke, PageAddingConnection,
		"adding a connection: the keys each kind takes, secrets, sign-in, test",
	},
}

// pageIndex renders the shipped-guidance index for the pages this caller's
// capabilities make relevant, or "" when none are. It exists because a search
// only surfaces a page once an agent already suspects it needs one; naming the
// pages up front is what makes the platform's own guidance reachable on the
// first attempt rather than the third.
//
// Without `fetch` a slug cannot be dereferenced, so the index says to find the
// pages through `search` instead of handing over references the caller cannot
// follow.
func pageIndex(has map[string]bool) string {
	entries := make([]string, 0, len(baselinePages))
	for _, p := range baselinePages {
		if !has[p.tool] {
			continue
		}
		entries = append(entries, agentinstructions.IndexEntry(p.slug, p.about))
	}
	if len(entries) == 0 {
		return ""
	}

	// The index is only worth carrying for a caller who can read a page. Naming
	// a tool the caller cannot reach would break the baseline's own rule, so a
	// caller with neither way in is given no index rather than references it
	// cannot follow.
	// The index page is named in the head rather than as an entry, which would
	// cost a line every session carries for a page that lists the others.
	head := "Platform pages (mcp:knowledge_page:" + PageIndex + " lists all); "
	var reach string
	switch {
	case has[toolFetch]:
		reach = "`fetch` one by the reference here:"
	case has[toolSearch]:
		reach = "`search` finds one by the slug named here:"
	default:
		return ""
	}
	return strings.Join(append([]string{head + reach}, entries...), "\n")
}

// toolSet indexes the caller's accessible tool names for the has[tool] lookups
// the instruction builders gate their fragments on.
func toolSet(accessibleTools []string) map[string]bool {
	has := make(map[string]bool, len(accessibleTools))
	for _, t := range accessibleTools {
		has[t] = true
	}
	return has
}

// reuseBullet returns the "reuse what is known" instruction, naming `fetch` as the
// way to read a result in full only when the caller can reach it (fetch is
// registered alongside search but a persona may deny it); otherwise it names only
// the scoped drill-in tools, so the baseline never tells an agent to call a tool it
// cannot reach.
func reuseBullet(hasFetch bool) string {
	const head = "Reuse what is known. Treat `search` results as the starting point and "
	const tail = "rather than re-deriving an answer or re-asking the user for something already recorded."
	if hasFetch {
		return head + "read a result in full with `fetch` (pass the result's `reference`), or drill in " +
			"with the scoped tool a result points to, " + tail
	}
	return head + "drill in with the scoped tool a result points to, " + tail
}

// Compose joins the platform baseline above the rest of the instruction stack
// (admin business context + persona tuning + runtime notes). The baseline is
// always first and is never overridden by the admin or persona layers; either
// side may be empty.
func Compose(baseline, rest string) string {
	baseline = strings.TrimSpace(baseline)
	rest = strings.TrimSpace(rest)
	switch {
	case baseline == "":
		return rest
	case rest == "":
		return baseline
	default:
		return baseline + "\n\n" + rest
	}
}

// AccessibleTools narrows allTools to the names the caller's persona may call,
// so the baseline names only reachable tools. A nil persona means no persona
// filtering is in effect (the caller can reach every registered tool); a
// resolved persona is filtered fail-closed by its allow/deny rules.
func AccessibleTools(allTools []string, p *persona.Persona, reg *persona.Registry) []string {
	if p == nil {
		return allTools
	}
	return persona.NewToolFilter(reg).FilterTools(p, allTools)
}

// ComposeForCaller assembles the full agent-instruction stack one caller sees in
// platform_info, layering it in a fixed order so the rule lives in one place:
//
//  1. the platform baseline (gated to the tools this persona may call),
//  2. the admin business/deployment context, with the persona's
//     suffix/override applied to that layer only,
//  3. runtime notes (for example the uploaded-resources hint and CallerNote),
//     appended last.
//
// The baseline is always present and is never replaced by the admin or persona
// layers. p may be nil (no persona filtering or tuning). Blank notes are
// skipped.
func ComposeForCaller(adminLayer string, allTools []string, p *persona.Persona, reg *persona.Registry, notes ...string) string {
	if p != nil {
		adminLayer = p.ApplyAgentInstructions(adminLayer)
	}
	out := Compose(Build(AccessibleTools(allTools, p, reg)), adminLayer)
	for _, note := range notes {
		out = Compose(out, note)
	}
	return out
}

// CallerNote is the note SetCallerNote installed for the caller's persona p
// (nil for none), "" when none is installed or it has nothing to say.
func CallerNote(ctx context.Context, p *persona.Persona) string {
	f := callerNote.Load()
	if f == nil {
		return ""
	}
	name := ""
	if p != nil {
		name = p.Name
	}
	return (*f)(ctx, name)
}

// callerNote is a note a part of the platform outside this package adds for a
// caller, "" for none.
var callerNote atomic.Pointer[func(ctx context.Context, personaName string) string]

// SetCallerNote installs the note CallerNote gives each caller's persona: the platform feedback wiring installs the two-loops note, given
// only when platform feedback is on and the persona may post (#2885). Nil
// removes it.
func SetCallerNote(f func(ctx context.Context, personaName string) string) {
	if f == nil {
		callerNote.Store(nil)
		return
	}
	callerNote.Store(&f)
}

// TwoLoopsNote is the instruction a session starts with when it may post
// platform feedback (#2885). It names both loops the platform improves
// through, so a lesson goes to the one it belongs to: a fact about the data to
// memory_capture, a fact about the platform to manage_feedback action=report,
// and asks for an improvement post before substantial work ends.
const TwoLoopsNote = "Two loops make later sessions better, and one session often feeds both. What you learn about the data " +
	"(a meaning, unit, join or convention) goes to `memory_capture`. What you learn about the platform goes to " +
	"`manage_feedback` action=report. Post kind=blocked the first time a refusal you " +
	"cannot fix by correcting your arguments, a missing tool, parameter or capability, a limit or gate that forces a " +
	"workaround, or a wrong or unclear error stops you; then keep working and tell the user you posted. During substantial " +
	"work, notice where the platform cost you calls, tokens or workarounds, and before you finish it post at least one " +
	"kind=improvement naming a specific change and what it would buy (observed, proposal, benefit). \"Better docs\" or " +
	"\"faster queries\" is not one."

// InfoToolTitle returns the display name for the platform_info tool. A custom
// server name is used as the title (so a client shows e.g. "ACME Data Platform"
// instead of "platform_info"); the default server name falls back to fallback.
func InfoToolTitle(serverName, defaultServerName, fallback string) string {
	if serverName != "" && serverName != defaultServerName {
		return serverName
	}
	return fallback
}

// InfoToolDescription builds the platform_info tool's description. It is itself
// operating-model text (platform_info is the mandatory first call, then search),
// so it lives here next to the baseline that carries the same guidance. A custom
// server name and tags are woven in for discovery.
func InfoToolDescription(serverName, defaultServerName string, tags []string) string {
	base := "MANDATORY first call in every session. "
	if serverName != "" && serverName != defaultServerName {
		base += fmt.Sprintf("Get information about %s", serverName)
	} else {
		base += "Get information about this MCP data platform"
	}
	if len(tags) > 0 {
		base += fmt.Sprintf(" (%s)", strings.Join(tags, ", "))
	}
	return base + ", including its purpose, available toolkits, and enabled features. " +
		"This tool MUST be called before any other tool (search, trino_query, " +
		"trino_describe_table, s3_list, etc.). Then call search, the one way to " +
		"discover, to reuse what is already known before re-asking the user or re-deriving it. " +
		"Skipping these causes incorrect query routing, operational rule violations, and degraded output quality."
}
