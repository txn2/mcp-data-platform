package knowledge

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
	"github.com/txn2/mcp-data-platform/pkg/textpatch/patchmcp"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// pageTarget is what a promotion writes: the whole page, the live page it
// updates (nil for a create), and the edits that made its body.
type pageTarget struct {
	page     pagePromotionInput
	existing *knowledgepage.Page
	patch    *textpatch.Result
}

// pageTargetOf reads what a call writes. A call naming page.id or sending
// page.edits changes a page that exists, and a field it does not send keeps its
// value (#2917); any other is find-or-create by slug.
func (t *Toolkit) pageTargetOf(ctx context.Context, in pagePromotionInput) (pageTarget, error) {
	if in.ID != "" || len(in.Edits) > 0 {
		return t.editedPage(ctx, in)
	}
	if msg := validatePagePromotion(in); msg != "" {
		return pageTarget{}, errors.New(msg)
	}
	existing, err := t.lookupExistingPage(ctx, in.Slug)
	if err != nil {
		return pageTarget{}, err
	}
	if existing == nil && in.BaseVersion != 0 {
		return pageTarget{}, fmt.Errorf("page.base_version names version %d, and there is no page with slug %q", in.BaseVersion, in.Slug)
	}
	if err := mayEditPage(existing, in.BaseVersion); err != nil {
		return pageTarget{}, err
	}
	return pageTarget{page: in, existing: existing}, nil
}

// editShape refuses an edit that names its page twice or not at all, or sends
// its body two ways.
func editShape(in pagePromotionInput) error {
	switch {
	case in.ID != "" && in.Slug != "":
		return errors.New("send page.id or page.slug, not both: either names the page, and neither renames it")
	case in.ID == "" && in.Slug == "":
		return errors.New("page.edits needs the page: send page.id (an id, a slug or an mcp:knowledge_page reference)")
	case in.Body != "" && len(in.Edits) > 0:
		return errors.New("send page.edits or page.body, not both")
	}
	return nil
}

// editedPage is an existing page with the fields a call sends changed.
func (t *Toolkit) editedPage(ctx context.Context, in pagePromotionInput) (pageTarget, error) {
	if err := editShape(in); err != nil {
		return pageTarget{}, err
	}
	key := cmp.Or(in.ID, in.Slug)
	existing, err := t.pageByKey(ctx, key)
	if errors.Is(err, knowledgepage.ErrNotFound) {
		return pageTarget{}, fmt.Errorf("there is no knowledge page %q", key)
	}
	if err != nil {
		return pageTarget{}, err
	}
	if err := mayEditPage(existing, in.BaseVersion); err != nil {
		return pageTarget{}, err
	}
	return mergePage(in, existing)
}

// mergePage is existing with the fields in sends changed.
func mergePage(in pagePromotionInput, existing *knowledgepage.Page) (pageTarget, error) {
	// The write is held to the version read here, so it cannot undo an edit
	// saved meanwhile.
	in.BaseVersion = existing.CurrentVersion
	// A page with no slug is recorded under its id.
	in.Slug = cmp.Or(existing.Slug, existing.ID)
	in.Title, in.Summary, in.Body = cmp.Or(in.Title, existing.Title), cmp.Or(in.Summary, existing.Summary), cmp.Or(in.Body, existing.Body)
	if in.Tags == nil {
		in.Tags = existing.Tags
	}
	target := pageTarget{existing: existing}
	if len(in.Edits) > 0 {
		res, err := textpatch.Apply(existing.Body, in.Edits, textpatch.Options{Syntax: textpatch.SyntaxMarkdown, MaxResultBytes: maxPageBodyLen})
		if err != nil {
			return pageTarget{}, err //nolint:wrapcheck // the caller reads the edit error's code
		}
		in.Body, target.patch = res.Body, &res
	}
	if msg := validatePagePromotion(in); msg != "" {
		return pageTarget{}, errors.New(msg)
	}
	target.page = in
	return target, nil
}

// mayEditPage refuses a page the platform or a vendor owns, and one that has
// moved past the version a caller read. A nil page is a create.
func mayEditPage(page *knowledgepage.Page, base int) error {
	switch {
	case page == nil:
		return nil
	// A builtin page is the platform's own documentation, reconciled from the
	// binary at startup: a promotion onto its slug would be overwritten by the
	// next start, so it is refused here, before the dedup and confirmation
	// gates ask the caller questions about a write that cannot happen. The
	// store refuses the same write (ErrBuiltinReadOnly); this earlier check
	// exists to name the way forward.
	case page.Builtin:
		return fmt.Errorf("slug %q is a built-in platform documentation page and is read-only; "+
			"promote under a different slug (or hide the built-in page in the portal and create your own)", page.Slug)
	case base != 0 && base != page.CurrentVersion:
		return stalePage(textpatch.StaleBaseError(base, page.CurrentVersion))
	}
	return nil
}

// stalePage is a stale-version refusal naming how a page is read again.
func stalePage(e *textpatch.Error) error {
	e.Hint = "Read the page again with fetch, which returns its version, and make the change against that."
	return e
}

// pageByKey is the live page an id, a slug or an mcp:knowledge_page reference
// names, read in the order fetch reads them: by id, then by slug.
func (t *Toolkit) pageByKey(ctx context.Context, key string) (*knowledgepage.Page, error) {
	if ref, err := knowledgepage.ParseEntityRef(key); err == nil && ref.TargetType == knowledgepage.RefTargetKnowledgePage {
		key = ref.RefPageID
	}
	page, err := t.pageWriter.Get(ctx, key)
	if errors.Is(err, knowledgepage.ErrNotFound) {
		page, err = t.pageWriter.GetBySlug(ctx, key)
	}
	if err != nil {
		return nil, fmt.Errorf("reading knowledge page: %w", err)
	}
	if page.DeletedAt != nil {
		return nil, knowledgepage.ErrNotFound
	}
	return page, nil
}

// pageRefID sets a knowledge page reference to the page's id when it names the
// page by its slug (#2917). One that names no page is left for the existence
// check to refuse.
func (t *Toolkit) pageRefID(ctx context.Context, ref *knowledgepage.EntityRef) error {
	if ref.TargetType != knowledgepage.RefTargetKnowledgePage {
		return nil
	}
	page, err := t.pageByKey(ctx, ref.RefPageID)
	switch {
	case errors.Is(err, knowledgepage.ErrNotFound):
		return nil
	case err != nil:
		return err
	}
	ref.RefPageID = page.ID
	return nil
}

// pageErrorResult is a page refusal as a result, an edit's own code kept.
func pageErrorResult(err error) *mcp.CallToolResult {
	if _, ok := errors.AsType[*textpatch.Error](err); ok {
		return patchmcp.ErrorResult(err)
	}
	return toolkit.ErrorResult(err.Error())
}

// pageChangeSummary is the version history's line for a promotion onto a page.
func pageChangeSummary(in pagePromotionInput) string {
	switch len(in.Edits) {
	case 0:
		return "promoted from capture"
	case 1:
		return "1 edit via apply_knowledge"
	}
	return fmt.Sprintf("%d edits via apply_knowledge", len(in.Edits))
}
