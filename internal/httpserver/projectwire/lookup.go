package projectwire

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/script"
)

// maxNamedScripts bounds the scripts a name is looked up among.
const maxNamedScripts = 100

// LookupID names an item by its id from the other forms its kind takes
// (#3002): an automation by its script's id, its reference
// (mcp:script:<id>, or under the deployment's scheme) or its name; a
// resource folder only with its library first, refused naming the forms
// otherwise. Every other kind's item is its id.
func (i *items) LookupID(ctx context.Context, _ project.Actor, kind, item string) (string, error) {
	switch kind {
	case project.KindAutomation:
		return i.automationID(ctx, item)
	case project.KindResourceFolder:
		return item, folderForm(item)
	}
	return item, nil
}

// automationID is the script an automation item names.
func (i *items) automationID(ctx context.Context, item string) (string, error) {
	if id, ok := strings.CutPrefix(refscheme.Canon(item), refscheme.Script); ok {
		return id, nil
	}
	if s, err := i.scripts.GetByID(ctx, item); err == nil && s != nil {
		return item, nil
	}
	if i.scriptList == nil {
		return item, nil
	}
	found, err := i.scriptList.List(ctx, script.ListFilter{Search: item, Limit: maxNamedScripts})
	if err != nil {
		return "", fmt.Errorf("looking up the automation %q: %w", item, err)
	}
	var ids, owners []string
	for _, s := range found {
		if s.Name == item {
			ids, owners = append(ids, s.ID), append(owners, s.OwnerEmail)
		}
	}
	switch len(ids) {
	case 0:
		return item, nil // refused by the open check as any unknown id is
	case 1:
		return ids[0], nil
	}
	slices.Sort(owners)
	return "", &project.RefusedError{Msg: fmt.Sprintf("%d automations are named %q, owned by %s: name it by its id or its %s reference",
		len(ids), item, strings.Join(owners, ", "), refscheme.Display(refscheme.Script+"<id>"))}
}

// folderForm refuses a resource folder named without its library.
func folderForm(item string) error {
	scope, _, _ := strings.Cut(item, "/")
	switch resource.Scope(scope) {
	case resource.ScopeGlobal, resource.ScopePersona, resource.ScopeUser, resource.ScopeProject:
		return nil
	}
	return &project.RefusedError{Msg: fmt.Sprintf("the resource folder %q names no library: write it as global/<path>, "+
		"persona/<name>/<path> or user/<id>/<path>, or pass scope (and scope_id) with the plain path", item)}
}
