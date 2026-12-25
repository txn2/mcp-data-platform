package portalperm

import (
	"net/http"
	"slices"
	"strings"
)

// ToolManageScript is the tool that creates and changes automations.
const ToolManageScript = "manage_script"

// changesOfScript are the writes to one automation that change what it is: its
// code, its names, its owner, and what starts it; and the trials of code that is
// not saved.
var changesOfScript = []string{
	"PUT source", "PUT name", "PUT names", "PUT owner",
	"POST handlers", "POST libraries/use", "POST validate", "POST dry-run", "POST tests", "POST form-try", "POST form-try/questions", "POST form-preview",
}

// Tool returns the tool a request asks for beyond its area, "" for none: a
// person creates automations and changes what they do in the portal when their
// persona lets them do it with the tool. Reading and running one, its
// description, turning it off and on, deleting it, and who may run it keep their
// own rules.
func Tool(method, path string) string {
	rest, ok := strings.CutPrefix(path, portalPrefix)
	if !ok || !isWrite(method) {
		return ""
	}
	if changesAutomation(method, strings.Split(rest, "/")) {
		return ToolManageScript
	}
	return ""
}

func changesAutomation(method string, segments []string) bool {
	switch segments[0] {
	case "vendor-templates":
		return segments[len(segments)-1] == "use"
	case "handlers":
		return method == http.MethodPut
	case "scripts":
		if len(segments) == 1 {
			return true
		}
		if len(segments) <= 2 {
			return false
		}
		restores := segments[2] == "versions" && segments[len(segments)-1] == "restore"
		return restores || slices.Contains(changesOfScript, method+" "+strings.Join(segments[2:], "/"))
	}
	return false
}
