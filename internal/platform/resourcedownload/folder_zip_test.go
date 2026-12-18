package resourcedownload

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// memSettings keeps the Resources section in memory.
type memSettings struct {
	saved  *settingsjson.Stored[ResourceSettings]
	getErr error
	setErr error
}

func (m *memSettings) Get(context.Context) (settingsjson.Stored[ResourceSettings], error) {
	switch {
	case m.getErr != nil:
		return settingsjson.Stored[ResourceSettings]{}, m.getErr
	case m.saved == nil:
		return settingsjson.Stored[ResourceSettings]{}, settingsjson.ErrNotFound
	}
	return *m.saved, nil
}

func (m *memSettings) Set(_ context.Context, v ResourceSettings, author string) error {
	if m.setErr != nil {
		return m.setErr
	}
	m.saved = &settingsjson.Stored[ResourceSettings]{Value: v, UpdatedBy: author, UpdatedAt: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC)}
	return nil
}

// TestZip_AWholeFolderIsBoundedByBytes: a folder's zip holds any number of
// files (#3153); files named one by one keep MaxZipFiles; either is refused
// past the byte limit, naming the size and the limit.
func TestZip_AWholeFolderIsBoundedByBytes(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	f := zipService(t, now)
	many := make([]*resource.Resource, MaxZipFiles+500)
	for i := range many {
		many[i] = &resource.Resource{ID: fmt.Sprintf("r%d", i), Filename: fmt.Sprintf("p%d.jpg", i), SizeBytes: 1 << 20}
	}
	_, err := f.s.MintZip(context.Background(), Zip{Files: many}, "")
	require.ErrorIs(t, err, ErrTooManyFiles, "files named one by one keep the file limit")
	link, err := f.s.MintZip(context.Background(), Zip{Name: "photos", Files: many, Whole: true}, "")
	require.NoError(t, err, "a folder holds any number of files")
	assert.Contains(t, link.URL, "/photos.zip")

	settings := &memSettings{}
	f.s.settings = &Settings{store: settings}
	require.NoError(t, settings.Set(context.Background(), ResourceSettings{ZipMaxBytes: 1 << 30}, "admin"))
	_, err = f.s.MintZip(context.Background(), Zip{Files: many, Whole: true}, "")
	require.ErrorIs(t, err, ErrTooLarge)
	assert.Equal(t, "This folder comes to 1.5 GB, and a zip can hold up to 1 GB (Admin > Settings > Resources). "+
		"Select a folder beneath it, or ask an administrator to raise the limit.", err.Error())
	_, err = f.s.MintZip(context.Background(), Zip{Files: many[:1000]}, "")
	require.NoError(t, err, "1,000 MB fits under 1 GB")
	assert.Contains(t, TooLarge(3<<30, 1<<30, false).Error(), "These files come to 3 GB")

	settings.getErr = errors.New("db down")
	_, err = f.s.MintZip(context.Background(), Zip{Files: many, Whole: true}, "")
	require.NoError(t, err, "a settings read that fails answers the default, 10 GiB")
}

// TestZip_StreamsAWindowAtATime: a link of more files than one window is
// served whole, every file at its name.
func TestZip_StreamsAWindowAtATime(t *testing.T) {
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	f := zipService(t, now)
	files := make([]*resource.Resource, 0, zipWindow*3+5)
	for i := range zipWindow*3 + 5 {
		id := fmt.Sprintf("w%03d", i)
		key := "k-" + id
		f.store.fakeStore[id] = &resource.Resource{ID: id, Scope: resource.ScopeUser, ScopeID: "u1", Path: "p", Filename: id + ".txt", S3Key: key, SizeBytes: 2}
		f.objects.objects[key] = []byte(id[1:3])
		files = append(files, f.store.fakeStore[id])
	}
	delete(f.store.fakeStore, "w070") // deleted since: left out
	link, err := f.s.MintZip(context.Background(), Zip{Name: "p", Folder: resource.ScopeFilter{Scope: resource.ScopeUser, ScopeID: "u1"}, Path: "p", Files: files, Whole: true}, SixHours)
	require.NoError(t, err)
	rec := get(f.mux, link.URL)
	require.Equal(t, http.StatusOK, rec.Code)
	got := unzip(t, rec.Body.Bytes())
	assert.Len(t, got, len(files)-1)
	assert.Equal(t, "00", got["w000.txt"])
	assert.Equal(t, "19", got["w196.txt"])
	assert.NotContains(t, got, "w070.txt")
}

// TestResourceSettingsRoutes: an administrator reads and sets the zip limit;
// a limit out of range is refused; a failed read or save says so.
func TestResourceSettingsRoutes(t *testing.T) {
	mem := &memSettings{}
	s := &Settings{store: mem}
	mux := http.NewServeMux()
	open := func(h http.Handler) http.Handler { return h }
	RegisterSettings(mux, open, s, func(*http.Request) string { return "admin@example.com" })
	do := func(method, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, resourcesSettingsPath, strings.NewReader(body)))
		return rec
	}
	rec := do(http.MethodGet, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.JSONEq(t, `{"zip_max_bytes":0,"default_zip_max_bytes":10737418240}`, rec.Body.String())

	rec = do(http.MethodPut, `{"zip_max_bytes":5368709120}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"zip_max_bytes":5368709120`)
	assert.Contains(t, rec.Body.String(), `"updated_by":"admin@example.com"`)
	assert.Equal(t, int64(5<<30), s.ZipMaxBytes(context.Background()))

	for _, bad := range []string{`{"zip_max_bytes":10}`, `{"zip_max_bytes":-1}`, `{"zip_max_bytes":2199023255552}`} {
		rec = do(http.MethodPut, bad)
		assert.Equal(t, http.StatusBadRequest, rec.Code, bad)
		assert.Contains(t, rec.Body.String(), "from 1 MB to 1 TB", bad)
	}
	assert.Equal(t, http.StatusBadRequest, do(http.MethodPut, `not json`).Code)

	mem.setErr = errors.New("db down")
	rec = do(http.MethodPut, `{"zip_max_bytes":0}`)
	assert.Equal(t, http.StatusInternalServerError, rec.Code)
	assert.NotContains(t, rec.Body.String(), "db down")
	mem.getErr = errors.New("db down")
	assert.Equal(t, http.StatusInternalServerError, do(http.MethodGet, "").Code)

	unmounted := http.NewServeMux()
	RegisterSettings(unmounted, nil, s, nil)
	RegisterSettings(unmounted, open, nil, nil)
	rec = httptest.NewRecorder()
	unmounted.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, resourcesSettingsPath, http.NoBody))
	assert.Equal(t, http.StatusNotFound, rec.Code, "no wrap or no database mounts nothing")
	assert.Nil(t, NewSettings(nil))
	db, _, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	assert.NotNil(t, NewSettings(db), "a database gives the section a store")
	var none *Settings
	assert.Equal(t, DefaultZipMaxBytes, none.ZipMaxBytes(context.Background()))
}

func TestFormatBytes(t *testing.T) {
	for n, want := range map[int64]string{
		900: "900 bytes", 1 << 10: "1 KB", 1536: "1.5 KB", 512 << 20: "512 MB", 15892198195: "14.8 GB", 10 << 30: "10 GB", 3 << 40: "3 TB", 5 << 50: "5120 TB",
	} {
		assert.Equal(t, want, FormatBytes(n), n)
	}
}
