package sitesvc

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepatch"
	"github.com/txn2/mcp-data-platform/internal/site/sitetree"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// maxSearchBytes bounds a file a search across a tree reads: a tree can hold
// 20,000 files of 64 MiB, and anyone who can open the site can search it. A file
// past it is counted in files_skipped.
const maxSearchBytes = 16 << 20

// sourceTree is one environment's current release, read for the content
// commands.
type sourceTree struct {
	st     *site.Site
	env    *site.Environment
	rel    *site.Release
	files  []site.File
	byPath map[string]site.File
}

// readableTree is the tree of one environment someone may read: the source
// for people who manage the site, what is served for anyone else who can open
// that environment (#2604: a view grant opens the environments it names, so a
// share of prod reads nothing of dev), and nothing for those who cannot. An
// email the provider has not verified matches no one.
func (s *Service) readableTree(ctx context.Context, actor Actor, st *site.Site, env string) (string, error) {
	tree, err := s.Sees(ctx, actor, st, env)
	if err != nil || tree != "" {
		return tree, err
	}
	return "", s.Denied(ctx, actor, st, fmt.Errorf("site %q is read by the people who can open it: %w", st.Name, site.ErrNotAllowed))
}

// Sees is what actor sees of one environment: site.TreeSource for someone who
// manages the site, site.TreeOutput for someone it opens for, "" for nobody.
func (s *Service) Sees(ctx context.Context, actor Actor, st *site.Site, env string) (string, error) {
	if actor.Admin || isOwner(actor, st) {
		return site.TreeSource, nil
	}
	return s.grantedTree(ctx, actor, st, env)
}

// grantedTree is what someone other than the owner reads of one environment,
// "" for nothing: the source for someone who manages the site, what is served
// when the environment opens for them as the gateway decides it, or when anyone
// opens it at one of its public domains.
func (s *Service) grantedTree(ctx context.Context, actor Actor, st *site.Site, env string) (string, error) {
	if actor.Email != "" && !actor.EmailUnverified {
		level, err := s.Store.HeldLevel(ctx, st.ID, site.NormalizeEmail(actor.Email))
		if err != nil {
			return "", err
		}
		if level == site.LevelManage {
			return site.TreeSource, nil
		}
	}
	if e := st.Environment(env); e != nil && e.AnswersAnyone() {
		return site.TreeOutput, nil
	}
	ok, err := s.Opens(ctx, actor, st, env)
	if err != nil || !ok {
		return "", err
	}
	return site.TreeOutput, nil
}

// treeFiles is one tree of a release. A release with no source tree of its own
// was published as it is served, so its files are its source.
func (s *Service) treeFiles(ctx context.Context, rel *site.Release, tree string) ([]site.File, error) {
	if tree == site.TreeSource && !rel.Rendered {
		tree = site.TreeOutput
	}
	files, err := s.Store.Tree(ctx, rel.ID, tree)
	if err != nil {
		return nil, err
	}
	return files, nil
}

// treeOf reads an environment's tree. Access is decided before anything about
// the environment or its files is looked at, so a refusal says nothing about
// what the site holds.
func (s *Service) treeOf(ctx context.Context, st *site.Site, environment, tree string) (*sourceTree, error) {
	if s.Objects == nil || s.Bucket == "" {
		return nil, refused("this deployment serves no sites: it has no portal bucket, or sites.enabled is false")
	}
	env := st.Environment(environment)
	if env == nil {
		return nil, noEnvironment(environment)
	}
	if env.Release == 0 {
		return nil, refused("environment %q serves no release yet", environment)
	}
	rel, err := s.Store.Release(ctx, st.ID, env.Release)
	if err != nil {
		return nil, err
	}
	files, err := s.servedFiles(ctx, st, env, rel, tree)
	if err != nil {
		return nil, err
	}
	return &sourceTree{st: st, env: env, rel: rel, files: files, byPath: sitetree.Index(files)}, nil
}

// servedFiles is one tree of the release env serves. What it serves is the
// release rendered with its content when it has any (#3024), so a read of
// what is served shows the pages a visitor gets, not the release's own output.
func (s *Service) servedFiles(ctx context.Context, st *site.Site, env *site.Environment, rel *site.Release, tree string) ([]site.File, error) {
	if tree == site.TreeOutput && s.Content != nil {
		files, ok, err := s.Store.ServedRender(ctx, st.ID, env.Name, rel.Number)
		if err != nil {
			return nil, err
		}
		if ok {
			return files, nil
		}
	}
	return s.treeFiles(ctx, rel, tree)
}

// openTree is treeOf for what someone may read.
func (s *Service) openTree(ctx context.Context, actor Actor, ref site.Ref) (*sourceTree, error) {
	st, err := s.Find(ctx, ref.Site)
	if err != nil {
		return nil, err
	}
	tree, err := s.readableTree(ctx, actor, st, ref.Environment)
	if err != nil {
		return nil, err
	}
	if ref.Rendered {
		tree = site.TreeOutput
	}
	return s.treeOf(ctx, st, ref.Environment, tree)
}

func filePath(ref site.Ref) (string, error) {
	if !ref.IsFile() {
		return "", refused("path names a folder or the whole site here; name one file")
	}
	name, err := CleanPath(ref.Path)
	if err != nil {
		return "", refusedBy(err)
	}
	return name, nil
}

// textOf is a file of a release as text, the _redirects file rendered from the
// redirect map it became and the _headers file from its rules.
func (s *Service) textOf(ctx context.Context, siteID string, rel *site.Release, files map[string]site.File, name string) (body, contentType string, err error) {
	if site.IsDataFile(name) {
		text, contentType, _ := rel.DataFile(name)
		return text, contentType, nil
	}
	f, ok := files[name]
	if !ok {
		return "", "", refused("release %d has no file %q", rel.Number, name)
	}
	if !contenttype.IsTextual(f.ContentType) {
		return "", "", textpatch.NotTextError(f.ContentType)
	}
	data, _, err := s.Objects.GetObject(ctx, s.Bucket, ObjectKey(siteID, f, ""))
	if err != nil {
		return "", "", fmt.Errorf("reading %s: %w", name, err)
	}
	return string(data), f.ContentType, nil
}

// FileText is one file as an environment serves it.
type FileText struct {
	Environment string
	Release     int
	Path        string
	ContentType string
	Body        string
}

// ReadFile is one text file of what an environment serves.
func (s *Service) ReadFile(ctx context.Context, actor Actor, ref site.Ref) (*FileText, error) {
	tree, err := s.openTree(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	name, err := filePath(ref)
	if err != nil {
		return nil, err
	}
	body, contentType, err := s.textOf(ctx, tree.st.ID, tree.rel, tree.byPath, name)
	if err != nil {
		return nil, err
	}
	return &FileText{Environment: tree.env.Name, Release: tree.rel.Number, Path: name, ContentType: contentType, Body: body}, nil
}

// TreeListing is the files under a reference, one page of them.
type TreeListing = sitetree.Listing

// DefaultTreeLimit is how many files a listing returns unless asked for fewer.
const DefaultTreeLimit = 1000

// Tree lists the files a tree or folder reference names, including the
// _redirects file when the release has a redirect map.
func (s *Service) Tree(ctx context.Context, actor Actor, ref site.Ref, offset, limit int) (*TreeListing, error) {
	tree, err := s.openTree(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	matched := sitetree.Files(tree.rel, tree.files, ref.Path)
	if limit <= 0 || limit > DefaultTreeLimit {
		limit = DefaultTreeLimit
	}
	offset = min(max(offset, 0), len(matched))
	end := min(offset+limit, len(matched))
	return &TreeListing{
		Environment: tree.env.Name, Release: tree.rel.Number, Files: matched[offset:end], Total: len(matched), Truncated: end < len(matched),
	}, nil
}

// LocateTree searches every text file a tree or folder reference names. It
// takes a literal or a pattern: a section or selector means nothing across
// files of different kinds.
// page says which files to search and which page of matches to answer (#2979,
// #3689).
func (s *Service) LocateTree(ctx context.Context, actor Actor, ref site.Ref, q textpatch.LocateQuery, page sitepatch.Page) (*sitepatch.TreeMatches, error) {
	if q.Section != "" || q.Selector != "" {
		return nil, refused("locate across a tree takes find or pattern; section and selector need one file")
	}
	if err := sitepatch.CheckPattern(page.PathPattern); err != nil {
		return nil, err
	}
	if page.Offset < 0 {
		return nil, refused("offset must not be negative")
	}
	tree, err := s.treeForLocate(ctx, actor, ref, page.Release)
	if err != nil {
		return nil, err
	}
	if _, err := textpatch.Locate("", q, textpatch.Options{}); err != nil {
		return nil, err
	}
	files := slices.DeleteFunc(sitetree.Files(tree.rel, tree.files, ref.Path), func(f site.File) bool { return !page.Covers(f.Path) })
	limit := q.Limit
	q.Limit = page.Reach(limit)
	found, skipped, err := s.searchFiles(ctx, tree, files, q)
	if err != nil {
		return nil, err
	}
	out := &sitepatch.TreeMatches{Environment: tree.env.Name, Release: tree.rel.Number, FilesScanned: len(files) - skipped, FilesSkipped: skipped}
	out.Collect(found, page, limit)
	return out, nil
}

// searchFiles is each file's matches, nil for one with none, and how many files
// hold no text to search.
func (s *Service) searchFiles(ctx context.Context, tree *sourceTree, files []site.File, q textpatch.LocateQuery) (found []*sitepatch.FileMatches, skipped int, err error) {
	found = make([]*sitepatch.FileMatches, len(files))
	var unread atomic.Int64
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(parallelUploads)
	for i, f := range files {
		g.Go(func() error {
			match, read, err := s.searchFile(gctx, tree, f, q)
			if err != nil {
				return err
			}
			if !read {
				unread.Add(1)
			}
			found[i] = match
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, 0, err //nolint:wrapcheck // says which file
	}
	return found, int(unread.Load()), nil
}

// treeForLocate opens the tree a reference names at release, or at the release the
// environment serves when release is 0 or that one.
func (s *Service) treeForLocate(ctx context.Context, actor Actor, ref site.Ref, release int) (*sourceTree, error) {
	tree, err := s.openTree(ctx, actor, ref)
	if err != nil || release == 0 || release == tree.rel.Number {
		return tree, err
	}
	return s.earlierTree(ctx, actor, ref, tree, release)
}

// searchFile searches one file. read is false for one it did not reach: not
// text, past the bound, or unreadable, none of which should lose the rest.
func (s *Service) searchFile(ctx context.Context, tree *sourceTree, f site.File, q textpatch.LocateQuery) (match *sitepatch.FileMatches, read bool, err error) {
	if !contenttype.IsTextual(f.ContentType) || f.Size > maxSearchBytes {
		return nil, false, nil
	}
	body, _, err := s.textOf(ctx, tree.st.ID, tree.rel, tree.byPath, f.Path)
	if err != nil {
		return nil, false, nil //nolint:nilerr // reported in files_skipped
	}
	res, err := textpatch.Locate(body, q, textpatch.Options{Syntax: textpatch.SyntaxForContentType(f.ContentType)})
	if err != nil {
		return nil, false, fmt.Errorf("searching %s: %w", f.Path, err)
	}
	if res.Count == 0 {
		return nil, true, nil
	}
	return &sitepatch.FileMatches{Path: f.Path, Count: res.Count, Matches: res.Matches, Truncated: res.Truncated}, true, nil
}
