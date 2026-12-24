package resourcedownload

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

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

	limit := int64(1 << 30)
	f.s.zipMaxBytes = func(context.Context) int64 { return limit }
	_, err = f.s.MintZip(context.Background(), Zip{Files: many, Whole: true}, "")
	require.ErrorIs(t, err, ErrTooLarge)
	assert.Equal(t, "This folder comes to 1.5 GB, and a zip can hold up to 1 GB (Admin > Settings > Resources). "+
		"Select a folder beneath it, or ask an administrator to raise the limit.", err.Error())
	_, err = f.s.MintZip(context.Background(), Zip{Files: many[:1000]}, "")
	require.NoError(t, err, "1,000 MB fits under 1 GB")
	assert.Contains(t, TooLarge(3<<30, 1<<30, false).Error(), "These files come to 3 GB")

	limit = 10 << 30
	_, err = f.s.MintZip(context.Background(), Zip{Files: many, Whole: true}, "")
	require.NoError(t, err, "a raised limit applies to the next link")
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

func TestFormatBytes(t *testing.T) {
	for n, want := range map[int64]string{
		900: "900 bytes", 1 << 10: "1 KB", 1536: "1.5 KB", 512 << 20: "512 MB", 15892198195: "14.8 GB", 10 << 30: "10 GB", 3 << 40: "3 TB", 5 << 50: "5120 TB",
	} {
		assert.Equal(t, want, FormatBytes(n), n)
	}
}
