package projecttool

import (
	"context"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// itemForms is the form each kind's item takes (#3002).
const itemForms = "automation: the script's id, its name or its mcp:script:<id> reference; site, application, connection, " +
	"webhook_source: the name; asset, collection, resource, prompt, knowledge_page: the id; resource_folder: the folder with its " +
	"library first (global/<path>, persona/<name>/<path>, user/<id>/<path>), or the plain path with scope and scope_id; dataset: " +
	"the catalog table's mcp:dataset:(kind,connection,path) reference."

// kItem is the item argument's name, in the schema and in each of items.
const kItem = "item"

// pathSep joins a resource folder's library and path.
const pathSep = "/"

// folderScopes are the libraries a resource folder's plain path may be in.
var folderScopes = []string{ //nolint:gochecknoglobals // a fixed list
	string(resource.ScopeGlobal), string(resource.ScopePersona), string(resource.ScopeUser), string(resource.ScopeProject),
}

// linkCommand links or unlinks one item, or with items many.
func linkCommand(ctx context.Context, s *project.Service, a project.Actor, in Input, unlink bool) (any, error) {
	if len(in.Items) == 0 {
		return linkOne(ctx, s, a, in, unlink)
	}
	return linkMany(ctx, s, a, in, unlink)
}

// linkOne links or unlinks the one item kind and item name.
func linkOne(ctx context.Context, s *project.Service, a project.Actor, in Input, unlink bool) (any, error) {
	item, err := folderItem(in.Kind, in.Item, in.Scope, in.ScopeID)
	if err != nil {
		return nil, err
	}
	if unlink {
		err = s.Unlink(ctx, a, in.Project, in.Kind, item)
	} else {
		err = s.Link(ctx, a, in.Project, in.Kind, item)
	}
	if err != nil {
		return nil, err //nolint:wrapcheck // read by Message
	}
	return map[string]any{"ok": true}, nil
}

// linkMany links or unlinks each of items, an item whose form is refused
// skipped with its reason.
func linkMany(ctx context.Context, s *project.Service, a project.Actor, in Input, unlink bool) (any, error) {
	if in.Kind != "" || in.Item != "" || in.Scope != "" || in.ScopeID != "" {
		return nil, &project.RefusedError{Msg: "items replaces kind, item, scope and scope_id: name each item's kind in items"}
	}
	items := make([]project.LinkItem, 0, len(in.Items))
	var refusedForms []project.SkippedItem
	for _, it := range in.Items {
		item, err := folderItem(it.Kind, it.Item, it.Scope, it.ScopeID)
		if err != nil {
			refusedForms = append(refusedForms, project.SkippedItem{Kind: it.Kind, Item: it.Item, Reason: Message(err, in.Project)})
			continue
		}
		items = append(items, project.LinkItem{Kind: it.Kind, Item: item})
	}
	if len(items) == 0 {
		return &project.BulkResult{Requested: len(in.Items), Applied: []project.LinkItem{}, Skipped: refusedForms}, nil
	}
	out, err := s.LinkMany(ctx, a, in.Project, items, unlink)
	if err != nil {
		return nil, err //nolint:wrapcheck // read by Message
	}
	out.Requested = len(in.Items)
	out.Skipped = append(refusedForms, out.Skipped...)
	return out, nil
}

// folderItem is a resource folder's item with the library scope names put
// first; any other kind's item is as written, and a scope on it is refused.
func folderItem(kind, item, scope, scopeID string) (string, error) {
	if scope == "" && scopeID == "" {
		return item, nil
	}
	if kind != project.KindResourceFolder {
		return "", &project.RefusedError{Msg: "scope and scope_id name a resource folder's library; kind is " + kind}
	}
	path := strings.Trim(strings.TrimSpace(item), pathSep)
	if resource.Scope(scope) == resource.ScopeGlobal {
		if scopeID != "" {
			return "", &project.RefusedError{Msg: "scope=global takes no scope_id"}
		}
		return scope + pathSep + path, nil
	}
	if err := resource.ValidateScope(resource.Scope(scope), scopeID); err != nil {
		return "", &project.RefusedError{Msg: "scope and scope_id: " + err.Error()}
	}
	return scope + pathSep + scopeID + pathSep + path, nil
}
