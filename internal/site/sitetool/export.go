package sitetool

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcedownload"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/internal/zipout"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// CmdExport files a zip of a release in the caller's library (#3093).
const CmdExport = "export"

// exportFolder is where a release's zip is filed when the caller names no
// folder: under the caller's own library, one folder per site.
const exportFolder = "exports/sites/"

// maxNamedPages bounds the content pages an export's answer names one by
// one; the count is always whole.
const maxNamedPages = 50

// Exports files a zip of a site's release in a managed-resource library: the
// one implementation manage_site export and the portal's Download release
// share (#3093).
type Exports struct {
	Service *sitesvc.Service
	Lander  toolkit.ResourceLander

	mu     sync.RWMutex
	links  LinkMinter
	served ServedCounter
}

// ExportRequest is one export: the release an environment serves, or a
// release by number, as served (Rendered) or as its source, and where in the
// caller's libraries to file it ("" for the default).
type ExportRequest struct {
	Site        string
	Environment string
	Release     int
	Rendered    bool
	Scope       string
	ScopeID     string
	Path        string
	Filename    string
	// Unattended is true for an export a script run makes: nobody is there to
	// follow a download link, which works for whoever holds it, so the answer
	// has none (#3744).
	Unattended bool
}

// Exported is what an export filed.
type Exported struct {
	Site        string `json:"site"`
	Release     int    `json:"release"`
	Environment string `json:"environment,omitempty"`
	Rendered    bool   `json:"rendered"`
	// Files and Bytes are the zip's entries and their size before compression.
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
	// Reference is the zip's mcp:resource:<id>, also under resource.
	Reference string                   `json:"reference"`
	Resource  *toolkit.ResourceLanding `json:"resource"`
	// DownloadLink is a single-download link to the zip, absent where the
	// deployment hands out none and in a script run.
	DownloadLink          string     `json:"download_link,omitempty"`
	DownloadLinkExpiresAt *time.Time `json:"download_link_expires_at,omitempty"`
	// LeftOut is what the site serves that no release holds: the pages its
	// content folders make. Absent for a site with no content folder.
	LeftOut *LeftOut `json:"left_out,omitempty"`
	// Served is true when a site serves the folder the zip was filed in.
	Served  bool   `json:"served"`
	Message string `json:"message"`
}

// LinkMinter mints the download link an export answers
// (resourcedownload.Service).
type LinkMinter interface {
	Mint(ctx context.Context, res *resource.Resource, expires string) (resourcedownload.Link, error)
}

// ServedCounter counts the sites serving the folder a resource is in (the
// resource store's CountMounting).
type ServedCounter interface {
	CountMounting(ctx context.Context, resourceID string, limit int) (int, error)
}

// Bind gives an export the download links it answers and the check of
// whether a site serves the folder it filed the zip in; either may be nil.
// The serving layer binds them once it has assembled them.
func (e *Exports) Bind(links LinkMinter, served ServedCounter) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.links, e.served = links, served
}

func (e *Exports) bound() (LinkMinter, ServedCounter) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.links, e.served
}

// LeftOut is the pages made from content folders, which an export leaves
// out (#3093).
type LeftOut struct {
	ContentFolders []string `json:"content_folders"`
	// Pages counts the pages the environment serves from them now; Paths
	// names the first of them.
	Pages int      `json:"pages"`
	Paths []string `json:"paths"`
	Note  string   `json:"note"`
}

// export is manage_site export.
func (t *Tool) export(ctx context.Context, actor sitesvc.Actor, in Input) (any, error) {
	if t.Exports == nil {
		return nil, &sitesvc.RefusedError{Msg: "this deployment cannot export a release"}
	}
	return t.Exports.Export(ctx, actor, ExportRequest{
		Site: in.Site, Environment: in.Environment, Release: in.Release, Rendered: in.Rendered == nil || *in.Rendered,
		Scope: in.Scope, ScopeID: in.ScopeID, Path: in.Path, Filename: in.Filename, Unattended: insideRun(ctx),
	})
}

// Export files the zip req names. Only someone who may edit the site exports
// it, since a release's source holds what its pages may not; the refusal
// comes before anything is read or written.
func (e *Exports) Export(ctx context.Context, actor sitesvc.Actor, req ExportRequest) (*Exported, error) {
	st, err := e.Service.Find(ctx, req.Site)
	if err != nil {
		return nil, err
	}
	if err := e.Service.MayEdit(ctx, actor, st); err != nil {
		return nil, err
	}
	if e.Lander == nil || e.Service.Objects == nil {
		return nil, &sitesvc.RefusedError{Msg: "this deployment has no resource library to file a release's zip in"}
	}
	rel, env, err := e.release(ctx, st, req)
	if err != nil {
		return nil, err
	}
	dest := Destination(st.Name, rel.Number, req)
	if err := e.Lander.CheckResourceDestination(ctx, dest); err != nil {
		return nil, &sitesvc.RefusedError{Msg: err.Error()}
	}
	files, err := e.files(ctx, rel, req.Rendered)
	if err != nil {
		return nil, err
	}
	landed, err := e.land(ctx, st.ID, rel, files, dest)
	if err != nil {
		return nil, err
	}
	out := &Exported{
		Site: st.Name, Release: rel.Number, Environment: req.Environment, Rendered: req.Rendered, Files: len(files),
		Reference: landed.Reference, Resource: landed,
	}
	for _, f := range files {
		out.Bytes += f.Size
	}
	out.LeftOut = e.leftOut(ctx, leftOutQuery{site: st, release: rel, env: env, files: files, rendered: req.Rendered})
	e.finish(ctx, out, !req.Unattended)
	return out, nil
}

// release is the release req names and the environment whose content pages
// it is compared with: the one named, else the first serving it, else none.
func (e *Exports) release(ctx context.Context, st *site.Site, req ExportRequest) (*site.Release, string, error) {
	number, env, err := releaseNamed(st, req)
	if err != nil {
		return nil, "", err
	}
	rel, err := e.Service.Store.Release(ctx, st.ID, number)
	if err != nil {
		return nil, "", err
	}
	if rel.Pruned {
		return nil, "", &sitesvc.RefusedError{Msg: fmt.Sprintf("release %d was removed by the daily cleanup and its files are gone", number)}
	}
	return rel, env, nil
}

// releaseNamed is the number of the release req names and the environment
// it is compared with: req names one of them, and the other follows from the
// site.
func releaseNamed(st *site.Site, req ExportRequest) (number int, env string, err error) {
	number, env = req.Release, req.Environment
	switch {
	case number > 0 && env != "":
		return 0, "", &sitesvc.RefusedError{Msg: "export names environment or release, not both"}
	case number <= 0 && env == "":
		return 0, "", &sitesvc.RefusedError{Msg: "export names the environment whose release it exports, or a release by number"}
	case env != "":
		number, err = servedRelease(st, env)
		if err != nil {
			return 0, "", err
		}
	default:
		if served := site.ServedBy(st, number); len(served) > 0 {
			env = served[0]
		}
	}
	return number, env, nil
}

// servedRelease is the release number env serves.
func servedRelease(st *site.Site, env string) (int, error) {
	e := st.Environment(env)
	if e == nil {
		return 0, fmt.Errorf("environment %q: %w", env, site.ErrNoEnvironment)
	}
	if e.Release == 0 {
		return 0, &sitesvc.RefusedError{Msg: fmt.Sprintf("environment %q serves no release yet", env)}
	}
	return e.Release, nil
}

// Destination is where an export files its zip: the folder and name the
// caller gave, else exports/sites/<site>/<site>-<n>.zip in their own library
// (<site>-<n>-source.zip for the source). It never replaces a file.
func Destination(siteName string, number int, req ExportRequest) toolkit.ResourceDestination {
	kind := "served pages"
	name := siteName + "-" + strconv.Itoa(number)
	if !req.Rendered {
		kind, name = "source files", name+"-source"
	}
	dest := toolkit.ResourceDestination{
		Scope: req.Scope, ScopeID: req.ScopeID, Path: req.Path, Filename: req.Filename,
		DisplayName: fmt.Sprintf("Release %d of %s", number, siteName),
		Description: fmt.Sprintf("The %s of release %d of the site %s, exported with manage_site.", kind, number, siteName),
		CreateOnly:  true,
	}
	if strings.TrimSpace(dest.Path) == "" {
		dest.Path = exportFolder + siteName
	}
	if strings.TrimSpace(dest.Filename) == "" {
		dest.Filename = name + ".zip"
	}
	return dest
}

// files is what the zip holds: the release's served output or its source,
// with the files publish read into the release's settings (_redirects,
// _headers, _application) written back as files, so the source zip publishes
// again as the same release.
func (e *Exports) files(ctx context.Context, rel *site.Release, rendered bool) ([]site.File, error) {
	tree := site.TreeOutput
	if !rendered && rel.Rendered {
		tree = site.TreeSource
	}
	files, err := e.Service.Store.Tree(ctx, rel.ID, tree)
	if err != nil {
		return nil, fmt.Errorf("listing release %d: %w", rel.Number, err)
	}
	return files, nil
}

// dataFiles is each of the release's data files it declares something in,
// that its tree does not already hold.
func dataFiles(rel *site.Release, files []site.File) []zipout.Entry {
	out := []zipout.Entry{}
	for _, name := range []string{site.RedirectsFile, site.HeadersFile, site.ApplicationFile} {
		text, _, present := rel.DataFile(name)
		if !present || slices.ContainsFunc(files, func(f site.File) bool { return f.Path == name }) {
			continue
		}
		body := []byte(text)
		out = append(out, zipout.Entry{Name: name, Modified: rel.CreatedAt, Open: func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(body)), nil
		}})
	}
	return out
}

// entries is the zip's files, each read from the site's bucket as the zip
// reaches it.
func (e *Exports) entries(ctx context.Context, siteID string, rel *site.Release, files []site.File) []zipout.Entry {
	entries := make([]zipout.Entry, 0, len(files))
	for _, f := range files {
		entries = append(entries, zipout.Entry{Name: f.Path, Modified: rel.CreatedAt, Open: func() (io.ReadCloser, error) {
			body, _, err := e.Service.Objects.GetObject(ctx, e.Service.Bucket, sitesvc.ObjectKey(siteID, f, ""))
			if err != nil {
				return nil, fmt.Errorf("reading %s: %w", f.Path, err)
			}
			return io.NopCloser(bytes.NewReader(body)), nil
		}})
	}
	return append(entries, dataFiles(rel, files)...)
}

// Zip is a release's zip that is not written yet.
type Zip struct {
	Name  string
	Write func(io.Writer) error
}

// Zip is the zip of a release for the person who asked, with no copy kept in
// Resources (#3392). The rule is Export's.
func (e *Exports) Zip(ctx context.Context, actor sitesvc.Actor, req ExportRequest) (*Zip, error) {
	st, err := e.Service.Find(ctx, req.Site)
	if err != nil {
		return nil, err
	}
	if err := e.Service.MayEdit(ctx, actor, st); err != nil {
		return nil, err
	}
	rel, _, err := e.release(ctx, st, req)
	if err != nil {
		return nil, err
	}
	files, err := e.files(ctx, rel, req.Rendered)
	if err != nil {
		return nil, err
	}
	return &Zip{Name: Destination(st.Name, rel.Number, req).Filename, Write: func(w io.Writer) error {
		return zipout.Write(ctx, w, e.entries(ctx, st.ID, rel, files))
	}}, nil
}

// land streams the zip into the destination: each file is read from the
// site's bucket as the zip reaches it, and the zip is never held whole.
func (e *Exports) land(ctx context.Context, siteID string, rel *site.Release, files []site.File, dest toolkit.ResourceDestination) (*toolkit.ResourceLanding, error) {
	entries := e.entries(ctx, siteID, rel, files)
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = pw.CloseWithError(zipout.Write(ctx, pw, entries))
	}()
	landed, err := e.Lander.LandResource(ctx, dest, pr, "application/zip")
	_ = pr.CloseWithError(io.ErrClosedPipe)
	<-done
	if err != nil {
		// The cause can name the bucket and its keys: it is logged, not answered.
		slog.WarnContext(ctx, "sites: filing a release's zip failed", "site", logsan.SanitizeForLog(siteID), "error", logsan.SanitizeForLog(err.Error()))
		return nil, &sitesvc.RefusedError{Msg: "the release's zip was not filed, and nothing was written; try again"}
	}
	return landed, nil
}

// leftOutQuery is what leftOut compares: the site, the release exported and
// its files, the environment it is compared with ("" for none), and whether
// the zip holds the served pages.
type leftOutQuery struct {
	site     *site.Site
	release  *site.Release
	env      string
	files    []site.File
	rendered bool
}

// leftOut names the content folders q.env's pages are made from and, for the
// served pages, the pages it serves from them that the release does not hold;
// nil when it has no content folder. With no environment serving the release
// it names every environment's.
func (e *Exports) leftOut(ctx context.Context, q leftOutQuery) *LeftOut {
	folders := contentFolders(q.site, q.env)
	if len(folders) == 0 {
		return nil
	}
	out := &LeftOut{ContentFolders: folders, Paths: []string{}}
	word := "folder " + strings.Join(folders, ", ")
	if len(folders) > 1 {
		word = "folders " + strings.Join(folders, ", ")
	}
	out.Note = "Pages made from the content " + word + " are not part of a release, so they are not in the zip."
	if !q.rendered || q.env == "" {
		return out
	}
	served, ok, err := e.Service.Store.ServedRender(ctx, q.site.ID, q.env, q.release.Number)
	if err != nil || !ok {
		return out
	}
	out.Pages, out.Paths = notIn(served, q.files)
	return out
}

// notIn counts the served files the release does not hold and names the
// first maxNamedPages of them.
func notIn(served, files []site.File) (count int, named []string) {
	own := make(map[string]bool, len(files))
	for _, f := range files {
		own[f.Path] = true
	}
	named = []string{}
	for _, f := range served {
		if own[f.Path] {
			continue
		}
		count++
		if len(named) < maxNamedPages {
			named = append(named, f.Path)
		}
	}
	return count, named
}

// contentFolders is every folder env makes pages from, once each, in order;
// for "", every one the site or any of its environments does.
func contentFolders(st *site.Site, env string) []string {
	var mounts []site.Mount
	if env == "" {
		mounts = st.Media
	}
	for _, e := range st.Environments {
		if env != "" && e.Name != env {
			continue
		}
		for _, f := range st.FoldersOf(e.Name) {
			mounts = append(mounts, site.Mount{Folder: f.Folder, Content: f.Content})
		}
	}
	out := []string{}
	for _, m := range mounts {
		if m.Content && !slices.Contains(out, m.Folder) {
			out = append(out, m.Folder)
		}
	}
	return out
}

// finish says where the zip is and who can open it, and adds the download
// link when linked is true and the deployment hands them out.
func (e *Exports) finish(ctx context.Context, out *Exported, linked bool) {
	links, served := e.bound()
	out.Message = fmt.Sprintf("Release %d is filed as %s in %s.", out.Release, out.Resource.Filename, cmp.Or(out.Resource.Path, "the top level of the library"))
	out.Resource.Message = ExportedMessage(out.Resource)
	if served != nil {
		n, err := served.CountMounting(ctx, out.Resource.ResourceID, 1)
		switch {
		case err != nil:
			out.Message += " Whether a site serves this folder could not be checked."
		case n > 0:
			out.Served = true
			out.Message += " A site serves this folder, so everyone who can open that site can now open this zip."
		}
	}
	if !out.Served && out.Resource.Scope == string(resource.ScopeUser) {
		out.Message += " Nobody else sees it until you share it."
	}
	if links == nil || !linked {
		return
	}
	link, err := links.Mint(ctx, &resource.Resource{ID: out.Resource.ResourceID, Filename: out.Resource.Filename}, resourcedownload.SingleDownload)
	if err != nil {
		out.Message += " No download link: " + err.Error()
		return
	}
	at := link.ExpiresAt
	out.DownloadLink, out.DownloadLinkExpiresAt = link.URL, &at
	out.Message += " download_link downloads it once, within an hour."
}

// ExportedMessage is what an export says of the file it filed (#3102). The
// lander's own sentence invites a second write to the same path, which
// replaces the file; an export never replaces one, and refuses a name already
// taken, so the answer says a later export takes another name.
func ExportedMessage(r *toolkit.ResourceLanding) string {
	return fmt.Sprintf("Created the managed resource %s (%d bytes). An export never replaces a file: "+
		"to export again, give another filename.", r.URI, r.SizeBytes)
}

// exportSchema adds export's arguments to the tool's; path is capture's too.
func exportSchema(props map[string]any) {
	if p, ok := props["path"].(map[string]any); ok {
		p[keyDesc] = fmt.Sprint(p[keyDesc]) + " export: the folder in your library to file the zip in (default exports/sites/<site>). " +
			"outline, locate, get_content, stats, diff, patch: a file from the site's root (\"docs/index.html\"), a folder ending in /, or every file when left out."
	}
	props["rendered"] = map[string]any{keyType: typBool, keyDesc: "outline, locate, get_content, stats, diff: true reads what the environment serves, such as a generated page, in place of the source; diff then compares one page. export: true (the default) zips the pages the release serves, " +
		"false its source files (templates, layouts, _data), which publish with archive takes back as the same release. Only people who can edit the site export it."}
	props["filename"] = map[string]any{keyType: typString, keyDesc: "export: the zip's name (default <site>-<release>.zip, -source for the source); a name already taken is refused. A script run may export too, with its author's access: it gets no download_link, and names each zip itself, with the date for example."}
}
