package siteupload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/site/sitetest"
)

func newUpload(t *testing.T) (*sitetest.World, sqlmock.Sqlmock, *Service) {
	t.Helper()
	db, mock, err := sqlmock.New()
	require.NoError(t, err)
	t.Cleanup(func() { _ = db.Close() })
	w := sitetest.New()
	return w, mock, &Service{Sites: w.Service, DB: db}
}

func sum(body string) string {
	s := sha256.Sum256([]byte(body))
	return hex.EncodeToString(s[:])
}

func file(name, body string) File { return File{Path: name, SHA256: sum(body), Size: int64(len(body))} }

// arrived has the database say which files are held.
func arrived(mock sqlmock.Sqlmock, query string, bodies ...string) {
	rows := sqlmock.NewRows([]string{"sha256", "size", "created_at"})
	for _, b := range bodies {
		rows.AddRow(sum(b), len(b), heldAt)
	}
	mock.ExpectQuery(query).WillReturnRows(rows)
}

const (
	compares  = "SELECT sha256, size"
	publishes = "WITH named AS"
)

var heldAt = time.Date(2026, 12, 24, 20, 0, 0, 0, time.UTC)

func TestCompare(t *testing.T) {
	w, mock, s := newUpload(t)
	ctx := t.Context()
	arrived(mock, compares)
	first, err := s.Compare(ctx, sitetest.Jane, sitetest.Shop, []File{file("a.txt", "a")})
	require.NoError(t, err)
	assert.False(t, first.HasStart)
	assert.Zero(t, first.Release)

	require.Equal(t, 1, w.Publish(ctx, "", map[string]string{"index.html": "one", "old.html": "old", "same.css": "p{}"}))
	arrived(mock, compares, "new")
	c, err := s.Compare(ctx, sitetest.Jane, sitetest.Shop, []File{file("index.html", "two"), file("same.css", "p{}"), file("b.html", "new"), file("c.html", "two")})
	require.NoError(t, err)
	assert.Equal(t, []string{"b.html", "c.html"}, c.New.First)
	assert.Equal(t, []string{"index.html"}, c.Changed.First)
	assert.Equal(t, []string{"old.html"}, c.Missing.First)
	assert.Equal(t, 1, c.Same)
	assert.True(t, c.HasStart)
	assert.Equal(t, []string{sum("two")}, c.Send, "each content once, and none that is here")

	_, err = s.Compare(ctx, sitetest.Vi, sitetest.Shop, nil)
	assert.ErrorIs(t, err, site.ErrNotAllowed)
	mock.ExpectQuery(compares).WillReturnError(errors.New("down"))
	_, err = s.Compare(ctx, sitetest.Jane, sitetest.Shop, nil)
	assert.Error(t, err)
}

func TestPlace_FilesNoReleaseCanHave(t *testing.T) {
	c := &Compared{}
	big := file("big.mp4", "x")
	big.Size = 9 << 20
	c.place([]File{big, {Path: "../a"}, {Path: "b.txt", SHA256: "zz"}, file("c.txt", "c"), {Path: "d.txt", SHA256: sum("d"), Size: -9 << 20}}, nil, nil, siteconfig.Config{MaxFiles: 1, MaxFileBytes: 2 << 20, MaxReleaseBytes: 4 << 20})
	reasons := make([]string, 0, len(c.Problems))
	for _, p := range c.Problems {
		reasons = append(reasons, p.Reason)
	}
	require.Len(t, reasons, 5)
	assert.Equal(t, "It has 9 MB. A file can have at most 2 MB.", reasons[0])
	assert.Contains(t, reasons[2], "SHA-256")
	assert.Equal(t, "Its size is not a number of bytes.", reasons[3])
	assert.Contains(t, reasons[4], "10 MB together")
	assert.ErrorContains(t, c.whole(1), "big.mp4 cannot be published. It has 9 MB.")
	assert.EqualError(t, (&Compared{Problems: c.Problems[4:]}).whole(1), reasons[4])
	assert.ErrorContains(t, (&Compared{}).whole(0), "No file was chosen.")
	assert.ErrorContains(t, (&Compared{Send: []string{"a"}}).whole(1), "1 files have not arrived")
	p := Paths{}
	for range 250 {
		p.add("a")
	}
	assert.Equal(t, 250, p.Total)
	assert.Len(t, p.First, 200)
}

// A list that no release can have is answered before anything is done for its
// entries, and no answer names more than some of what is wrong.
func TestCompare_AListOfTooManyFiles(t *testing.T) {
	w, mock, s := newUpload(t)
	s.Sites.Live = siteconfig.NewLive(siteconfig.Config{MaxFiles: 300})
	w.Objects.Put[key(sitetest.ShopID, sum("a"))] = []byte("a")
	c, err := s.Compare(t.Context(), sitetest.Jane, sitetest.Shop, make([]File, 301))
	require.NoError(t, err)
	assert.Equal(t, []Problem{{Reason: "There are 301 files. A release can have at most 300."}}, c.Problems)
	assert.Equal(t, 301, c.Files)
	_, err = s.Compare(t.Context(), sitetest.Vi, sitetest.Shop, make([]File, 301))
	require.ErrorIs(t, err, site.ErrNotAllowed)
	_, _, err = s.Read(t.Context(), sitetest.Jane, sitetest.Shop, make([]File, 301))
	require.EqualError(t, err, "There are 301 files. A release can have at most 300.")
	require.NoError(t, mock.ExpectationsWereMet(), "the database is not asked")

	arrived(mock, compares)
	c, err = s.Compare(t.Context(), sitetest.Jane, sitetest.Shop, make([]File, 300))
	require.NoError(t, err)
	assert.Len(t, c.Problems, listed)
	assert.Equal(t, 300, c.ProblemsTotal)
}

// reserved has the database make room for a file, or refuse it with n 0.
func reserved(mock sqlmock.Sqlmock, n int64) {
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WithArgs(sitetest.ShopID).WillReturnResult(sqlmock.NewResult(0, 0))
	mock.ExpectExec("INSERT INTO site_upload_files .* SELECT").WillReturnResult(sqlmock.NewResult(0, n))
	if n > 0 {
		mock.ExpectCommit()
		return
	}
	mock.ExpectRollback()
}

func TestPut(t *testing.T) {
	w, mock, s := newUpload(t)
	put := func(name, body string) error {
		return s.Put(t.Context(), sitetest.Jane, sitetest.Shop, name, []byte(body))
	}
	assert.ErrorContains(t, put(sum("a"), "b"), "did not arrive whole")
	reserved(mock, 1)
	mock.ExpectExec("SET arrived = TRUE").WithArgs(sitetest.ShopID, sum("a"), 1).WillReturnResult(sqlmock.NewResult(0, 1))
	require.NoError(t, put(sum("a"), "a"))
	assert.Equal(t, []byte("a"), w.Objects.Put[key(sitetest.ShopID, sum("a"))])
	reserved(mock, 0)
	assert.ErrorContains(t, put(sum("b"), "b"), "try again tomorrow")
	down := errors.New("down")
	mock.ExpectBegin().WillReturnError(down)
	assert.ErrorIs(t, put(sum("b"), "b"), down)
	mock.ExpectBegin()
	mock.ExpectExec("pg_advisory_xact_lock").WillReturnError(down)
	mock.ExpectRollback()
	assert.ErrorIs(t, put(sum("b"), "b"), down)
	reserved(mock, 1)
	mock.ExpectExec("SET arrived = TRUE").WillReturnError(down)
	assert.ErrorIs(t, put(sum("b"), "b"), down)
	assert.ErrorIs(t, s.Put(t.Context(), sitetest.Joe, sitetest.Shop, sum("b"), []byte("b")), site.ErrNotFound)

	s.Sites.Objects = broken{}
	reserved(mock, 1)
	dropped(mock, 1, sum("b"))
	assert.ErrorIs(t, put(sum("b"), "b"), errBroken)
	require.NoError(t, mock.ExpectationsWereMet(), "a file that could not be stored holds no room")
}

var errBroken = errors.New("the bucket is gone")

// broken is an object store that keeps nothing.
type broken struct{ sitesvc.Objects }

func (broken) PutObject(context.Context, string, string, []byte, string) error { return errBroken }
func (broken) DeleteObject(context.Context, string, string) error              { return nil }

// dropped has the database find files to drop and let n rows of each go: 0 is
// one that is wanted again.
func dropped(mock sqlmock.Sqlmock, n int64, sums ...string) {
	rows := sqlmock.NewRows([]string{"site_id", "sha256"})
	for _, s := range sums {
		rows.AddRow(sitetest.ShopID, s)
	}
	mock.ExpectQuery("SELECT site_id, sha256").WillReturnRows(rows)
	for range sums {
		mock.ExpectBegin()
		mock.ExpectExec("DELETE FROM site_upload_files").WillReturnResult(sqlmock.NewResult(0, n))
		if n > 0 {
			mock.ExpectCommit()
		} else {
			mock.ExpectRollback()
		}
	}
}

// counted counts what is read from the bucket.
type counted struct {
	sitesvc.Objects
	reads *atomic.Int64
}

func (c counted) GetObject(ctx context.Context, bucket, key string) (body []byte, contentType string, err error) {
	c.reads.Add(1)
	return c.Objects.GetObject(ctx, bucket, key)
}

// A file counts with the size it is stored with, once for each path that has
// it, and its content is read once.
func TestRead_ALimitCountsWhatIsStored(t *testing.T) {
	w, mock, s := newUpload(t)
	reads := &atomic.Int64{}
	s.Sites.Objects = counted{Objects: w.Objects, reads: reads}
	s.Sites.Live = siteconfig.NewLive(siteconfig.Config{MaxReleaseBytes: 100})
	body := strings.Repeat("a", 30)
	w.Objects.Put[key(sitetest.ShopID, sum(body))] = []byte(body)
	names := []string{"a.txt", "b.txt", "c.txt", "d.txt"}
	files := make([]File, 0, len(names))
	for _, name := range names {
		files = append(files, File{Path: name, SHA256: sum(body), Size: 1})
	}
	arrived(mock, publishes, body)
	in, _, err := s.Read(t.Context(), sitetest.Jane, sitetest.Shop, files[:3])
	require.NoError(t, err)
	assert.Len(t, in, 3)
	assert.EqualValues(t, 1, reads.Load())
	arrived(mock, publishes, body)
	_, _, err = s.Read(t.Context(), sitetest.Jane, sitetest.Shop, files)
	assert.ErrorContains(t, err, "together. A release can have at most")
	assert.EqualValues(t, 1, reads.Load(), "too much is refused before it is read")

	// Reading stops at the limit also when a stored file is larger than its row says.
	first, second := strings.Repeat("b", 60), strings.Repeat("c", 60)
	w.Objects.Put[key(sitetest.ShopID, sum("b"))], w.Objects.Put[key(sitetest.ShopID, sum("c"))] = []byte(first), []byte(second)
	arrived(mock, publishes, "b", "c")
	_, _, err = s.Read(t.Context(), sitetest.Jane, sitetest.Shop, []File{file("a.txt", "b"), file("b.txt", "c")})
	assert.ErrorContains(t, err, "together. A release can have at most")
}

func TestReadAndPublished(t *testing.T) {
	w, mock, s := newUpload(t)
	ctx := t.Context()
	require.Equal(t, 1, w.Publish(ctx, "", map[string]string{"index.html": "one", "same.css": "p{}"}))
	w.Objects.Put[key(sitetest.ShopID, sum("two"))] = []byte("two")
	files := []File{file("index.html", "two"), file("copy.css", "p{}")}
	arrived(mock, publishes, "two")
	in, held, err := s.Read(ctx, sitetest.Jane, sitetest.Shop, files)
	require.NoError(t, err)
	assert.Equal(t, heldAt, held)
	assert.Equal(t, "two", string(in[0].Body))
	assert.Equal(t, "p{}", string(in[1].Body), "from the release")
	arrived(mock, publishes)
	_, _, err = s.Read(ctx, sitetest.Jane, sitetest.Shop, files)
	assert.ErrorContains(t, err, "1 files have not arrived")
	arrived(mock, publishes, "three")
	_, _, err = s.Read(ctx, sitetest.Jane, sitetest.Shop, []File{file("index.html", "three")})
	assert.Error(t, err, "its object is gone")
	mock.ExpectQuery(publishes).WillReturnError(errors.New("down"))
	_, _, err = s.Read(ctx, sitetest.Jane, sitetest.Shop, files)
	assert.Error(t, err)

	dropped(mock, 0, sum("two"))
	require.NoError(t, s.Published(ctx, sitetest.ShopID, files, held))
	assert.Contains(t, w.Objects.Put, key(sitetest.ShopID, sum("two")), "a file sent again stays")
	dropped(mock, 1, sum("two"))
	require.NoError(t, s.Published(ctx, sitetest.ShopID, files, held))
	assert.NotContains(t, w.Objects.Put, key(sitetest.ShopID, sum("two")))
	mock.ExpectQuery("SELECT site_id, sha256").WillReturnError(errors.New("down"))
	assert.Error(t, s.Expire(ctx))
	mock.ExpectQuery("SELECT site_id, sha256").WillReturnRows(sqlmock.NewRows([]string{"site_id", "sha256"}).AddRow(sitetest.ShopID, "a"))
	mock.ExpectBegin()
	mock.ExpectExec("DELETE FROM site_upload_files").WillReturnError(errors.New("down"))
	mock.ExpectRollback()
	assert.Error(t, s.Expire(ctx))
}
