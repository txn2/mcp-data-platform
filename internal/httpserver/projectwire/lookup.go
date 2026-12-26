package projectwire

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/libscope"
	"github.com/txn2/mcp-data-platform/internal/project"
	"github.com/txn2/mcp-data-platform/internal/project/linkfilter"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/persona"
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
	if libscope.Known(scope) {
		return nil
	}
	return &project.RefusedError{Msg: fmt.Sprintf("the resource folder %q names no library: write it as global/<path>, "+
		"persona/<name>/<path>, project/<id>/<path> or user/<id>/<path>, or pass scope (and scope_id) with the plain path", item)}
}

// rowsAtOnce is how many items one read of the projects and the attributes of
// a list's rows names.
const rowsAtOnce = 500

// rowsOf reads the projects and attributes a list's rows carry (#3584), by the
// rules each item's own page applies: a project the caller is not on and an
// attribute the caller does not read are left out.
func rowsOf(svc *project.Service, reg *persona.Registry, isAdmin func([]string) bool) linkfilter.ByRow {
	return func(ctx context.Context, kind string, ids []string) (map[string]linkfilter.Row, error) {
		out := map[string]linkfilter.Row{}
		a, ok := actorOf(ctx, reg, isAdmin)
		if !ok {
			return out, nil
		}
		for chunk := range slices.Chunk(ids, rowsAtOnce) {
			rows, err := readRows(ctx, svc, a, kind, chunk)
			if err != nil {
				return nil, err
			}
			maps.Copy(out, rows)
		}
		return out, nil
	}
}

func readRows(ctx context.Context, svc *project.Service, a project.Actor, kind string, ids []string) (map[string]linkfilter.Row, error) {
	var projects map[string][]project.Ref
	groups := map[string][]attribute.GroupView{}
	g, gctx := errgroup.WithContext(project.WithReadMemo(ctx))
	g.Go(func() (err error) {
		if projects, err = svc.ItemsProjects(gctx, a, kind, ids); err != nil {
			return fmt.Errorf("reading the projects of a list: %w", err)
		}
		return nil
	})
	if svc.Attributes != nil {
		g.Go(func() (err error) {
			if groups, err = svc.Attributes.Views(gctx, attribute.Who(a), kind, ids); err != nil {
				return fmt.Errorf("reading the attributes of a list: %w", err)
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("reading the rows of a list: %w", err)
	}
	out := map[string]linkfilter.Row{}
	for _, id := range ids {
		out[id] = linkfilter.Row{Projects: projects[id], Attributes: linkfilter.RowAttributes(groups[id])}
	}
	return out, nil
}
