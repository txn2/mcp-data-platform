package resourcewrite_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcewrite"
	"github.com/txn2/mcp-data-platform/internal/unarchive"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// landing fixture: a writer over the in-memory store plus the lander in front of
// it, and the table follower it reports through.
type landFixture struct {
	*fixture
	lander   *resourcewrite.Lander
	followed []int
	tables   []string
}

func newLandFixture(t *testing.T) *landFixture {
	t.Helper()
	lf := &landFixture{fixture: newFixture(t)}
	lf.lander = resourcewrite.NewLander(resourcewrite.LanderDeps{
		Writer: lf.writer,
		Claims: func(context.Context) resource.Claims { return analyst() },
	})
	require.NotNil(t, lf.lander)
	lf.lander.SetTableFollower(func(_ context.Context, _ string, version int) []string {
		lf.followed = append(lf.followed, version)
		return lf.tables
	})
	return lf
}

// orders is the destination an export names: a folder, a filename, and the
// caller's own library by default.
func orders() toolkit.ResourceDestination {
	return toolkit.ResourceDestination{
		Path: "datasets", Filename: "orders.csv",
		DisplayName: "ACME orders", Description: "Nightly pull",
		Tags: []string{"orders"},
	}
}

func land(t *testing.T, lf *landFixture, body string) *toolkit.ResourceLanding {
	t.Helper()
	out, err := lf.lander.LandResource(context.Background(), orders(), strings.NewReader(body), "text/csv")
	require.NoError(t, err)
	return out
}

// A first landing creates the file and reports the two names the caller hands to
// the next call.
func TestLandCreatesTheFileAtThePath(t *testing.T) {
	lf := newLandFixture(t)

	out := land(t, lf, "id,total\n1,10\n")

	assert.True(t, out.Created)
	assert.Equal(t, 1, out.Version)
	assert.Equal(t, "mcp://user/"+authorSub+"/datasets/orders.csv", out.URI)
	assert.Equal(t, "mcp:resource:"+out.ResourceID, out.Reference)
	assert.Equal(t, "orders.csv", out.Filename)
	assert.Equal(t, "datasets", out.Path)
	assert.Equal(t, "text/csv", out.ContentType)
	assert.Equal(t, int64(len("id,total\n1,10\n")), out.SizeBytes)
	assert.Empty(t, lf.followed, "a file nothing was registered over needs no follow")

	stored, err := lf.store.Get(context.Background(), out.ResourceID)
	require.NoError(t, err)
	assert.Equal(t, "ACME orders", stored.DisplayName)
	assert.Equal(t, []string{"orders"}, stored.Tags)
}

// The second landing at the same address is a VERSION of the first file, not a
// second file. This is the whole contract of the destination.
func TestLandReplacesTheFileAlreadyAtThePath(t *testing.T) {
	lf := newLandFixture(t)
	lf.tables = []string{"acme.orders followed onto version 2."}

	first := land(t, lf, "id,total\n1,10\n")
	second := land(t, lf, "id,total\n1,10\n2,20\n")

	assert.Equal(t, first.ResourceID, second.ResourceID, "the same path is the same file")
	assert.Equal(t, first.URI, second.URI)
	assert.Equal(t, first.Reference, second.Reference)
	assert.False(t, second.Created)
	assert.Equal(t, 2, second.Version)
	assert.Equal(t, []int{2}, lf.followed, "the tables over the file follow the version written")
	assert.Equal(t, lf.tables, second.TableChanges)
	assert.Contains(t, second.Message, "acme.orders followed onto version 2.")

	versions, err := lf.store.ListVersions(context.Background(), second.ResourceID)
	require.NoError(t, err)
	assert.Len(t, versions, 2, "the trail holds both landings")

	body, _, err := lf.blobs.GetObject(context.Background(), testBucket, mustGet(t, lf, second.ResourceID).S3Key)
	require.NoError(t, err)
	assert.Equal(t, "id,total\n1,10\n2,20\n", string(body), "the file serves the newest bytes")
}

// What an export records about the content it lands (#2057) is on the version
// written, a create's first and a replacement's next; a landing that records
// nothing leaves its version with nothing.
func TestLandRecordsTheExportsMetadataOnTheVersion(t *testing.T) {
	lf := newLandFixture(t)
	cut := map[string]any{"truncated": true, "limit_applied": 100}
	dest := orders()
	dest.Metadata = cut
	first, err := lf.lander.LandResource(context.Background(), dest, strings.NewReader("id\n1\n"), "text/csv")
	require.NoError(t, err)
	_, err = lf.lander.LandResource(context.Background(), orders(), strings.NewReader("id\n1\n2\n"), "text/csv")
	require.NoError(t, err)
	_, err = lf.lander.LandResource(context.Background(), dest, strings.NewReader("id\n3\n"), "text/csv")
	require.NoError(t, err)

	versions, err := lf.store.ListVersions(context.Background(), first.ResourceID)
	require.NoError(t, err)
	require.Len(t, versions, 3)
	assert.Equal(t, cut, versions[2].Metadata, "the create records it on version 1")
	assert.Nil(t, versions[1].Metadata, "a complete landing records nothing")
	assert.Equal(t, cut, versions[0].Metadata, "a replacement records it on its version")
}

func mustGet(t *testing.T, lf *landFixture, id string) *resource.Resource {
	t.Helper()
	res, err := lf.store.Get(context.Background(), id)
	require.NoError(t, err)
	return res
}

// A file somebody refiled is still the file that path names: the landing follows
// the address it vacated and reports where it actually wrote, rather than
// creating a second file at the old address and leaving the moved one stale.
func TestLandFollowsAFileThatWasMoved(t *testing.T) {
	lf := newLandFixture(t)
	first := land(t, lf, "id,total\n1,10\n")

	moved := mustGet(t, lf, first.ResourceID)
	require.NoError(t, lf.store.Move(context.Background(), []resource.Move{{
		ID: moved.ID, FromURI: moved.URI, Scope: moved.Scope, ScopeID: moved.ScopeID,
		Path: "archive/2026",
		URI:  resource.BuildURI(testScheme, moved.Scope, moved.ScopeID, "archive/2026", moved.Filename),
	}}))

	second := land(t, lf, "id,total\n1,10\n2,20\n")

	assert.Equal(t, first.ResourceID, second.ResourceID)
	assert.Equal(t, 2, second.Version)
	assert.Equal(t, "mcp://user/"+authorSub+"/archive/2026/orders.csv", second.URI,
		"the result names the address the file is at now")
}

// Check is the refusal an export needs BEFORE it calls an upstream, and it
// writes nothing.
func TestCheckRefusesWithoutWriting(t *testing.T) {
	lf := newLandFixture(t)

	dest := orders()
	dest.Scope = string(resource.ScopeGlobal)
	err := lf.lander.CheckResourceDestination(context.Background(), dest)

	require.Error(t, err)
	assert.ErrorIs(t, err, resourcewrite.ErrRefused)
	assert.Contains(t, err.Error(), "global folder")
	_, _, listErr := lf.store.List(context.Background(), resource.Filter{})
	require.NoError(t, listErr)
	assert.Empty(t, lf.blobs.objects, "a refused destination stores nothing")
}

func TestCheckAcceptsADestinationLandWrites(t *testing.T) {
	lf := newLandFixture(t)
	require.NoError(t, lf.lander.CheckResourceDestination(context.Background(), orders()))
	land(t, lf, "id\n1\n")
	require.NoError(t, lf.lander.CheckResourceDestination(context.Background(), orders()),
		"an address with a replaceable file is still an address this caller may write")
}

// A create-only destination (#3093) is refused at an address that holds a
// file, before and at the landing, and the file there is left as it was.
func TestCreateOnlyRefusesAnAddressThatHoldsAFile(t *testing.T) {
	lf := newLandFixture(t)
	first := land(t, lf, "id\n1\n")
	dest := orders()
	dest.CreateOnly = true

	err := lf.lander.CheckResourceDestination(context.Background(), dest)
	require.Error(t, err)
	assert.ErrorIs(t, err, resourcewrite.ErrRefused)
	assert.Equal(t, "A file named orders.csv already exists in datasets. Enter another name.", err.Error())

	_, err = lf.lander.LandResource(context.Background(), dest, strings.NewReader("id\n2\n"), "text/csv")
	var exists *resourcewrite.ExistsError
	require.ErrorAs(t, err, &exists)
	assert.Equal(t, "orders.csv", exists.Filename)
	assert.Equal(t, 1, first.Version)
	assert.Empty(t, lf.followed, "nothing was replaced")

	dest.Filename = "orders-2.csv"
	out, err := lf.lander.LandResource(context.Background(), dest, strings.NewReader("id\n2\n"), "text/csv")
	require.NoError(t, err)
	assert.True(t, out.Created)
}

// A destination whose parts the library would refuse is refused here, in the
// library's own words.
func TestLandRefusesAnAddressTheLibraryWouldNotAccept(t *testing.T) {
	cases := map[string]struct {
		mutate func(*toolkit.ResourceDestination)
		want   string
	}{
		"an empty segment":   {func(d *toolkit.ResourceDestination) { d.Path = "a//b" }, "empty folder name"},
		"a relative segment": {func(d *toolkit.ResourceDestination) { d.Path = "../etc" }, "path"},
		"no filename":        {func(d *toolkit.ResourceDestination) { d.Filename = "" }, "plain file name"},
		"a refused type":     {func(d *toolkit.ResourceDestination) { d.Filename = "payload.exe" }, "not allowed"},
		"an unknown library": {func(d *toolkit.ResourceDestination) { d.Scope = "everyone" }, "unknown scope"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			lf := newLandFixture(t)
			dest := orders()
			tc.mutate(&dest)
			_, err := lf.lander.LandResource(context.Background(), dest, strings.NewReader("x"), "text/csv")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
			assert.Empty(t, lf.blobs.objects)
		})
	}
}

// A file at the address that this caller may not replace is refused, and the
// file is left alone.
func TestLandRefusesAFileTheCallerMayNotReplace(t *testing.T) {
	lf := newLandFixture(t)
	dest := orders()
	dest.Scope, dest.ScopeID = string(resource.ScopeUser), "someone-else"
	// Filed by an administrator into another person's library, which the analyst
	// can neither write to nor replace within.
	_, err := lf.lander.Land(context.Background(), dest, strings.NewReader("id\n1\n"), "text/csv", admin())
	require.NoError(t, err)

	_, err = lf.lander.LandResource(context.Background(), dest, strings.NewReader("id\n2\n"), "text/csv")
	require.Error(t, err)
	assert.ErrorIs(t, err, resourcewrite.ErrRefused)
	assert.NotContains(t, err.Error(), "already a file at", "a file the caller cannot open is not confirmed to them (#3567)")

	// One they can open, in the global library, is named.
	dest.Scope, dest.ScopeID = string(resource.ScopeGlobal), ""
	_, err = lf.lander.Land(context.Background(), dest, strings.NewReader("id\n1\n"), "text/csv", admin())
	require.NoError(t, err)
	_, err = lf.lander.LandResource(context.Background(), dest, strings.NewReader("id\n2\n"), "text/csv")
	assert.ErrorContains(t, err, "already a file at")
}

// The producer's declaration decides the stored type when it says something
// specific, and the destination's filename decides when it does not. A CSV has
// no content signature, so an upstream that could only say "text" must not cost
// the file its family.
func TestLandSettlesTheTypeTheBytesAreStoredUnder(t *testing.T) {
	cases := map[string]struct {
		filename string
		declared string
		want     string
	}{
		"a specific declaration stands":     {"orders.csv", "text/csv", "text/csv"},
		"plain text yields to the filename": {"orders.csv", "text/plain", "text/csv"},
		"bytes yield to the filename":       {"orders.csv", "application/octet-stream", "text/csv"},
		"nothing declared reads the name":   {"report.md", "", "text/markdown"},
		"an unknown name keeps the type":    {"orders.dat", "application/json", "application/json"},
		"neither says anything":             {"orders.dat", "", "application/octet-stream"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			lf := newLandFixture(t)
			dest := orders()
			dest.Filename = tc.filename
			out, err := lf.lander.LandResource(context.Background(), dest, strings.NewReader("a,b\n"), tc.declared)
			require.NoError(t, err)
			assert.Equal(t, tc.want, out.ContentType)
		})
	}
}

// ceilingOf is an upload limit of n bytes, the default when it is 0.
func ceilingOf(n int64) func(context.Context) int64 {
	return func(context.Context) int64 { return resource.NormalizeMaxUploadBytes(n) }
}

// always is extract limits that do not change.
func always(l unarchive.Limits) func(context.Context) unarchive.Limits {
	return func(context.Context) unarchive.Limits { return l.Normalized() }
}

// The ceiling that applies is the managed-resource library's own, so a file this
// platform would refuse at its upload form is one it refuses here, at the same
// size.
func TestLandRefusesContentOverTheLibraryCeiling(t *testing.T) {
	lf := newLandFixture(t)
	small := resourcewrite.NewLander(resourcewrite.LanderDeps{
		Writer:         lf.writer,
		Claims:         func(context.Context) resource.Claims { return analyst() },
		MaxUploadBytes: ceilingOf(8),
	})

	_, err := small.LandResource(context.Background(), orders(), strings.NewReader(strings.Repeat("x", 64)), "text/csv")

	require.Error(t, err)
	assert.ErrorIs(t, err, resourcewrite.ErrTooLarge)
	assert.Contains(t, err.Error(), "nothing was written")
	_, getErr := lf.store.GetByURI(context.Background(), "mcp://user/"+authorSub+"/datasets/orders.csv")
	require.Error(t, getErr, "an over-ceiling landing leaves no record behind")
}

// An over-ceiling REPLACEMENT leaves the file serving what it served before.
func TestAnOverCeilingReplacementLeavesTheHeadWhereItWas(t *testing.T) {
	lf := newLandFixture(t)
	first := land(t, lf, "id\n1\n")
	small := resourcewrite.NewLander(resourcewrite.LanderDeps{
		Writer:         lf.writer,
		Claims:         func(context.Context) resource.Claims { return analyst() },
		MaxUploadBytes: ceilingOf(4),
	})

	_, err := small.LandResource(context.Background(), orders(), strings.NewReader(strings.Repeat("x", 64)), "text/csv")
	require.Error(t, err)
	assert.ErrorIs(t, err, resourcewrite.ErrTooLarge)

	head := mustGet(t, lf, first.ResourceID)
	body, _, readErr := lf.blobs.GetObject(context.Background(), testBucket, head.S3Key)
	require.NoError(t, readErr)
	assert.Equal(t, "id\n1\n", string(body))
	versions, err := lf.store.ListVersions(context.Background(), first.ResourceID)
	require.NoError(t, err)
	assert.Len(t, versions, 1)
}

// A deployment that keeps no version trail cannot offer this destination at all:
// the second landing would have nowhere to record the version it wrote.
func TestLandNeedsAVersionTrail(t *testing.T) {
	store := newMemStore()
	blobs := newMemBlobs()
	w := resourcewrite.New(resourcewrite.Deps{
		Store: metadataOnlyStore{inner: store}, Blobs: blobs, Bucket: testBucket, URIScheme: testScheme,
	})
	require.NotNil(t, w)
	lander := resourcewrite.NewLander(resourcewrite.LanderDeps{
		Writer: w, Claims: func(context.Context) resource.Claims { return analyst() },
	})

	_, err := lander.LandResource(context.Background(), orders(), strings.NewReader("id\n1\n"), "text/csv")

	require.Error(t, err)
	assert.ErrorIs(t, err, resourcewrite.ErrUnavailable)
	assert.Empty(t, blobs.objects)
}

// A run files its output in the library of the person it acts for, not under the
// principal it authenticates as (#1419).
func TestLandUnderARunFilesInTheAuthorsLibrary(t *testing.T) {
	lf := newLandFixture(t)

	out, err := lf.lander.Land(context.Background(), orders(),
		strings.NewReader("id\n1\n"), "text/csv", runFor(authorMail))

	require.NoError(t, err)
	assert.Equal(t, "mcp://user/"+authorMail+"/datasets/orders.csv", out.URI)
	assert.Equal(t, authorMail, mustGet(t, lf, out.ResourceID).UploaderEmail)
}

func TestNewLanderWithoutAWriter(t *testing.T) {
	assert.Nil(t, resourcewrite.NewLander(resourcewrite.LanderDeps{
		Claims: func(context.Context) resource.Claims { return analyst() },
	}))
}

// With no identity resolver a lander takes the one every request-driven surface
// uses, so a deployment cannot be assembled with a landing path that authorizes
// against nobody.
func TestALanderDefaultsToTheCallersOwnIdentity(t *testing.T) {
	f := newFixture(t)
	lander := resourcewrite.NewLander(resourcewrite.LanderDeps{Writer: f.writer})
	require.NotNil(t, lander)

	// A context with no platform identity is anonymous, and an anonymous caller
	// has no library of their own to file anything in.
	err := lander.CheckResourceDestination(context.Background(), orders())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "scope_id is required")
}

// The holder every export tool is wired to answers for itself until the library
// exists, including when there is no holder at all.
func TestRefAnswersUntilItIsBound(t *testing.T) {
	var absent *resourcewrite.Ref
	unbound := &resourcewrite.Ref{}

	for name, ref := range map[string]*resourcewrite.Ref{"nil": absent, "unbound": unbound} {
		t.Run(name, func(t *testing.T) {
			err := ref.CheckResourceDestination(context.Background(), orders())
			assert.ErrorIs(t, err, resourcewrite.ErrNoLibrary)
			_, landErr := ref.LandResource(context.Background(), orders(), bytes.NewReader(nil), "text/csv")
			assert.ErrorIs(t, landErr, resourcewrite.ErrNoLibrary)
			_, runErr := ref.Land(context.Background(), orders(), bytes.NewReader(nil), "text/csv", analyst())
			assert.ErrorIs(t, runErr, resourcewrite.ErrNoLibrary)
		})
	}
	absent.Bind(nil) // a nil holder binds nothing rather than panicking
}

func TestRefLandsThroughWhatIsBound(t *testing.T) {
	lf := newLandFixture(t)
	ref := &resourcewrite.Ref{}
	ref.Bind(lf.lander)

	require.NoError(t, ref.CheckResourceDestination(context.Background(), orders()))
	out, err := ref.LandResource(context.Background(), orders(), strings.NewReader("id\n1\n"), "text/csv")
	require.NoError(t, err)
	assert.True(t, out.Created)

	runOut, err := ref.Land(context.Background(), orders(), strings.NewReader("id\n2\n"), "text/csv", analyst())
	require.NoError(t, err)
	assert.Equal(t, out.ResourceID, runOut.ResourceID)
	assert.Equal(t, 2, runOut.Version)
}

// A store that could not answer is not a store that answered "no": creating on a
// failed read would file a second file at an address that already has one.
func TestLandRefusesWhenTheAddressCannotBeRead(t *testing.T) {
	lf := newLandFixture(t)
	lf.store.getByURIErr = errors.New("connection reset")

	_, err := lf.lander.LandResource(context.Background(), orders(), strings.NewReader("id\n1\n"), "text/csv")

	require.Error(t, err)
	assert.Contains(t, err.Error(), "could not read what is filed at")
	assert.Empty(t, lf.blobs.objects)
}

// TestARunOfASeenAuthorLandsWhereTheAuthorsSessionLooks is #1677 at the
// library: a run that presents its author's subject files a path with no scope
// named in the library the author's own session resolves that path to, so the
// session's lookup at the same address finds the run's file. A run whose author
// the platform has not seen stays keyed by address, and the session's lookup at
// its default address answers nothing -- which is what the fold exists for.
func TestARunOfASeenAuthorLandsWhereTheAuthorsSessionLooks(t *testing.T) {
	seen := resource.BuildClaims("script:weekly-refresh", "owner@example.com", "analyst", []string{"analyst"}, false).
		ActingFor(authorMail, authorSub)
	unseen := resource.BuildClaims("script:weekly-refresh", "owner@example.com", "analyst", []string{"analyst"}, false).
		ActingFor(authorMail, "")
	dest := toolkit.ResourceDestination{Path: "reports", Filename: "rolling.csv", DisplayName: "Rolling", Description: "A rolling file"}
	addr := toolkit.ResourceAddress{Path: "reports", Filename: "rolling.csv"}

	t.Run("seen author", func(t *testing.T) {
		lf := newLandFixture(t)
		landed, err := lf.lander.Land(context.Background(), dest, strings.NewReader("a,b\n"), "text/csv", seen)
		require.NoError(t, err)
		assert.Equal(t, "mcp://user/"+authorSub+"/reports/rolling.csv", landed.URI)

		found, uri, err := lf.writer.Locate(context.Background(), addr, analyst())
		require.NoError(t, err)
		require.NotNil(t, found, "the author's session finds the run's file at its own default address")
		assert.Equal(t, landed.ResourceID, found.ID)
		assert.Equal(t, landed.URI, uri)
		assert.Equal(t, authorMail, found.UploaderEmail)
	})
	t.Run("unseen author", func(t *testing.T) {
		lf := newLandFixture(t)
		landed, err := lf.lander.Land(context.Background(), dest, strings.NewReader("a,b\n"), "text/csv", unseen)
		require.NoError(t, err)
		assert.Equal(t, "mcp://user/"+authorMail+"/reports/rolling.csv", landed.URI)

		found, _, err := lf.writer.Locate(context.Background(), addr, analyst())
		require.NoError(t, err)
		assert.Nil(t, found, "keyed by address, the file is not at the session's default address")
	})
}

// A run's output named into another library (#2080) is held to the resource
// rule against the run's identity: a run whose author is no administrator is
// refused the global library before anything is written, and one whose author
// writes a persona's folder (#2899) writes that persona's library, where the next run's
// landing records the next version of the same file.
func TestLandUnderARunIsHeldToTheLibraryItNames(t *testing.T) {
	lf := newLandFixture(t)
	global := orders()
	global.Scope = string(resource.ScopeGlobal)
	_, err := lf.lander.Land(context.Background(), global, strings.NewReader("id\n1\n"), "text/csv", runFor(authorMail))
	require.ErrorIs(t, err, resourcewrite.ErrRefused)
	assert.Contains(t, err.Error(), "global")

	t.Cleanup(func() { resource.InstallPersonaFolderRule(nil) })
	resource.InstallPersonaFolderRule(func([]string) []string { return []string{"finance"} })
	financeAdmin := resource.BuildClaims("script:weekly-refresh", authorMail, "analyst+finance",
		[]string{"analyst"}, false).ActingFor(authorMail, "")
	persona := orders()
	persona.Scope, persona.ScopeID = string(resource.ScopePersona), "finance"
	first, err := lf.lander.Land(context.Background(), persona, strings.NewReader("id\n1\n"), "text/csv", financeAdmin)
	require.NoError(t, err)
	assert.Equal(t, "mcp://persona/finance/datasets/orders.csv", first.URI)
	assert.Equal(t, "persona", first.Scope)
	assert.Equal(t, "finance", first.ScopeID)
	next, err := lf.lander.Land(context.Background(), persona, strings.NewReader("id\n2\n"), "text/csv", financeAdmin)
	require.NoError(t, err)
	assert.Equal(t, first.ResourceID, next.ResourceID, "the same key and scope is the same file")
	assert.Equal(t, first.URI, next.URI)
	assert.Equal(t, 2, next.Version)

	sales := orders()
	sales.Scope, sales.ScopeID = string(resource.ScopePersona), "sales"
	_, err = lf.lander.Land(context.Background(), sales, strings.NewReader("id\n1\n"), "text/csv", financeAdmin)
	require.ErrorIs(t, err, resourcewrite.ErrRefused)
}

// TestLandCarriesTheExportsIndexPolicy is #2111 for exports: the destination's
// index decides the file's policy on a create, a later landing that says
// nothing keeps it, and one that names another changes it.
func TestLandCarriesTheExportsIndexPolicy(t *testing.T) {
	lf := newLandFixture(t)
	dest := orders()
	dest.Index = "none"
	out, err := lf.lander.LandResource(context.Background(), dest, strings.NewReader("id\n1\n"), "text/csv")
	require.NoError(t, err)
	assert.Equal(t, "none", mustGet(t, lf, out.ResourceID).IndexPolicy)
	assert.True(t, mustGet(t, lf, out.ResourceID).IndexPolicyExplicit)

	again := land(t, lf, "id\n1\n2\n")
	assert.Equal(t, "none", mustGet(t, lf, again.ResourceID).IndexPolicy, "a refresh keeps the policy")

	dest.Index = "metadata"
	_, err = lf.lander.LandResource(context.Background(), dest, strings.NewReader("id\n3\n"), "text/csv")
	require.NoError(t, err)
	assert.Equal(t, "metadata", mustGet(t, lf, out.ResourceID).IndexPolicy)
}

func TestLandRefusesAnIndexItCannotRead(t *testing.T) {
	lf := newLandFixture(t)
	dest := orders()
	dest.Index = "everything"
	_, err := lf.lander.LandResource(context.Background(), dest, strings.NewReader("id\n1\n"), "text/csv")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "index must be one of")
	assert.Empty(t, lf.store.resources, "nothing is written")
}

// projectTeam installs a team where priya writes prj_1 and victor reads it.
func projectTeam(t *testing.T) {
	t.Helper()
	resource.InstallProjectFolderRule(func(address string, _ []string) (read, write []string) {
		switch address {
		case "priya@example.com":
			return []string{"prj_1"}, []string{"prj_1"}
		case "victor@example.com":
			return []string{"prj_1"}, nil
		}
		return nil, nil
	})
	t.Cleanup(func() { resource.InstallProjectFolderRule(nil) })
}

// TestLandInAProject (#3567): a Member lands a file in the project's folder,
// and its next version; a Viewer is told who writes there; and someone off the
// team reads the same words whether the project exists, whether a file is at
// the address, or neither.
func TestLandInAProject(t *testing.T) {
	projectTeam(t)
	lf := newLandFixture(t)
	ctx := context.Background()
	dest := orders()
	dest.Scope, dest.ScopeID = "project", "prj_1"
	member := resource.Claims{Sub: "priya", Email: "priya@example.com"}

	first, err := lf.lander.Land(ctx, dest, strings.NewReader("a\n1\n"), "text/csv", member)
	require.NoError(t, err)
	assert.Equal(t, "mcp://project/prj_1/datasets/orders.csv", first.URI)
	second, err := lf.lander.Land(ctx, dest, strings.NewReader("a\n2\n"), "text/csv", member)
	require.NoError(t, err)
	assert.Equal(t, first.ResourceID, second.ResourceID)
	assert.Equal(t, 2, second.Version)

	_, err = lf.lander.Land(ctx, dest, strings.NewReader("a\n3\n"), "text/csv", resource.Claims{Sub: "victor", Email: "victor@example.com"})
	require.ErrorIs(t, err, resourcewrite.ErrRefused)

	stranger := resource.Claims{Sub: "olive", Email: "olive@example.com"}
	refusal := func(id, filename string) string {
		d := dest
		d.ScopeID, d.Filename = id, filename
		_, err := lf.lander.Land(ctx, d, strings.NewReader("x"), "text/csv", stranger)
		require.ErrorIs(t, err, resourcewrite.ErrRefused)
		return strings.ReplaceAll(err.Error(), id, "ID")
	}
	want := refusal("prj_none", "orders.csv")
	assert.Equal(t, want, refusal("prj_1", "orders.csv"), "a file that is there is told apart")
	assert.Equal(t, want, refusal("prj_1", "other.csv"), "the project is told apart")
}

// TestFolderPhraseForAProject: a Viewer reads who writes there.
func TestFolderPhraseForAProject(t *testing.T) {
	projectTeam(t)
	viewer := resource.Claims{Sub: "victor", Email: "victor@example.com"}
	assert.Contains(t, resourcewrite.FolderPhrase(viewer, resource.ScopeProject, "prj_1", "a"), "Leads and Members write")
	assert.Contains(t, resourcewrite.FolderPhrase(viewer, resource.ScopeProject, "prj_2", "a"), "not a project you can open")
}
