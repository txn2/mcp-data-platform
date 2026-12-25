// Package stepwords names each step of a flow in the words of the person who
// reads it (#3408, #3423): “Reads weekly_store_sales”, beside the title an
// author knows it by.
package stepwords

import (
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow"
)

// Words is a step in plain words.
type Words struct {
	Name string `json:"name" example:"Reads weekly_store_sales"`
	// On is what it reads from or writes to, and Connection the connection
	// that is, when it is one.
	On         string `json:"on,omitempty" example:"warehouse"`
	Connection string `json:"connection,omitempty" example:"warehouse"`
}

const (
	memory = "Memory of this automation"
	// changed begins the words of a step that changes what is there.
	changed = "Changes "
	space   = " "
)

// always are the words of the steps that read the same in every automation.
var always = map[string]Words{
	scriptflow.KindState:     {Name: "Reads what the last run kept", On: memory},
	scriptflow.KindSaveState: {Name: "Keeps what the next run needs", On: memory},
	scriptflow.KindResult:    {Name: "Gives back its result", On: "Whoever started the run"},
}

// Of is the words of every step of g, by its id.
func Of(g scriptflow.Graph) map[string]Words {
	out := make(map[string]Words, len(g.Nodes))
	for i := range g.Nodes {
		out[g.Nodes[i].ID] = wordsOf(&g.Nodes[i])
	}
	return out
}

func wordsOf(n *scriptflow.Node) Words {
	if w, ok := always[n.Kind]; ok {
		return w
	}
	switch n.Kind {
	case scriptflow.KindQuery:
		return on(n, "Query ", "Reads "+tables(n.Detail))
	case scriptflow.KindWrite:
		return on(n, "Write ", change(n.Subtitle))
	case scriptflow.KindTransaction:
		return transaction(n)
	case scriptflow.KindExport:
		return export(n)
	case scriptflow.KindTable:
		return on(n, "Table on ", "Makes the table "+n.Subtitle)
	case scriptflow.KindPublishData:
		return Words{Name: "Updates the data of " + n.Subtitle, On: "Assets"}
	case scriptflow.KindNotify, scriptflow.KindPublish:
		to := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(n.Title, "Notify "), "Post to "), "Send to ")
		return Words{Name: "Sends a message to " + to, On: n.Subtitle}
	case scriptflow.KindAPI:
		return api(n)
	}
	return tool(n)
}

func transaction(n *scriptflow.Node) Words {
	switch {
	case n.Role == scriptflow.RoleReads:
		return on(n, "Transaction ", "Reads data in one step")
	case strings.HasPrefix(n.Title, "Batch"):
		return on(n, "Batch ", "Changes data in one step")
	}
	return on(n, "Transaction ", "Changes data in one step")
}

// on is a step on the connection its title ends with.
func on(n *scriptflow.Node, before, name string) Words {
	conn := strings.TrimSpace(strings.TrimPrefix(n.Title+space, before))
	if conn == strings.TrimSpace(before) {
		conn = ""
	}
	w := Words{Name: name, On: conn}
	if !strings.ContainsAny(conn, "{ ") {
		w.Connection = conn
	}
	return w
}

// tables is what a query reads.
func tables(names []string) string {
	if len(names) == 0 || strings.HasPrefix(names[0], "SQL ") {
		return "data"
	}
	more := ""
	if last := names[len(names)-1]; strings.HasPrefix(last, "+ ") {
		names, more = names[:len(names)-1], " and "+strings.TrimPrefix(last, "+ ")
	}
	if more == "" && len(names) > 1 {
		return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	}
	return strings.Join(names, ", ") + more
}

var changes = map[string]string{
	"insert": "Adds rows to ", "copy": "Adds rows to ", "update": changed, "merge": changed, "upsert": changed,
	"delete": "Deletes rows from ", "truncate": "Empties ", "create": "Makes the table ", "drop": "Deletes the table ", "alter": "Changes the table ",
}

// change is what a statement does to the table it names.
func change(statement string) string {
	verb, rest, _ := strings.Cut(statement, space)
	table := rest[strings.LastIndex(rest, space)+1:]
	if does, ok := changes[strings.ToLower(verb)]; ok && table != "" && !strings.HasSuffix(statement, "at run time") {
		return does + table
	}
	return "Writes data"
}

func export(n *scriptflow.Node) Words {
	format, to, _ := strings.Cut(strings.TrimPrefix(n.Title, "Export "), " to ")
	switch to {
	case "portal":
		to = "Assets"
	case "resources":
		to = "Resources"
	}
	return Words{Name: "Makes the file " + n.Subtitle, On: format + " in " + to}
}

func api(n *scriptflow.Node) Words {
	title := strings.TrimSuffix(n.Title, " to file")
	method, path, found := strings.Cut(n.Subtitle, space)
	if !found {
		method, path = "", n.Subtitle
	}
	does := "Reads "
	switch strings.ToUpper(method) {
	case "POST":
		does = "Sends to "
	case "PUT", "PATCH":
		does = changed
	case "DELETE":
		does = "Deletes "
	}
	if path == "" {
		path = "data"
	}
	return on(&scriptflow.Node{Title: title}, "API ", does+path)
}

// tools are the titles of steps and what each step does.
var tools = [][2]string{
	{"Mint token", "Makes a signed token"},
	{"Verify token", "Checks a signed token"},
	{"Decrypt", "Reads encrypted answers"},
	{"Store secret", "Stores a secret"},
	{"Delete secret", "Deletes a secret"},
	{"Secret stored?", "Looks for a secret"},
	{"Read resource", "Reads a file"},
	{"Needs an approved version", "Waits for an approved version"},
	{"Scan file", "Checks a file for viruses"},
}

func tool(n *scriptflow.Node) Words {
	for _, t := range tools {
		if t[0] == n.Title {
			return Words{Name: t[1], On: n.Subtitle}
		}
	}
	name := "Uses " + strings.TrimPrefix(n.Title, "Call ")
	if n.Subtitle != "" {
		name += " to " + strings.ReplaceAll(n.Subtitle, "_", space)
	}
	return Words{Name: name, On: strings.Join(n.Detail, ", ")}
}
