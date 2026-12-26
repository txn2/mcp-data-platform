//go:build integration

package resource

import (
	"time"

	"github.com/txn2/mcp-data-platform/internal/thumbdue/filetiles"
)

// SQLSamples renders each statement this package assembles at run time, for the
// gate that hands store SQL to a real PostgreSQL to parse and plan (#1512).
//
// A statement built from a format string or from a scope predicate has no text
// in the source, so nothing could reach it: it is these builders, called here
// with representative inputs, that the gate prepares. The inputs exercise the
// shapes that differ structurally -- several scopes, a global scope with no id,
// every optional filter present, each sort, and an update that sets every
// column -- rather than one happy path.
//
// The file is integration-tagged, so it is absent from the default build.
func SQLSamples() map[string]string {
	scopes := []ScopeFilter{
		{Scope: ScopeUser, ScopeID: "u-1"},
		{Scope: ScopePersona, ScopeID: "analyst"},
		{Scope: ScopeGlobal},
	}
	// 768 is the width of the resources.embedding column (migration 000091).
	// The gate prepares rather than executes, so the values do not matter, but
	// a vector of the declared width is what the planner types $1 against.
	q := SearchQuery{
		Embedding: make([]float32, 768),
		QueryText: "quarterly report",
		Scopes:    scopes,
		Limit:     10,
	}
	filter := Filter{
		Scopes: scopes,
		Path:   "reference/quarterly",
		Tag:    "finance",
		Query:  "report",
		Limit:  25,
	}
	lastRead := filter
	lastRead.Sort = SortLastRead
	// The administrator's unrestricted listing, whose visibility clause is a
	// constant rather than a scope predicate, so every later placeholder in the
	// statement is numbered from a different starting point (#1553).
	everyLibrary := filter
	everyLibrary.Scopes = nil
	everyLibrary.AllScopes = true
	// A folder's own files (#1837): the path arm is an equality, so every
	// placeholder after it shifts down by one.
	direct := filter
	direct.Direct = true

	name, desc := "Q4 report", "the quarterly numbers"
	policy := "metadata"
	now := time.Now()
	update := Update{
		Times:       timesChange{from: timeChange{set: true, at: &now}, until: timeChange{set: true}},
		DisplayName: &name,
		Description: &desc,
		Tags:        []string{"finance", "q4"},
		Index:       &policy,
	}

	hybrid, _ := buildHybridSearch(q)
	lexical, _ := buildLexicalSearch(q)
	// A folder's search entry (#2111): the vector arm, and the lexical one a
	// query with no embedding takes.
	folderHybrid, _ := buildFolderSearch(q)
	lexicalOnly := q
	lexicalOnly.Embedding = nil
	folderLexical, _ := buildFolderSearch(lexicalOnly)
	updateSQL, _ := buildUpdate("r-1", "", update)
	count, page, _ := buildList(filter)
	_, lastReadPage, _ := buildList(lastRead)
	everyCount, everyPage, _ := buildList(everyLibrary)
	directCount, directPage, _ := buildList(direct)
	// The folder rollup (#1555): a lateral expansion over each path's segments,
	// which is the one statement here whose shape the planner has to accept
	// rather than just its predicate.
	folders, _ := buildFolders(Filter{Scopes: scopes})
	// The renderer's claim (#1554, #1787): a locking subquery over the owed
	// predicate, an ILIKE ANY over a bound array, and the whole projection
	// RETURNED. The tile writes are the statements the store runs, not copies.
	claim, _ := filetiles.Claim(selectColumns, 1, time.Minute, 25)
	backlog, _ := filetiles.Backlog(1)
	clear, _ := filetiles.Clear(1, 1000)
	foldersAll, _ := buildFolders(Filter{AllScopes: true})
	// One level of a library's folders (#2837), at its root and inside a folder.
	levelRoot, _ := buildFolderLevel(Filter{Scopes: scopes}, "")
	levelIn, _ := buildFolderLevel(Filter{Scopes: scopes}, "webhooks/mail")
	// A narrowed facet reads no stored folder, so the second arm is FALSE and
	// binds nothing (#1872).
	foldersTagged, _ := buildFolders(Filter{Scopes: scopes, Tag: "finance"})
	persona := ScopeFilter{Scope: ScopePersona, ScopeID: "analyst"}
	global := ScopeFilter{Scope: ScopeGlobal}
	resourcesUnder, _ := buildFolderRowsUnder("resources", persona, "data/weekly")
	foldersUnder, _ := buildFolderRowsUnder("resource_folders", global, "data")
	deleteFolders, _ := buildDeleteFolders(persona, "data/weekly")
	selectFolders, _ := buildSelectFolders(global, "data")
	narrowed := filter
	narrowed.IDs = []string{"r-1"}
	_, narrowedPage, _ := buildList(narrowed)
	byName := filter
	byName.Sort = SortName
	_, byNamePage, _ := buildList(byName)
	bySize := filter
	bySize.Sort = SortSizeDesc
	_, bySizePage, _ := buildList(bySize)
	// The page resources/list continues with (#3615).
	after := filter
	after.ByID, after.AfterID = true, "r-1"
	afterCount, afterPage, _ := buildList(after)

	return map[string]string{
		"buildHybridSearch":       hybrid,
		"buildLexicalSearch":      lexical,
		"buildFolderSearch":       folderHybrid,
		"buildFolderSearch/lex":   folderLexical,
		"buildUpdate":             updateSQL,
		"buildList/count":         count,
		"buildList/page":          page,
		"buildList/page.lastRead": lastReadPage,
		"buildList/count.all":     everyCount,
		"buildList/page.all":      everyPage,
		"buildList/count.direct":  directCount,
		"buildList/page.direct":   directPage,
		"buildFolders":            folders,
		"buildThumbnailClaim":     claim,
		"buildThumbnailBacklog":   backlog,
		"buildThumbnailClear":     clear,
		"setThumbnailLight":       setThumbnailQuery(ThumbnailVariantLight),
		"setThumbnailDark":        setThumbnailQuery(ThumbnailVariantDark),
		"clearThumbnailLight":     clearThumbnailQuery(ThumbnailVariantLight),
		"clearThumbnailDark":      clearThumbnailQuery(ThumbnailVariantDark),
		"recordThumbnailFailure":  recordThumbnailFailureQuery,
		"holdThumbnailWork":       holdThumbnailWorkQuery,
		"buildFolders/all":        foldersAll,
		"buildFolderLevel/root":   levelRoot,
		"buildFolderLevel/in":     levelIn,
		"buildFolders/tagged":     foldersTagged,
		"countUnder/resources":    resourcesUnder,
		"countUnder/folders":      foldersUnder,
		"buildDeleteFolders":      deleteFolders,
		"buildSelectFolders":      selectFolders,
		"buildList/page.name":     byNamePage,
		"buildList/page.ids":      narrowedPage,
		"buildList/page.sizeDesc": bySizePage,
		"buildList/count.after":   afterCount,
		"buildList/page.after":    afterPage,
		"insertFolder":            insertFolder,
		"selectPeople":            selectPeople,
		"moveGrantsQuery":         moveGrantsQuery(),
		"deleteGrantsQuery":       deleteGrantsQuery(),
		"carryFolderQuery":        carryFolderQuery,
		"countMountingQuery":      countMountingQuery(),
	}
}
