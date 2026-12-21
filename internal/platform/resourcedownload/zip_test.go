package resourcedownload

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/contenturl"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareguest"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// versionedStore is a store that keeps each file's versions.
type versionedStore struct {
	fakeStore
	versions map[string][]resource.Version
	listErr  error
}

func (v *versionedStore) ListVersions(_ context.Context, id string) ([]resource.Version, error) {
	return v.versions[id], v.listErr
}

func (*versionedStore) AddRevision(context.Context, resource.Revision) (*resource.Version, error) {
	return nil, errors.New("unused")
}

func (*versionedStore) GetVersion(context.Context, string, int) (*resource.Version, error) {
	return nil, errors.New("unused")
}

func (*versionedStore) PruneVersions(context.Context, string, int) ([]resource.Version, error) {
	return nil, errors.New("unused")
}

// rangeObjects reads by range as SeaweedFS does.
type rangeObjects struct {
	fakeObjects
	ranged int
}

func (r *rangeObjects) GetObjectRange(_ context.Context, _, key string, offset, length int64) (body []byte, size int64, err error) {
	r.ranged++
	b, ok := r.objects[key]
	if !ok {
		return nil, 0, errors.New("no such key")
	}
	end := min(offset+length, int64(len(b)))
	return b[offset:end], int64(len(b)), nil
}

// memZipLinks keeps zip links in memory.
type memZipLinks struct {
	links   map[string]zipLink
	saveErr error
	loadErr error
}

func (m *memZipLinks) save(_ context.Context, l zipLink, now time.Time) error {
	if m.saveErr != nil {
		return m.saveErr
	}
	for id, old := range m.links {
		if !old.Expires.After(now) {
			delete(m.links, id)
		}
	}
	m.links[l.ID] = l
	return nil
}

func (m *memZipLinks) load(_ context.Context, id string, now time.Time) (zipLink, bool, error) {
	l, ok := m.links[id]
	if m.loadErr != nil || !ok || !l.Expires.After(now) {
		return zipLink{}, false, m.loadErr
	}
	return l, true, nil
}

const hexA = "0123456789abcdef0123456789abcdef"

// zipFixture is a service minting zip links, the mux it is mounted on, and
// the store and objects it reads.
type zipFixture struct {
	s       *Service
	mux     *http.ServeMux
	store   *versionedStore
	objects *rangeObjects
}

func zipService(t *testing.T, now time.Time) zipFixture {
	t.Helper()
	store := &versionedStore{fakeStore: fakeStore{
		hexA:   {ID: hexA, Scope: resource.ScopeUser, ScopeID: "u1", Path: "exports/2026-q3", Filename: "orders.csv", S3Key: "ka2", SizeBytes: 9},
		"r2":   {ID: "r2", Scope: resource.ScopeUser, ScopeID: "u1", Path: "exports/2026-q3/raw", Filename: "orders.csv", S3Key: "kb", SizeBytes: 3},
		"r3":   {ID: "r3", Scope: resource.ScopePersona, ScopeID: "ops", Path: "x", Filename: "orders.csv", OriginalFilename: "Orders.CSV", S3Key: "kc", SizeBytes: 0},
		"gone": {ID: "gone", Scope: resource.ScopeUser, ScopeID: "u1", Path: "exports/2026-q3", Filename: "gone.csv", S3Key: "missing", SizeBytes: 4},
	}, versions: map[string][]resource.Version{
		hexA: {{Version: 2, S3Key: "ka2", SizeBytes: 9}, {Version: 1, S3Key: "ka1", SizeBytes: 5}},
	}}
	objects := &rangeObjects{objects: map[string][]byte{
		"ka1": []byte("id\n1\n2\n3"), "ka2": []byte("id\n1\n2\n3\n"), "kb": {0, 1, 2}, "kc": {},
	}}
	s := New(Options{
		Master: master, Base: "https://data.example.com", Store: store, Objects: objects, Bucket: "resources",
		Uses: &memUses{used: map[string]bool{}}, ZipLinks: &memZipLinks{links: map[string]zipLink{}},
	})
	require.NotNil(t, s)
	s.Now = func() time.Time { return now }
	mux := http.NewServeMux()
	s.Mount(mux)
	return zipFixture{s: s, mux: mux, store: store, objects: objects}
}

func unzip(t *testing.T, body []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	require.NoError(t, err)
	out := map[string]string{}
	for _, f := range zr.File {
		rc, err := f.Open()
		require.NoError(t, err)
		b, err := io.ReadAll(rc)
		require.NoError(t, err)
		_ = rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func filesOf(s *versionedStore, ids ...string) []*resource.Resource {
	out := make([]*resource.Resource, 0, len(ids))
	for _, id := range ids {
		r := *s.fakeStore[id]
		out = append(out, &r)
	}
	return out
}

// TestZip_HoldsWhatWasPinned: the zip holds each file's bytes as they were at
// mint time, under its name and its path below the folder; a file changed
// since is served from the version it was, a file deleted since is left out,
// and a file filed later is never in it.
func TestZip_HoldsWhatWasPinned(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	f := zipService(t, now)
	s, mux, store, objects := f.s, f.mux, f.store, f.objects
	folder := resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "u1"}
	link, err := s.MintZip(context.Background(), Zip{Name: "2026-q3", Folder: folder, Path: "/exports/2026-q3/", Files: filesOf(store, hexA, "r2", "r3", "gone")}, SixHours)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(link.URL, "https://data.example.com"+ZipRoutePrefix), link.URL)
	assert.True(t, strings.HasSuffix(link.URL, "/2026-q3.zip"), link.URL)
	assert.Equal(t, now.Add(6*time.Hour), link.ExpiresAt)

	// Changed after the link was minted: the head moves on, and a new file
	// lands in the folder.
	store.fakeStore[hexA] = &resource.Resource{ID: hexA, Scope: resource.ScopeUser, ScopeID: "u1", Path: "exports/2026-q3", Filename: "orders.csv", S3Key: "ka3", SizeBytes: 1}
	store.versions[hexA] = append([]resource.Version{{Version: 3, S3Key: "ka3"}}, store.versions[hexA]...)
	delete(store.fakeStore, "gone")
	store.fakeStore["new"] = &resource.Resource{ID: "new", Scope: resource.ScopeUser, ScopeID: "u1", Path: "exports/2026-q3", Filename: "new.csv", S3Key: "kb"}

	rec := get(mux, link.URL)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "application/zip", rec.Header().Get("Content-Type"))
	assert.Contains(t, rec.Header().Get("Content-Disposition"), `filename=2026-q3.zip`)
	got := unzip(t, rec.Body.Bytes())
	assert.Equal(t, map[string]string{
		"orders.csv":     "id\n1\n2\n3\n",
		"raw/orders.csv": string([]byte{0, 1, 2}),
		"Orders (2).CSV": "",
	}, got, "the pinned version, the path below the folder, a name taken once; the deleted file and the new one are not in it")
	assert.Positive(t, objects.ranged, "a file is read by range where the store can")

	delete(store.versions, hexA)
	rec = get(mux, link.URL)
	assert.NotContains(t, unzip(t, rec.Body.Bytes()), "orders.csv", "a version no longer kept is left out")
	store.listErr = errors.New("down")
	rec = get(mux, link.URL)
	assert.Equal(t, http.StatusOK, rec.Code)
}

// TestZip_SingleDownload: a single-download zip is used by its first GET, a
// HEAD does not use it, and a second GET is refused.
func TestZip_SingleDownload(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	f := zipService(t, now)
	s, mux, store := f.s, f.mux, f.store
	link, err := s.MintZip(context.Background(), Zip{Name: "x.zip", Files: filesOf(store, "r2")}, "")
	require.NoError(t, err)
	assert.Equal(t, SingleDownload, link.Expires)
	assert.Equal(t, now.Add(time.Hour), link.ExpiresAt)
	assert.Equal(t, http.StatusOK, send(mux, http.MethodHead, link.URL, "").Code)
	rec := send(mux, http.MethodGet, link.URL, "bytes=0-3")
	require.Equal(t, http.StatusOK, rec.Code, "a range read of a zip is the download")
	assert.Equal(t, map[string]string{"orders.csv": string([]byte{0, 1, 2})}, unzip(t, rec.Body.Bytes()), "a file outside the folder keeps its name")
	rec = get(mux, link.URL)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "has been used")

	s.uses = &memUses{err: errors.New("db down")}
	again, err := s.MintZip(context.Background(), Zip{Name: "x.zip", Files: filesOf(store, "r2")}, "")
	require.NoError(t, err)
	assert.Equal(t, http.StatusServiceUnavailable, get(mux, again.URL).Code)
}

// TestZip_Refusals: an expired, altered or foreign link, a name not the zip's
// and a link of the single-file kind are refused; a mint of nothing, of too
// many files or of an unknown kind is refused.
func TestZip_Refusals(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	f := zipService(t, now)
	s, mux, store := f.s, f.mux, f.store
	link, err := s.MintZip(context.Background(), Zip{Name: "x.zip", Files: filesOf(store, "r2")}, SixHours)
	require.NoError(t, err)
	token, _, _ := strings.Cut(strings.TrimPrefix(link.URL, "https://data.example.com"+ZipRoutePrefix), "/")

	swap := "AA" // two characters the token does not end in
	if strings.HasSuffix(token, swap) {
		swap = "BB"
	}
	assert.Equal(t, http.StatusForbidden, get(mux, ZipRoutePrefix+token[:len(token)-2]+swap+"/x.zip").Code, "altered")
	assert.Equal(t, http.StatusForbidden, get(mux, ZipRoutePrefix+"nodot/x.zip").Code)
	assert.Equal(t, http.StatusNotFound, get(mux, ZipRoutePrefix+token+"/y.zip").Code)
	single, err := s.Mint(t.Context(), &resource.Resource{ID: "r2", Filename: "orders.csv"}, SixHours)
	require.NoError(t, err)
	singleToken, _, _ := strings.Cut(strings.TrimPrefix(single.URL, "https://data.example.com"+RoutePrefix), "/")
	assert.Equal(t, http.StatusForbidden, get(mux, ZipRoutePrefix+singleToken+"/x.zip").Code, "a single file's link is not a zip link")
	assert.Equal(t, http.StatusForbidden, get(mux, RoutePrefix+token+"/orders.csv").Code, "a zip link is not a single file's")

	s.Now = func() time.Time { return now.Add(6 * time.Hour) }
	rec := get(mux, link.URL)
	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "expired")

	_, err = s.MintZip(context.Background(), Zip{Name: "x"}, "")
	require.ErrorIs(t, err, ErrNoFiles)
	many := make([]*resource.Resource, MaxZipFiles+1)
	for i := range many {
		many[i] = &resource.Resource{ID: fmt.Sprintf("r%d", i)}
	}
	_, err = s.MintZip(context.Background(), Zip{Files: many}, "")
	require.ErrorIs(t, err, ErrTooManyFiles)
	_, err = s.MintZip(context.Background(), Zip{Files: filesOf(store, "r2")}, "2h")
	require.ErrorIs(t, err, ErrBadExpiry)
	s.Now = func() time.Time { return now }
	s.objects = nil
	assert.Equal(t, http.StatusServiceUnavailable, get(mux, link.URL).Code)
	s.objects = &fakeObjects{}

	zips, ok := s.zips.(*memZipLinks)
	require.True(t, ok)
	zips.saveErr = errors.New(`pq: relation "resource_zip_links" does not exist`)
	_, err = s.MintZip(context.Background(), Zip{Files: filesOf(store, "r2")}, "")
	require.ErrorIs(t, err, ErrNotRecorded, "a link that could not be kept is not handed out")
	assert.NotContains(t, err.Error(), "resource_zip_links", "the store's error is never repeated to the caller")
	zips.saveErr = nil
	zips.loadErr = errors.New("db down")
	assert.Equal(t, http.StatusServiceUnavailable, get(mux, link.URL).Code)
	zips.loadErr = nil
	delete(zips.links, linkID(t, link.URL))
	assert.Equal(t, http.StatusForbidden, get(mux, link.URL).Code, "a link whose row is gone")
	s.zips = nil
	_, err = s.MintZip(context.Background(), Zip{Files: filesOf(store, "r2")}, "")
	require.ErrorIs(t, err, ErrUnavailable, "no zip links without a place to keep them")
	assert.Equal(t, http.StatusForbidden, get(mux, link.URL).Code)
	var nilService *Service
	_, err = nilService.MintZip(context.Background(), Zip{Files: filesOf(store, "r2")}, "")
	require.ErrorIs(t, err, ErrUnavailable)
}

// TestZip_WholeObjectStore: a store that cannot read by range is read whole.
func TestZip_WholeObjectStore(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	f := zipService(t, now)
	s, mux, store, objects := f.s, f.mux, f.store, f.objects
	s.objects = &objects.fakeObjects
	link, err := s.MintZip(context.Background(), Zip{Name: "x.zip", Files: filesOf(store, "r2", "gone")}, SixHours)
	require.NoError(t, err)
	rec := get(mux, link.URL)
	require.Equal(t, http.StatusOK, rec.Code)
	// The object of "gone" is missing from storage: the zip stops there.
	_, err = zip.NewReader(bytes.NewReader(rec.Body.Bytes()), int64(rec.Body.Len()))
	assert.Error(t, err, "a zip cut short by a missing object is not a whole zip")
}

// TestZipNameAndToken: a zip's name, and its link: the token is a
// single-file token's shape over the link id, as short for a thousand files as
// for one, and the files, their pinned objects and entry names are kept with
// the link.
func TestZipNameAndToken(t *testing.T) {
	assert.Equal(t, "2026-q3.zip", ZipName("2026-q3"))
	assert.Equal(t, "a.ZIP", ZipName("a.ZIP"))
	assert.Equal(t, "files.zip", ZipName(" "))
	assert.Equal(t, "evil.zip", ZipName(`..\..\evil`))

	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	f := zipService(t, now)
	s, store := f.s, f.store
	many := make([]*resource.Resource, MaxZipFiles)
	for i := range many {
		many[i] = &resource.Resource{ID: fmt.Sprintf("%032x", i), Filename: "f.csv", S3Key: fmt.Sprintf("k%d", i)}
	}
	big, err := s.MintZip(context.Background(), Zip{Name: "x", Files: many, By: "u1"}, "")
	require.NoError(t, err)
	small, err := s.MintZip(context.Background(), Zip{Name: "x", Files: filesOf(store, "r2")}, "")
	require.NoError(t, err)
	assert.Len(t, big.URL, len(small.URL), "the URL does not grow with the files")
	assert.Less(t, len(big.URL), 512)
	single, err := s.Mint(t.Context(), &resource.Resource{ID: hexA, Filename: "x.zip"}, "")
	require.NoError(t, err)
	assert.Len(t, strings.TrimPrefix(big.URL, "https://data.example.com"+ZipRoutePrefix),
		len(strings.TrimPrefix(single.URL, "https://data.example.com"+RoutePrefix)), "a zip token is as long as a single file's")

	zips, ok := s.zips.(*memZipLinks)
	require.True(t, ok)
	kept := zips.links[linkID(t, big.URL)]
	assert.Equal(t, "u1", kept.By)
	assert.Equal(t, now.Add(time.Hour), kept.Expires)
	require.Len(t, kept.Files, MaxZipFiles)
	assert.Equal(t, zipFile{ID: many[0].ID, Key: "k0", Entry: "f.csv"}, kept.Files[0])
	assert.Equal(t, "f (2).csv", kept.Files[1].Entry)
}

// linkID is the link id a zip link's token is signed over.
func linkID(t *testing.T, link string) string {
	t.Helper()
	token, _, _ := strings.Cut(strings.TrimPrefix(link, "https://data.example.com"+ZipRoutePrefix), "/")
	target, err := contenturl.Verify(shareguest.DeriveKey(master, ZipKeyLabel), token, time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	return target.ID
}

// TestBelow: a file keeps its path below the folder it was zipped from; one in
// another library or beside the folder is not beneath it.
func TestBelow(t *testing.T) {
	lib := resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "u1"}
	file := func(scopeID, p string) *resource.Resource {
		return &resource.Resource{Scope: resource.ScopeUser, ScopeID: scopeID, Path: p}
	}
	for _, c := range []struct {
		base, scopeID, path, want string
		ok                        bool
	}{
		{"", "u1", "a/b", "a/b", true},
		{"a", "u1", "a", "", true},
		{"a", "u1", "a/b/c", "b/c", true},
		{"a", "u1", "ab", "", false},
		{"a", "u2", "a/b", "", false},
	} {
		got, ok := below(lib, c.base, file(c.scopeID, c.path))
		assert.Equal(t, c.want, got, c)
		assert.Equal(t, c.ok, ok, c)
	}
}
