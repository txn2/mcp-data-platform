package scripthttp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/application/appenv"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsave"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptshare"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// The edit route is the portal mutation that changes what a script DOES
// (#1307). Every save applies to the live row through script.ApplyEdit — the
// one gate every mutation surface crosses — and the saved version is the
// version that runs.

// sourcePath is the route under test, on the global script carol owns.
const sourcePath = "/api/v1/portal/scripts/script_2/source"

// editedSource is the request the tests send: valid Starlark reaching for one
// connection and one export, with the test every saved script carries.
const editedSource = "def main():\n" +
	"    \"\"\"Exports the daily rows.\"\"\"\n" +
	"    res = platform.query(connection = \"warehouse\", sql = \"SELECT 2\")\n" +
	"    platform.export(name = \"daily\", rows = res[\"rows\"])\n" +
	dailyTest

// dailyTest is the test a source exporting the warehouse's rows as "daily"
// is saved with: it declares the query's answer and asserts on the rows.
const dailyTest = "\n" +
	"def test_daily():\n" +
	"    \"\"\"The warehouse's rows are exported.\"\"\"\n" +
	"    testing.answer(\"trino_query\", {\"connection\": \"warehouse\"}, {\"columns\": [\"region\"], \"rows\": [{\"region\": \"east\"}]})\n" +
	"    main()\n" +
	"    assert.eq(testing.outputs().exports[0].rows, [{\"region\": \"east\"}])\n"

// editedBody is that source as a request body.
var editedBody = `{"source":` + strconv.Quote(editedSource) + `}`

// editStore records what ApplyEdit wrote to the live row and who it recorded
// as the author, which is what every assertion here is about.
type editStore struct {
	*stubStore
	updated   *script.Script
	updatedBy script.Author
	updateErr error
}

// UpdateWithVersion models the real store's contract: an edit that moved a
// versioned field snapshots a new version and ADVANCES sc.Version to it. A
// fake that left the number alone would make every save look like an edit that
// produced nothing.
func (e *editStore) UpdateWithVersion(
	_ context.Context, sc *script.Script, author script.Author,
) error {
	if e.updateErr != nil {
		return e.updateErr
	}
	for i := range e.scripts {
		if e.scripts[i].ID == sc.ID && script.SnapshotChanged(&e.scripts[i], sc) {
			sc.Version++
		}
	}
	e.updated, e.updatedBy = sc, author
	return nil
}

// newEditStore returns the portal fixture with an edit-aware store.
func newEditStore() *editStore {
	return &editStore{stubStore: portalStore()}
}

func editDeps(store *editStore, user *PortalIdentity) Deps {
	deps := portalDeps(store.stubStore, nil, nil, user)
	deps.Scripts, deps.Versions = store, store
	return deps
}

// TestPortalSetSource_AppliesToTheLiveRow is the load-bearing case: the owner
// saves, the live script carries the new source, and the save says it runs now.
func TestPortalSetSource_AppliesToTheLiveRow(t *testing.T) {
	store := newEditStore()
	rec := servePortalRequest(t, editDeps(store, carol), http.MethodPut, sourcePath,
		editedBody)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body sourceResponse
	decodeInto(t, rec, &body)
	assert.True(t, body.Applied)
	assert.Contains(t, body.Message, "this version is what runs now")

	require.NotNil(t, store.updated, "the live row was not written")
	assert.Equal(t, editedSource, store.updated.Source)
}

// sharedLibrary answers the save gate with one library holding with_region.
type sharedLibrary struct{}

func (sharedLibrary) CodeSources(context.Context) ([]scriptshare.Source, error) {
	return []scriptshare.Source{{ID: "lib-1", Name: "regions", Library: true, Version: 2, Code: "def with_region(items):\n" +
		"    \"\"\"The rows that name a region.\"\"\"\n    kept = []\n    for item in items:\n" +
		"        if item.get(\"region\"):\n            kept.append(item)\n    return kept\n"}}, nil
}

// A portal save answers shared_code as the tool does (#2273): each function a
// library already holds, with the load line that replaces it, and [] when
// nothing matches, never null.
func TestPortalSetSource_AnswersTheFunctionsALibraryAlreadyHolds(t *testing.T) {
	store := newEditStore()
	rec := servePortalRequest(t, editDeps(store, carol), http.MethodPut, sourcePath, editedBody)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"shared_code":[]`)

	source := "def keep(rows):\n    \"\"\"The rows that name a region.\"\"\"\n    out = []\n    for r in rows:\n" +
		"        if r.get(\"region\"):\n            out.append(r)\n    return out\n\n" +
		"def main():\n    \"\"\"Exports the daily rows.\"\"\"\n" +
		"    res = platform.query(connection = \"warehouse\", sql = \"SELECT 2\")\n" +
		"    platform.export(name = \"daily\", rows = keep(res[\"rows\"]))\n" + dailyTest
	store = newEditStore()
	deps := editDeps(store, carol)
	deps.Gate = &scriptsave.Gate{Shared: sharedLibrary{}}
	rec = servePortalRequest(t, deps, http.MethodPut, sourcePath, `{"source":`+strconv.Quote(source)+`}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body sourceResponse
	decodeInto(t, rec, &body)
	require.Len(t, body.SharedCode, 1, rec.Body.String())
	assert.Equal(t, "keep", body.SharedCode[0].Function)
	assert.Equal(t, `load("lib:regions@2", "with_region")`, body.SharedCode[0].Load)
	assert.Zero(t, body.SharedCodeCount)

	for i := range store.scripts {
		if store.scripts[i].ID == store.updated.ID {
			store.scripts[i].Source = store.updated.Source
		}
	}
	// The next save of it adds no shared function, so it lists none and counts
	// the one the saved version had (#3198).
	rec = servePortalRequest(t, deps, http.MethodPut, sourcePath,
		`{"source":`+strconv.Quote(strings.Replace(source, "Exports the daily rows.", "Exports each day's rows.", 1))+`}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), `"shared_code":[]`)
	assert.Contains(t, rec.Body.String(), `"shared_code_count":1`)
}

// TestPortalSetSource_RecordsTheAuthorAndTheirRoles pins the authority ceiling:
// a run of the saved version presents the roles its author held, so the version
// has to carry the roles of the person who actually wrote it.
func TestPortalSetSource_RecordsTheAuthorAndTheirRoles(t *testing.T) {
	store := newEditStore()
	author := &PortalIdentity{
		UserID: "u4", Email: "carol@example.com", Persona: "analyst",
		Roles: []string{"dp_analyst"},
	}
	rec := servePortalRequest(t, editDeps(store, author), http.MethodPut, sourcePath,
		editedBody)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "carol@example.com", store.updatedBy.Email)
	assert.Equal(t, []string{"dp_analyst"}, store.updatedBy.Roles)
}

// A caller the platform cannot name authors with no roles rather than
// inheriting somebody else's.
func TestPortalSetSource_AnAuthorWithNoRolesCarriesNone(t *testing.T) {
	store := newEditStore()
	author := &PortalIdentity{UserID: "u4", Email: "carol@example.com"}
	rec := servePortalRequest(t, editDeps(store, author), http.MethodPut, sourcePath,
		editedBody)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{}, store.updatedBy.Roles)
}

// TestPortalSetSource_DoesNotClaimARefusedScriptRuns keeps the save honest
// about what it means for execution: the run gate refuses a disabled or
// deprecated script whatever was just saved, and the save says so in the
// gate's own words.
func TestPortalSetSource_DoesNotClaimARefusedScriptRuns(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*script.Script)
		want   string
	}{
		{"disabled", func(sc *script.Script) { sc.Enabled = false }, "disabled"},
		{"deprecated", func(sc *script.Script) { sc.Status = script.StatusDeprecated }, "deprecated"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			store := newEditStore()
			tc.mutate(&store.scripts[1])

			rec := servePortalRequest(t, editDeps(store, carol), http.MethodPut, sourcePath, editedBody)

			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			var body sourceResponse
			decodeInto(t, rec, &body)
			assert.True(t, body.Applied, "the save itself still lands")
			assert.Contains(t, body.Message, "Nothing executes this script")
			assert.Contains(t, body.Message, tc.want)
			assert.NotContains(t, body.Message, "what runs now")
		})
	}
}

// TestPortalSetSource_RefusesSourceThatDoesNotParse pins that the static read
// happens before anything is stored, rather than at the next run with nobody
// watching.
func TestPortalSetSource_RefusesSourceThatDoesNotParse(t *testing.T) {
	store := newEditStore()
	rec := servePortalRequest(t, editDeps(store, carol), http.MethodPut, sourcePath,
		`{"source":"def broken(:\n"}`)

	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "syntax error and was not saved")
	assert.Nil(t, store.updated)
}

func TestPortalSetSource_RefusesAnEmptySource(t *testing.T) {
	store := newEditStore()
	rec := servePortalRequest(t, editDeps(store, carol), http.MethodPut, sourcePath, `{"source":""}`)
	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Nil(t, store.updated)
}

// The edit is the owner's, and a caller who may only SEE the script is refused
// exactly as one who may not see it at all.
func TestPortalSetSource_RefusedForANonOwner(t *testing.T) {
	store := newEditStore()
	notYours := servePortalRequest(t, editDeps(store, stranger), http.MethodPut, sourcePath,
		editedBody)
	require.Equal(t, http.StatusNotFound, notYours.Code)
	assert.Nil(t, store.updated)

	missing := servePortalRequest(t, editDeps(store, stranger), http.MethodPut,
		"/api/v1/portal/scripts/nope/source", editedBody)
	require.Equal(t, http.StatusNotFound, missing.Code)
	assert.Equal(t, missing.Body.String(), notYours.Body.String())
}

func TestPortalSetSource_AdminIsUnrestricted(t *testing.T) {
	store := newEditStore()
	rec := servePortalRequest(t, editDeps(store, admin), http.MethodPut, sourcePath,
		editedBody)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.NotNil(t, store.updated, "an administrator edits like any owner")
}

// TestPortalSetSource_AVersionConflictIsA409 pins the one edit failure a
// caller can act on: somebody else saved first, and re-reading is the fix.
func TestPortalSetSource_AVersionConflictIsA409(t *testing.T) {
	store := newEditStore()
	store.updateErr = fmt.Errorf("the script moved underneath the edit: %w", script.ErrVersionConflict)
	rec := servePortalRequest(t, editDeps(store, carol), http.MethodPut, sourcePath,
		editedBody)

	assert.Equal(t, http.StatusConflict, rec.Code, rec.Body.String())
}

func TestPortalSetSource_Failures(t *testing.T) {
	t.Run("an unreadable body", func(t *testing.T) {
		rec := servePortalRequest(t, editDeps(newEditStore(), carol), http.MethodPut,
			sourcePath, "{not json")
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("a body past the bound", func(t *testing.T) {
		body := `{"source":"` + strings.Repeat("x", maxSourceBodyBytes) + `"}`
		rec := servePortalRequest(t, editDeps(newEditStore(), carol), http.MethodPut,
			sourcePath, body)
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("the live update could not be written", func(t *testing.T) {
		store := newEditStore()
		store.updateErr = errors.New("boom")
		rec := servePortalRequest(t, editDeps(store, carol), http.MethodPut, sourcePath,
			editedBody)
		assert.Equal(t, http.StatusInternalServerError, rec.Code)
		assert.NotContains(t, rec.Body.String(), "boom", "a store failure's detail stays in the log")
	})
}

func TestPortalSetSource_RequiresAuthentication(t *testing.T) {
	rec := servePortalRequest(t, editDeps(newEditStore(), nil), http.MethodPut, sourcePath,
		editedBody)
	assert.Equal(t, http.StatusUnauthorized, rec.Code)
}

// TestPortalGetScript_CarriesTheLiveSourceForItsOwner pins where the editor
// gets what it opens, and that everyone else reads the same code without the
// editor.
func TestPortalGetScript_CarriesTheLiveSourceForItsOwner(t *testing.T) {
	store := portalStore()
	store.scripts[1].Source = reportSource
	contracts := &stubContracts{contract: &script.Contract{
		ID: "script_2", Name: "carols-report",
		OwnerEmail: "carol@example.com",
	}}

	rec := servePortal(t, portalDeps(store, nil, contracts, carol), "/api/v1/portal/scripts/script_2")
	require.Equal(t, http.StatusOK, rec.Code)
	var owned portalScriptResponse
	decodeInto(t, rec, &owned)
	assert.Equal(t, reportSource, owned.Source)

	// The definition is readable by everyone (#1866): a stranger reads the
	// same code with owned false, which is what the page renders read-only
	// from.
	rec = servePortal(t, portalDeps(store, nil, contracts, stranger), "/api/v1/portal/scripts/script_2")
	require.Equal(t, http.StatusOK, rec.Code)
	var seen portalScriptResponse
	decodeInto(t, rec, &seen)
	assert.False(t, seen.Owned, "a stranger does not own the script")
	assert.Equal(t, reportSource, seen.Source, "the code is the definition")
}

// TestPortalSetSource_StoresTheFormattedSource is #1937 on the editor: the
// portal saves through the same gates as the tool, so the version it stores,
// and the source the editor shows after the save, is the formatted one.
func TestPortalSetSource_StoresTheFormattedSource(t *testing.T) {
	store := newEditStore()
	untidy := "def main():\n  '''Exports the daily rows.'''\n  res=platform.query(connection='warehouse',sql='SELECT 2')\n  platform.export(name='daily',rows=res['rows'])\n" + dailyTest
	rec := servePortalRequest(t, editDeps(store, carol), http.MethodPut, sourcePath,
		`{"source":`+strconv.Quote(untidy)+`}`)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NotNil(t, store.updated)
	assert.Equal(t, editedSource, store.updated.Source)
}

// TestPortalSetSource_RefusesWhatTheGatesRefuse: a save with a lint finding is
// refused with every refused finding's line, rule and hint, and nothing is
// written. A script saved before the gates saves an edit that adds none.
func TestPortalSetSource_RefusesWhatTheGatesRefuse(t *testing.T) {
	store := newEditStore()
	rec := servePortalRequest(t, editDeps(store, carol), http.MethodPut, sourcePath,
		`{"source":"def main():\n    print(1)\n"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "line 1: `main` has no docstring (missing-docstring)")
	assert.Nil(t, store.updated)

	// A script saved before the gates is held to them like any other (#1965).
	old := newEditStore()
	for i := range old.scripts {
		old.scripts[i].Source = "print(1)\n"
	}
	rec = servePortalRequest(t, editDeps(old, carol), http.MethodPut, sourcePath, `{"source":"print(2)\n"}`)
	require.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "top-level-work")
}

// TestPortalValidateSource_ReportsTheGates: Validate in the editor shows the
// gates' findings, each with its rule, and says the save would be refused.
func TestPortalValidateSource_ReportsTheGates(t *testing.T) {
	deps, _, _ := draftDeps(portalStore(), carol)
	rec := servePortalRequest(t, deps, http.MethodPost, validatePath, draftBody("def main():\n    print(1)\n"))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body validateResponse
	decodeInto(t, rec, &body)
	assert.False(t, body.OK)
	require.Len(t, body.Findings, 1)
	assert.Equal(t, "missing-docstring", body.Findings[0].Rule)
	assert.Equal(t, 1, body.Findings[0].Line)
}

// partEnvironments is an application holding the edited script: dev and prod
// each run version 3 of it.
type partEnvironments struct{}

func (partEnvironments) EnvironmentsOf(context.Context, string) ([]appenv.Script, error) {
	return []appenv.Script{{OK: true, Environment: "dev", Version: 3}, {OK: true, Environment: "prod", Version: 3, Last: true, ReleasedOnly: true}}, nil
}

// TestPortalSetSource_APartSaysWhatEachEnvironmentRuns is #3105 in the
// editor: the save answers the text manage_script answers, naming what each
// environment runs, never that the new version runs now.
func TestPortalSetSource_APartSaysWhatEachEnvironmentRuns(t *testing.T) {
	store := newEditStore()
	deps := editDeps(store, carol)
	deps.Environments = partEnvironments{}
	rec := servePortalRequest(t, deps, http.MethodPut, sourcePath, editedBody)

	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var body sourceResponse
	decodeInto(t, rec, &body)
	assert.Contains(t, body.Message, "which is not running")
	assert.Contains(t, body.Message, "dev runs version 3 and prod runs version 3")
	assert.NotContains(t, body.Message, "what runs now")
}
