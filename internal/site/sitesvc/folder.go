package sitesvc

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitefolder"
	"github.com/txn2/mcp-data-platform/internal/site/sitetree"
)

// folderHold is how long after an environment moved on someone who does not
// manage the site may go on reading the release it served: long enough to
// follow a folder to its end (#2963).
const folderHold = 15 * time.Minute

// Folder is a folder open for reading, and the release it is of.
type Folder struct {
	sitefolder.Tree
	Environment string
	Release     int
}

// OpenFolder opens the files under ref for someone who may read that
// environment, decided as reading one file is. release 0 is what the
// environment serves; another continues a read that began before it moved.
func (s *Service) OpenFolder(ctx context.Context, actor Actor, ref site.Ref, release int) (*Folder, error) {
	tree, err := s.openTree(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	if release != 0 && release != tree.rel.Number {
		if tree, err = s.earlierTree(ctx, actor, ref, tree, release); err != nil {
			return nil, err
		}
	}
	return &Folder{
		Environment: tree.env.Name, Release: tree.rel.Number,
		Files: sitetree.Files(tree.rel, tree.files, ref.Path),
		Text: func(ctx context.Context, name string) (string, string, error) {
			return s.textOf(ctx, tree.st.ID, tree.rel, tree.byPath, name)
		},
	}, nil
}

// earlierTree is current's environment at a release it no longer serves. The
// people who manage the site read any release. Anyone else reads only one this
// environment itself served within folderHold: a number alone must not open a
// release that was only ever somewhere they cannot look.
func (s *Service) earlierTree(ctx context.Context, actor Actor, ref site.Ref, current *sourceTree, release int) (*sourceTree, error) {
	kind, err := s.readableTree(ctx, actor, current.st, current.env.Name)
	if err != nil {
		return nil, err
	}
	gone := refused("release %d can no longer be read from %s: start again without version", release, current.env.Name)
	open := kind == site.TreeSource
	if !open {
		open, err = s.servedLately(ctx, current, release)
	}
	if err != nil {
		return nil, err
	}
	if !open {
		return nil, gone
	}
	if ref.Rendered {
		kind = site.TreeOutput
	}
	return s.treeAt(ctx, current, release, kind, gone)
}

// treeAt is current's environment at another release, gone being the error for
// one that is no longer kept.
func (s *Service) treeAt(ctx context.Context, current *sourceTree, release int, kind string, gone error) (*sourceTree, error) {
	rel, err := s.Store.Release(ctx, current.st.ID, release)
	if errors.Is(err, site.ErrNoRelease) || err == nil && rel.Pruned {
		return nil, gone
	}
	if err != nil {
		return nil, err
	}
	files, err := s.treeFiles(ctx, rel, kind)
	if err != nil {
		return nil, err
	}
	return &sourceTree{st: current.st, env: current.env, rel: rel, files: files, byPath: sitetree.Index(files)}, nil
}

// servedLately reports whether the environment moved off release within
// folderHold.
func (s *Service) servedLately(ctx context.Context, current *sourceTree, release int) (bool, error) {
	moves, err := s.Store.Deployments(ctx, current.st.ID, current.env.Name, site.EveryMove)
	if err != nil {
		return false, err
	}
	since := time.Now().Add(-folderHold)
	return slices.ContainsFunc(moves, func(d site.Deployment) bool {
		return d.MovesRelease() && !d.Removed && d.From == release && d.CreatedAt.After(since)
	}), nil
}
