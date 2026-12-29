// Package retiredcall is the calls a tool stopped taking, each with the call
// that does it now (#3692, #3693). The refusal of an argument the schema no
// longer has, the refusal of a call the tool still reads, and the check a
// managed script is saved under all answer from this one list.
package retiredcall

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
)

// The tools the list is about.
const (
	manageAsset = "manage_asset"
	manageSite  = "manage_site"

	argAction  = "action"
	argCommand = "command"
	argAssetID = "asset_id"

	argCollection = "collection_id"
)

// parameters is what replaced each argument a tool no longer has.
var parameters = map[string]map[string]string{
	manageAsset: {
		"files":         "several files of a site are patched with manage_site command=patch and file_edits",
		"path_pattern":  "a site's files are read and edited with manage_site (locate, get_content and patch take path_pattern)",
		"rendered":      "what a site serves is read with manage_site (outline, locate, get_content, stats and diff take rendered)",
		"section_title": insteadSections,
		"recipients":    "share with one person a call, named with recipient, or with a persona",
		"width":         insteadSize,
		"height":        insteadSize,
		"color_scheme":  insteadScheme,
		"keep_scroll":   insteadScroll,
	},
	manageSite: {
		"width":         insteadSize,
		"height":        insteadSize,
		"color_scheme":  insteadScheme,
		"keep_scroll":   insteadScroll,
		"pictures":      insteadPaths,
		"allow_writes":  "a page being captured writes nothing: test a form's endpoint with manage_script handler_call, and have a person submit the form on dev",
		"all_unchanged": insteadBranchCopy,
		"replace":       insteadBranchCopy,
	},
}

// What replaced more than one argument or command.
const (
	insteadSize       = "size takes a screen's width and height, such as 1100x800, and so does each entry of sizes on manage_site"
	insteadScheme     = "a capture is drawn in the light color scheme; the capture page of a site in the portal draws the dark one"
	insteadScroll     = "clip_selector draws the part of the page the steps led to, and scroll_y says where they left it"
	insteadPaths      = "a capture draws one page, named with path; capture each page with its own call"
	insteadBranchCopy = "a person copies the original's files into the branch on its Release tab in the portal, or publish them into the branch's dev with base"
	insteadSections   = "set_sections writes a collection's sections with the assets in each; get_collection answers the ones it has"
	insteadShared     = "a collection is shared, and its shares ended, on its page in the portal"
)

// values is what replaced each command a tool no longer has.
var values = map[string]map[string]string{
	manageAsset: {"add_to_collection": insteadSections, "remove_from_collection": insteadSections},
	manageSite:  {"branch_copy": insteadBranchCopy},
}

// combinations is what replaced an argument a tool still has on a command that
// no longer takes it, by tool, command and argument.
var combinations = map[string]map[string]map[string]string{
	manageAsset: {
		"share":        {argCollection: insteadShared},
		"list_shares":  {argCollection: insteadShared},
		"revoke_share": {argCollection: insteadShared},
	},
	manageSite: {"capture": {"paths": insteadPaths}},
}

// Combination is why command of tool does not take argument name, which other
// commands of it do; "" when it takes it, or never did.
func Combination(tool, command, name string) string {
	instead := combinations[tool][command][name]
	if instead == "" {
		return ""
	}
	return fmt.Sprintf("%s %s no longer takes %q: %s", tool, command, name, instead)
}

// commandField is the argument each tool names its operation by.
var commandField = map[string]string{manageAsset: argAction, manageSite: argCommand}

// Parameter is what replaced tool's argument name, "" for one it never had.
func Parameter(tool, name string) string { return parameters[tool][name] }

// Value is what replaced the value of tool's argument, "" for one that was
// never a command of it.
func Value(tool, argument, value string) string {
	if commandField[tool] != argument {
		return ""
	}
	return values[tool][value]
}

// Reason is why a call of tool with args is no longer taken and the call that
// replaces it, "" for one that is. A script's source shows some values only in
// part: an argument is there with whatever text of its start is known.
func Reason(tool string, args map[string]any) string {
	field := commandField[tool]
	if field == "" {
		return ""
	}
	if tool == manageAsset {
		id, _ := args[argAssetID].(string)
		action, _ := args[field].(string)
		if why := OtherLibrary(action, id); why != "" {
			return why
		}
	}
	command, _ := args[field].(string)
	if instead := Value(tool, field, command); instead != "" {
		return fmt.Sprintf("%s no longer takes %s %q: %s", tool, field, command, instead)
	}
	for _, name := range slices.Sorted(maps.Keys(args)) {
		if instead := Parameter(tool, name); instead != "" {
			return fmt.Sprintf("%s no longer takes %q: %s", tool, name, instead)
		}
		if why := Combination(tool, command, name); why != "" {
			return why
		}
	}
	return ""
}

// contentActions are the actions both libraries' own tools have by the same
// name.
var contentActions = []string{"get_content", "outline", "locate", "stats", "diff", "patch"}

// siteRefParts is the most parts of a site reference: the site, the
// environment and the file.
const siteRefParts = 3

// OtherLibrary is why manage_asset does not act on id, a site's file or a file
// of the resource library, and the call that does; "" when id is neither.
func OtherLibrary(action, id string) string {
	ref := refscheme.Canon(strings.TrimSpace(id))
	switch {
	case strings.HasPrefix(ref, refscheme.Site):
		return siteFile(action, strings.TrimPrefix(ref, refscheme.Site))
	case strings.HasPrefix(ref, refscheme.Resource), refscheme.IsResourceAddress(ref):
		call := "manage_resource"
		if slices.Contains(contentActions, action) {
			call += " action=" + action
		}
		return fmt.Sprintf("manage_asset acts on assets, and %s names a file in the resource library: use %s with reference=%s. "+
			"The other arguments keep their names.", argAssetID, call, id)
	}
	return ""
}

// siteFile is OtherLibrary for the rest of a site reference.
func siteFile(action, rest string) string {
	call := manageSite
	if slices.Contains(contentActions, action) {
		call += " command=" + action
	}
	parts := strings.SplitN(rest, "/", siteRefParts)
	named := "site, environment and path (the file's path from the site's root)"
	if len(parts) > 1 && parts[0] != "" && parts[1] != "" {
		named = fmt.Sprintf("site=%s, environment=%s", parts[0], parts[1])
		if len(parts) == siteRefParts && parts[2] != "" {
			named += ", path=" + parts[2]
		}
	}
	return fmt.Sprintf("manage_asset acts on assets, and %s names a site's files: use %s with %s. "+
		"files is file_edits there, version is release and change_summary is note; the other arguments keep their names.", argAssetID, call, named)
}

// Arguments are the arguments whose text, or the start of it, Reason reads.
func Arguments() []string { return []string{argAction, argCommand, argAssetID} }
