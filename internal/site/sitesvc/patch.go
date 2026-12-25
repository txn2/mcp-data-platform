package sitesvc

import (
	"cmp"
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitebuild"
	"github.com/txn2/mcp-data-platform/internal/site/sitepatch"
	"github.com/txn2/mcp-data-platform/internal/site/siterender"
	"github.com/txn2/mcp-data-platform/internal/site/sitetree"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// PatchRequest is an anchored edit of one file.
type PatchRequest struct {
	Ref site.Ref
	// Base is the release the edit was made against, 0 for whichever the
	// environment serves now.
	Base    int
	Edits   []textpatch.Edit
	Summary string
	DryRun  bool
}

// Patched is what a patch did.
type Patched struct {
	Result      textpatch.Result
	Path        string
	ContentType string
	Release     int
	Address     string
	// Unchanged is true when the edits left the file as it was, so no release
	// was written.
	Unchanged bool
	// OutputsChanged is how many served files a dry run would change.
	OutputsChanged int
	// Outputs lists them.
	Outputs *sitetree.Outputs
	// Builds is each compiled entry's report (#2783).
	Builds []sitebuild.Report
	// Warnings are the publish's (#2960).
	Warnings []siterender.Warning
}

// PatchFile applies anchored edits to one file and writes the result as a new
// release derived from the current one, moving the environment to it. It is the
// one way an edit reaches a site: nothing is written unless every edit resolves.
func (s *Service) PatchFile(ctx context.Context, actor Actor, req PatchRequest) (*Patched, error) {
	st, err := s.Managed(ctx, actor, req.Ref.Site)
	if err != nil {
		return nil, err
	}
	name, err := filePath(req.Ref)
	if err != nil {
		return nil, err
	}
	tree, err := s.patchTarget(ctx, st, req)
	if err != nil {
		return nil, err
	}
	if err := s.refuseRendered(ctx, tree, req.Ref, name); err != nil {
		return nil, err
	}
	body, contentType, err := s.textOf(ctx, st.ID, tree.rel, tree.byPath, name)
	if err != nil {
		return nil, err
	}
	res, err := textpatch.Apply(body, req.Edits, textpatch.Options{
		Syntax: textpatch.SyntaxForContentType(contentType), MaxResultBytes: int(s.cfg().Limits().MaxFileBytes),
	})
	if err != nil {
		return nil, err
	}
	pub, err := s.Publish(ctx, actor, PublishRequest{
		Site: req.Ref.Site, Environment: tree.env.Name, Source: "patch " + name, Note: req.Summary, DryRun: req.DryRun,
		Base: tree.rel.Number, Files: []InputFile{{Path: name, Body: []byte(res.Body)}},
	})
	if err != nil {
		return nil, err
	}
	return &Patched{
		Result: res, Path: name, ContentType: contentType, Release: pub.Release.Number, Address: pub.Address,
		Unchanged: pub.Unchanged, OutputsChanged: pub.OutputsChanged, Outputs: pub.Outputs, Builds: pub.Builds, Warnings: pub.Warnings,
	}, nil
}

// OpenSource is the source an edit of several files applies to (#2948), and the
// release it is, for someone who may edit it.
func (s *Service) OpenSource(ctx context.Context, actor Actor, req PatchRequest) (*sitepatch.Tree, int, error) {
	st, err := s.Find(ctx, req.Ref.Site)
	if err == nil {
		err = s.MayEdit(ctx, actor, st)
	}
	if err != nil {
		return nil, 0, err
	}
	tree, err := s.patchTarget(ctx, st, req)
	if err != nil {
		return nil, 0, err
	}
	return &sitepatch.Tree{Files: sitetree.Files(tree.rel, tree.files, req.Ref.Path), Clean: CleanPath, Text: func(ctx context.Context, name string) (string, string, error) {
		return s.textOf(ctx, st.ID, tree.rel, tree.byPath, name)
	}}, tree.rel.Number, nil
}

// patchTarget is the tree an edit applies to, or why it cannot: only the working
// environment takes edits, and only at the release the editor read.
func (s *Service) patchTarget(ctx context.Context, st *site.Site, req PatchRequest) (*sourceTree, error) {
	env, err := s.publishTarget(st, PublishRequest{Environment: req.Ref.Environment, Note: req.Summary})
	if err != nil {
		return nil, err
	}
	if req.Base != 0 && req.Base != env.Release {
		return nil, textpatch.StaleBaseError(req.Base, env.Release)
	}
	return s.treeOf(ctx, st, env.Name, site.TreeSource)
}

// refuseRendered refuses an edit of a file a release renders, naming the source
// it is rendered from (#2920).
func (s *Service) refuseRendered(ctx context.Context, tree *sourceTree, ref site.Ref, name string) error {
	_, source := tree.byPath[name]
	if !tree.rel.Rendered || (!ref.Rendered && (source || site.IsDataFile(name))) {
		return nil
	}
	index, err := s.readIndex(ctx, tree.st.ID, tree.rel)
	if err != nil {
		return err
	}
	from := index.SourceOf(name)
	if from == "" && source {
		from = name
	}
	switch {
	case from != "":
		return refused("%q is what release %d renders, so it is not edited: edit its source, mcp:site:%s/%s/%s, without rendered", name, tree.rel.Number, ref.Site, ref.Environment, from)
	case ref.Rendered:
		return refused("%q is what release %d renders, so it is not edited: edit the source it is rendered from, without rendered", name, tree.rel.Number)
	}
	return nil
}

// Diffed compares two releases: a unified diff of one file, or the paths that
// differ across a whole tree.
type Diffed struct {
	From, To   int
	Diff       string
	Comparison *Comparison
}

// Diff compares two releases of a file or a tree. Earlier releases can hold what
// a later one took out, so it is for the people who manage the site. to defaults
// to the environment's release and from to the release to was derived from.
func (s *Service) Diff(ctx context.Context, actor Actor, ref site.Ref, from, to int) (*Diffed, error) {
	st, err := s.Managed(ctx, actor, ref.Site)
	if err != nil {
		return nil, err
	}
	target, err := s.diffTarget(ctx, st, ref.Environment, to)
	if err != nil {
		return nil, err
	}
	if from == 0 {
		from = cmp.Or(target.Base, target.Number-1)
	}
	if from < 1 {
		return nil, refused("release %d has no earlier release to compare with", target.Number)
	}
	if ref.IsFile() {
		return s.diffFile(ctx, st, ref, from, target)
	}
	c, err := s.compareTree(ctx, st, comparePair{from, target.Number}, site.TreeSource)
	if err != nil {
		return nil, err
	}
	if ref.Path != "" {
		c.Changed, c.Added, c.Removed = sitetree.Under(c.Changed, ref.Path), sitetree.Under(c.Added, ref.Path), sitetree.Under(c.Removed, ref.Path)
	}
	return &Diffed{From: from, To: target.Number, Comparison: c}, nil
}

// diffTarget is the release a diff compares to: the numbered one, or what the
// environment serves.
func (s *Service) diffTarget(ctx context.Context, st *site.Site, environment string, to int) (*site.Release, error) {
	tree, err := s.treeOf(ctx, st, environment, site.TreeSource)
	if err != nil {
		return nil, err
	}
	if to == 0 || to == tree.rel.Number {
		return tree.rel, nil
	}
	return s.comparable(ctx, st, to)
}

func (s *Service) diffFile(ctx context.Context, st *site.Site, ref site.Ref, from int, target *site.Release) (*Diffed, error) {
	name, err := filePath(ref)
	if err != nil {
		return nil, err
	}
	earlier, err := s.comparable(ctx, st, from)
	if err != nil {
		return nil, err
	}
	before, beforeOK, err := s.textIfPresent(ctx, st.ID, earlier, name)
	if err != nil {
		return nil, err
	}
	after, afterOK, err := s.textIfPresent(ctx, st.ID, target, name)
	if err != nil {
		return nil, err
	}
	if !beforeOK && !afterOK {
		return nil, refused("neither release %d nor %d has a file %q", from, target.Number, name)
	}
	return &Diffed{
		From: from, To: target.Number,
		Diff: textpatch.UnifiedDiffLabeled(before, after, fmt.Sprintf("r%d", from), fmt.Sprintf("r%d", target.Number), 0),
	}, nil
}

// textIfPresent is a file of a release, with false when the release has none.
func (s *Service) textIfPresent(ctx context.Context, siteID string, rel *site.Release, name string) (body string, present bool, err error) {
	files, err := s.treeFiles(ctx, rel, site.TreeSource)
	if err != nil {
		return "", false, err
	}
	index := sitetree.Index(files)
	if _, ok := index[name]; !ok && !site.IsDataFile(name) {
		return "", false, nil
	}
	body, _, err = s.textOf(ctx, siteID, rel, index, name)
	return body, err == nil, err
}

// Comparison is what moving from one release to another changes, read from
// each release's file digests.
type Comparison struct {
	From             int             `json:"from" example:"9"`
	To               int             `json:"to" example:"11"`
	Changed          []string        `json:"changed"`
	Added            []string        `json:"added"`
	Removed          []string        `json:"removed"`
	RedirectsAdded   []site.Redirect `json:"redirects_added"`
	RedirectsRemoved []site.Redirect `json:"redirects_removed"`
}

// Compare says what serving release to changes for someone served release
// from; from 0 is an environment with no release yet. It names files, so it is
// for someone who manages the site.
func (s *Service) Compare(ctx context.Context, actor Actor, ref string, from, to int) (*Comparison, error) {
	st, err := s.Managed(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	return s.Compared(ctx, st, from, to)
}

// Compared is Compare on a site its caller may already read.
func (s *Service) Compared(ctx context.Context, st *site.Site, from, to int) (*Comparison, error) {
	return s.compareTree(ctx, st, comparePair{from, to}, site.TreeOutput)
}

// comparePair is two release numbers, the first 0 for no release yet.
type comparePair struct{ from, to int }

func (s *Service) compareTree(ctx context.Context, st *site.Site, pair comparePair, tree string) (*Comparison, error) {
	from, to := pair.from, pair.to
	target, err := s.comparable(ctx, st, to)
	if err != nil {
		return nil, err
	}
	targetFiles, err := s.treeFiles(ctx, target, tree)
	if err != nil {
		return nil, err
	}
	base := &site.Release{Redirects: []site.Redirect{}}
	baseFiles := []site.File{}
	if from != 0 {
		if base, err = s.comparable(ctx, st, from); err != nil {
			return nil, err
		}
		if baseFiles, err = s.treeFiles(ctx, base, tree); err != nil {
			return nil, err
		}
	}
	out := compareFiles(baseFiles, targetFiles)
	out.From, out.To = from, to
	out.RedirectsAdded = site.MissingRedirects(target.Redirects, base.Redirects)
	out.RedirectsRemoved = site.MissingRedirects(base.Redirects, target.Redirects)
	return out, nil
}

// comparable reads a release a comparison or a diff reads, refusing a pruned
// one: its own file rows are gone, and its chain would read a kept ancestor's
// files as its own. The refusal names the release alone, since Compare
// answers anyone who can find the site and the site's environments and their
// limits are its managers' to know.
func (s *Service) comparable(ctx context.Context, st *site.Site, number int) (*site.Release, error) {
	rel, err := s.Store.Release(ctx, st.ID, number)
	if err != nil {
		return nil, err
	}
	if rel.Pruned {
		return nil, &RefusedError{Err: site.ErrPruned, Msg: fmt.Sprintf("release %d was removed by the release limit, so it cannot be compared", number)}
	}
	return rel, nil
}

func compareFiles(base, target []site.File) *Comparison {
	changed, added, removed := site.DiffFiles(base, target)
	return &Comparison{Changed: changed, Added: added, Removed: removed}
}
