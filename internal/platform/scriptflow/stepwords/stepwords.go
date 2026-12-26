// Package stepwords names each step of a flow in the words of the person who
// reads it (#3408, #3423): “Reads weekly_store_sales”, beside the title an
// author knows it by.
package stepwords

import (
	"cmp"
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
	scriptflow.KindState:     {Name: "Reads what the last run saved", On: memory},
	scriptflow.KindSaveState: {Name: "Saves values for the next run", On: memory},
	scriptflow.KindResult:    {Name: "Returns the result", On: "Whoever started the run"},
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
		return query(n)
	case scriptflow.KindWrite:
		return on(n, "Write ", change(n.Subtitle))
	case scriptflow.KindTransaction:
		return transaction(n)
	case scriptflow.KindExport:
		return export(n)
	case scriptflow.KindTable:
		return on(n, "Table on ", "Creates the table "+n.Subtitle)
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
		return on(n, "Transaction ", "Reads from "+cmp.Or(reached(n, "Transaction "), "a database"))
	case strings.HasPrefix(n.Title, "Batch"):
		return on(n, "Batch ", "Changes data in "+cmp.Or(reached(n, "Batch "), "a database"))
	}
	return on(n, "Transaction ", "Changes data in "+cmp.Or(reached(n, "Transaction "), "a database"))
}

// reached is the connection a step's title ends with, after the words before.
func reached(n *scriptflow.Node, before string) string {
	conn := strings.TrimSpace(strings.TrimPrefix(n.Title+space, before))
	if conn == strings.TrimSpace(before) {
		return ""
	}
	return conn
}

// query names the tables a query reads, or the connection when the tables are
// only known while it runs.
func query(n *scriptflow.Node) Words {
	names := tables(n.Detail)
	if names == "" {
		names = "from " + cmp.Or(reached(n, "Query "), "a database")
	}
	return on(n, "Query ", "Reads "+names)
}

// on is a step on the connection its title ends with.
func on(n *scriptflow.Node, before, name string) Words {
	conn := reached(n, before)
	w := Words{Name: name, On: conn}
	if !strings.ContainsAny(conn, "{ ") {
		w.Connection = conn
	}
	return w
}

// tables is what a query reads, empty when the source does not say.
func tables(names []string) string {
	if len(names) == 0 || strings.HasPrefix(names[0], "SQL ") {
		return ""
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
	"delete": "Deletes rows from ", "truncate": "Empties ", "create": "Creates the table ", "drop": "Deletes the table ", "alter": "Changes the table ",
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
	return Words{Name: "Saves the file " + n.Subtitle, On: format + " in " + to}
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
	{"Mint token", "Creates a signed token"},
	{"Verify token", "Checks a signed token"},
	{"Decrypt", "Reads encrypted answers"},
	{"Store secret", "Stores a secret"},
	{"Delete secret", "Deletes a secret"},
	{"Secret stored?", "Checks whether a secret is stored"},
	{"Read resource", "Reads a file from Resources"},
	{"Needs an approved version", "Checks that the version is approved"},
	{"Scan file", "Checks a file for viruses"},
	{"Count", "Counts how often this happened"},
	{"Allow", "Allows the call"},
	{"Deny", "Refuses the call"},
	{"Ask for approval", "Asks somebody to approve the call"},
}

func tool(n *scriptflow.Node) Words {
	for _, t := range tools {
		if t[0] == n.Title {
			return Words{Name: t[1], On: n.Subtitle}
		}
	}
	if strings.HasPrefix(n.Title, "Maintain") {
		return on(n, "Maintain ", "Runs maintenance on "+cmp.Or(reached(n, "Maintain "), "a database"))
	}
	return Words{Name: other(n), On: strings.Join(n.Detail, ", ")}
}

// other names a tool by the action it is asked for, "Set tags (manage asset)",
// or by the tool alone when the call names no action.
func other(n *scriptflow.Node) string {
	name := strings.TrimPrefix(strings.TrimPrefix(n.Title, "Call "), "platform.")
	if n.Subtitle == "" {
		return "Runs the tool " + name
	}
	does := strings.ReplaceAll(n.Subtitle, "_", space)
	return strings.ToUpper(does[:1]) + does[1:] + " (" + name + ")"
}
