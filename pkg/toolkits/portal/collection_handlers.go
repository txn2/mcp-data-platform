package portal

import (
	"cmp"
	"context"
	"errors"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// collectionDeletedMsg is returned when an operation targets a soft-deleted collection.
const collectionDeletedMsg = "collection has been deleted"

// validationMsgFmt formats a validation error for MCP error responses.
const validationMsgFmt = "validation: %s"

// getActiveCollection fetches a collection and rejects soft-deleted ones.
func (t *Toolkit) getActiveCollection(ctx context.Context, id string) (*portal.Collection, *mcp.CallToolResult) {
	coll, err := t.collectionStore.Get(ctx, id)
	if err != nil {
		return nil, middleware.NotFoundResult("collection not found: "+err.Error(),
			"Verify the collection_id; call manage_asset action=list_collections to see your collections.")
	}
	if coll.DeletedAt != nil {
		return nil, toolkit.ErrorResult(collectionDeletedMsg)
	}
	return coll, nil
}

func (t *Toolkit) handleCreateCollection(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if err := portal.ValidateCollectionName(input.Name); err != nil {
		return toolkit.ErrorResult(fmt.Sprintf(validationMsgFmt, err)), nil, nil
	}
	if err := portal.ValidateCollectionDescription(input.Description); err != nil {
		return toolkit.ErrorResult(fmt.Sprintf(validationMsgFmt, err)), nil, nil
	}

	// Sections are read and checked before the collection exists, so a
	// refused item leaves no empty collection behind.
	var sections []portal.CollectionSection
	if len(input.Sections) > 0 {
		var err error
		if sections, err = convertSections(input.Sections); err != nil {
			return toolkit.ErrorResult(fmt.Sprintf(validationMsgFmt, err)), nil, nil
		}
		if refused := t.refuseUnaddable(ctx, nil, sections); refused != nil {
			return refused, nil, nil
		}
	}

	ownerID := resolveOwnerID(ctx)
	ownerEmail := resolveOwnerEmail(ctx)

	collID, err := generateID()
	if err != nil {
		return toolkit.ErrorResult("internal error generating collection ID"), nil, nil
	}

	coll := portal.Collection{
		ID:          collID,
		OwnerID:     ownerID,
		OwnerEmail:  ownerEmail,
		Name:        input.Name,
		Description: input.Description,
	}

	if err := t.collectionStore.Insert(ctx, coll); err != nil {
		return toolkit.ErrorResult("failed to create collection: " + err.Error()), nil, nil
	}

	if len(sections) > 0 {
		if err := t.collectionStore.SetSections(ctx, collID, sections); err != nil {
			// Include collection_id so the agent can retry set_sections on the orphaned collection.
			return toolkit.ErrorResult(fmt.Sprintf(
				"collection %s created but failed to set sections: %s", collID, err.Error(),
			)), nil, nil
		}
	}

	result := map[string]any{
		fieldCollectionID: collID,
		fieldMessage:      "Collection created successfully.",
	}
	if t.baseURL != "" {
		result["portal_url"] = t.baseURL + "/portal/collections/" + collID
	}
	return toolkit.JSONResultTyped(result)
}

func (t *Toolkit) handleListCollections(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	ownerID, producer := collectionScope(ctx)
	if ownerID == "" && !producer.Named() {
		return middleware.UnauthorizedResult(
			"a user identity is required to list collections",
			"Authenticate so the listing can be scoped to your collections. "+
				"This is an identity problem, not a platform outage.",
		), nil, nil
	}

	filter := portal.CollectionFilter{
		OwnerID:    ownerID,
		ProducedBy: producer,
		Search:     input.Search,
		Limit:      input.Limit,
		Offset:     input.Offset,
	}
	ids, narrows, err := input.IDs(ctx, linkfilter.KindCollection)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}
	if narrows {
		filter.IDs = ids
	}
	collections, total, err := t.collectionStore.List(ctx, filter)
	if err != nil {
		return toolkit.ErrorResult("failed to list collections: " + err.Error()), nil, nil
	}

	// Each collection carries its sections with their item counts, so one
	// holding items never reads as empty (#3017).
	listed, err := t.listedCollections(ctx, collections)
	if err != nil {
		return toolkit.ErrorResult("failed to list collections: " + err.Error()), nil, nil
	}

	return toolkit.JSONResultTyped(map[string]any{
		"collections": listed,
		fieldTotal:    total,
	})
}

// handleGetCollection answers a collection to a caller who can open it, by the
// rule a share of it is read by.
func (t *Toolkit) handleGetCollection(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.CollectionID == "" {
		return toolkit.ErrorResult("collection_id is required for get_collection action"), nil, nil
	}
	coll, denial := t.readableCollection(ctx, input.CollectionID)
	if denial != nil {
		return denial, nil, nil
	}
	if coll.DeletedAt != nil {
		return toolkit.ErrorResult(collectionDeletedMsg), nil, nil
	}
	return toolkit.JSONResultTyped(collectionWithAttributes(ctx, coll))
}

// collectionView is a collection with its attributes as the caller sees them
// (#3157).
type collectionView struct {
	*portal.Collection
	Attributes linkfilter.Held `json:"attributes"`
}

func collectionWithAttributes(ctx context.Context, coll *portal.Collection) collectionView {
	return collectionView{Collection: coll, Attributes: linkfilter.HeldBy(ctx, linkfilter.KindCollection, coll.ID)}
}

func (t *Toolkit) handleUpdateCollection(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.CollectionID == "" {
		return toolkit.ErrorResult("collection_id is required for update_collection action"), nil, nil
	}

	coll, errResult := t.getActiveCollection(ctx, input.CollectionID)
	if errResult != nil {
		return errResult, nil, nil
	}

	if !t.isAdmin(ctx) && !ownsResource(ctx, coll.OwnerID, coll.OwnerEmail) {
		return toolkit.ErrorResult("you can only update your own collections"), nil, nil
	}

	name, desc := cmp.Or(input.Name, coll.Name), cmp.Or(input.Description, coll.Description)
	if err := errors.Join(portal.ValidateCollectionName(name), portal.ValidateCollectionDescription(desc)); err != nil {
		return toolkit.ErrorResult(fmt.Sprintf(validationMsgFmt, err)), nil, nil
	}
	writeAttributes, err := input.PlanAttributes(ctx, linkfilter.KindCollection, coll.ID)
	if err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}

	if err := t.collectionStore.Update(ctx, input.CollectionID, name, desc); err != nil {
		return toolkit.ErrorResult("failed to update collection: " + err.Error()), nil, nil
	}
	if err := writeAttributes(ctx); err != nil {
		return toolkit.ErrorResult(err.Error()), nil, nil
	}

	updated, err := t.collectionStore.Get(ctx, input.CollectionID)
	if err != nil {
		return toolkit.ErrorResult("updated but failed to retrieve collection: " + err.Error()), nil, nil
	}

	return toolkit.JSONResultTyped(collectionWithAttributes(ctx, updated))
}

func (t *Toolkit) handleDeleteCollection(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.CollectionID == "" {
		return toolkit.ErrorResult("collection_id is required for delete_collection action"), nil, nil
	}
	if trashed := (manageAssetInput{CollectionID: input.CollectionID}); input.Permanent && t.deletedItem(ctx, trashed).found {
		return t.deleteTrashed(ctx, trashed)
	}

	coll, errResult := t.getActiveCollection(ctx, input.CollectionID)
	if errResult != nil {
		return errResult, nil, nil
	}

	if !t.isAdmin(ctx) && !ownsResource(ctx, coll.OwnerID, coll.OwnerEmail) {
		return toolkit.ErrorResult("you can only delete your own collections"), nil, nil
	}
	if input.Permanent && t.purger == nil {
		return toolkit.ErrorResult(noPurger), nil, nil
	}

	if err := t.collectionStore.SoftDelete(ctx, input.CollectionID); err != nil {
		return toolkit.ErrorResult("failed to delete collection: " + err.Error()), nil, nil
	}

	return t.deleted(ctx, library.KindCollection, input.CollectionID, input.Permanent)
}

func (t *Toolkit) handleSetSections(ctx context.Context, input manageAssetInput) (*mcp.CallToolResult, any, error) {
	if input.CollectionID == "" {
		return toolkit.ErrorResult("collection_id is required for set_sections action"), nil, nil
	}

	coll, errResult := t.getActiveCollection(ctx, input.CollectionID)
	if errResult != nil {
		return errResult, nil, nil
	}

	if !t.isAdmin(ctx) && !ownsResource(ctx, coll.OwnerID, coll.OwnerEmail) {
		return toolkit.ErrorResult("you can only modify your own collections"), nil, nil
	}

	sections, err := convertSections(input.Sections)
	if err != nil {
		return toolkit.ErrorResult(fmt.Sprintf(validationMsgFmt, err)), nil, nil
	}
	if refused := t.refuseUnaddable(ctx, coll, sections); refused != nil {
		return refused, nil, nil
	}

	if err := t.collectionStore.SetSections(ctx, input.CollectionID, sections); err != nil {
		return toolkit.ErrorResult("failed to set sections: " + err.Error()), nil, nil
	}

	updated, err := t.collectionStore.Get(ctx, input.CollectionID)
	if err != nil {
		return toolkit.ErrorResult("sections updated but failed to retrieve collection: " + err.Error()), nil, nil
	}

	return toolkit.JSONResultTyped(updated)
}

// refuseUnaddable answers the refusal for the first asset sections adds to
// existing (nil for a new collection) that the caller cannot read, or nil when
// every one is readable. A collection's share opens every asset it holds, so
// an asset goes in only when the caller could open it themselves; the items
// already in the collection stay without a check.
func (t *Toolkit) refuseUnaddable(ctx context.Context, existing *portal.Collection, sections []portal.CollectionSection) *mcp.CallToolResult {
	for _, assetID := range portaldomain.AddedAssets(existing, sections) {
		if _, refused := t.loadReadableAsset(ctx, assetID); refused != nil {
			return refused
		}
	}
	return nil
}

// convertSections transforms MCP input sections into portal CollectionSection
// values with generated IDs, validating each section and item.
func convertSections(inputs []sectionInput) ([]portal.CollectionSection, error) {
	sections := make([]portal.CollectionSection, len(inputs))
	for i, s := range inputs {
		items := make([]portal.CollectionItem, len(s.Items))
		for j, item := range s.Items {
			if item.AssetID == "" {
				return nil, fmt.Errorf("section %d, item %d: asset_id is required", i, j)
			}
			itemID, err := generateID()
			if err != nil {
				return nil, fmt.Errorf("generating item ID: %w", err)
			}
			items[j] = portal.CollectionItem{ID: itemID, AssetID: item.AssetID}
		}
		secID, err := generateID()
		if err != nil {
			return nil, fmt.Errorf("generating section ID: %w", err)
		}
		sections[i] = portal.CollectionSection{
			ID:          secID,
			Title:       s.Title,
			Description: s.Description,
			Items:       items,
		}
	}
	if err := portal.ValidateSections(sections); err != nil {
		return nil, fmt.Errorf("validating sections: %w", err)
	}
	return sections, nil
}

// collectionScope is what a collection ENUMERATION is limited to: for a person
// the owner id every row they created records, and for a managed-script run the
// producer that created them. Exactly one of the two is returned; a caller for
// whom neither names anything is refused by the handler rather than passed to
// the store.
//
// A run's collections carry the principal script:<name> as their owner id
// (handleCreateCollection), and a script name is unique only within its owner,
// so scoping on it hands a run of one person's daily-sales the collections
// another person's daily-sales created (#1579). The producer id recorded beside
// the row is the script's own uuid, which is unique and survives both a rename
// and a transfer -- unlike the owner columns, which nothing rewrites after the
// insert. It is the same judgment callerAssetScope makes for assets, on the
// same relation, and it reads the same signal: a caller is unattended when it
// carries an address it acts for, not when the request is tagged as a script
// run -- a DRAFT run carries that tag and is a person.
func collectionScope(ctx context.Context) (ownerID string, producer portaldomain.ContentProducer) {
	pc := middleware.GetPlatformContext(ctx)
	if pc != nil && pc.OnBehalfOfEmail != "" {
		return "", callerProducer(ctx)
	}
	return resolveOwnerID(ctx), portaldomain.ContentProducer{}
}
