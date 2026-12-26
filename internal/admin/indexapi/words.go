package indexapi

import (
	"slices"
	"strings"

	sq "github.com/Masterminds/squirrel"
	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/listquery"
)

// content is a kind of content, with the table its items are in.
type content struct {
	// kind is what the index calls it. many is what a person reads for it, and
	// one for an item of it.
	kind, many, one string
	// table is empty for a kind that ownNameSQL names. id is the item's id
	// there as a text, and at the key it is found by for a row j.
	table, id, at, name string
}

const (
	nameColumn = "name"

	plainID = "id"
	textID  = "id::text"
	byID    = "id = j.source_id"
	byUUID  = "id = " + uuidSQL
)

// contents are the kinds in the order a person meets them.
var contents = []content{
	{"resources", "Resources", "Resource", "resources", plainID, byID, "display_name"},
	{"portal-assets", "Assets", "Asset", "portal_assets", plainID, byID, nameColumn},
	{"portal-knowledge-pages", "Knowledge pages", "Knowledge page", "portal_knowledge_pages", plainID, byID, "title"},
	{kind: "catalog-datasets", many: "Catalog tables", one: "Catalog"},
	{
		"calls", "Calls", "Call", "call_records", textID, byUUID,
		"LEFT(COALESCE(NULLIF(purpose, ''), NULLIF(operation_id, ''), NULLIF(TRIM(method || ' ' || path), ''), statement), 200)",
	},
	{"memory", "Memory", "Memory", "memory_records", plainID, byID, "LEFT(content, 200)"},
	{"prompts", "Prompts", "Prompt", "prompts", textID, byUUID, "COALESCE(NULLIF(display_name, ''), name)"},
	{"scripts", "Automations", "Automation", "scripts", textID, byUUID, "COALESCE(NULLIF(display_name, ''), name)"},
	{"portal-collections", "Collections", "Collection", "portal_collections", plainID, byID, nameColumn},
	{kind: "api_catalog", many: "API operations", one: "API catalog"},
	{kind: "graphql_operations", many: "GraphQL operations", one: "GraphQL connection"},
	{kind: "tools", many: "Tools", one: "Tools"},
	{kind: "resource_folders", many: "Folders", one: "Folder"},
}

// place is where a kind stands among contents, after them for one that is not
// there.
func place(kind string) int {
	if i := slices.IndexFunc(contents, func(c content) bool { return c.kind == kind }); i >= 0 {
		return i
	}
	return len(contents)
}

func kindName(kind string) string {
	if i := place(kind); i < len(contents) {
		return contents[i].many
	}
	return kind
}

func kindOne(kind string) string {
	if i := place(kind); i < len(contents) {
		return contents[i].one
	}
	return kind
}

// ownNameSQL is the name of an item that its id holds, or that stands for a
// whole kind.
const ownNameSQL = `CASE j.source_kind
	WHEN 'api_catalog' THEN (SELECT COALESCE(NULLIF(c.display_name, ''), c.name) FROM api_catalogs c WHERE c.id = SPLIT_PART(j.source_id, CHR(31), 1))
	WHEN 'graphql_operations' THEN j.source_id
	WHEN 'tools' THEN 'All tools'
	WHEN 'catalog-datasets' THEN 'The whole catalog'
	WHEN 'resource_folders' THEN REGEXP_REPLACE(j.source_id, '^[^:]*:[^:]*:', '')
	END`

// nameSQL is the name of the item of a row j, empty for one that no longer
// exists. Each part looks up one row by its key, and only for its own kind.
var nameSQL = func() string {
	var b strings.Builder
	_, _ = b.WriteString("COALESCE(CASE j.source_kind")
	for _, s := range contents {
		if s.table == "" {
			continue
		}
		_, _ = b.WriteString(" WHEN '" + s.kind + "' THEN (SELECT " + s.name + " FROM " + s.table + " WHERE " + s.at + ")")
	}
	_, _ = b.WriteString(" END, " + ownNameSQL + ", '')")
	return b.String()
}()

// named is the condition that the name of the item of a row j holds words. It
// reads each table once: looking up the name of every run takes seconds.
func named(text string) sq.Sqlizer {
	own := make([]string, 0, len(contents))
	or := make(sq.Or, 0, len(contents))
	for _, s := range contents {
		if s.table == "" {
			own = append(own, s.kind)
			continue
		}
		found := sq.Select(s.id).From(s.table).Where(listquery.Contains(text, s.name))
		or = append(or, sq.Expr("(j.source_kind = '"+s.kind+"' AND j.source_id IN (?))", found))
	}
	return append(or, sq.And{sq.Eq{kindColumn: own}, listquery.Contains(text, ownNameSQL)})
}

// uuidSQL is the item's id as a UUID, NULL for a text that is none.
const uuidSQL = `(CASE WHEN j.source_id ~* '^[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$' THEN j.source_id::uuid END)`

// Reason is a kind of failure.
type Reason struct {
	Value string `json:"value" example:"too_long"`
	Name  string `json:"name" example:"The text is longer than the embedding service accepts"`

	like []string
}

const otherReason = "other"

// reasons are the kinds of failure. The first that fits is an item's.
var reasons = []Reason{
	{Value: "too_long", Name: "The text is longer than the embedding service accepts", like: []string{"%context length%", "%input length%exceeds%", "%input exceeds%"}},
	{Value: "not_saved", Name: "The result could not be saved", like: []string{"persist failed%", "%persist batch%", "list existing failed%"}},
	{Value: "unreadable", Name: "The content could not be read", like: []string{"load items failed%"}},
	{Value: "no_longer", Name: "This kind of content is not indexed any more", like: []string{"no consumer registered%"}},
	{Value: "too_slow", Name: "The embedding service did not answer in time", like: []string{"embed failed%deadline exceeded%", "embed failed%timeout%"}},
	{Value: "unreachable", Name: "The embedding service cannot be reached", like: []string{"embed failed%dial tcp%", "embed failed%connection re%", "embed failed%EOF%"}},
	{Value: "refused", Name: "The embedding service answered with an error", like: []string{"embed failed%"}},
	{Value: otherReason, Name: "Another reason"},
}

func reasonOf(value string) (Reason, bool) {
	for _, r := range reasons {
		if r.Value == value {
			return r, true
		}
	}
	return Reason{}, false
}

func reasonName(value string) string {
	r, _ := reasonOf(value)
	return r.Name
}

// reasonSQL is the reason of the last error of a row j, empty for none.
var reasonSQL = func() string {
	var b strings.Builder
	_, _ = b.WriteString("CASE WHEN j.last_error = '' THEN ''")
	for _, r := range reasons {
		for _, text := range r.like {
			_, _ = b.WriteString(" WHEN j.last_error ILIKE " + pq.QuoteLiteral(text) + " THEN " + pq.QuoteLiteral(r.Value))
		}
	}
	_, _ = b.WriteString(" ELSE '" + otherReason + "' END")
	return b.String()
}()

// triggers is why something was indexed.
var triggers = map[string]string{
	"write": "It was saved or changed", "reconciler": "The platform found it missing", "manual_retry": "Someone asked for it",
}

// How a run stands.
const (
	runIndexed = "succeeded"
	runNow     = "running"
	runWaiting = "pending"
	runFailed  = "failed"
)

var results = map[string]string{runIndexed: "Indexed", runNow: "Now", runWaiting: "Waiting", runFailed: "Failed"}
