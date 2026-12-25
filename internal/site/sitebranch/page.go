package sitebranch

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

// StartPlan is what a branch would start with (#3393).
type StartPlan struct {
	From    string `json:"from" enums:"prod,dev" example:"prod"`
	Release int    `json:"release" example:"18"`
	// LeftOut are the folders the reader cannot open: the branch would not
	// show them.
	LeftOut []LeftOutFolder `json:"left_out"`
}

// LeftOutFolder is a folder a branch would not show.
type LeftOutFolder struct {
	Prefix string `json:"prefix" example:"/photos/"`
	// AddedBy put the folder on the site, and so can open it.
	AddedBy string `json:"added_by,omitempty" example:"alex@example.com"`
}

// PlanStart says what a branch started from an environment would be without.
func (s *Service) PlanStart(ctx context.Context, actor sitesvc.Actor, ref, from string) (*StartPlan, error) {
	orig, err := s.branchable(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	from, release, err := startOf(orig, from)
	if err != nil {
		return nil, err
	}
	out := &StartPlan{From: from, Release: release, LeftOut: []LeftOutFolder{}}
	if from == site.FromEmpty {
		return out, nil
	}
	served, err := s.Store.ServedMedia(ctx, orig.ID, from)
	if err != nil {
		return nil, err
	}
	for _, m := range served {
		if s.Sites.MediaFolders == nil || s.Sites.MediaFolders.CheckFolder(ctx, m) != nil {
			out.LeftOut = append(out.LeftOut, LeftOutFolder{Prefix: m.Prefix, AddedBy: m.CreatedBy})
		}
	}
	return out, nil
}

// Waiting is a release of the original's dev that is not in prod yet.
type Waiting struct {
	Release   int       `json:"release" example:"19"`
	Note      string    `json:"note,omitempty" example:"Opening hours of the holidays"`
	CreatedBy string    `json:"created_by" example:"dana@example.com"`
	CreatedAt time.Time `json:"created_at"`
}

// Choose keeps where a missing page leads once the branch is released (#3394),
// without a release of the branch for each. An empty address takes the choice
// back. It answers every choice.
func (s *Service) Choose(ctx context.Context, actor sitesvc.Actor, ref string, in []PageRedirect) ([]PageRedirect, error) {
	st, err := s.open(ctx, actor, ref)
	if err != nil {
		return nil, err
	}
	set, chosen := map[string]string{}, []PageRedirect{}
	for _, r := range in {
		if !strings.HasPrefix(r.Page, slash) || len(r.Page) > maxPage {
			return nil, refused("page %q: an address of the site, starting with /", r.Page)
		}
		if set[r.Page] = strings.TrimSpace(r.To); set[r.Page] != "" {
			chosen = append(chosen, PageRedirect{Page: r.Page, To: set[r.Page]})
		}
	}
	if len(chosen) > 0 {
		if _, err := rulesFor(chosen); err != nil {
			return nil, err
		}
	}
	all, err := s.Store.ChooseRedirects(ctx, st.ID, set)
	if err != nil {
		return nil, refusal(err)
	}
	return asList(all), nil
}

func asList(chosen map[string]string) []PageRedirect {
	out := make([]PageRedirect, 0, len(chosen))
	for page, to := range chosen {
		out = append(out, PageRedirect{Page: page, To: to})
	}
	slices.SortFunc(out, func(a, b PageRedirect) int { return strings.Compare(a.Page, b.Page) })
	return out
}

// withChosen is the release of a branch that has the redirects a person chose:
// a new one when any of the pages is still missing, and otherwise number.
func (s *Service) withChosen(ctx context.Context, actor sitesvc.Actor, st *site.Site, number int) (int, error) {
	chosen, err := s.Store.ChosenRedirects(ctx, st.ID)
	if err != nil || len(chosen) == 0 {
		return number, err
	}
	if number != devRelease(st) {
		return 0, refused("Release %d does not have the redirects that you chose for missing pages. Release the newest one, or take the choices back first.", number)
	}
	here, err := s.pagesOf(ctx, st, *st.Environment(site.EnvDev))
	if err != nil {
		return 0, err
	}
	open := slices.DeleteFunc(asList(chosen), func(r PageRedirect) bool { return here.answers(r.Page) })
	if len(open) == 0 {
		return number, nil
	}
	pub, err := s.AddRedirects(ctx, actor, st.ID, open)
	if err != nil {
		return 0, err
	}
	return pub.Release.Number, nil
}
