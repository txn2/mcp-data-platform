package appdiagram

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

// Finding kinds. A library version the application does not pin refuses a
// release; the others are recorded.
const (
	FindingLibraryVersion = "library_version"
	FindingUnwrittenTable = "unwritten_table"
	FindingForeignSchema  = "foreign_schema"
)

// What a part named by a finding does in its sentence.
const (
	// RoleReads and RoleMayWrite are the automations that read a table no part
	// is known to write, and those that choose a table when they run.
	RoleReads    = "reads"
	RoleMayWrite = "may_write"
	// RoleUses is an automation that uses a table, or loads a library.
	RoleUses    = "uses"
	RoleTable   = "table"
	RoleLibrary = "library"
)

// FindingPart is one thing a finding's sentence is about, so that a page can
// link it (#3369).
type FindingPart struct {
	Role string `json:"role" enums:"reads,may_write,uses,table,library" example:"reads"`
	// Node is its node in the diagram.
	Node string `json:"node" example:"script:5b0c..."`
	Kind string `json:"kind" enums:"script,library,table" example:"script"`
	// Label is the name the sentence says.
	Label string `json:"label" example:"Weekly order summary"`
	// ID and Name are an automation's id and its unique name, empty for a table.
	ID   string `json:"id,omitempty" example:"5b0c..."`
	Name string `json:"name,omitempty" example:"weekly-order-summary"`
	// Schema and Connection are where a table outside the application is.
	Schema     string `json:"schema,omitempty" example:"billing"`
	Connection string `json:"connection,omitempty" example:"orders"`
	// Version is the version of a library this version of the application has,
	// and Loaded the one that is loaded instead.
	Version int `json:"version,omitempty" example:"3"`
	Loaded  int `json:"loaded,omitempty" example:"2"`
}

// Finding is one thing the diagram finds wrong.
type Finding struct {
	Kind string `json:"kind" enums:"library_version,unwritten_table,foreign_schema" example:"unwritten_table"`
	// Node is the node it is about.
	Node string `json:"node"`
	// Message is a sentence that names the parts as people named them.
	Message string `json:"message"`
	// Blocks is true for a finding a release refuses.
	Blocks bool `json:"blocks"`
	// Parts are all the parts it is about, in the order the sentence names
	// them. The sentence names two of many and counts the rest.
	Parts []FindingPart `json:"parts"`
}

// Key is the same for the same finding in two versions of an application,
// whichever other automations its sentence names.
func (f Finding) Key() string {
	key := []string{f.Kind, f.Node}
	for _, p := range f.Parts {
		if p.Role == RoleTable || p.Role == RoleLibrary {
			key = append(key, p.Node, strconv.Itoa(p.Loaded))
		}
	}
	return strings.Join(key, keySep)
}

// finding adds a finding once.
func (b *builder) finding(f Finding) {
	if slices.ContainsFunc(b.d.Findings, func(o Finding) bool { return o.Key() == f.Key() }) {
		return
	}
	b.d.Findings = append(b.d.Findings, f)
}

// scriptPart is the automation sc in a finding.
func scriptPart(role string, sc *script.Script) FindingPart {
	kind := NodeScript
	if sc.Library {
		kind = NodeLibrary
	}
	return FindingPart{Role: role, Node: "script:" + sc.ID, Kind: kind, Label: scriptName(sc), ID: sc.ID, Name: sc.Name}
}

// otherVersion finds an automation that loads one of the application's
// libraries at a version other than the one drawn.
func (b *builder) otherVersion(sc *script.Script, library, libID string, loaded, has int) {
	by := scriptPart(RoleUses, sc)
	in := "automation"
	if sc.Library {
		in = "library"
	}
	b.finding(Finding{
		Kind: FindingLibraryVersion, Node: by.Node, Blocks: true,
		Message: fmt.Sprintf("“%s” uses version %d of the library “%s”. This application has version %d. Update the version in the %s to %d.",
			by.Label, loaded, library, has, in, has),
		Parts: []FindingPart{by, {
			Role: RoleLibrary, Node: "script:" + libID, Kind: NodeLibrary, Label: library, ID: libID, Name: library, Version: has, Loaded: loaded,
		}},
	})
}

// foreignTable finds a table in a schema of an application database that the
// application does not hold.
func (b *builder) foreignTable(sc *script.Script, node, connection, schema, name string) {
	by := scriptPart(RoleUses, sc)
	b.finding(Finding{
		Kind: FindingForeignSchema, Node: by.Node,
		Message: fmt.Sprintf("“%s” uses the table “%s” in the schema “%s” of the connection “%s”, but that schema does not belong to this application.",
			by.Label, name, schema, connection),
		Parts: []FindingPart{by, {Role: RoleTable, Node: node, Kind: NodeTable, Label: name, Schema: schema, Connection: connection}},
	})
}

// unwritten finds a table of the application's schema its scripts read that
// no script writes and no migration fills.
func (b *builder) unwritten() {
	if b.app.Schema == "" {
		return
	}
	ids := make([]string, 0, len(b.reads))
	for id := range b.reads {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	writers := inOrder(b.unknownWriters)
	for _, id := range ids {
		n := b.d.Nodes[b.nodes[id]]
		if n.Group != GroupSchema || b.writes[id] || slices.Contains(b.schema.Filled, n.Label) {
			continue
		}
		readers := inOrder(b.reads[id])
		table := FindingPart{Role: RoleTable, Node: id, Kind: NodeTable, Label: n.Label}
		b.finding(Finding{
			Kind: FindingUnwrittenTable, Node: id, Message: unwrittenMessage(readers, n.Label, writers),
			Parts: slices.Concat(readers, []FindingPart{table}, writers),
		})
	}
}

// unwrittenMessage says a table has no writer the diagram knows of. With an
// automation that chooses a table when it runs, it does not claim no part
// writes it, since that one may (#2615).
func unwrittenMessage(readers []FindingPart, table string, writers []FindingPart) string {
	reads := "reads"
	if len(readers) > 1 {
		reads = "read"
	}
	first := fmt.Sprintf("%s %s the table “%s”, but no part of this application ", named(readers), reads, table)
	switch len(writers) {
	case 0:
		return first + "writes it."
	case 1:
		return first + "is known to write it. " + named(writers) + " may, because it chooses a table when it runs."
	default:
		return first + "is known to write it. " + named(writers) + " may, because they choose a table when they run."
	}
}

// inOrder is each part once, by the name people see.
func inOrder(parts []FindingPart) []FindingPart {
	out := slices.Clone(parts)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		return out[i].ID < out[j].ID
	})
	return slices.CompactFunc(out, func(a, b FindingPart) bool { return a.ID == b.ID })
}

// namedInFull is how many parts a sentence names before it counts the rest, so
// that the same long list is not read again on every table (#2699).
const namedInFull = 2

// named is the parts as a sentence names them.
func named(parts []FindingPart) string {
	quoted := make([]string, 0, len(parts))
	for _, p := range parts {
		quoted = append(quoted, "“"+p.Label+"”")
	}
	switch n := len(quoted); n {
	case 0:
		return ""
	case 1:
		return quoted[0]
	case namedInFull:
		return quoted[0] + " and " + quoted[1]
	case namedInFull + 1:
		return quoted[0] + ", " + quoted[1] + " and 1 other"
	default:
		return quoted[0] + ", " + quoted[1] + " and " + strconv.Itoa(n-namedInFull) + " others"
	}
}

// unknownWrite records an automation that writes a table chosen when it runs,
// when that table could be in the schema: its connection is the schema's, the
// default, or computed.
func (b *builder) unknownWrite(sc *script.Script, connection string) {
	if b.app.Schema == "" || (connection != "" && connection != b.app.Connection) {
		return
	}
	b.unknownWriters = append(b.unknownWriters, scriptPart(RoleMayWrite, sc))
}

// Problems is the findings as the lines manage_application get reports.
func Problems(d *Diagram) []string {
	out := make([]string, 0, len(d.Findings))
	for _, f := range d.Findings {
		out = append(out, f.Message)
	}
	return out
}
