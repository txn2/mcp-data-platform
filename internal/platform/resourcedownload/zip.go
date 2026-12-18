package resourcedownload

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"iter"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/contenturl"
	"github.com/txn2/mcp-data-platform/internal/zipout"
	"github.com/txn2/mcp-data-platform/pkg/blobserve"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// One link to a zip of several files (#3089): manage_resource download_link
// naming several files or a folder, and the portal's Download and Copy link
// for a selection. The caller's right to read each file is settled before
// MintZip, which pins the list; the zip is streamed when the link is used.

// MaxZipFiles is the most files one zip link holds.
const MaxZipFiles = 1000

// ZipRoutePrefix is where a zip link is served: the token, then the zip's name.
const ZipRoutePrefix = "/api/v1/resources/zips/"

// ZipRoute is the pattern a zip link is served on.
const ZipRoute = "GET " + ZipRoutePrefix + "{token}/{filename}"

// sep separates the folders of a path and of a zip entry's name.
const sep = "/"

// logErr is the log attribute a failure's error is logged under.
const logErr = "error"

// ErrTooManyFiles is a zip asked of more than MaxZipFiles files.
var ErrTooManyFiles = fmt.Errorf("a download holds up to %d files", MaxZipFiles)

// ErrTooLarge is a zip whose files add up to more than the limit an
// administrator set (#3153).
var ErrTooLarge = errors.New("the files are larger than a zip may be")

// ErrNoFiles is a zip asked of nothing.
var ErrNoFiles = errors.New("there is no file to put in the zip")

// ErrNotRecorded is a zip link that could not be kept; the store's own error
// is logged and never repeated to the caller.
var ErrNotRecorded = errors.New("the download link could not be recorded: try again")

// Zip is what a zip link is minted for: the files, as the caller may read them
// now, and the folder their entry names are taken below.
type Zip struct {
	// Name is the zip's file name; ".zip" is added when it is missing.
	Name string
	// Folder is the folder the files' entry names are relative to: a file
	// filed beneath it keeps its path below it, any other file only its name.
	Folder resource.ScopeFilter
	Path   string
	Files  []*resource.Resource
	// By is who minted the link, kept with it for the record.
	By string
	// Whole marks the files of a whole folder (#3153): any number of
	// them, bounded only by bytes. Files named one by one keep
	// MaxZipFiles.
	Whole bool
}

// ZipNames are the entry names files take in a zip rooted at the folder:
// each file's name, with its path below the folder for a file beneath it, and
// " (2)", " (3)" ... before the extension of a name already taken.
func ZipNames(folder resource.ScopeFilter, base string, files []*resource.Resource) []string {
	base = strings.Trim(base, sep)
	taken := make(map[string]bool, len(files))
	names := make([]string, len(files))
	for i, f := range files {
		name := f.DownloadName()
		if rel, ok := below(folder, base, f); ok && rel != "" {
			name = rel + sep + name
		}
		names[i] = unique(name, taken)
	}
	return names
}

// below is f's path under the folder, and whether f is beneath it.
func below(folder resource.ScopeFilter, base string, f *resource.Resource) (string, bool) {
	if f.Scope != folder.Scope || f.ScopeID != folder.ScopeID {
		return "", false
	}
	p := strings.Trim(f.Path, sep)
	switch {
	case base == "":
		return p, true
	case p == base:
		return "", true
	case strings.HasPrefix(p, base+sep):
		return strings.TrimPrefix(p, base+sep), true
	}
	return "", false
}

// unique is name, or name with a counter before its extension when name, as
// the zip will write it, is already taken.
func unique(name string, taken map[string]bool) string {
	candidate := name
	ext := path.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for n := 2; taken[cleanKey(candidate)]; n++ {
		candidate = stem + " (" + strconv.Itoa(n) + ")" + ext
	}
	taken[cleanKey(candidate)] = true
	return candidate
}

// cleanKey is how a name collides in the zip: once cleaned, and in any case,
// since a zip is unpacked onto file systems that do not tell case apart.
func cleanKey(name string) string {
	if c, err := zipout.CleanName(name); err == nil {
		name = c
	}
	return strings.ToLower(name)
}

// ZipName is name as a zip's file name.
func ZipName(name string) string {
	name = strings.TrimSpace(path.Base(strings.ReplaceAll(name, `\`, sep)))
	if name == "" || name == "." || name == sep {
		name = "files"
	}
	if strings.HasSuffix(strings.ToLower(name), ".zip") {
		return name
	}
	return name + ".zip"
}

// ZipKeyLabel derives the zip link key from the browser-session signing key,
// so a zip link's token is never valid as a single file's.
const ZipKeyLabel = "resource-zip-link"

// ZipLinks keeps the files each zip link holds (NewZipLinks).
type ZipLinks interface {
	// save records a minted link.
	save(ctx context.Context, l zipLink, now time.Time) error
	// load reads the link id names, false when there is none or it has
	// expired.
	load(ctx context.Context, id string, now time.Time) (zipLink, bool, error)
}

// zipLink is a minted zip link as it is kept: its URL carries only the
// signed ID, so it is as short for a thousand files as for one.
type zipLink struct {
	ID      string
	Name    string
	By      string
	Expires time.Time
	Files   []zipFile
}

// zipFile is one file of a zip link: the file, the object its content was in
// when the link was minted, and its name in the zip.
type zipFile struct {
	ID    string `json:"id"`
	Key   string `json:"key"`
	Entry string `json:"entry"`
}

// MintZip returns a link to a zip of z's files, of the kind expires names. The
// caller has already checked that the person asking may download each file.
func (s *Service) MintZip(ctx context.Context, z Zip, expires string) (Link, error) {
	if s == nil || s.zips == nil {
		return Link{}, ErrUnavailable
	}
	if err := s.admitZip(ctx, z); err != nil {
		return Link{}, err
	}
	// The id is a resource id's shape and the token a single file's, so a
	// zip link is as long as a link to one file.
	l := zipLink{ID: strings.ReplaceAll(uuid.NewString(), "-", ""), Name: ZipName(z.Name), By: z.By}
	target := contenturl.Target{ID: l.ID}
	switch expires {
	case "", SingleDownload:
		expires, target.Once = SingleDownload, uuid.NewString()
		target.Expires = s.now().Add(SingleTTL).Truncate(time.Second)
	case SixHours:
		target.Expires = s.now().Add(SixHoursTTL).Truncate(time.Second)
	default:
		return Link{}, ErrBadExpiry
	}
	l.Expires = target.Expires
	names := ZipNames(z.Folder, z.Path, z.Files)
	l.Files = make([]zipFile, len(z.Files))
	for i, f := range z.Files {
		l.Files[i] = zipFile{ID: f.ID, Key: f.S3Key, Entry: names[i]}
	}
	if err := s.zips.save(ctx, l, s.now()); err != nil {
		slog.WarnContext(ctx, "zip link: recording the link failed", logErr, logsan.SanitizeForLog(err.Error()))
		return Link{}, ErrNotRecorded
	}
	return Link{
		URL: s.base + ZipRoutePrefix + contenturl.Sign(s.zipKey, target) + sep + url.PathEscape(l.Name), Expires: expires, ExpiresAt: l.Expires.UTC(),
	}, nil
}

// admitZip refuses a zip of nothing, of more files named one by one than
// MaxZipFiles, or of more bytes than the deployment's limit.
func (s *Service) admitZip(ctx context.Context, z Zip) error {
	switch {
	case len(z.Files) == 0:
		return ErrNoFiles
	case !z.Whole && len(z.Files) > MaxZipFiles:
		return fmt.Errorf("%w; this one names %d", ErrTooManyFiles, len(z.Files)) //nolint:revive // begins with the error it wraps
	}
	var total int64
	for _, f := range z.Files {
		total += f.SizeBytes
	}
	if limit := s.settings.ZipMaxBytes(ctx); total > limit {
		return TooLarge(total, limit, z.Whole)
	}
	return nil
}

// TooLarge is the refusal of a zip of total bytes past limit, naming both
// and where the limit is set. It wraps ErrTooLarge.
func TooLarge(total, limit int64, whole bool) error {
	what, fix := "These files come", "Select fewer files"
	if whole {
		what, fix = "This folder comes", "Select a folder beneath it"
	}
	return tooLargeError(fmt.Sprintf("%s to %s, and a zip can hold up to %s (Admin > Settings > Resources). %s, or ask "+
		"an administrator to raise the limit.", what, FormatBytes(total), FormatBytes(limit), fix))
}

// tooLargeError is a refusal that reads as its own sentence and is ErrTooLarge.
type tooLargeError string

func (t tooLargeError) Error() string { return string(t) }

func (tooLargeError) Unwrap() error { return ErrTooLarge }

// serveZip answers GET /api/v1/resources/zips/{token}/{filename}.
//
// @Summary      Download several files through one zip link
// @Description  Streams a zip of the files a zip link names (manage_resource action=download_link with references, filenames or folder, or the portal's Download of a selection, #3089), with no session or key. The link holds the files and their content as they were when it was minted: a file filed later is never in it, and a file since deleted is left out. A single-download link ends after its first GET or after an hour, a six-hour link after six hours; a HEAD request does not use it. An expired, used or altered link answers 403; a name that is not the zip's answers 404.
// @Tags         Resources
// @Produce      application/zip
// @Param        token     path  string  true  "The link's signed token"
// @Param        filename  path  string  true  "The zip's name"
// @Success      200  {file}  binary
// @Failure      403  {object}  httpjson.ProblemDetail
// @Failure      404  {object}  httpjson.ProblemDetail
// @Router       /resources/zips/{token}/{filename} [get]
func (s *Service) serveZip(w http.ResponseWriter, r *http.Request) {
	l, target, ok := s.resolveZip(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": l.Name}))
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	// A zip is never served by range, so every GET is the download.
	if target.Once != "" && !s.spendZip(w, r, target) {
		return
	}
	if err := zipout.WriteSeq(r.Context(), w, s.zipEntries(r.Context(), l)); err != nil {
		slog.WarnContext(r.Context(), "zip link: streaming the zip stopped", logErr, logsan.SanitizeForLog(err.Error()))
	}
}

// resolveZip reads the zip link the request names, answering for one that is
// expired, altered, gone or named under another name.
func (s *Service) resolveZip(w http.ResponseWriter, r *http.Request) (zipLink, contenturl.Target, bool) {
	target, err := contenturl.Verify(s.zipKey, r.PathValue("token"), s.now())
	switch {
	case errors.Is(err, contenturl.ErrExpired):
		httpjson.WriteError(w, http.StatusForbidden, "this download link has expired: ask for a new one")
		return zipLink{}, target, false
	case err != nil || s.zips == nil:
		httpjson.WriteError(w, http.StatusForbidden, "this download link is not valid")
		return zipLink{}, target, false
	}
	l, found, err := s.zips.load(r.Context(), target.ID, s.now())
	switch {
	case err != nil:
		slog.WarnContext(r.Context(), "zip link: reading the link failed", logErr, logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusServiceUnavailable, "the download could not be read: try again")
		return zipLink{}, target, false
	case !found:
		httpjson.WriteError(w, http.StatusForbidden, "this download link is not valid")
		return zipLink{}, target, false
	case l.Name != r.PathValue("filename"):
		httpjson.WriteError(w, http.StatusNotFound, "this link names another zip")
		return zipLink{}, target, false
	case s.objects == nil:
		httpjson.WriteError(w, http.StatusServiceUnavailable, "blob storage not configured")
		return zipLink{}, target, false
	}
	return l, target, true
}

// spendZip records the download of a single-download zip link.
func (s *Service) spendZip(w http.ResponseWriter, r *http.Request, target contenturl.Target) bool {
	fresh, err := s.uses.claim(r.Context(), target.Once, "", target.Expires, s.now())
	switch {
	case err != nil:
		slog.WarnContext(r.Context(), "zip link: recording the download failed", logErr, logsan.SanitizeForLog(err.Error()))
		httpjson.WriteError(w, http.StatusServiceUnavailable, "the download could not be recorded: try again")
		return false
	case !fresh:
		httpjson.WriteError(w, http.StatusForbidden, "this single-download link has been used: ask for a new one")
		return false
	}
	return true
}

// zipReads is how many of a zip's files are looked up at once.
const zipReads = 8

// zipWindow is how many of a zip's files are looked up ahead of the ones
// being written: a zip of any number of files holds at most this many
// lookups at a time (#3153).
const zipWindow = 64

// zipEntries resolves the files a link holds to the objects their content
// was in at mint time, a window at a time, leaving out a file since deleted
// or whose pinned version is no longer kept. Each entry's bytes are read
// when it is written.
func (s *Service) zipEntries(ctx context.Context, l zipLink) iter.Seq2[zipout.Entry, error] {
	return func(yield func(zipout.Entry, error) bool) {
		for start := 0; start < len(l.Files); start += zipWindow {
			window := l.Files[start:min(start+zipWindow, len(l.Files))]
			if !s.yieldWindow(ctx, window, yield) {
				return
			}
		}
	}
}

// yieldWindow yields the entries of a window of a zip's files that still
// resolve, reporting false when the writer stopped.
func (s *Service) yieldWindow(ctx context.Context, window []zipFile, yield func(zipout.Entry, error) bool) bool {
	for i, p := range s.resolveWindow(ctx, window) {
		if p == nil {
			continue
		}
		obj := *p
		open := func() (io.ReadCloser, error) { return s.openObject(ctx, obj) }
		if !yield(zipout.Entry{Name: window[i].Entry, Modified: p.modified, Open: open}, nil) {
			return false
		}
	}
	return true
}

// resolveWindow looks up a window of a zip's files, zipReads at a time.
func (s *Service) resolveWindow(ctx context.Context, files []zipFile) []*pinned {
	found := make([]*pinned, len(files))
	var wg sync.WaitGroup
	sem := make(chan struct{}, zipReads)
	for i, f := range files {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			found[i] = s.resolvePin(ctx, f)
		}()
	}
	wg.Wait()
	return found
}

// pinned is a file of a zip and the object its pinned content is in.
type pinned struct {
	res      *resource.Resource
	key      string
	size     int64
	modified time.Time
}

// resolvePin finds the object a file was pinned to: the file's head when it
// has not changed since, else the kept version whose object it was.
func (s *Service) resolvePin(ctx context.Context, p zipFile) *pinned {
	res, err := s.store.Get(ctx, p.ID)
	if err != nil || res == nil {
		return nil
	}
	if res.S3Key == p.Key {
		return &pinned{res: res, key: res.S3Key, size: res.SizeBytes, modified: res.UpdatedAt}
	}
	versions, ok := s.store.(resource.VersionStore)
	if !ok {
		return nil
	}
	list, err := versions.ListVersions(ctx, p.ID)
	if err != nil {
		slog.WarnContext(ctx, "zip link: reading a file's versions failed", logErr, logsan.SanitizeForLog(err.Error()))
		return nil
	}
	for _, v := range list {
		if v.S3Key == p.Key {
			return &pinned{res: res, key: v.S3Key, size: v.SizeBytes, modified: v.CreatedAt}
		}
	}
	return nil
}

// openObject reads an object a block at a time where the store reads by
// range, so a large file is never held whole, and whole where it does not.
func (s *Service) openObject(ctx context.Context, p pinned) (io.ReadCloser, error) {
	if reader, ok := s.objects.(blobserve.RangeReader); ok && p.size > 0 {
		return io.NopCloser(blobserve.NewRangeSource(p.size, func(offset, length int64) ([]byte, error) {
			body, _, err := reader.GetObjectRange(ctx, s.bucket, p.key, offset, length)
			return body, err //nolint:wrapcheck // named by RangeSource.Read
		})), nil
	}
	body, _, err := s.objects.GetObject(ctx, s.bucket, p.key)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", p.res.Filename, err)
	}
	return io.NopCloser(bytes.NewReader(body)), nil
}
