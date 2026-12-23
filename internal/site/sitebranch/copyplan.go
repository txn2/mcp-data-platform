package sitebranch

import (
	"context"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// Folders counts the resource folders a site serves: the ones whose records
// are pages, the ones served as files, and the environments' own in place of
// either.
type Folders struct {
	Content int `json:"content" example:"2"`
	Media   int `json:"media" example:"1"`
	Own     int `json:"own" example:"1"`
}

func foldersOf(st *site.Site) Folders {
	var f Folders
	for _, m := range st.Media {
		if m.Content {
			f.Content++
		} else {
			f.Media++
		}
	}
	for _, e := range st.Environments {
		f.Own += len(e.Media)
	}
	return f
}

// CopySource is an environment a copy can start from.
type CopySource struct {
	Environment string `json:"environment" enums:"prod,dev" example:"prod"`
	Release     int    `json:"release" example:"12"`
	Files       int    `json:"files" example:"148"`
}

// CopyPlan is what a copy of a site would take.
type CopyPlan struct {
	// From is the environments with a release, the default first.
	From    []CopySource `json:"from"`
	Folders Folders      `json:"folders"`
}

// PlanCopy is what a copy of a site would take, for someone who may copy it.
func (s *Service) PlanCopy(ctx context.Context, actor sitesvc.Actor, ref string) (*CopyPlan, error) {
	orig, err := s.copyable(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	out := &CopyPlan{From: []CopySource{}, Folders: foldersOf(orig)}
	for _, name := range []string{site.EnvProd, site.EnvDev} {
		env := orig.Environment(name)
		if env == nil || env.Release == 0 {
			continue
		}
		rel, err := s.Sites.Store.Release(ctx, orig.ID, env.Release)
		if err != nil {
			return nil, err
		}
		out.From = append(out.From, CopySource{Environment: name, Release: env.Release, Files: rel.FileCount})
	}
	return out, nil
}
