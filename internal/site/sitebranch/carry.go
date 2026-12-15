package sitebranch

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// CopyRequest asks to copy files the original changed since a branch started
// into the branch (#3083): the paths named, or every one the branch has not
// changed.
type CopyRequest struct {
	Branch       string
	Paths        []string
	AllUnchanged bool
	// Replace copies over a file the branch changed too.
	Replace bool
}

// Copied is the original's changes put into a branch's dev as one release.
type Copied struct {
	Branch   string `json:"branch"`
	Original string `json:"original"`
	// OriginalRelease is the original's release the files were copied from.
	OriginalRelease int `json:"original_release" example:"86"`
	// Release is the branch's release that holds them, served in its dev.
	Release int `json:"release" example:"5"`
	// Copied are the files put into the branch, Removed the ones taken out of
	// it because the original removed them.
	Copied  []string `json:"copied"`
	Removed []string `json:"removed"`
	Address string   `json:"address"`
}

// AuditFacts names both sites on the audit row of a tool call.
func (c *Copied) AuditFacts() map[string]any {
	return map[string]any{
		factSite: c.Branch, FactOriginal: c.Original, "original_release": c.OriginalRelease, "release": c.Release,
		"copied": len(c.Copied), "removed": len(c.Removed),
	}
}

// Copy puts the original's current version of files it changed since the
// branch started into the branch's dev, as one release, and takes out the ones
// it removed. It needs manage access to the branch and to the original, whose
// source files it reads; it writes nothing but the branch's dev.
func (s *Service) Copy(ctx context.Context, actor sitesvc.Actor, req CopyRequest) (*Copied, error) {
	st, err := s.open(ctx, actor, req.Branch)
	if err != nil {
		return nil, err
	}
	orig, err := s.Sites.Find(ctx, st.Branch.OriginalID)
	if err != nil {
		return nil, err //nolint:wrapcheck // read by identity
	}
	if err := s.manages(ctx, actor, orig, "Copying from "+orig.Name); err != nil {
		return nil, err
	}
	now := current(orig)
	check := &Check{StartRelease: st.Branch.StartRelease, OriginalRelease: now.Release, BranchRelease: devRelease(st), Changes: []Change{}}
	if err := s.changes(ctx, st, orig, true, check); err != nil {
		return nil, err
	}
	plan, err := pick(check.Changes, req, orig.Name)
	if err != nil {
		return nil, err
	}
	files, err := s.bodies(ctx, orig, now.Release, plan.copy)
	if err != nil {
		return nil, err
	}
	pub, err := s.Sites.Publish(ctx, actor, sitesvc.PublishRequest{
		Site: st.ID, Environment: site.EnvDev, Base: check.BranchRelease, Files: files, Remove: plan.remove,
		Source: "copy from " + orig.Name, Note: fmt.Sprintf("Copied %d files from release %d of %s", len(plan.copy)+len(plan.remove), now.Release, orig.Name),
	})
	if err != nil {
		return nil, refusal(err)
	}
	return &Copied{
		Branch: st.Name, Original: orig.Name, OriginalRelease: now.Release, Release: pub.Release.Number,
		Copied: plan.copy, Removed: plan.remove, Address: pub.Address,
	}, nil
}

// carry is what one copy writes: the paths it copies and the ones it removes.
type carry struct {
	copy, remove []string
}

// pick is what a copy writes, refusing a path the original did not change and,
// unless the request replaces, one the branch changed too. A file already the
// same in both is left alone.
func pick(changes []Change, req CopyRequest, original string) (carry, error) {
	out := carry{copy: []string{}, remove: []string{}}
	if req.AllUnchanged == (len(req.Paths) > 0) {
		return out, refused("name the files to copy with paths, or copy every file this branch did not change with all_unchanged, not both")
	}
	if len(req.Paths) > maxListed {
		return out, refused("paths: at most %d files at a time", maxListed)
	}
	for _, c := range wanted(changes, req) {
		if err := out.take(c, req.Replace, original); err != nil {
			return carry{}, err
		}
	}
	if len(out.copy)+len(out.remove) == 0 {
		return out, refused("nothing to copy: each file is already the same in this branch as on %s", original)
	}
	return out, nil
}

// take adds one change a copy names to what it writes, or refuses it: a path
// the original did not change, or, unless replace, one the branch changed too.
// A file already the same in both is left alone.
func (out *carry) take(c Change, replace bool, original string) error {
	switch {
	case c.Here == "":
		return refused("%s did not change %s since this branch started, so there is nothing to copy: branch_check lists what it changed", original, c.Path)
	case c.Here == HereChanged && !replace:
		return refused("%s was changed in this branch too: send replace true to replace it with %s's", c.Path, original)
	case c.Here == HereSame:
	case c.There == ThereRemoved:
		out.remove = append(out.remove, c.Path)
	default:
		out.copy = append(out.copy, c.Path)
	}
	return nil
}

// wanted is the changes a copy names, in its order; a path the original did not
// change is a Change with no Here.
func wanted(changes []Change, req CopyRequest) []Change {
	if req.AllUnchanged {
		return slices.DeleteFunc(slices.Clone(changes), func(c Change) bool { return c.Here == HereChanged })
	}
	out := make([]Change, 0, len(req.Paths))
	for _, p := range req.Paths {
		name := strings.TrimPrefix(path.Clean(slash+strings.TrimSpace(p)), slash)
		i := slices.IndexFunc(changes, func(c Change) bool { return c.Path == name })
		if i < 0 {
			out = append(out, Change{Path: name})
			continue
		}
		out = append(out, changes[i])
	}
	return out
}

// bodies reads each path from the original's release as it is edited: its
// source files, or what it serves when it is not rendered.
func (s *Service) bodies(ctx context.Context, orig *site.Site, number int, paths []string) ([]sitesvc.InputFile, error) {
	rel, err := s.Sites.Store.Release(ctx, orig.ID, number)
	if err != nil {
		return nil, err //nolint:wrapcheck // read by identity
	}
	tree := site.TreeSource
	if !rel.Rendered {
		tree = site.TreeOutput
	}
	files, err := s.Sites.Store.Tree(ctx, rel.ID, tree)
	if err != nil {
		return nil, err //nolint:wrapcheck // the store's own sentence
	}
	byPath := make(map[string]site.File, len(files))
	for _, f := range files {
		byPath[f.Path] = f
	}
	out := make([]sitesvc.InputFile, len(paths))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(copyAtOnce)
	for i, p := range paths {
		if site.IsDataFile(p) {
			text, _, _ := rel.DataFile(p)
			out[i] = sitesvc.InputFile{Path: p, Body: []byte(text)}
			continue
		}
		f, ok := byPath[p]
		if !ok {
			return nil, fmt.Errorf("release %d of %s has no file %s", number, orig.Name, p)
		}
		g.Go(func() error {
			body, _, err := s.Sites.Objects.GetObject(gctx, s.Sites.Bucket, sitesvc.ObjectKey(orig.ID, f, ""))
			if err != nil {
				return fmt.Errorf("reading %s: %w", p, err)
			}
			out[i] = sitesvc.InputFile{Path: p, Body: body}
			return nil
		})
	}
	return out, g.Wait() //nolint:wrapcheck // said where it failed
}
