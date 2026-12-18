package project

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// ErrPageMoved is what Pages.Update answers when the page was saved since the
// version the write was made against.
var ErrPageMoved = errors.New("the page was changed by another save")

// MaxPageBody is the most a project page's markdown may hold after an edit,
// the knowledge page store's own limit.
const MaxPageBody = 1 << 20

// PageEdit is one change to a project page (#3128): the whole body, or edits
// anchored in the current one (the manage_asset patch grammar), made against
// BaseVersion when it is not 0.
type PageEdit struct {
	Body        string
	Edits       []textpatch.Edit
	BaseVersion int
}

// UpdatePage writes the next version of one of the project's pages, the brief
// when pageID is "". Who may add a page may edit one (Member or Lead). A stale
// BaseVersion, or a save made between the read and the write, is refused and
// nothing is written.
func (s *Service) UpdatePage(ctx context.Context, actor Actor, id, pageID string, in PageEdit) (*Page, error) {
	a, err := s.need(ctx, actor, id, RoleMember, "editing a page")
	if err != nil {
		return nil, err
	}
	if err := in.check(); err != nil {
		return nil, err
	}
	if pageID == "" {
		pageID = a.project.BriefPageID
	}
	cur, err := s.ownPage(ctx, a, pageID)
	if err != nil {
		return nil, err
	}
	if in.BaseVersion != 0 && in.BaseVersion != cur.Version {
		return nil, stale(in.BaseVersion, cur.Version)
	}
	body, err := in.apply(cur.Body)
	if err != nil {
		return nil, err
	}
	if err := s.Pages.Update(ctx, id, PageWrite{PageID: pageID, Body: body, Base: cur.Version, By: actor.Email}); err != nil {
		if errors.Is(err, ErrPageMoved) {
			return nil, refused("the page was saved by someone else while this edit was made; read_page it again and make the change against the new version")
		}
		return nil, err //nolint:wrapcheck // the page store says what failed
	}
	s.record(ctx, actor, "update_page", id, map[string]any{"page": pageID, "version": cur.Version + 1})
	return s.Pages.Read(ctx, id, pageID) //nolint:wrapcheck // the page store says what failed
}

// check refuses an edit that names neither or both of body and edits.
func (in PageEdit) check() error {
	switch hasBody, hasEdits := strings.TrimSpace(in.Body) != "", len(in.Edits) > 0; {
	case hasBody && hasEdits:
		return refused("update_page takes body or edits, not both")
	case !hasBody && !hasEdits:
		return refused("update_page needs body (the whole page) or edits (anchored changes to it)")
	case len(in.Body) > MaxPageBody:
		return refused(fmt.Sprintf("body: at most %d bytes", MaxPageBody))
	}
	return nil
}

// apply is the page's next body.
func (in PageEdit) apply(current string) (string, error) {
	if len(in.Edits) == 0 {
		return in.Body, nil
	}
	res, err := textpatch.Apply(current, in.Edits, textpatch.Options{Syntax: textpatch.SyntaxMarkdown, MaxResultBytes: MaxPageBody})
	if err != nil {
		return "", refused(err.Error())
	}
	return res.Body, nil
}

// ownPage is one of the project's pages with its body, refused when the
// project has no such page, in the same words whether it is another project's
// page or none.
func (s *Service) ownPage(ctx context.Context, a *access, pageID string) (*Page, error) {
	if s.Pages == nil || pageID == "" {
		return nil, refused("this project has no knowledge pages")
	}
	pages, err := s.Pages.List(ctx, a.project.ID)
	if err != nil {
		return nil, err //nolint:wrapcheck // the page store says what failed
	}
	if !slices.ContainsFunc(pages, func(p Page) bool { return p.ID == pageID }) {
		return nil, refused(fmt.Sprintf("project %s has no page %q", a.project.Name, pageID))
	}
	return s.Pages.Read(ctx, a.project.ID, pageID) //nolint:wrapcheck // the page store says what failed
}

// stale refuses an edit made against a version the page has moved past.
func stale(base, current int) error {
	return refused(fmt.Sprintf("base_version %d is not the page's current version %d; read_page it again and make the change against that version", base, current))
}

// MaxPageOrder is the most pages a lead's order of linked pages names.
const MaxPageOrder = 500

// PageArrangement is how a project's linked knowledge pages are listed
// (#3145): the order a lead set, by page id (empty lists them by title), and
// the one page pinned to the top for every member ("" for none).
type PageArrangement struct {
	Order  []string `json:"order"`
	Pinned string   `json:"pinned"`
}

// ArrangePages records how the project's linked pages are listed (Lead). The
// order keeps only pages linked to the project, each once; the pinned page is
// one linked to it.
func (s *Service) ArrangePages(ctx context.Context, actor Actor, id string, in PageArrangement) (*Project, error) {
	a, err := s.need(ctx, actor, id, RoleLead, "arranging the page list")
	if err != nil {
		return nil, err
	}
	if len(in.Order) > MaxPageOrder {
		return nil, refused("a page order names at most 500 pages")
	}
	linked, err := s.linkedPages(ctx, id)
	if err != nil {
		return nil, err
	}
	order := []string{}
	for _, pid := range in.Order {
		if slices.Contains(linked, pid) && !slices.Contains(order, pid) {
			order = append(order, pid)
		}
	}
	if in.Pinned != "" && !slices.Contains(linked, in.Pinned) {
		return nil, refused("the pinned page is one linked to the project")
	}
	if err := s.Repo.SetPageArrangement(ctx, id, order, in.Pinned); err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}
	p := a.project
	p.PageOrder, p.PinnedPage = order, in.Pinned
	s.record(ctx, actor, "arrange_pages", id, map[string]any{"order": len(order), "pinned": in.Pinned})
	return p, nil
}

// linkedPages is the ids of the knowledge pages linked to the project.
func (s *Service) linkedPages(ctx context.Context, id string) ([]string, error) {
	links, err := s.Repo.Links(ctx, []string{id})
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}
	out := []string{}
	for _, l := range links {
		if l.Kind == KindKnowledgePage {
			out = append(out, l.ItemID)
		}
	}
	return out, nil
}
