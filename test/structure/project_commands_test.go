package structure_test

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/txn2/mcp-data-platform/internal/portal/toolschema"
	"github.com/txn2/mcp-data-platform/internal/project/projecttool"
)

// What the portal does with a project, an agent does with manage_project
// (#3742). Every route about projects and their work is listed with its
// command, or with why it is only for people, so a route added without either
// fails here and in CI, and so does a command that was renamed or removed.

const (
	projectRoutesFile = "testdata/project_routes.tsv"
	apiFile           = "../../internal/apidocs/swagger.json"
	onlyForPeople     = "people: "
	feedbackTool      = "manage_feedback "
	fewestWords       = 4
)

// projectAreas are the tags of the API whose portal routes are about projects.
var projectAreas = []string{"Projects", "Logbooks", "Attributes", "Undo"}

// projectRoutes is every such route the API describes, as "GET /portal/...".
func projectRoutes(t *testing.T) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(apiFile)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Paths map[string]map[string]struct {
			Tags []string `json:"tags"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for path, methods := range doc.Paths {
		for method, op := range methods {
			about := slices.ContainsFunc(op.Tags, func(tag string) bool { return slices.Contains(projectAreas, tag) })
			if strings.HasPrefix(path, "/portal/") && (about || strings.HasPrefix(path, "/portal/threads")) {
				out[strings.ToUpper(method)+" "+path] = true
			}
		}
	}
	return out
}

// feedbackActions is every action of manage_feedback.
func feedbackActions(t *testing.T) []string {
	t.Helper()
	var s struct {
		Properties struct {
			Action struct {
				Enum []string `json:"enum"`
			} `json:"action"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(toolschema.ManageFeedback, &s); err != nil {
		t.Fatal(err)
	}
	return s.Properties.Action.Enum
}

func TestEveryProjectRouteHasACommand(t *testing.T) {
	raw, err := os.ReadFile(projectRoutesFile)
	if err != nil {
		t.Fatal(err)
	}
	routes, listed := projectRoutes(t), map[string]string{}
	for i, line := range strings.Split(string(raw), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 3 {
			t.Fatalf("%s:%d: want <method>\\t<path>\\t<commands or people: why>, got %q", projectRoutesFile, i+1, line)
		}
		route := f[0] + " " + f[1]
		if listed[route] != "" {
			t.Errorf("%s:%d: %s is listed twice", projectRoutesFile, i+1, route)
		}
		if !routes[route] {
			t.Errorf("%s:%d: the API has no route %s; take it off the list", projectRoutesFile, i+1, route)
		}
		listed[route] = f[2]
	}
	for route := range routes {
		if listed[route] == "" {
			t.Errorf("%s is not in test/structure/%s: name the command of manage_project that does the same, or write one, or say \"people: \" and why an agent does not need it", route, projectRoutesFile)
		}
	}
	used := namedCommands(t, listed)
	for _, c := range projecttool.Commands {
		if c != projecttool.CmdHelp && !used[c] {
			t.Errorf("no route in test/structure/%s names the command %s", projectRoutesFile, c)
		}
	}
}

// namedCommands is each command of manage_project the list names, having
// checked that there is every one it names.
func namedCommands(t *testing.T, listed map[string]string) map[string]bool {
	t.Helper()
	used, actions := map[string]bool{}, feedbackActions(t)
	for route, by := range listed {
		if why, people := strings.CutPrefix(by, onlyForPeople); people {
			if len(strings.Fields(why)) < fewestWords {
				t.Errorf("%s: say why an agent does not need it", route)
			}
			continue
		}
		if action, feedback := strings.CutPrefix(by, feedbackTool); feedback {
			if !slices.Contains(actions, action) {
				t.Errorf("%s: manage_feedback has no action %q", route, action)
			}
			continue
		}
		for c := range strings.SplitSeq(by, ", ") {
			if !slices.Contains(projecttool.Commands, c) {
				t.Errorf("%s: manage_project has no command %q", route, c)
			}
			used[c] = true
		}
	}
	return used
}
