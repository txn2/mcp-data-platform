package pglint

import (
	"slices"
	"strings"
)

// The statements a migration held to its schema may be made of (#3753): what
// each begins with, the kinds of object it makes or changes, and the settings
// it changes. Each is a list of what is allowed, so that what nobody thought
// of is refused and left to an administrator.

// Words and signs a confined migration is read by.
const (
	kwComment   = "comment"
	kwDelete    = "delete"
	kwDo        = "do"
	kwExtension = "extension"
	kwFrom      = "from"
	kwReset     = "reset"
	kwSet       = "set"
	kwUpdate    = "update"
	kwDot       = "."
	kwClose     = ")"
)

// confinedWords are the words a statement of a confined migration begins with.
var confinedWords = map[string]bool{
	kwCreate: true, kwAlter: true, kwDrop: true, kwComment: true, kwGrant: true, kwRevoke: true,
	"insert": true, kwUpdate: true, kwDelete: true, "merge": true, "select": true, kwWith: true, "values": true,
	kwDo: true, "truncate": true, kwSet: true, kwReset: true, "analyze": true, "reindex": true, "refresh": true,
	"lock": true, "call": true,
}

// refusedWords begin the statements of PostgreSQL that code in a function or a
// DO block could run and a confined migration may not hold. What else begins a
// statement there is a word of PL/pgSQL or the name of a variable.
var refusedWords = map[string]bool{
	"listen": true, "unlisten": true, "notify": true, "discard": true, "checkpoint": true, "prepare": true,
	"deallocate": true, "security": true, "vacuum": true, "cluster": true, "explain": true,
	"copy": true, "load": true, "import": true,
}

// confinedKinds are the kinds of object that stand in a schema and that a
// confined migration makes, changes and removes.
var confinedKinds = map[string]bool{
	kwTable: true, "index": true, "view": true, "sequence": true, "type": true, "domain": true,
	kwFunction: true, kwProcedure: true, "routine": true, "aggregate": true, "trigger": true, "rule": true, "policy": true,
	kwColumn: true, kwConstr: true, kwStats: true, "collation": true, "conversion": true, "text": true, kwExtension: true,
}

// sharedNames are the kinds whose objects the transaction does not show, so
// that only a name without a schema keeps a statement on one in its schema.
var sharedNames = map[string]bool{"collation": true, "conversion": true, "text": true, kwStats: true}

// kindEnds end the name of what a statement is about.
var kindEnds = map[string]bool{kwFrom: true, "on": true, "is": true, kwAs: true, "for": true}

// confinedSettings are the settings a confined migration may change. None
// decides whose rights it has, what is read or what the server counts.
var confinedSettings = map[string]bool{
	"lock_timeout": true, "statement_timeout": true, "client_min_messages": true, "check_function_bodies": true,
	"work_mem": true, "maintenance_work_mem": true, "timezone": true, "datestyle": true,
	// SET TIME ZONE, and SET CONSTRAINTS, which lasts as long as the
	// transaction and is over before what it touched is read.
	"time": true, "constraints": true,
}

// startsStatement reports whether a statement can begin at i: at the start,
// after a word that is followed by one, or after a label.
func startsStatement(ts toks, i int) bool {
	return i == 0 || starters[ts[i-1].word] || (i > 1 && ts[i-1].text == ">" && ts[i-2].text == ">")
}

// isVariable reports whether the word at i is the variable of an assignment.
func isVariable(ts toks, i int) bool {
	return i+1 < len(ts) && ts[i+1].word == "" && slices.Contains([]string{":", "=", kwDot, "["}, ts[i+1].text)
}

// beginningOf refuses a statement of the migration itself by the word it
// begins with.
func beginningOf(ts toks) string {
	i := 0
	for i < len(ts) && ts[i].text == kwOpen {
		i++
	}
	if i < len(ts) && confinedWords[ts[i].word] {
		return ""
	}
	if i >= len(ts) {
		return "it holds a statement that cannot be read"
	}
	return refusedStatement(ts[i].text)
}

func refusedStatement(word string) string {
	return "it runs " + strings.ToUpper(word) + ", which is not a change of the tables, code or rows of a schema"
}

// statementAt is what a statement that begins at i does and a confined
// migration may not, "" when none begins there.
func statementAt(ts toks, i int) string {
	if !startsStatement(ts, i) || isVariable(ts, i) {
		return ""
	}
	switch w := ts[i].word; {
	case refusedWords[w]:
		return refusedStatement(w)
	case w == kwSet, w == kwReset:
		return settingAt(ts, i)
	case w == kwCreate, w == kwAlter, w == kwDrop, w == kwComment && ts.at(i+1, "on"):
		if why := beyondSchema(ts[i:]); why != "" {
			return why
		}
		return kindOf(ts[i:])
	}
	return ""
}

// settingAt is the setting that the SET or RESET at i changes, when a confined
// migration may not.
func settingAt(ts toks, i int) string {
	i++
	if ts.at(i, "local") || ts.at(i, "session") {
		i++
	}
	if i >= len(ts) {
		return ""
	}
	name := strings.ToLower(ts[i].text)
	if confinedSettings[name] || (name == searchPath && fromCurrent(ts, i+1)) {
		return ""
	}
	return "it changes the setting " + name + "; it may change lock_timeout, statement_timeout, client_min_messages, " +
		"check_function_bodies, work_mem, maintenance_work_mem, timezone and datestyle"
}

// searchPath is the setting that decides the schema a name is read in.
const searchPath = "search_path"

// kindOf refuses the CREATE, ALTER, DROP or COMMENT that ts begins with by the
// kind of object it is about, and by how the object's name is written.
func kindOf(ts toks) string {
	k := kindAt(ts)
	if k >= len(ts) {
		return ""
	}
	if !confinedKinds[ts[k].word] {
		return "it changes " + withArticle(ts[k].text) + ", which is not a table, an index, a view, a sequence, a type, a function or a trigger"
	}
	for _, read := range []func(toks, int) string{sharedName, ofCatalog, routineSettings} {
		if why := read(ts, k); why != "" {
			return why
		}
	}
	return ""
}

// sharedName refuses a statement on an object of kind k that PostgreSQL could
// find outside the schema. Without a schema in its name it is made in the
// schema, but PostgreSQL's own of that name is found first, and changed.
func sharedName(ts toks, k int) string {
	kind := ts[k].word
	switch {
	case !sharedNames[kind]:
		return ""
	case ts[0].word == kwAlter && kind != kwStats:
		return "it alters " + withArticle(kind) + " object, which PostgreSQL may find outside the schema"
	case namesSchema(ts, k+1):
		return "it names " + withArticle(kind) + " object with a schema; write its name alone"
	}
	return ""
}

// ofCatalog refuses a statement on something of PostgreSQL's own, and a view
// through which its tables could be written.
func ofCatalog(ts toks, k int) string {
	if table := catalogTable(ts); ts[k].word == "view" && ts[0].word == kwCreate && table != "" {
		return "it makes a view of PostgreSQL's own catalog (" + table + ")"
	}
	if at := skipIfNotExists(ts, skipIfExists(ts, k+1)); at+1 < len(ts) && ownSchemas[ts[at].word] && ts[at+1].text == kwDot {
		return "it changes PostgreSQL's own catalog (" + ts[at].word + ")"
	}
	return ""
}

// ownSchemas are the schemas PostgreSQL keeps for itself.
var ownSchemas = map[string]bool{"pg_catalog": true, "information_schema": true}

// kindAt is the index of the kind of object that ts, a CREATE, ALTER, DROP or
// COMMENT ON, is about.
func kindAt(ts toks) int {
	k := 1
	for k < len(ts) && (betweenWords[ts[k].word] || (ts[0].word == kwComment && ts.at(k, "on"))) {
		k++
	}
	return k
}

func withArticle(kind string) string {
	if kind != "" && strings.IndexByte("aeiou", kind[0]) >= 0 {
		return "an " + kind
	}
	return "a " + kind
}

// namesSchema reports whether a name that starts at i is written with a schema.
func namesSchema(ts toks, i int) bool {
	for ; i < len(ts) && !kindEnds[ts[i].word] && ts[i].text != kwOpen; i++ {
		if ts[i].is(kwDot) {
			return true
		}
	}
	return false
}

// routineKinds are the kinds whose statements can hold a SET clause.
var routineKinds = map[string]bool{kwFunction: true, kwProcedure: true, "routine": true}

// routineSettings is what the SET clause of the function at k changes, when a
// confined migration may not.
func routineSettings(ts toks, k int) string {
	if ts[0].word == kwDrop || !routineKinds[ts[k].word] {
		return ""
	}
	depth := 0
	for i := k; i < len(ts); i++ {
		switch {
		case ts[i].text == kwOpen:
			depth++
		case ts[i].text == kwClose:
			depth--
		case depth == 0 && (ts[i].word == kwSet || ts[i].word == kwReset):
			if why := settingAt(ts, i); why != "" {
				return why
			}
		}
	}
	return ""
}

// catalogTable is the first of PostgreSQL's own tables that ts reads by its
// name, "" for none. A name with a bracket after it is a function.
func catalogTable(ts toks) string {
	for i, t := range ts {
		if strings.HasPrefix(t.word, "pg_") && t.word != "pg_catalog" && (i+1 >= len(ts) || ts[i+1].text != kwOpen) {
			return t.word
		}
	}
	return ""
}

// ownerAt is a change of who owns something. The column of that name can be
// renamed.
func ownerAt(ts toks, i int) string {
	if !ts.at(i, "owner") || !ts.at(i+1, "to") {
		return ""
	}
	if ts.at(i-1, kwColumn) || ts.at(i-1, "attribute") || (ts.at(i-1, "rename") && !beginsName(ts, i-1)) {
		return ""
	}
	return "it gives something to another owner (OWNER TO)"
}

// beginsName reports whether the word at i is the name a statement is about and
// not a word of the statement.
func beginsName(ts toks, i int) bool {
	return i > 0 && (confinedKinds[ts[i-1].word] || ts.at(i-1, "exists") || ts.at(i-1, "only"))
}

// writesAfter are the words a written table stands after, with those one of
// which has to stand before them.
var writesAfter = map[string][]string{kwUpdate: nil, "lock": nil, "into": {"insert", "merge"}, kwFrom: {kwDelete}}

// writesCatalog is a write to one of PostgreSQL's own tables, which only a
// superuser can do and no list of what was touched shows.
func writesCatalog(ts toks, i int) string {
	before, writes := writesAfter[ts[i].word]
	if !writes || (before != nil && (i == 0 || !slices.Contains(before, ts[i-1].word))) {
		return ""
	}
	at := skipWord(ts, skipWord(ts, i+1, kwTable), "only")
	if at < len(ts) && (strings.HasPrefix(ts[at].word, "pg_") || ownSchemas[ts[at].word]) {
		return "it changes PostgreSQL's own catalog (" + ts[at].word + ")"
	}
	return ""
}

// ownRights is what a GRANT or REVOKE changes beyond the objects of a schema.
func ownRights(ts toks) string {
	on := ts.findWord("on")
	switch {
	case on < 0 || on+1 >= len(ts):
		return ""
	case serverWide[ts[on+1].word], ts.at(on+1, "large"), ts.at(on+1, "parameter"):
		return "it changes who may use " + withArticle(ts[on+1].word)
	case ts.findPair("in", "schema") > 0:
		return "it changes who may use everything in a schema"
	}
	return ""
}
