package portal

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// manage_asset actions that file assets into one section of a collection, or
// take them out, without resending the collection's sections (#3017).
const (
	actionAddToCollection      = "add_to_collection"
	actionRemoveFromCollection = "remove_from_collection"
)

// collectionItemActions take asset_ids as the assets they file or take out,
// not as the bulk form of one asset's action.
var collectionItemActions = map[string]bool{actionAddToCollection: true, actionRemoveFromCollection: true}

// maxCollectionAssets bounds the assets one add or remove names.
const maxCollectionAssets = 500

// Reasons an asset is skipped by an add or a remove.
const (
	skipAlreadyInSection = "already in this section"
	skipNotInSection     = "not in this section"
	skipNoAccess         = "not found or no access"
)

// collectionItemsOutput is what an add or a remove did: the section it
// worked on, the assets it applied to and those it skipped, each with why.
type collectionItemsOutput struct {
	CollectionID string         `json:"collection_id"`
	SectionTitle string         `json:"section_title"`
	SectionID    string         `json:"section_id,omitempty"`
	Applied      []string       `json:"applied"`
	Skipped      []skippedAsset `json:"skipped"`
	Message      string         `json:"message"`
}

// skippedAsset is one asset an add or a remove left alone.
type skippedAsset struct {
	AssetID string `json:"asset_id"`
	Reason  string `json:"reason"`
}

// sectionEdit is an add or a remove, as the two share every step but the one
// that changes the section.
type sectionEdit struct {
	verb string
	// apply changes sec for each asset, reporting whether it applied and,
	// when not, why. It is given the asset id after the access check.
	apply func(ctx context.Context, sec *portal.CollectionSection, assetID string) (bool, string)
	// create is whether a missing section is made at the end.
	create bool
}

// applyAll runs the edit on each asset, sorting them into applied and
// skipped with why.
func (edit sectionEdit) applyAll(ctx context.Context, sec *portal.CollectionSection, ids []string) (applied []string, skipped []skippedAsset) {
	applied, skipped = []string{}, []skippedAsset{}
	for _, assetID := range ids {
		if ok, why := edit.apply(ctx, sec, assetID); ok {
			applied = append(applied, assetID)
		} else {
			skipped = append(skipped, skippedAsset{AssetID: assetID, Reason: why})
		}
	}
	return applied, skipped
}

// handleAddToCollection files assets into one section of a collection,
// making the section at the end when the collection has none by that title,
// and leaves every other section and item as it was (#3017).
func (t *Toolkit) handleAddToCollection(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	return t.editSection(ctx, input, sectionEdit{verb: actionAddToCollection, create: true, apply: t.addItem})
}

// handleRemoveFromCollection takes the named assets out of one section.
func (t *Toolkit) handleRemoveFromCollection(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	return t.editSection(ctx, input, sectionEdit{verb: actionRemoveFromCollection, apply: removeItem})
}

// editSection runs an add or a remove: the checks set_sections makes, then
// one write of the collection's sections with only the named section changed.
func (t *Toolkit) editSection(ctx context.Context, input manageAssetInput, edit sectionEdit) (*mcp.CallToolResult, any, error) {
	if refusal := sectionEditRefusal(input, edit.verb); refusal != "" {
		return toolkit.ErrorResult(refusal), nil, nil
	}
	coll, errResult := t.getActiveCollection(ctx, input.CollectionID)
	if errResult != nil {
		return errResult, nil, nil
	}
	if !t.isAdmin(ctx) && !ownsResource(ctx, coll.OwnerID, coll.OwnerEmail) {
		return toolkit.ErrorResult("you can only modify your own collections"), nil, nil
	}
	title := strings.TrimSpace(input.SectionTitle)
	sections, idx, err := sectionNamed(coll.Sections, title, edit.create)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	out := collectionItemsOutput{
		CollectionID: coll.ID, SectionTitle: title, SectionID: sections[idx].ID,
	}
	out.Applied, out.Skipped = edit.applyAll(ctx, &sections[idx], uniqueIDs(input.AssetIDs))
	if len(out.Applied) == 0 {
		out.Message = "Nothing changed: every asset was skipped."
		return toolkit.JSONResultTyped(out)
	}
	if err := portal.ValidateSections(sections); err != nil {
		return toolkit.ErrorResult(fmt.Sprintf(validationMsgFmt, err) + ". Nothing was changed."), nil, nil
	}
	if err := t.collectionStore.SetSections(ctx, coll.ID, sections); err != nil {
		return toolkit.ErrorResult("failed to update the collection: " + err.Error()), nil, nil
	}
	out.Message = fmt.Sprintf("%d applied, %d skipped. The collection's other sections and items are unchanged.",
		len(out.Applied), len(out.Skipped))
	return toolkit.JSONResultTyped(out)
}

// sectionEditRefusal is what an add or a remove is refused for before
// anything is read, or "".
func sectionEditRefusal(input manageAssetInput, verb string) string {
	switch {
	case strings.TrimSpace(input.CollectionID) == "":
		return "collection_id is required for " + verb
	case strings.TrimSpace(input.SectionTitle) == "":
		return "section_title is required for " + verb + ": the title of the section the assets go in or come out of"
	case len(input.AssetIDs) == 0:
		return "asset_ids is required for " + verb + ": the assets to " + strings.TrimSuffix(verb, "_collection")
	case len(input.AssetIDs) > maxCollectionAssets:
		return fmt.Sprintf("asset_ids names %d assets; at most %d at once", len(input.AssetIDs), maxCollectionAssets)
	}
	return ""
}

// sectionNamed is the collection's sections, copied so the edit is not made
// on the record read, and the index of the one titled title. A missing one
// is made at the end when create is set, and refused otherwise.
func sectionNamed(held []portal.CollectionSection, title string, create bool) (sections []portal.CollectionSection, index int, err error) {
	sections = make([]portal.CollectionSection, 0, len(held))
	for _, s := range held {
		s.Items = append([]portal.CollectionItem(nil), s.Items...)
		sections = append(sections, s)
	}
	for i, s := range sections {
		if strings.EqualFold(strings.TrimSpace(s.Title), title) {
			return sections, i, nil
		}
	}
	if !create {
		return nil, 0, fmt.Errorf("the collection has no section titled %q: nothing was changed", title)
	}
	id, err := generateID()
	if err != nil {
		return nil, 0, fmt.Errorf("generating section ID: %w", err)
	}
	index = len(sections)
	return append(sections, portal.CollectionSection{ID: id, Title: title, Items: []portal.CollectionItem{}}), index, nil
}

// addItem adds assetID at the end of sec, unless it is already there or the
// caller could not open it: a collection's share opens every asset it holds,
// so an asset goes in only when the caller could open it themselves, as
// set_sections checks (refuseUnaddable).
func (t *Toolkit) addItem(ctx context.Context, sec *portal.CollectionSection, assetID string) (applied bool, reason string) {
	if indexOfAsset(sec.Items, assetID) >= 0 {
		return false, skipAlreadyInSection
	}
	if _, refused := t.loadReadableAsset(ctx, assetID); refused != nil {
		return false, skipNoAccess
	}
	id, err := generateID()
	if err != nil {
		return false, "could not make the item: " + err.Error()
	}
	sec.Items = append(sec.Items, portal.CollectionItem{ID: id, SectionID: sec.ID, AssetID: assetID})
	return true, ""
}

// removeItem takes assetID out of sec.
func removeItem(_ context.Context, sec *portal.CollectionSection, assetID string) (applied bool, reason string) {
	i := indexOfAsset(sec.Items, assetID)
	if i < 0 {
		return false, skipNotInSection
	}
	sec.Items = append(sec.Items[:i], sec.Items[i+1:]...)
	return true, ""
}

// indexOfAsset is the position of assetID among items, -1 when absent.
func indexOfAsset(items []portal.CollectionItem, assetID string) int {
	for i, it := range items {
		if it.AssetID == assetID {
			return i
		}
	}
	return -1
}

// uniqueIDs is ids trimmed, without blanks or repeats, in the order given.
func uniqueIDs(ids []string) []string {
	seen := make(map[string]bool, len(ids))
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// listedCollection is one collection as list_collections reports it (#3017):
// its sections with how many items each holds, and the items in all, so a
// collection that holds items never reads as empty. The items themselves are
// get_collection's.
type listedCollection struct {
	portal.Collection
	Sections  []listedSection `json:"sections"`
	ItemCount int             `json:"item_count"`
}

// listedSection is one section of a listed collection.
type listedSection struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	ItemCount int    `json:"item_count"`
}

// sectionSummarizer is the store side of a listing's section counts: one
// query for the whole page. The PostgreSQL store implements it; a store that
// does not is read one collection at a time.
type sectionSummarizer interface {
	SectionSummaries(ctx context.Context, ids []string, assetID string) (map[string][]portaldomain.SectionSummary, error)
}

// listedCollections is a page of collections with their section counts.
func (t *Toolkit) listedCollections(ctx context.Context, page []portal.Collection) ([]listedCollection, error) {
	out := make([]listedCollection, 0, len(page))
	summaries, err := t.sectionSummaries(ctx, page)
	if err != nil {
		return nil, err
	}
	for _, c := range page {
		lc := listedCollection{Collection: c, Sections: []listedSection{}}
		for _, s := range summaries[c.ID] {
			lc.Sections = append(lc.Sections, listedSection{ID: s.ID, Title: s.Title, ItemCount: s.ItemCount})
			lc.ItemCount += s.ItemCount
		}
		out = append(out, lc)
	}
	return out, nil
}

// sectionSummaries reads the page's sections with their item counts.
func (t *Toolkit) sectionSummaries(ctx context.Context, page []portal.Collection) (map[string][]portaldomain.SectionSummary, error) {
	ids := make([]string, 0, len(page))
	for _, c := range page {
		ids = append(ids, c.ID)
	}
	if s, ok := t.collectionStore.(sectionSummarizer); ok {
		got, err := s.SectionSummaries(ctx, ids, "")
		if err != nil {
			return nil, fmt.Errorf("reading the collections' sections: %w", err)
		}
		return got, nil
	}
	out := make(map[string][]portaldomain.SectionSummary, len(ids))
	for _, id := range ids {
		c, err := t.collectionStore.Get(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("reading collection %s: %w", id, err)
		}
		for _, s := range c.Sections {
			out[id] = append(out[id], portaldomain.SectionSummary{ID: s.ID, Title: s.Title, ItemCount: len(s.Items)})
		}
	}
	return out, nil
}
