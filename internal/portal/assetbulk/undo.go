package assetbulk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/txn2/mcp-data-platform/internal/bulkroute"
	"github.com/txn2/mcp-data-platform/internal/portal/itembulk"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// Undo of a bulk action (#3354): what each asset was before, and the single
// requests that make it so again.

// earlier is what the assets were before an action.
type earlier struct {
	tags   map[string][]string
	status map[string]*portaldomain.AssetStatus
	// linked are the projects an asset was in, by asset and project.
	linked itembulk.Links
}

func notRead(err error) error { return fmt.Errorf("reading the assets: %w", err) }

// read reads what req will change.
func (a *API) read(ctx context.Context, req Request) (*earlier, error) {
	was := &earlier{tags: map[string][]string{}, status: map[string]*portaldomain.AssetStatus{}}
	switch req.Action {
	case ActionAddTags, ActionRemoveTags, ActionSetStatus, ActionClearStatus:
		found, err := a.cfg.Assets.GetByIDs(ctx, req.AssetIDs)
		if err != nil {
			return was, notRead(err)
		}
		for id, asset := range found {
			was.tags[id], was.status[id] = asset.Tags, asset.Status
		}
	case ActionAddToProject:
		var err error
		if was.linked, err = itembulk.LinksOf(ctx, a.cfg.DB, kindAsset, req.AssetIDs, req.ProjectIDs); err != nil {
			return was, notRead(err)
		}
	}
	return was, nil
}

// back is the requests that undo done on an asset, which answered body; none
// when the asset was so already.
func (was *earlier) back(req Request, id string, done bulkroute.Call, body []byte) []bulkroute.Call {
	path := assetsPath + url.PathEscape(id)
	switch req.Action {
	case ActionAddTags, ActionRemoveTags:
		if tags := was.tags[id]; len(Retagged(tags, req.Tags, req.Action == ActionAddTags)) != len(tags) {
			return []bulkroute.Call{{Method: http.MethodPut, Path: path, Body: map[string]any{"tags": append([]string{}, tags...)}}}
		}
	case ActionSetStatus, ActionClearStatus:
		if st := was.status[id]; st != nil {
			return []bulkroute.Call{{Method: http.MethodPut, Path: path + "/status", Body: statusOf(st.Value, st.Note, st.ReplacedBy)}}
		}
		return []bulkroute.Call{{Method: http.MethodDelete, Path: path + "/status"}}
	case ActionAddToProject:
		return was.linked.Unlink(kindAsset, id, req.ProjectIDs, done)
	case ActionAddToCollection:
		var added portaldomain.AppendedItem
		if json.Unmarshal(body, &added) == nil && added.Item.ID != "" {
			return []bulkroute.Call{{Method: http.MethodDelete, Path: done.Path + "/" + url.PathEscape(added.Item.ID)}}
		}
	case ActionShare:
		return itembulk.Unshare(done, body, "/api/v1/portal/shares/")
	}
	return nil
}

// statusOf is the body of a status request.
func statusOf(status, note, replacedBy string) map[string]string {
	return map[string]string{"status": status, "note": note, "replaced_by": replacedBy}
}

// now is the tags and the status of each asset, which an undo compares.
func (a *API) now(ctx context.Context, ids []string) (map[string]string, error) {
	found, err := a.cfg.Assets.GetByIDs(ctx, ids)
	if err != nil {
		return nil, notRead(err)
	}
	out := make(map[string]string, len(found))
	for id, asset := range found {
		status := ""
		if asset.Status != nil {
			status = asset.Status.Value + " " + asset.Status.ReplacedBy + " " + asset.Status.Note
		}
		text, err := json.Marshal([]any{asset.Tags, status})
		if err != nil {
			return nil, notRead(err)
		}
		out[id] = string(text)
	}
	return out, nil
}
