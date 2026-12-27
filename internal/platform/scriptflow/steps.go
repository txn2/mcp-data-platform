package scriptflow

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/flowdoc"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/sqlread"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/starcalls"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/stmtlookup"
	"github.com/txn2/mcp-data-platform/internal/scriptconst"
)

// step is one platform call as the walk found it.
type step struct {
	seq     int
	member  string
	call    *syntax.CallExpr
	group   string
	line    int
	endLine int
	site    int
	wrapper string
	loops   []string
	inputs  origins
	scope   *scope
	// callSite is the stack of call positions a run records for this step's
	// call (#1907).
	callSite []string
}

// position is a call's "line:col" at its opening parenthesis, the form a run
// records a call site in (internal/scriptcallsite).
func position(p syntax.Position) string {
	return fmt.Sprintf("%d:%d", p.Line, p.Col)
}

func (s *step) id() string { return fmt.Sprintf("op:%d", s.seq) }

// newStep records a platform call with the scope it was written in.
func (a *analyzer) newStep(f *frame, c *syntax.CallExpr, member string) *step {
	start, end := c.Span()
	return &step{
		seq: len(a.order) + 1, member: member, call: c, group: f.group,
		line: int(start.Line), endLine: int(end.Line), site: f.site, wrapper: f.wrapper,
		loops: append([]string{}, f.loops...), inputs: origins{}, scope: a.scopeOf(f).keep(),
		callSite: append(slices.Clone(f.sites), position(c.Lparen)),
	}
}

// card renders one step's text.
type card struct {
	a  *analyzer
	s  *step
	r  *scriptconst.Renderer
	kw map[string]syntax.Expr
	// pos is the positional arguments.
	pos []syntax.Expr
}

// value renders an argument, reporting whether the source fully determines it.
func (c *card) value(e syntax.Expr) (string, bool) {
	if e == nil {
		return "", true
	}
	return c.r.Render(e)
}

// arg is the argument passed by keyword, or at position i.
func (c *card) arg(keyword string, i int) syntax.Expr {
	if e, ok := c.kw[keyword]; ok {
		return e
	}
	if i >= 0 && i < len(c.pos) {
		return c.pos[i]
	}
	return nil
}

// nodes renders a step as its card, plus the registered table an export
// creates.
func (a *analyzer) nodes(s *step) []Node {
	c := &card{a: a, s: s, r: a.renderer(s.scope), kw: map[string]syntax.Expr{}}
	for _, arg := range s.call.Args {
		if b, ok := arg.(*syntax.BinaryExpr); ok && b.Op == syntax.EQ {
			if id, ok := b.X.(*syntax.Ident); ok {
				c.kw[id.Name] = b.Y
			}
			continue
		}
		c.pos = append(c.pos, arg)
	}
	n := Node{
		ID: s.id(), Group: s.group, Line: s.line, EndLine: s.endLine, Site: s.site,
		Wrapper: s.wrapper, Loops: s.loops, Detail: []string{}, CallSite: s.callSite,
	}
	if s.member == "export" {
		return c.export(n)
	}
	if render, ok := memberCards[s.member]; ok {
		render(c, &n)
	} else {
		n.Role, n.Kind, n.Title = RoleWrites, KindTool, "platform."+s.member
	}
	return []Node{n}
}

// memberCards renders the card of each platform member but export, which also
// draws the table it registers.
var memberCards = map[string]func(*card, *Node){
	KindQuery:          (*card).query,
	memberExecute:      (*card).execute,
	"publish_data":     (*card).publishData,
	"notify":           (*card).notify,
	"publish":          (*card).publish,
	"call":             (*card).toolCall,
	"transaction":      (*card).transaction,
	"batch":            (*card).batch,
	memberCopyIn:       (*card).copyIn,
	"query_iter":       (*card).queryIter,
	"copy_out":         (*card).copyOut,
	"maintain":         (*card).maintain,
	"save_state":       saveState,
	"checkpoint":       saveState,
	"mint_token":       readCard(KindToken, "Mint token", "secret", -1, "key "),
	"verify_token":     readCard(KindToken, "Verify token", "secret", -1, "key "),
	"decrypt":          readCard(KindToken, "Decrypt", "form", 0, "form "),
	"secret_put":       readCard(KindToken, "Store secret", "name", 0, ""),
	"secret_delete":    readCard(KindToken, "Delete secret", "name", 0, ""),
	"secret_exists":    readCard(KindToken, "Secret stored?", "name", 0, ""),
	"read_resource":    readCard(KindTool, "Read resource", "resource", 0, ""),
	"require_approved": readCard(KindTool, "Needs an approved version", "ref", 0, ""),
	"scan":             readCard(KindTool, "Scan file", "resource", 0, ""),
	"count":            readCard(KindTool, "Count", "key", 0, ""),
	"allow":            decisionCard("Allow", "", -1),
	"deny":             decisionCard("Deny", "reason", 0),
	"require_approval": decisionCard("Ask for approval", "summary", 1),
	"result": func(_ *card, n *Node) {
		n.Role, n.Kind, n.Title, n.Subtitle = RoleOutput, KindResult, "Run result", "handed back to whoever ran it"
	},
}

// readCard is the card of a member that reads one thing: the argument that
// names it, at pos or -1 for a keyword alone, shown after prefix.
func readCard(kind, title, arg string, pos int, prefix string) func(*card, *Node) {
	return func(c *card, n *Node) {
		ref, full := c.value(c.arg(arg, pos))
		n.Role, n.Kind, n.Title, n.Subtitle, n.Computed = RoleReads, kind, title, prefix+ref, !full
	}
}

// saveState is the card of a value kept for the next run.
func saveState(_ *card, n *Node) {
	n.Role, n.Kind, n.Title, n.Subtitle = RoleOutput, KindSaveState, "Save state", "run.state of the next run"
}

// decisionCard is the card of the answer an automation gives about a call: arg
// is the argument that explains it, at pos, or -1 for none.
func decisionCard(title, arg string, pos int) func(*card, *Node) {
	return func(c *card, n *Node) {
		why, full := c.value(c.arg(arg, pos))
		n.Role, n.Kind, n.Title, n.Subtitle, n.Computed = RoleOutput, KindTool, title, why, !full
	}
}

// argConnection is the argument a member names its connection in.
const argConnection = "connection"

// memberExecute is platform.execute's member name, and a transaction's.
const memberExecute = "execute"

// argSQL is the argument a statement member names its SQL in.
const argSQL = "sql"

// maxStandIn is the longest source text a {…} stand-in on a card carries.
const maxStandIn = 26

// defaultConnection is how a query that names no connection is shown: it runs
// on the deployment's default query connection.
const defaultConnection = "default connection"

func (c *card) query(n *Node) {
	c.queryOn(n, -1, 0)
	if c.kw[argConnection] == nil {
		n.Title = "Query " + defaultConnection
	}
	n.Data = c.dataRef(c.kw[argConnection], c.arg(argSQL, 0))
}

// queryIter is platform.query_iter: a query read page by page.
func (c *card) queryIter(n *Node) {
	c.queryOn(n, 0, 1)
}

// queryOn is the card of a query whose connection and SQL are at the positions
// given.
func (c *card) queryOn(n *Node, connAt, sqlAt int) {
	conn, full := c.value(c.arg(argConnection, connAt))
	sql, sqlFull := c.value(c.arg(argSQL, sqlAt))
	tables := sqlread.TablesIn(sql)
	n.Role, n.Kind, n.Title = RoleReads, KindQuery, "Query "+conn
	n.Detail = shortList(tables, maxDetail)
	n.Computed = !full || sqlread.HasHole(tables) || (!sqlFull && len(tables) == 0)
	if !sqlFull && len(tables) == 0 {
		n.Detail = []string{"SQL assembled at run time"}
	}
}

// copyOut is platform.copy_out: the rows of a query saved as a file.
func (c *card) copyOut(n *Node) {
	name, _ := c.value(c.arg(argName, 1))
	dest, full := c.value(c.kw["destination"])
	n.Role, n.Kind, n.Title = RoleOutput, KindExport, "Export CSV to "+cmp.Or(dest, destPortal)
	n.Subtitle, n.Computed = name, !full
}

// maintain is platform.maintain: a maintenance command on a connection.
func (c *card) maintain(n *Node) {
	conn, full := c.value(c.arg(argConnection, 0))
	n.Role, n.Kind, n.Title, n.Computed = RoleWrites, KindTool, onConn("Maintain", conn), !full
}

// execute is platform.execute: the statement it writes with, on the
// connection it names (#1950).
func (c *card) execute(n *Node) {
	conn, full := c.value(c.kw[argConnection])
	if c.kw[argConnection] == nil {
		conn = defaultConnection
	}
	c.writeStatement(n, c.arg(argSQL, 0), conn)
	n.Computed = n.Computed || !full
	n.Data = c.dataRef(c.kw[argConnection], c.arg(argSQL, 0))
	n.Data.Write = true
}

func (c *card) export(n Node) []Node {
	n.Role, n.Kind = RoleOutput, KindExport
	name, nameFull := c.value(c.arg(argName, 0))
	format, _ := c.value(c.arg("format", 2))
	if format == "" {
		format = "csv"
	}
	dest, full := c.value(c.kw["destination"])
	if c.kw["destination"] == nil {
		dest = destPortal
	}
	n.Title, n.Subtitle, n.Computed = "Export "+strings.ToUpper(format)+" to "+dest, name, !full
	n.Output = &OutputRef{Kind: KindExport, Name: name, Computed: !nameFull || sqlread.HasHole([]string{name}), Portal: dest == destPortal}
	if k, ok := c.kw["key"]; ok {
		kt, _ := c.value(k)
		n.Detail = append(n.Detail, kt)
	}
	if ap, ok := c.kw["append"]; ok && isTrue(ap) {
		n.Detail = append(n.Detail, "appended across batches")
	}
	reg, ok := c.kw["register"]
	if !ok {
		return []Node{n}
	}
	return []Node{n, c.table(n, reg)}
}

// table is the table an export's register= puts over the file.
func (c *card) table(export Node, reg syntax.Expr) Node {
	t := Node{
		ID: export.ID + tableSuffix, Role: RoleOutput, Kind: KindTable, Group: export.Group,
		Line: export.Line, EndLine: export.EndLine, Site: export.Site, Wrapper: export.Wrapper,
		Loops: export.Loops, Detail: []string{}, CallSite: export.CallSite,
	}
	d := c.s.scope.dict(reg)
	if d == nil {
		t.Title, t.Computed = "Table on {"+flowdoc.Clip(c.a.srcOf(reg), maxStandIn)+"}", true
		return t
	}
	f := dictFields(d)
	conn, connFull := c.value(f[argConnection])
	t.Title = "Table on " + conn
	name, nameFull := c.value(f["table_name"])
	if f["table_name"] == nil {
		name, nameFull = "named after the file", true
	}
	t.Subtitle = name
	t.Computed = !connFull || !nameFull
	if fv, ok := f["follow"]; !ok || isTrue(fv) {
		t.Detail = append(t.Detail, "follows each new version of the file")
	}
	return t
}

const (
	// destPortal is the destination of an export that names none.
	destPortal = "portal"
	// argName is the argument most host calls name their result by.
	argName = "name"
	// tableSuffix is appended to an export's id to name the table it registers.
	tableSuffix = ":table"
)

func (c *card) publishData(n *Node) {
	n.Role, n.Kind = RoleOutput, KindPublishData
	name, full := c.value(c.arg(argName, 0))
	n.Title, n.Subtitle, n.Computed = "Refresh data on portal", name, !full
	n.Output = &OutputRef{Kind: KindPublishData, Name: name, Computed: !full, Portal: true}
}

// notify and publish are a message to a channel, or to the people it names
// (#3044).
func (c *card) notify(n *Node) { c.post(n, KindNotify, "Notify ", "Notify ", "title") }

func (c *card) publish(n *Node) { c.post(n, KindPublish, "Post to ", "Send to ", argName) }

// post titles a message with who it is for: verb and the channel, or toPeople
// and the people.
func (c *card) post(n *Node, kind, verb, toPeople, subject string) {
	audience := []syntax.Expr{c.arg("channel", 0)}
	if people, ok := c.kw["people"]; ok {
		verb, audience = toPeople, []syntax.Expr{people}
		if list := starcalls.Items(people); list != nil {
			audience = list
		}
	}
	names, full := make([]string, len(audience)), true
	for i, e := range audience {
		name, known := c.value(e)
		names[i], full = name, full && known
	}
	to := strings.Join(shortList(names, maxDetail), ", ")
	what, _ := c.value(c.arg(subject, 1))
	n.Role, n.Kind, n.Title, n.Subtitle, n.Computed = RoleOutput, kind, verb+to, what, !full
	n.Output = &OutputRef{Kind: kind, Name: to, Computed: !full}
}

// maxDetail is how many tables or paths a card lists before "+ n more".
const maxDetail = 4

func shortList(xs []string, n int) []string {
	if len(xs) <= n {
		return xs
	}
	return append(append([]string{}, xs[:n]...), fmt.Sprintf("+ %d more", len(xs)-n))
}

// dictFields maps a dict literal's string keys to their values.
func dictFields(d *syntax.DictExpr) map[string]syntax.Expr {
	m := map[string]syntax.Expr{}
	if d == nil {
		return m
	}
	for _, it := range d.List {
		de, ok := it.(*syntax.DictEntry)
		if !ok {
			continue
		}
		if lit, ok := de.Key.(*syntax.Literal); ok {
			if s, ok := lit.Value.(string); ok {
				m[s] = de.Value
			}
		}
	}
	return m
}

// isTrue reports whether an expression is the literal True.
func isTrue(e syntax.Expr) bool {
	id, ok := e.(*syntax.Ident)
	return ok && id.Name == "True"
}

// transaction is platform.transaction (#2402): one card for the transaction,
// holding the statements its function runs through tx, in source order.
func (c *card) transaction(n *Node) {
	conn, full := c.value(c.arg(argConnection, 0))
	n.Role, n.Kind, n.Title, n.Computed = RoleWrites, KindTransaction, onConn("Transaction", conn), !full
	if ro, ok := c.kw["read_only"]; ok && isTrue(ro) {
		n.Role = RoleReads
	}
	fn, ok := c.arg("fn", 1).(*syntax.Ident)
	def := c.s.scope.localFunc(nameOf(fn, ok))
	if def == nil || len(def.Params) == 0 {
		n.Detail = []string{"statements in a function the source does not name"}
		n.Computed = true
		return
	}
	tx, _ := def.Params[0].(*syntax.Ident)
	n.Detail = c.txStatements(def.Body, nameOf(tx, tx != nil))
	stmts, copies := txStatementExprs(def.Body, nameOf(tx, tx != nil), c.s.scope)
	n.Data = c.dataRef(c.arg(argConnection, 0), stmts...)
	c.addCopies(n.Data, copies...)
	n.Data.Write = n.Role == RoleWrites
	if len(n.Detail) == 0 {
		n.Detail = []string{"no statement through tx"}
	}
}

// copyIn is platform.copy_in (#2453): the table it writes rows into through
// COPY, a write as an INSERT is (#2665).
func (c *card) copyIn(n *Node) {
	conn, full := c.value(c.arg(argConnection, 0))
	n.Role, n.Kind, n.Title = RoleWrites, KindWrite, onConn("Write", conn)
	n.Subtitle = c.copyLine(c.arg(argTable, 1))
	n.Data = c.dataRef(c.arg(argConnection, 0))
	c.addCopies(n.Data, c.arg(argTable, 1))
	n.Data.Write = true
	n.Computed = !full || n.Data.Computed
}

// copyLine is a copy_in as a card lists it.
func (c *card) copyLine(table syntax.Expr) string {
	name, full := c.value(table)
	if table == nil || !full {
		return "COPY into a table named at run time"
	}
	return "COPY " + name
}

// batch is platform.batch: the statements it pipelines in one transaction.
func (c *card) batch(n *Node) {
	conn, full := c.value(c.arg(argConnection, 0))
	n.Role, n.Kind, n.Title, n.Computed = RoleWrites, KindTransaction, onConn("Batch", conn), !full
	stmts, ok := stmtlookup.Statements(c.s.scope, c.arg("statements", 1), stmtlookup.ListsBound(c.s.scope.body))
	if !ok {
		n.Detail, n.Computed = []string{"statements assembled at run time"}, true
		n.Data = c.dataRef(c.arg(argConnection, 0), nil)
		n.Data.Write = true
		return
	}
	for _, e := range stmts {
		n.Detail = append(n.Detail, c.statementLine(memberExecute, e))
	}
	n.Detail = shortList(n.Detail, maxDetail)
	n.Data = c.dataRef(c.arg(argConnection, 0), stmts...)
	n.Data.Write = true
}

// txStatements are the statements a transaction's function runs through its
// tx parameter, one line each.
func (c *card) txStatements(body []syntax.Stmt, tx string) []string {
	var out []string
	bound := stmtlookup.ListsBound(body)
	for _, stmt := range body {
		syntax.Walk(stmt, func(node syntax.Node) bool {
			call, ok := node.(*syntax.CallExpr)
			if !ok {
				return true
			}
			dot, ok := call.Fn.(*syntax.DotExpr)
			if !ok {
				return true
			}
			if recv, ok := dot.X.(*syntax.Ident); !ok || recv.Name != tx || len(call.Args) == 0 {
				return true
			}
			switch dot.Name.Name {
			case "query", memberExecute:
				out = append(out, c.statementLine(dot.Name.Name, call.Args[0]))
			case memberCopyIn:
				out = append(out, c.copyLine(starcalls.Arg(call, argTable, 0)))
			case memberBatch:
				stmts, ok := stmtlookup.Statements(c.s.scope, starcalls.Arg(call, "statements", 0), bound)
				if !ok {
					out = append(out, "batch of statements")
				}
				for _, e := range stmts {
					out = append(out, c.statementLine(memberExecute, e))
				}
			}
			return true
		})
	}
	return shortList(out, maxDetail)
}

// statementLine is one statement as a card lists it: the verb and table of a
// write, the tables of a read.
func (c *card) statementLine(member string, e syntax.Expr) string {
	if d, ok := e.(*syntax.DictExpr); ok {
		e = dictFields(d)[argSQL]
	}
	if verb, tables, ok := c.lookupWrites(e); ok {
		return verb + " " + strings.Join(tables, ", ")
	}
	sql, full := c.value(e)
	if w, ok := sqlread.LastWrite(sql); ok {
		return w.Verb + " " + w.Table
	}
	if tables := sqlread.TablesIn(sql); len(tables) > 0 {
		return "read " + strings.Join(tables, ", ")
	}
	switch {
	case !full:
		return "SQL assembled at run time"
	case member == "query":
		return "read"
	default:
		return "statement"
	}
}

// nameOf is an identifier's name, or "" when there is none.
func nameOf(id *syntax.Ident, ok bool) string {
	if !ok || id == nil {
		return ""
	}
	return id.Name
}
