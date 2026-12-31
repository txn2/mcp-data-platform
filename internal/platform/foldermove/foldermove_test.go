package foldermove

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

var (
	mine      = resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "dana"}
	marketing = resource.ScopeFilter{Scope: resource.ScopePersona, ScopeID: "marketing"}
	global    = resource.ScopeFilter{Scope: resource.ScopeGlobal}
)

// library is a store of files and folders in memory, moving a tree the way the
// Postgres store does.
type library struct {
	resource.Store
	files   []resource.Resource
	folders map[resource.ScopeFilter][]string
	mounts  map[string]Place // site id to what it mounts
	fail    string           // the read or write that fails
	moveErr error
	trees   []resource.FolderRename
}

var errDown = errors.New("down")

func (l *library) broken(step string) error {
	if l.fail == step {
		return errDown
	}
	return nil
}

func (l *library) file(id string, lib resource.ScopeFilter, path, name, owner string) {
	l.files = append(l.files, resource.Resource{
		ID: id, Scope: lib.Scope, ScopeID: lib.ScopeID, Path: path, Filename: name, DisplayName: name, SizeBytes: 10,
		URI: resource.BuildURI("mcp", lib.Scope, lib.ScopeID, path, name), UploaderSub: owner,
	})
}

func (l *library) FilesUnder(_ context.Context, lib resource.ScopeFilter, path string, limit int) ([]resource.Resource, error) {
	out := []resource.Resource{}
	for _, f := range l.files {
		if f.Scope == lib.Scope && f.ScopeID == lib.ScopeID && resource.PathUnder(f.Path, path) && len(out) < limit {
			out = append(out, f)
		}
	}
	return out, l.broken("files")
}

// FolderLevel is the folder and the folders directly in it, by name, each with
// the files in it and further down.
func (l *library) FolderLevel(_ context.Context, filter resource.Filter, parent string) ([]resource.Folder, error) {
	lib, counts := filter.Scopes[0], map[string]int{}
	add := func(path string, n int) {
		if !resource.PathUnder(path, parent) {
			return
		}
		counts[parent] += n
		if child, _, _ := strings.Cut(strings.TrimPrefix(path, parent+"/"), "/"); path != parent {
			counts[parent+"/"+child] += n
		}
	}
	for _, f := range l.files {
		if f.Scope == lib.Scope && f.ScopeID == lib.ScopeID {
			add(f.Path, 1)
		}
	}
	for _, path := range l.folders[lib] {
		add(path, 0)
	}
	out := make([]resource.Folder, 0, len(counts))
	for _, path := range slices.Sorted(maps.Keys(counts)) {
		out = append(out, resource.Folder{Path: path, Count: counts[path]})
	}
	return out, l.broken("level")
}

func (l *library) FiledAt(_ context.Context, uris []string) ([]resource.Resource, error) {
	out := []resource.Resource{}
	for _, f := range l.files {
		if slices.Contains(uris, f.URI) {
			out = append(out, f)
		}
	}
	return out, l.broken("at")
}

func (l *library) FoldersUnder(_ context.Context, lib resource.ScopeFilter, path string) (int, error) {
	n := 0
	for _, f := range l.folders[lib] {
		if resource.PathUnder(f, path) {
			n++
		}
	}
	return n, l.broken("folders")
}

func (l *library) SitesMounting(_ context.Context, lib resource.ScopeFilter, path string) ([]string, error) {
	ids := []string{}
	for id, at := range l.mounts {
		if at.Library == lib && (resource.PathUnder(at.Path, path) || resource.PathUnder(path, at.Path)) {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids, l.broken("sites")
}

func (*library) CreateFolder(context.Context, resource.ScopeFilter, string, string) error { return nil }

func (*library) DeleteFolder(context.Context, resource.ScopeFilter, string) error { return nil }

func (l *library) FolderExists(_ context.Context, lib resource.ScopeFilter, path string) (bool, error) {
	return slices.Contains(l.folders[lib], path), l.broken("exists")
}

func (l *library) MoveFolderTree(_ context.Context, tree resource.FolderRename, moves []resource.Move) error {
	if l.moveErr != nil {
		return l.moveErr
	}
	l.trees = append(l.trees, tree)
	for _, m := range moves {
		for i := range l.files {
			if f := &l.files[i]; f.ID == m.ID {
				f.Scope, f.ScopeID, f.Path, f.URI = m.Scope, m.ScopeID, m.Path, m.URI
			}
		}
	}
	return nil
}

func (l *library) at(id string) string {
	for _, f := range l.files {
		if f.ID == id {
			return f.URI
		}
	}
	return ""
}

type trail struct {
	mu      sync.Mutex
	files   []resource.MoveEvent
	folders []resource.FolderMoveEvent
}

func (t *trail) RecordMove(_ context.Context, ev resource.MoveEvent) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.files = append(t.files, ev)
}

func (t *trail) RecordFolderMove(_ context.Context, ev resource.FolderMoveEvent) {
	t.folders = append(t.folders, ev)
}

// brandGuide is Dana's folder of three files in two folders, and an empty one.
func brandGuide() *library {
	l := &library{folders: map[resource.ScopeFilter][]string{mine: {"drafts", "drafts/guide", "drafts/guide/logos", "drafts/guide/empty"}}, mounts: map[string]Place{}}
	l.file("r1", mine, "drafts/guide", "guide.md", "dana")
	l.file("r2", mine, "drafts/guide/logos", "logo.svg", "dana")
	l.file("r3", mine, "drafts/guide/logos", "mark.svg", "dana")
	l.file("r4", mine, "drafts/guidelines", "other.md", "dana") // a sibling that starts the same
	return l
}

func dana() *resource.Claims {
	c := resource.BuildClaims("dana", "dana@example.com", "marketing", nil, false)
	return &c
}

func admin() *resource.Claims {
	c := resource.BuildClaims("root", "root@example.com", "admin", nil, true)
	return &c
}

func (l *library) mover() Mover {
	return Mover{Deps: resource.Deps{Store: l, Folders: l, URIScheme: "mcp"}}
}

func toMarketing() Request {
	return Request{From: Place{mine, "drafts/guide"}, To: Place{marketing, "brand/guide"}}
}

func refused(t *testing.T, err error, status int, words string) *RefusedError {
	t.Helper()
	var r *RefusedError
	require.ErrorAs(t, err, &r)
	assert.Equal(t, status, r.Status, r.Error())
	assert.Contains(t, r.Error(), words)
	return r
}

func TestMove_ToAnotherLibrary(t *testing.T) {
	l, rec := brandGuide(), &trail{}
	m := l.mover()
	left, joined := []string{}, []string{}
	m.Deps.MoveRecorder = rec
	m.Deps.OnDelete = func(uri string) { left = append(left, uri) }
	m.Deps.OnCreate = func(r *resource.Resource) { joined = append(joined, r.URI) }

	req := toMarketing()
	req.DryRun = true
	plan, err := m.Move(context.Background(), admin(), Request{From: req.From, To: req.To, DryRun: true})
	require.NoError(t, err)
	assert.Equal(t, 3, plan.Files)
	assert.Equal(t, int64(30), plan.SizeBytes)
	assert.Equal(t, 3, plan.Folders, "the folder, one with files and an empty one")
	assert.Equal(t, []Conflict{}, plan.Conflicts)
	assert.Equal(t, []string{}, plan.Sites.Names)
	assert.Empty(t, plan.Confirm)
	assert.Equal(t, "only the person whose library it is, and administrators", plan.ReadersNow)
	assert.Equal(t, "everyone in the marketing persona, and administrators", plan.ReadersAfter)
	assert.Empty(t, l.trees, "a dry run moves nothing")
	assert.Empty(t, rec.folders)

	out, err := m.Move(context.Background(), admin(), toMarketing())
	require.NoError(t, err)
	assert.Len(t, out.Moved, 3)
	assert.Equal(t, "mcp://persona/marketing/brand/guide/guide.md", l.at("r1"))
	assert.Equal(t, "mcp://persona/marketing/brand/guide/logos/logo.svg", l.at("r2"))
	assert.Equal(t, "mcp://user/dana/drafts/guidelines/other.md", l.at("r4"))
	assert.Equal(t, []resource.FolderRename{{Library: mine, From: "drafts/guide", To: "brand/guide", ToLibrary: marketing}}, l.trees)
	assert.Len(t, left, 3)
	assert.Contains(t, joined, "mcp://persona/marketing/brand/guide/guide.md")

	assert.Equal(t, []resource.FolderMoveEvent{{
		From: mine, To: marketing, FromPath: "drafts/guide", ToPath: "brand/guide", Files: 3, UserID: "root", UserEmail: "root@example.com",
	}}, rec.folders)
	assert.Len(t, rec.files, 3)
}

func TestMove_InsideALibrary(t *testing.T) {
	l := brandGuide()
	// Up its own tree: a file takes the address another has not left yet.
	l.file("r5", mine, "a/b", "x.csv", "dana")
	l.file("r6", mine, "a/b/b", "x.csv", "dana")
	_, err := l.mover().Move(context.Background(), dana(), Request{From: Place{mine, "a/b"}, To: Place{mine, "a"}})
	require.NoError(t, err)
	assert.Equal(t, "mcp://user/dana/a/x.csv", l.at("r5"))
	assert.Equal(t, "mcp://user/dana/a/b/x.csv", l.at("r6"))
	assert.Equal(t, resource.ScopeFilter{}, l.trees[0].ToLibrary)

	// An empty folder moves when it is stored.
	out, err := l.mover().Move(context.Background(), dana(), Request{From: Place{mine, "drafts/guide/empty"}, To: Place{mine, "kept"}})
	require.NoError(t, err)
	assert.Equal(t, []Entry{}, out.Moved)
}

func TestMove_Refusals(t *testing.T) {
	stranger := resource.BuildClaims("lee", "lee@example.com", "sales", nil, false)
	for name, tc := range map[string]struct {
		who    *resource.Claims
		req    Request
		status int
		words  string
	}{
		"no such scope":         {dana(), Request{From: Place{resource.ScopeFilter{Scope: "moon"}, "a"}, To: Place{mine, "a"}}, http.StatusBadRequest, "moon"},
		"a bad path":            {dana(), Request{From: Place{mine, "a//b"}, To: Place{mine, "a"}}, http.StatusBadRequest, "empty folder name"},
		"a bad target path":     {dana(), Request{From: Place{mine, "a"}, To: Place{mine, "/x/"}}, http.StatusBadRequest, ""},
		"where it is":           {dana(), Request{From: Place{mine, "drafts/guide"}, To: Place{mine, "drafts/guide"}}, http.StatusConflict, "already where it is"},
		"inside itself":         {dana(), Request{From: Place{mine, "drafts"}, To: Place{mine, "drafts/old"}}, http.StatusConflict, "cannot hold it"},
		"another's folder":      {&stranger, toMarketing(), http.StatusForbidden, "out of that library"},
		"another's, not there":  {&stranger, Request{From: Place{mine, "nothing"}, To: Place{marketing, "x"}}, http.StatusForbidden, "out of that library"},
		"a target not writable": {dana(), Request{From: Place{mine, "drafts/guide"}, To: Place{global, "guide"}}, http.StatusForbidden, "target library"},
		"nothing there":         {dana(), Request{From: Place{mine, "nothing"}, To: Place{mine, "x"}}, http.StatusNotFound, "no resources"},
		"too deep": {
			dana(), Request{From: Place{mine, "drafts"}, To: Place{mine, "a/b/c/d/e/f/g"}}, http.StatusBadRequest, "",
		},
	} {
		t.Run(name, func(t *testing.T) {
			l := brandGuide()
			_, err := l.mover().Move(context.Background(), tc.who, tc.req)
			_ = refused(t, err, tc.status, tc.words)
			assert.Empty(t, l.trees)
		})
	}
}

// One file the caller may not change refuses the whole folder.
func TestMove_OneFileOfAnothers(t *testing.T) {
	libscope.InstallProjects(nil)
	reader := resource.BuildClaims("lee", "lee@example.com", "sales", nil, false)
	l := brandGuide()
	l.file("g1", global, "news", "a.md", "lee")
	_, err := l.mover().Move(context.Background(), &reader, Request{From: Place{global, "news"}, To: Place{resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "lee"}, "news"}})
	_ = refused(t, err, http.StatusForbidden, "out of that library")
	assert.Empty(t, l.trees)
}

func TestMove_ATargetProjectThatDoesNotExist(t *testing.T) {
	libscope.InstallProjects(func(context.Context, string) (bool, error) { return false, nil })
	t.Cleanup(func() { libscope.InstallProjects(nil) })
	req := toMarketing()
	req.To.Library = resource.ScopeFilter{Scope: resource.ScopeProject, ScopeID: "prj_x"}
	_, err := brandGuide().mover().Move(context.Background(), admin(), req)
	_ = refused(t, err, http.StatusBadRequest, "project")
}

func TestMove_Conflicts(t *testing.T) {
	l := brandGuide()
	l.file("m1", marketing, "brand/guide/logos", "logo.svg", "x")
	req := toMarketing()
	req.DryRun = true
	plan, err := l.mover().Move(context.Background(), admin(), req)
	require.NoError(t, err, "a dry run answers what is taken")
	assert.Equal(t, []Conflict{{URI: "mcp://persona/marketing/brand/guide/logos/logo.svg", Name: "logo.svg"}}, plan.Conflicts)
	_, err = l.mover().Move(context.Background(), admin(), toMarketing())
	r := refused(t, err, http.StatusConflict, `"logo.svg" already answers at mcp://persona/marketing/brand/guide/logos/logo.svg`)
	assert.Equal(t, 1, r.Plan.ConflictCount)
	assert.Empty(t, l.trees)
	assert.Equal(t, "mcp://user/dana/drafts/guide/guide.md", l.at("r1"), "nothing of the folder moved")

	// The folder itself is a name: two libraries' folders are never merged.
	l = brandGuide()
	l.file("m1", marketing, "brand/guide", "unrelated.md", "x")
	_, err = l.mover().Move(context.Background(), admin(), toMarketing())
	_ = refused(t, err, http.StatusConflict, "the folder brand/guide")
	l = brandGuide()
	l.folders[marketing] = []string{"brand/guide"}
	_, err = l.mover().Move(context.Background(), admin(), toMarketing())
	_ = refused(t, err, http.StatusConflict, "mcp://persona/marketing/brand/guide/")
}

func TestMove_ManyConflictsAreCounted(t *testing.T) {
	l := &library{folders: map[resource.ScopeFilter][]string{mine: {"a"}}}
	for i := range maxNamed + 5 {
		l.file(fmt.Sprintf("a%d", i), mine, "a", fmt.Sprintf("f%d.md", i), "dana")
		l.file(fmt.Sprintf("b%d", i), marketing, "a", fmt.Sprintf("f%d.md", i), "x")
	}
	_, err := l.mover().Move(context.Background(), admin(), Request{From: Place{mine, "a"}, To: Place{marketing, "a"}})
	r := refused(t, err, http.StatusConflict, "24 more names are taken")
	assert.Len(t, r.Plan.Conflicts, maxNamed)
}

func TestMove_ASiteServesIt(t *testing.T) {
	l := brandGuide()
	l.mounts["site_1"] = Place{mine, "drafts/guide/logos"}
	l.mounts["site_2"] = Place{mine, "drafts"}
	l.mounts["site_9"] = Place{mine, "elsewhere"}
	m := l.mover()
	m.Sites = func(_ context.Context, _ *resource.Claims, ids []string) ([]string, int, error) {
		names, others := []string{}, 0
		for _, id := range ids {
			if id == "site_1" {
				names = append(names, "docs")
				continue
			}
			others++
		}
		return names, others, nil
	}
	_, err := m.Move(context.Background(), admin(), toMarketing())
	r := refused(t, err, http.StatusConflict, "the site docs and 1 site you do not have access to")
	assert.NotContains(t, r.Error(), "site_2", "a site they cannot open is counted, never named")
	assert.Empty(t, l.trees)

	// A site that mounts the folder after the plan was read asks again.
	l.mounts["site_3"] = Place{mine, "drafts/guide"}
	again := toMarketing()
	again.Confirm = r.Plan.Confirm
	_, err = m.Move(context.Background(), admin(), again)
	r2 := refused(t, err, http.StatusConflict, "2 sites you do not have access to")
	assert.NotEqual(t, r.Plan.Confirm, r2.Plan.Confirm)

	// The value is for this move, not for another of the same folder.
	other := toMarketing()
	other.To.Library, other.Confirm = global, r2.Plan.Confirm
	_, err = m.Move(context.Background(), admin(), other)
	_ = refused(t, err, http.StatusConflict, "send the same move with confirm")

	again.Confirm = r2.Plan.Confirm
	out, err := m.Move(context.Background(), admin(), again)
	require.NoError(t, err)
	assert.Len(t, out.Moved, 3)
}

// The platform's own upkeep asks nobody.
func TestMove_Upkeep(t *testing.T) {
	l := brandGuide()
	l.mounts["site_1"] = Place{mine, "drafts/guide"}
	req := toMarketing()
	req.Upkeep = true
	_, err := l.mover().Move(context.Background(), admin(), req)
	require.NoError(t, err)
	assert.Len(t, l.trees, 1)
}

func TestMove_IntoAFolderASiteServes(t *testing.T) {
	l := brandGuide()
	l.mounts["site_1"] = Place{marketing, "brand"}
	m := l.mover()
	m.Sites = func(context.Context, *resource.Claims, []string) ([]string, int, error) {
		return []string{"docs"}, 0, nil
	}
	req := toMarketing()
	req.DryRun = true
	plan, err := m.Move(context.Background(), admin(), req)
	require.NoError(t, err)
	assert.Equal(t, "everyone in the marketing persona, and administrators, and everyone who can open the site docs", plan.ReadersAfter)
	assert.Empty(t, plan.Confirm)
}

// full is a folder in the caller's own library with that many files in each of
// the folders below it, "" being the folder itself.
func full(in map[string]int) *library {
	l := &library{}
	for sub, n := range in {
		path := strings.TrimSuffix("a/"+sub, "/")
		for i := range n {
			l.files = append(l.files, resource.Resource{
				ID: fmt.Sprintf("%s-%d", sub, i), Scope: mine.Scope, ScopeID: mine.ScopeID, Path: path, Filename: fmt.Sprint(i),
				URI: resource.BuildURI("mcp", mine.Scope, mine.ScopeID, path, fmt.Sprint(i)), UploaderSub: "dana",
			})
		}
	}
	return l
}

func moveA(l *library, dryRun bool) (*Answer, error) {
	return l.mover().Move(context.Background(), dana(), Request{From: Place{mine, "a"}, To: Place{mine, "b"}, DryRun: dryRun})
}

// The refusal of a folder over the limit names what can be moved instead, for
// a dry run as for the move (#3730).
func TestMove_TooManyFiles(t *testing.T) {
	l := full(map[string]int{"": 12, "maps": 400, "photos": MaxFiles + 1, "maps/old": 5, "drawings": 1})
	for _, dry := range []bool{true, false} {
		_, err := moveA(l, dry)
		r := refused(t, err, http.StatusConflict, `"a" has 20419 files, and one move carries up to 20000. Nothing was moved.`)
		assert.Equal(t, &TooLarge{Files: 20419, Limit: MaxFiles, Direct: 12, AtOnce: 500, Folders: []Inside{
			{Path: "a/drawings", Files: 1}, {Path: "a/maps", Files: 405}, {Path: "a/photos", Files: MaxFiles + 1},
		}}, r.TooLarge)
		assert.Contains(t, err.Error(), "Move the folders in mcp://user/dana/a/ one at a time: drawings (1 file), maps (405 files), photos (20001 files, more than one move carries).")
		assert.Contains(t, err.Error(), "12 files are in none of them")
		assert.Contains(t, err.Error(), "up to 500 in one call")
		assert.Empty(t, l.trees)
	}
	// The files are counted, never read.
	l.fail = "files"
	_, err := moveA(l, true)
	_ = refused(t, err, http.StatusConflict, "20419 files")
	l.fail = ""
	// What it names moves.
	_, err = l.mover().Move(context.Background(), dana(), Request{From: Place{mine, "a/maps"}, To: Place{mine, "maps"}})
	require.NoError(t, err)
}

func TestMove_TooManyFilesAndNoFolderInside(t *testing.T) {
	_, err := moveA(full(map[string]int{"": MaxFiles + 1}), false)
	r := refused(t, err, http.StatusConflict, "It has no folders in it:")
	assert.Equal(t, []Inside{}, r.TooLarge.Folders, "[] and never null")
	assert.Equal(t, MaxFiles+1, r.TooLarge.Direct)
	assert.Contains(t, err.Error(), "up to 500 in one call")
	assert.NotContains(t, err.Error(), "one at a time")
}

// Of many folders the first 20 by name are listed, and one without a file only
// after those that have some.
func TestMove_TooManyFilesInManyFolders(t *testing.T) {
	in := map[string]int{"z": MaxFiles}
	for i := range 23 {
		in[fmt.Sprintf("f%02d", i)] = 1
	}
	l := full(in)
	l.folders = map[resource.ScopeFilter][]string{mine: {"a", "a/empty", "a/z"}}
	_, err := moveA(l, false)
	r := refused(t, err, http.StatusConflict, "f19 (1 file) and 5 more folders.")
	require.Len(t, r.TooLarge.Folders, 20)
	assert.Equal(t, "a/f00", r.TooLarge.Folders[0].Path)
	assert.Equal(t, 5, r.TooLarge.MoreFolders)
	assert.Zero(t, r.TooLarge.Direct)
	assert.NotContains(t, err.Error(), "in none of them")
}

func TestMove_AtTheLimit(t *testing.T) {
	out, err := moveA(full(map[string]int{"": 1, "b": MaxFiles - 1}), false)
	require.NoError(t, err)
	assert.Equal(t, MaxFiles, out.Files)
}

// Somebody who may not move the folder is not told what is in it.
func TestMove_TooManyFilesOfSomebodyElse(t *testing.T) {
	l := full(map[string]int{"secret": MaxFiles + 1})
	_, err := l.mover().Move(context.Background(), &resource.Claims{Sub: "lee"}, Request{From: Place{mine, "a"}, To: Place{resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "lee"}, "a"}})
	r := refused(t, err, http.StatusForbidden, "you cannot move folders out of that library")
	assert.Nil(t, r.TooLarge)
	assert.NotContains(t, err.Error(), "secret")
}

func TestMove_Failures(t *testing.T) {
	for _, step := range []string{"level", "files", "at", "folders", "sites"} {
		l := brandGuide()
		l.fail = step
		_, err := l.mover().Move(context.Background(), admin(), toMarketing())
		require.ErrorIs(t, err, errDown, step)
		assert.Empty(t, l.trees)
	}
	l := brandGuide()
	l.fail = "exists"
	_, err := l.mover().Move(context.Background(), admin(), Request{From: Place{mine, "nothing"}, To: Place{mine, "x"}})
	require.ErrorIs(t, err, errDown)

	for cause, words := range map[error]string{
		resource.ErrURIConflict: "already answers at an address under", resource.ErrFolderChanged: "try again",
	} {
		l := brandGuide()
		l.moveErr = fmt.Errorf("tree: %w", cause)
		_, err := l.mover().Move(context.Background(), admin(), toMarketing())
		_ = refused(t, err, http.StatusConflict, words)
	}
	l = brandGuide()
	l.moveErr = errDown
	_, err = l.mover().Move(context.Background(), admin(), toMarketing())
	require.ErrorIs(t, err, errDown)

	m := brandGuide().mover()
	m.Deps.Folders = nil
	_, err = m.Move(context.Background(), admin(), toMarketing())
	_ = refused(t, err, http.StatusServiceUnavailable, "does not store folders")

	l = brandGuide()
	l.mounts["site_1"] = Place{mine, "drafts/guide"}
	m = l.mover()
	m.Sites = func(context.Context, *resource.Claims, []string) ([]string, int, error) { return nil, 0, errDown }
	_, err = m.Move(context.Background(), admin(), toMarketing())
	require.ErrorIs(t, err, errDown)
}

// The Postgres store answers what a move plans from.
func TestThePostgresStoreIsAReader(t *testing.T) {
	_, ok := resource.NewPostgresStore(nil).(Reader)
	assert.True(t, ok)
}

func TestReaders(t *testing.T) {
	me := *dana()
	for lib, want := range map[resource.ScopeFilter]string{
		mine:   "only you",
		global: "everyone signed in",
		{Scope: resource.ScopeProject, ScopeID: "prj_1"}: "project's team",
		{Scope: resource.ScopeUser, ScopeID: "lee"}:      "person whose library",
	} {
		assert.Contains(t, Readers(me, lib, Sites{}), want)
	}
	assert.True(t, strings.HasSuffix(Readers(me, mine, Sites{Names: []string{"docs", "shop"}, Others: 2}),
		"the sites docs, shop and 2 sites you do not have access to"))
}

// A refusal keeps its cause for a caller that reads it by identity, and a
// folder's address has the default scheme where the deployment names none.
func TestRefusalCauseAndAddress(t *testing.T) {
	l := brandGuide()
	_, err := l.mover().Move(context.Background(), dana(), Request{From: Place{mine, "drafts/guide"}, To: Place{global, "guide"}})
	require.ErrorIs(t, err, resource.ErrMoveForbidden)
	assert.Equal(t, "mcp://global/brand/", address("", Place{global, "brand"}))
}
