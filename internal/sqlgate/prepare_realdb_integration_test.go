//go:build integration

package sqlgate_test

// The gate #1512 asks for: every SQL statement this repository holds is handed
// to a real PostgreSQL, which parses and plans it and executes nothing.
//
// It exists because no gate required a statement to be run by a database.
// sqlmock matches a query as a string and returns rows the test supplies, so
// #1506's SELECT -- whose unqualified column list was ambiguous across two
// joined tables -- passed its store test, counted as covered, and shipped.
//
// Two things are checked. Every statement whose text is known at compile time
// is prepared as written. A statement assembled at run time -- from a format
// string, through a builder library, or a clause at a time with += -- has no
// text in the source to prepare, so its package renders it through an
// SQLSamples the gate calls; a package that assembles SQL and renders nothing
// fails here rather than being skipped, so the gap is never silent.

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/admin/changesapi"
	"github.com/txn2/mcp-data-platform/internal/admin/deliveryapi"
	"github.com/txn2/mcp-data-platform/internal/admin/eventsapi"
	"github.com/txn2/mcp-data-platform/internal/admin/indexapi"
	"github.com/txn2/mcp-data-platform/internal/admin/platformfeedbackapi"
	"github.com/txn2/mcp-data-platform/internal/admin/settingfacts"
	"github.com/txn2/mcp-data-platform/internal/admin/webhooklistapi"
	"github.com/txn2/mcp-data-platform/internal/apicatalogs"
	"github.com/txn2/mcp-data-platform/internal/application/appidentity"
	"github.com/txn2/mcp-data-platform/internal/application/applists"
	"github.com/txn2/mcp-data-platform/internal/application/appsignin"
	"github.com/txn2/mcp-data-platform/internal/approval"
	"github.com/txn2/mcp-data-platform/internal/approval/apprlist"
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore"
	"github.com/txn2/mcp-data-platform/internal/automation/autolist"
	"github.com/txn2/mcp-data-platform/internal/automation/autopage"
	"github.com/txn2/mcp-data-platform/internal/automation/codeversions"
	"github.com/txn2/mcp-data-platform/internal/automation/runlist"
	"github.com/txn2/mcp-data-platform/internal/automation/startable"
	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/connuse"
	"github.com/txn2/mcp-data-platform/internal/feedbackprompt"
	"github.com/txn2/mcp-data-platform/internal/ftsquery"
	"github.com/txn2/mcp-data-platform/internal/httpserver/notifyhttp"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/callrun"
	"github.com/txn2/mcp-data-platform/internal/platform/capacity"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogcuration"
	"github.com/txn2/mcp-data-platform/internal/platform/catalogimport/skipped"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcetrash"
	scriptstore "github.com/txn2/mcp-data-platform/internal/platform/scriptstore"
	"github.com/txn2/mcp-data-platform/internal/platform/sessionlist"
	"github.com/txn2/mcp-data-platform/internal/platform/tablefiles"
	"github.com/txn2/mcp-data-platform/internal/platform/tablelist"
	"github.com/txn2/mcp-data-platform/internal/platformfeedback"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlinks"
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist"
	"github.com/txn2/mcp-data-platform/internal/portal/assetsimilar"
	"github.com/txn2/mcp-data-platform/internal/portal/assettags"
	"github.com/txn2/mcp-data-platform/internal/portal/changesets"
	"github.com/txn2/mcp-data-platform/internal/portal/conversations"
	"github.com/txn2/mcp-data-platform/internal/portal/embeduse"
	"github.com/txn2/mcp-data-platform/internal/portal/filelist"
	"github.com/txn2/mcp-data-platform/internal/portal/foldergrant"
	"github.com/txn2/mcp-data-platform/internal/portal/graph"
	"github.com/txn2/mcp-data-platform/internal/portal/insights"
	"github.com/txn2/mcp-data-platform/internal/portal/knowsearch"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/ownership"
	"github.com/txn2/mcp-data-platform/internal/portal/pages"
	portalstore "github.com/txn2/mcp-data-platform/internal/portal/portalstore"
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore"
	"github.com/txn2/mcp-data-platform/internal/portal/records"
	"github.com/txn2/mcp-data-platform/internal/portal/shareditems"
	"github.com/txn2/mcp-data-platform/internal/portal/topics"
	"github.com/txn2/mcp-data-platform/internal/portal/views"
	"github.com/txn2/mcp-data-platform/internal/project/happened"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/project/planned"
	"github.com/txn2/mcp-data-platform/internal/project/projectlist"
	"github.com/txn2/mcp-data-platform/internal/project/projectpages"
	"github.com/txn2/mcp-data-platform/internal/project/timeline"
	"github.com/txn2/mcp-data-platform/internal/project/work"
	"github.com/txn2/mcp-data-platform/internal/project/workattr"
	"github.com/txn2/mcp-data-platform/internal/project/workitem"
	"github.com/txn2/mcp-data-platform/internal/project/worklist"
	"github.com/txn2/mcp-data-platform/internal/project/worklog"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport"
	"github.com/txn2/mcp-data-platform/internal/prompts/promptlist"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/internal/site/jobstore"
	"github.com/txn2/mcp-data-platform/internal/site/sitefiles"
	"github.com/txn2/mcp-data-platform/internal/site/sitehistory"
	"github.com/txn2/mcp-data-platform/internal/site/sitestore"
	"github.com/txn2/mcp-data-platform/internal/site/siteupload"
	"github.com/txn2/mcp-data-platform/internal/sqlgate"
	"github.com/txn2/mcp-data-platform/internal/sqlrank"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/thumbdue"
	"github.com/txn2/mcp-data-platform/internal/waitson/holding"
	"github.com/txn2/mcp-data-platform/internal/webhook/whoutbox"
	auditpg "github.com/txn2/mcp-data-platform/pkg/audit/postgres"
	promptpg "github.com/txn2/mcp-data-platform/pkg/prompt/postgres"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// modulePattern loads every package in the module. Nothing is enumerated, so a
// new store package is covered the day it is written rather than the day
// somebody remembers to join it.
const modulePattern = "github.com/txn2/mcp-data-platform/..."

// pendingFile lists the packages that assemble SQL at run time and do not yet
// render it for this gate. It is a ratchet, not an exemption: a package that
// appears with dynamic SQL and is absent from the file fails, and a package
// that starts supplying samples and stays in the file fails too, so the list
// cannot quietly outlive what it describes.
const pendingFile = "templated_pending.txt"

// otherEngines are packages whose SQL is not PostgreSQL. pkg/query/trino and
// pkg/toolkits/trino build statements for Trino (the toolkit's existence lookup
// names a catalog's information_schema, which PostgreSQL reads as a database
// reference), whose dialect PostgreSQL does not parse; preparing them here
// would report a dialect difference as a defect.
var otherEngines = map[string]bool{
	"github.com/txn2/mcp-data-platform/pkg/query/trino":    true,
	"github.com/txn2/mcp-data-platform/pkg/toolkits/trino": true,
	// The catalog scan's reader of a Trino catalog's information_schema
	// (#1918); the package holds no PostgreSQL.
	"github.com/txn2/mcp-data-platform/internal/httpserver/catalogwire": true,
	// The read of a form's submissions out of webhook_form_<endpoint>
	// through Trino (#2180); the package holds no PostgreSQL.
	"github.com/txn2/mcp-data-platform/internal/endpoint/epsubmit": true,
	// The application database kind (#2400, #2404). Its statements are
	// PostgreSQL, but they run on an operator's database, never the
	// platform's: the migration ledger (mcp_schema.migrations, its schema
	// configurable) exists only there, so preparing them against the
	// platform's schema would report a missing table. Its RealDB tests run
	// every one of them against a real target database.
	"github.com/txn2/mcp-data-platform/pkg/toolkits/postgres": true,
	// Operating an application database (#2406, #2409, #2410, #2427): the
	// health report, the drift check and the adopted baseline, and the
	// console's signals read an operator's database's catalog and statistics
	// views (pg_stat_statements among them, an extension the platform's own
	// database does not hold). Their RealDB tests run every one of them on
	// PostgreSQL 17 and 18.
	"github.com/txn2/mcp-data-platform/internal/appdbhealth":  true,
	"github.com/txn2/mcp-data-platform/internal/appdbdrift":   true,
	"github.com/txn2/mcp-data-platform/internal/appdbconsole": true,
	// The tool-call handlers' wiring (#2634): a protected column is followed
	// through a view read from a Trino catalog's information_schema, or from
	// pg_catalog on an application database, an operator's database, never
	// the platform's. The package holds no statement the platform runs.
	"github.com/txn2/mcp-data-platform/internal/platform/scriptwiring": true,
	// The first rows and the number of rows of a scratch table (#3432), read
	// through Trino; the package holds no PostgreSQL.
	"github.com/txn2/mcp-data-platform/internal/httpserver/tablepage": true,
	// The example query of a registered table (#1833), which a person runs
	// through Trino; the package holds no PostgreSQL.
	"github.com/txn2/mcp-data-platform/internal/platform/tableregister/regrecord": true,
}

// source is a package that renders its run-time SQL for this gate.
type source struct {
	// samples renders one statement per builder, keyed by builder name.
	samples func() map[string]string
	// templated is how many statements the extractor finds assembled from a
	// format string in this package. It is asserted, so adding a builder to a
	// joined package fails until the builder is rendered here too -- without
	// it, "the package renders its SQL" would be satisfied forever by the
	// samples that were written the day it joined.
	templated int
}

// sampleSources are the packages that render their run-time SQL. Each is
// imported for its SQLSamples, so adding a package here is the whole of
// "joining" it.
var sampleSources = map[string]source{
	"github.com/txn2/mcp-data-platform/pkg/audit/postgres":              {auditpg.SQLSamples, 3},
	"github.com/txn2/mcp-data-platform/pkg/resource":                    {resource.SQLSamples, 23},
	"github.com/txn2/mcp-data-platform/internal/portal/foldergrant":     {foldergrant.SQLSamples, 3},
	"github.com/txn2/mcp-data-platform/internal/portal/portalstore":     {portalstore.SQLSamples, 4},
	"github.com/txn2/mcp-data-platform/internal/portal/reachstore":      {reachstore.SQLSamples, 4},
	"github.com/txn2/mcp-data-platform/internal/platformfeedback":       {platformfeedback.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/feedbackprompt":         {feedbackprompt.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/portal/views":           {views.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/chat":                   {chat.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/portal/assetlist":       {assetlist.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/listquery":              {listquery.SQLSamples, 2},
	"github.com/txn2/mcp-data-platform/internal/portal/filelist":        {filelist.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/portal/ownership":       {ownership.SQLSamples, 2},
	"github.com/txn2/mcp-data-platform/internal/portal/assetlinks":      {assetlinks.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/portal/assetsimilar":    {assetsimilar.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/portal/knowsearch":      {knowsearch.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/portal/library":         {library.SQLSamples, 2},
	"github.com/txn2/mcp-data-platform/internal/portal/shareditems":     {shareditems.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/portal/assettags":       {assettags.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/sqlrank":                {sqlrank.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/ftsquery":               {ftsquery.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/pkg/prompt/postgres":             {promptpg.SQLSamples, 6},
	"github.com/txn2/mcp-data-platform/internal/platform/resourcetrash": {resourcetrash.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstore":   {scriptstore.SQLSamples, 5},
	"github.com/txn2/mcp-data-platform/internal/configlog":              {configlog.SQLSamples, 5},
	"github.com/txn2/mcp-data-platform/internal/thumbdue":               {thumbdue.SQLSamples, 2},
	"github.com/txn2/mcp-data-platform/internal/approval":               {approval.SQLSamples, 2},
	"github.com/txn2/mcp-data-platform/internal/platform/callrun":       {callrun.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/platform/capacity":      {capacity.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/attribute/attrstore":    {attrstore.SQLSamples, 5},
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter":     {linkfilter.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/project/planned":        {planned.SQLSamples, 5},
	"github.com/txn2/mcp-data-platform/internal/project/projectlist":    {projectlist.SQLSamples, 3},
	"github.com/txn2/mcp-data-platform/internal/project/projectpages":   {projectpages.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/project/happened":       {happened.SQLSamples, 3},
	"github.com/txn2/mcp-data-platform/internal/project/timeline":       {timeline.SQLSamples, 4},
	// change writes the statements of timeline, which renders them with its filters.
	"github.com/txn2/mcp-data-platform/internal/project/timeline/change": {timeline.SQLSamples, 5},
	"github.com/txn2/mcp-data-platform/internal/waitson/holding":         {holding.SQLSamples, 7},
	"github.com/txn2/mcp-data-platform/internal/project/work":            {work.SQLSamples, 2},
	"github.com/txn2/mcp-data-platform/internal/project/workitem":        {workitem.SQLSamples, 0},
	// worksql writes the statements of workitem, which renders them with its filters.
	"github.com/txn2/mcp-data-platform/internal/project/worksql":                {workitem.SQLSamples, 6},
	"github.com/txn2/mcp-data-platform/internal/project/workattr":               {workattr.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/project/worklist":               {worklist.SQLSamples, 2},
	"github.com/txn2/mcp-data-platform/internal/project/worklog":                {worklog.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logreport":      {logreport.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/admin/changesapi":               {changesapi.SQLSamples, 2},
	"github.com/txn2/mcp-data-platform/internal/admin/deliveryapi":              {deliveryapi.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/admin/eventsapi":                {eventsapi.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/admin/indexapi":                 {indexapi.SQLSamples, 2},
	"github.com/txn2/mcp-data-platform/internal/admin/platformfeedbackapi":      {platformfeedbackapi.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/admin/settingfacts":             {settingfacts.SQLSamples, 2},
	"github.com/txn2/mcp-data-platform/internal/admin/webhooklistapi":           {webhooklistapi.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/apicatalogs":                    {apicatalogs.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/application/appidentity":        {appidentity.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/application/applists":           {applists.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/application/appsignin":          {appsignin.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/approval/apprlist":              {apprlist.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/automation/autolist":            {autolist.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/automation/autopage":            {autopage.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/automation/codeversions":        {codeversions.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/automation/runlist":             {runlist.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/automation/startable":           {startable.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/connuse":                        {connuse.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/httpserver/notifyhttp":          {notifyhttp.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/platform/catalogcuration":       {catalogcuration.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/platform/catalogimport/skipped": {skipped.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/platform/people":                {people.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/platform/sessionlist":           {sessionlist.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/platform/tablefiles":            {tablefiles.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/platform/tablelist":             {tablelist.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/portal/changesets":              {changesets.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/portal/conversations":           {conversations.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/portal/embeduse":                {embeduse.SQLSamples, 3},
	"github.com/txn2/mcp-data-platform/internal/portal/graph":                   {graph.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/portal/insights":                {insights.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/portal/topics":                  {topics.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/portal/pages":                   {pages.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/portal/records":                 {records.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/prompts/promptlist":             {promptlist.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/secretstore":                    {secretstore.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/site/jobstore":                  {jobstore.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/site/sitefiles":                 {sitefiles.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/site/sitehistory":               {sitehistory.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/site/sitestore":                 {sitestore.SQLSamples, 1},
	"github.com/txn2/mcp-data-platform/internal/site/siteupload":                {siteupload.SQLSamples, 0},
	"github.com/txn2/mcp-data-platform/internal/webhook/whoutbox":               {whoutbox.SQLSamples, 1},
}

func TestStoreStatementsPrepare_RealDB(t *testing.T) {
	stmts, facts, err := sqlgate.Extract(modulePattern)
	require.NoError(t, err, "extracting SQL from the module")
	require.NotEmpty(t, stmts, "the extractor found no SQL at all, which means it is broken rather than that the repo has none")

	db := testdb.New(t)
	ctx := context.Background()

	t.Run("every compile-time statement prepares", func(t *testing.T) {
		checked := 0
		for _, s := range stmts {
			if s.Kind != sqlgate.Constant || otherEngines[s.Package] {
				continue
			}
			checked++
			if err := prepare(ctx, db, s.SQL); err != nil {
				t.Errorf("PostgreSQL cannot prepare this statement:\n  %s\n  %v", s, err)
			}
		}
		t.Logf("prepared %d compile-time statements", checked)
		assert.Greater(t, checked, 100, "far fewer statements than this repository holds; the extractor is not seeing them")
	})

	t.Run("every rendered statement prepares", func(t *testing.T) {
		for _, pkg := range sortedKeys(sampleSources) {
			for name, stmt := range sampleSources[pkg].samples() {
				if err := prepare(ctx, db, stmt); err != nil {
					t.Errorf("PostgreSQL cannot prepare what %s.%s renders:\n  %s\n  %v",
						pkg, name, flatten(stmt), err)
				}
			}
		}
	})

	t.Run("a joined package renders every statement it assembles", func(t *testing.T) {
		for _, pkg := range sortedKeys(sampleSources) {
			assert.Equal(t, sampleSources[pkg].templated, facts[pkg].Templated,
				"%s assembles a different number of statements than when it joined: "+
					"render the new one in its SQLSamples and update the count in sampleSources",
				pkg)
		}
	})

	t.Run("a package that assembles SQL either renders it or is recorded as pending", func(t *testing.T) {
		pending, err := readPending(pendingFile)
		require.NoError(t, err)

		owes := map[string]bool{}
		for pkg, fact := range facts {
			if !otherEngines[pkg] && fact.AssembledAtRunTime() {
				owes[pkg] = true
			}
		}

		for pkg := range owes {
			_, renders := sampleSources[pkg]
			switch {
			case renders && pending[pkg]:
				t.Errorf("%s renders its SQL through SQLSamples and is still listed in %s; remove it from the file",
					pkg, pendingFile)
			case !renders && !pending[pkg]:
				t.Errorf("%s assembles SQL that no test can reach:%s\n"+
					"give the package an SQLSamples and add it to sampleSources, or record it in %s",
					pkg, sqlgate.Describe(sqlgate.TemplatedPackages(stmts)[pkg]), pendingFile)
			}
		}

		// The other direction: a line naming a package that no longer assembles
		// SQL is stale and is removed rather than left to rot.
		for pkg := range pending {
			if !owes[pkg] {
				t.Errorf("%s is listed in %s but assembles no SQL at run time; remove the line", pkg, pendingFile)
			}
		}
	})
}

// The gate is only as good as what the extractor calls a statement. These are
// the three judgments it has to get right, each anchored on a case in the tree:
// fold a concatenation of constants into one statement, do not mistake a
// fragment for one, and do not mistake prose for SQL.
func TestExtractorSeparatesStatementsFromFragments_RealDB(t *testing.T) {
	stmts, facts, err := sqlgate.Extract("github.com/txn2/mcp-data-platform/pkg/resource",
		"github.com/txn2/mcp-data-platform/pkg/prompt/postgres",
		"github.com/txn2/mcp-data-platform/pkg/audit/postgres",
		"github.com/txn2/mcp-data-platform/internal/platform/callrecord")
	require.NoError(t, err)

	find := func(substr string) []sqlgate.Statement {
		var out []sqlgate.Statement
		for _, s := range stmts {
			if strings.Contains(flatten(s.SQL), substr) {
				out = append(out, s)
			}
		}
		return out
	}

	// `"SELECT " + selectColumns + " FROM resources WHERE uri = $1"` is one
	// statement, carrying the columns the named constant holds -- the form
	// #1506's bug was written in.
	byURI := find("FROM resources WHERE uri = $1")
	require.Len(t, byURI, 1, "the concatenation is one statement, not one per operand")
	assert.Equal(t, sqlgate.Constant, byURI[0].Kind)
	assert.Contains(t, flatten(byURI[0].SQL), "display_name", "the named constant's columns are folded in")

	// A projection is part of a statement, not one of its own.
	assert.Empty(t, find("AS reuse_count"),
		"a parenthesized subquery aliased as a column is a fragment")

	// A SELECT that every caller completes with a GROUP BY is a fragment too,
	// and the completed form is what is reported.
	collection := find("FROM prompt_collections c LEFT JOIN prompts p")
	require.NotEmpty(t, collection)
	for _, s := range collection {
		assert.Contains(t, flatten(s.SQL), "GROUP BY",
			"only the rendering that carries its GROUP BY is a statement")
	}

	// A statement assembled around a run-time value is reported once, as
	// Templated, rather than as its constant half.
	count := find("SELECT COUNT(*) FROM resources WHERE")
	require.NotEmpty(t, count)
	for _, s := range count {
		assert.Equal(t, sqlgate.Templated, s.Kind)
	}

	// A package that composes every statement through a builder library writes
	// no SQL down at all, so the statements cannot speak for it: pkg/audit/postgres
	// builds its metrics SELECTs with squirrel, and only the Fact says so.
	audit := facts["github.com/txn2/mcp-data-platform/pkg/audit/postgres"]
	assert.True(t, audit.UsesBuilder, "the audit store composes SQL through squirrel")
	assert.True(t, audit.AssembledAtRunTime(),
		"a builder package owes a rendering even with no templated statement")

	// Prose that opens with a SQL keyword is not SQL.
	assert.False(t, sqlgate.IsSQL("delete prompt collection: %w"))
	assert.False(t, sqlgate.IsSQL("DELETE /api/v1/resources/{id}"))
	assert.False(t, sqlgate.IsSQL("select: fields cannot be selected from it"))
	assert.True(t, sqlgate.IsSQL("DELETE FROM resources WHERE id = $1"))
	assert.True(t, sqlgate.IsSQL("SELECT id FROM resources"))
	assert.True(t, sqlgate.IsSQL("SELECT\n\tid::text FROM resources"))
}

// prepare asks PostgreSQL to parse and plan the statement. Nothing is executed,
// and the prepared statement is closed immediately.
func prepare(ctx context.Context, db *sql.DB, stmt string) error {
	ps, err := db.PrepareContext(ctx, stmt)
	if err != nil {
		return err //nolint:wrapcheck // the caller prints it beside the statement
	}
	return ps.Close() //nolint:wrapcheck // same
}

// readPending parses the ratchet file: one import path per line, blank lines and
// # comments ignored.
func readPending(path string) (map[string]bool, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // fixed path in this package
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	out := map[string]bool{}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		out[line] = true
	}
	return out, nil
}

func sortedKeys(m map[string]source) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func flatten(sql string) string { return strings.Join(strings.Fields(sql), " ") }
