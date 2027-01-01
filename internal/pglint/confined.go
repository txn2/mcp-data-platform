package pglint

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/pglex"
)

// What a migration has to be so that it can be held to the one schema it is
// applied to (#3753). An application's owner releases into its first
// environment without an administrator, and a migration runs as the
// connection's own user, who may own every schema of the database. What it
// touches is read from the database in its own transaction
// (internal/pgmigration); what is found here is what that reading would not
// see: a statement about the whole server, code that runs later with the
// connection's rights, SQL that nobody can read before it runs, what stays
// when the transaction is undone (a sequence set to a number, a file, a
// session ended), and a statement that has no transaction to be read in.

// maxBodies is how deep a body written in a body is read.
const maxBodies = 4

// serverWide are the kinds of object that belong to the server or the
// database, or that make one, and not to a schema.
var serverWide = map[string]bool{
	"database": true, "tablespace": true, "server": true, "subscription": true, "publication": true,
	"event": true, "system": true, "language": true, "schema": true, "foreign": true, kwExtension: true,
	"cast": true, "transform": true, "access": true,
}

// textReaders are PostgreSQL's functions that run a query given as text, its
// tables of sampled values, and what it says of other sessions, of passwords
// and of large objects. A read by one of them that a block with an exception
// handler undid leaves no trace of what it read.
var textReaders = map[string]bool{
	"query_to_xml": true, "query_to_xmlschema": true, "query_to_xml_and_xmlschema": true, "cursor_to_xml": true,
	"table_to_xml": true, "table_to_xml_and_xmlschema": true, "schema_to_xml": true, "database_to_xml": true,
	"ts_stat": true, "ts_rewrite": true, "crosstab": true, "crosstabn": true, "crosstab_hash": true, "connectby": true, "xpath_table": true,
	"pg_stats": true, "pg_stats_ext": true, "pg_stats_ext_exprs": true, "pg_statistic": true, "pg_statistic_ext_data": true,
	"pg_stat_activity": true, "pg_stat_get_activity": true, "pg_stat_get_backend_activity": true, "pg_stat_statements": true,
	"pg_prepared_statements": true, "pg_prepared_statement": true, "pg_cursors": true, "pg_cursor": true,
	"pg_authid": true, "pg_shadow": true, "pg_user_mapping": true, "pg_user_mappings": true, "pg_subscription": true,
	"pg_db_role_setting": true, "pg_hba_file_rules": true, "pg_ident_file_mappings": true, "pg_largeobject": true,
}

// lasting begins the names of PostgreSQL's functions whose effect is not
// undone with the transaction, or that read the server's files.
var lasting = []string{
	"dblink", "pg_read_", "pg_ls_", "pg_stat_file", "pg_file_", "lo_import", "lo_export", "pg_terminate_", "pg_cancel_",
	"pg_reload_", "pg_rotate_", "pg_promote", "pg_switch_", "pg_create_", "pg_backup_", "pg_logical_", "pg_replication_",
	"pg_drop_replication", "pg_advisory_lock", "pg_try_advisory_lock", "pg_advisory_unlock", "pg_stat_reset", "pg_stat_statements_reset",
}

// setters are the functions that change what their first argument names, at
// once and for good, or for the rest of the session.
var setters = map[string]bool{"setval": true, "nextval": true, "set_config": true}

// starters are the words a statement of a body stands after.
var starters = map[string]bool{"begin": true, "then": true, "else": true, "loop": true}

// betweenWords are what stands between CREATE and the kind it makes.
var betweenWords = map[string]bool{
	"or": true, "replace": true, "trusted": true, "procedural": true, "temp": true, "temporary": true, "unlogged": true,
	"local": true, "global": true, "recursive": true, "unique": true, "materialized": true,
}

// Unconfined says, for each thing in sql that could reach past the schema it
// is applied to without the transaction showing it, what it is; none is a
// migration that can be held to its schema. transactional is whether it runs
// in one.
func Unconfined(sql string, transactional bool) []string {
	var out []string
	for _, stmt := range splitStatements(sql) {
		if !transactional && !indexAlone(lex(stmt)) {
			out = append(out, "it runs outside a transaction and is more than an index of its own tables")
			continue
		}
		out = append(out, unconfinedIn(stmt, 0)...)
	}
	return out
}

// unconfinedIn is Unconfined of one statement and of every body written in it.
func unconfinedIn(stmt string, depth int) []string {
	ts := lex(stmt)
	var out []string
	if depth == 0 {
		if why := beginningOf(ts); why != "" {
			out = append(out, why)
		}
	}
	for i := range ts {
		if why := unconfinedAt(ts, i); why != "" {
			out = append(out, why)
		}
	}
	for _, body := range bodiesIn(stmt) {
		if depth == maxBodies {
			return append(out, "it holds code written in code too deep to read")
		}
		for _, inner := range splitStatements(body) {
			out = append(out, unconfinedIn(inner, depth+1)...)
		}
	}
	return out
}

// unconfinedAt is what the words from i on do that a transaction does not show.
func unconfinedAt(ts toks, i int) string {
	if why := unreadableAt(ts, i); why != "" {
		return why
	}
	for _, read := range []func(toks, int) string{lastingAt, statementAt, ownerAt, writesCatalog} {
		if why := read(ts, i); why != "" {
			return why
		}
	}
	switch w := ts[i].word; {
	case w == kwDo, w == kwFunction, w == kwProcedure:
		return hiddenBody(ts, i)
	case i > 0 && ts[0].word == kwAlter:
		return "" // an action of ALTER TABLE, such as DROP role
	case w == kwCreate, w == kwAlter, w == kwDrop, w == "reassign", w == kwGrant, w == kwRevoke, w == kwComment:
		return beyondSchema(ts[i:])
	}
	return ""
}

// unreadableAt is what the words from i on hide from whoever reads them.
func unreadableAt(ts toks, i int) string {
	switch w := ts[i].word; {
	case w == "execute" && runsText(ts, i):
		return "it runs SQL that is put together while it runs (EXECUTE)"
	case w == "definer":
		return "it makes a function that runs with the connection's own rights (SECURITY DEFINER)"
	case textReaders[w]:
		return "it reads what a query in a text finds, or what PostgreSQL keeps of other tables and sessions (" + w + ")"
	case w == "u" && i+1 < len(ts) && ts[i+1].text == "&":
		return "it writes a name or a text in escapes (U&)"
	case w == "atomic" && ts.at(i-1, "begin"):
		return "it writes code between BEGIN ATOMIC and END; write it between $$ and $$"
	}
	return movesPath(ts, i)
}

// movesPath is a change at i of the schema the names after it are read in.
func movesPath(ts toks, i int) string {
	switch {
	case ts.at(i, searchPath) && !fromCurrent(ts, i+1):
		return "it changes the search path, which decides the schema its names are read in"
	case ts.at(i, "schema") && i+1 < len(ts) && ts[i+1].text != "=" && (ts.at(i-1, kwSet) || ts.at(i-1, "local") || ts.at(i-1, "session")):
		return "it sets another schema (SET SCHEMA)"
	}
	return ""
}

// fromCurrent reports whether FROM CURRENT stands at i: a setting that stays
// as it is.
func fromCurrent(ts toks, i int) bool { return ts.at(i, kwFrom) && ts.at(i+1, "current") }

// lastingAt is what the words from i on do that stays when the transaction is
// undone.
func lastingAt(ts toks, i int) string {
	w := ts[i].word
	for _, name := range lasting {
		if strings.HasPrefix(w, name) {
			return "it calls " + w + ", whose effect is not undone with the transaction or reaches past the database"
		}
	}
	if name := configured(ts, i); name != "" {
		return "it changes the setting " + name + " (set_config)"
	}
	if setters[w] && i+1 < len(ts) && ts[i+1].text == kwOpen && !setsPlainName(ts, i+2) {
		return "it calls " + w + " on a name that is put together while it runs; write the name as a plain text, such as 'orders_id_seq'"
	}
	return ""
}

// configured is the setting that the set_config at i names as a plain text and
// a confined migration may not change, "" for none.
func configured(ts toks, i int) string {
	if !ts.at(i, "set_config") || i+2 >= len(ts) || ts[i+1].text != kwOpen {
		return ""
	}
	name := ts[i+2].text
	if !plainName.MatchString(name) || confinedSettings[strings.ToLower(name)] {
		return ""
	}
	return name
}

// plainName is a name that a text spells out: no escape, and no letter that
// PostgreSQL could read another way.
var plainName = regexp.MustCompile(`^["\w$.]+$`)

// setsPlainName reports whether the argument at i is a text that spells the
// name out, or pg_get_serial_sequence of one.
func setsPlainName(ts toks, i int) bool {
	if ts.at(i, "pg_get_serial_sequence") {
		i += 2
	}
	if i+1 >= len(ts) || ts[i].word != "" || !plainName.MatchString(ts[i].text) {
		return false
	}
	return slices.Contains([]string{kwComma, kwClose, ":"}, ts[i+1].text)
}

// textNames finds the names a text spells with their schema.
var textNames = regexp.MustCompile(`[\p{L}\p{N}_$]+(?:\.[\p{L}\p{N}_$]+)+`)

// Names is every name sql writes with something before it and a dot between
// ("prod.orders"), in lower case, in its code, in the code written in it and
// in its texts. The words before the dot are a schema, a table or an alias:
// only the database can tell.
func Names(sql string) map[string]bool {
	out := map[string]bool{}
	namesIn(sql, out, 0)
	return out
}

func namesIn(sql string, out map[string]bool, depth int) {
	ts := lex(sql)
	for i, t := range ts {
		if t.word == "" {
			for _, name := range textNames.FindAllString(aroundDots.ReplaceAllString(strings.ReplaceAll(t.text, `"`, ""), kwDot), -1) {
				pairsOf(strings.Split(name, kwDot), out)
			}
			continue
		}
		if i+2 < len(ts) && ts[i+1].is(kwDot) && ts[i+2].word != "" {
			pairsOf([]string{t.word, ts[i+2].word}, out)
		}
	}
	if depth == maxBodies {
		return
	}
	for _, body := range bodiesIn(sql) {
		namesIn(body, out, depth+1)
	}
}

// aroundDots is the space PostgreSQL allows around the dot of a name.
var aroundDots = regexp.MustCompile(`\s*\.\s*`)

// pairsOf notes each part of a name with the one before it.
func pairsOf(parts []string, out map[string]bool) {
	for i := 1; i < len(parts); i++ {
		out[strings.ToLower(parts[i-1]+kwDot+parts[i])] = true
	}
}

// runsText reports whether the EXECUTE at i runs a statement: not the
// privilege of that name, and not what a trigger does (FOR EACH ROW EXECUTE
// FUNCTION f()).
func runsText(ts toks, i int) bool {
	if ts.at(i+1, "on") || (i+1 < len(ts) && ts[i+1].text == kwComma) {
		return false
	}
	if !ts.at(i+1, kwFunction) && !ts.at(i+1, kwProcedure) {
		return true
	}
	return !ts.at(i-1, "row") && !ts.at(i-1, "statement") && (i == 0 || ts[i-1].text != kwClose)
}

// hiddenBody is a DO block or a new function whose code is written as a
// quoted string, which can spell a word in ways that are not read here.
func hiddenBody(ts toks, i int) string {
	if actsOnRow(ts, i) {
		return ""
	}
	if l := codeLanguage(ts, i); l != "" && l != "sql" && l != "plpgsql" {
		return "it writes code in " + l + ", which is not held to the database"
	}
	quoted := quotedRoutine
	if ts[i].word == kwDo {
		quoted = quotedBlock
	}
	if quoted(ts, i) {
		return "it writes code as a quoted string; write it between $$ and $$"
	}
	return ""
}

// quotedBlock reports whether the code of the DO at i is a quoted string.
func quotedBlock(ts toks, i int) bool {
	j := i + 1
	if ts.at(j, "language") {
		j += 2
	}
	return j < len(ts) && ts[j].text != "$$" && (i == 0 || !conflictWords[ts[j].word])
}

// quotedRoutine reports whether the FUNCTION or PROCEDURE at i is a new one
// whose code is a quoted string, and not SQL of the statement itself or a body
// that is read.
func quotedRoutine(ts toks, i int) bool {
	if !makesRoutine(ts, i) {
		return false
	}
	rest := ts[i:]
	at := rest.findWord(kwAs)
	return at >= 0 && (at+1 >= len(rest) || rest[at+1].text != "$$")
}

// makesRoutine reports whether the word at i is the kind in CREATE FUNCTION or
// CREATE OR REPLACE FUNCTION, or of a procedure.
func makesRoutine(ts toks, i int) bool {
	return createsRoutine(ts[max(0, i-3):]) || createsRoutine(ts[max(0, i-1):])
}

// codeLanguage is the language of the DO block or the new function at i, ""
// for none named.
func codeLanguage(ts toks, i int) string {
	if ts[i].word != kwDo && !makesRoutine(ts, i) {
		return ""
	}
	at := ts[i:].findWord("language")
	if at < 0 || i+at+1 >= len(ts) {
		return ""
	}
	return strings.ToLower(ts[i+at+1].text)
}

// actsOnRow reports whether the DO at i says what happens to one row and holds
// no code: DO NOTHING and DO UPDATE after ON CONFLICT, and the DO NOTHING of a
// WHEN in a MERGE. What it changes is read as in any statement. A statement
// that begins with DO is a block.
func actsOnRow(ts toks, i int) bool {
	if i == 0 || ts[i].word != kwDo {
		return false
	}
	before, nothing := ts[:i], ts.at(i+1, "nothing")
	if before.findPair("on", "conflict") >= 0 {
		return nothing || ts.at(i+1, kwUpdate)
	}
	return nothing && ts.at(i-1, "then") && before.findWord("merge") >= 0
}

// conflictWords follow a DO that is no block: ON CONFLICT DO NOTHING, and a
// rule's DO INSTEAD.
var conflictWords = map[string]bool{"nothing": true, kwUpdate: true, "instead": true, "also": true}

// beyondSchema is a statement on a role, or on something of the whole server.
func beyondSchema(ts toks) string {
	if len(ts) == 1 {
		return ""
	}
	if roles := namedRoles(ts); len(roles) > 0 {
		return "it names role " + roles[0]
	}
	if (ts[0].word == kwDrop || ts[0].word == "reassign") && ts.at(1, "owned") {
		return "it changes everything a role owns"
	}
	if ts[0].word == kwGrant || ts[0].word == kwRevoke {
		return ownRights(ts)
	}
	return ofServer(ts)
}

// ofServer is a statement on an object that belongs to the server or the
// database.
func ofServer(ts toks) string {
	k := kindAt(ts)
	if k >= len(ts) {
		return ""
	}
	// CREATE EXTENSION IF NOT EXISTS of one that is there does nothing; one
	// that it makes is read from the transaction.
	if serverWide[ts[k].word] && (ts[0].word != kwCreate || ts[k].word != kwExtension) {
		return fmt.Sprintf("it changes a %s, which is not in a schema", ts[k].word)
	}
	return ""
}

// indexAlone reports whether a statement that runs outside a transaction can
// be read whole: an index made or dropped CONCURRENTLY on a table of the
// schema, or a new value of one of its enums. Every name in it stands without
// a schema, so the search path decides, and it calls nothing but the common
// functions of an index.
func indexAlone(ts toks) bool {
	if !changesIndex(ts) && !addsValue(ts) {
		return false
	}
	opened := false
	for i, t := range ts {
		if t.text == "$$" || t.is(kwDot) {
			return false
		}
		if !t.is(kwOpen) {
			continue
		}
		if opened && !indexFunctions[ts[i-1].word] {
			return false
		}
		opened = true
	}
	return true
}

// changesIndex reports whether ts makes or drops an index.
func changesIndex(ts toks) bool {
	if ts.at(0, kwDrop) {
		return ts.at(1, "index")
	}
	return ts.at(0, kwCreate) && (ts.at(1, "index") || (ts.at(1, "unique") && ts.at(2, "index")))
}

// addsValue reports whether ts gives an enum a new value.
func addsValue(ts toks) bool {
	return ts.at(0, kwAlter) && ts.at(1, "type") && ts.findPair(kwAdd, "value") > 0
}

// indexFunctions are PostgreSQL's own functions an index is often made on, and
// the clauses of an index that are written in brackets. A schema cannot put a
// function of its own in their place: PostgreSQL looks in pg_catalog first.
var indexFunctions = map[string]bool{"lower": true, "upper": true, "coalesce": true, "include": true, kwWith: true}

// bodiesIn is the dollar-quoted bodies written in s, in order.
func bodiesIn(s string) []string {
	var out []string
	for i := 0; i < len(s); {
		if pglex.SkipComment(s, i) == i {
			if end := dollarEnd(s, i); end > i {
				out = append(out, dollarBody(s[i:end]))
			}
		}
		_, i, _ = lexAt(s, i)
	}
	return out
}
