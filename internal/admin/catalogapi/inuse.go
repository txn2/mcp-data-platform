package catalogapi

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// usersOf is the connections that use a catalog.
func (h *handler) usersOf(ctx context.Context, id string) ([]apicatalog.UsingConnection, error) {
	if h.cfg.Connections != nil {
		all, err := h.cfg.Connections(ctx)
		if err != nil {
			return nil, fmt.Errorf("reading the connections: %w", err)
		}
		return all[id], nil
	}
	refs, err := h.cfg.Catalogs.ReferencingConnections(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("reading the connections: %w", err)
	}
	out := make([]apicatalog.UsingConnection, 0, len(refs))
	for _, ref := range refs {
		out = append(out, apicatalog.UsingConnection{Kind: ref.Kind, Name: ref.Name})
	}
	return out, nil
}

// inUse says which connections keep a catalog from being deleted, and what to
// do about each.
func (h *handler) inUse(ctx context.Context, id string, users []apicatalog.UsingConnection) string {
	title := id
	if c, err := h.cfg.Catalogs.GetCatalog(ctx, id); err == nil && c != nil {
		if title = cmp.Or(c.DisplayName, c.Name); c.Version != "" {
			title += ", version " + c.Version
		}
	}
	all := make([]string, 0, len(users))
	var file []string
	for _, u := range users {
		all = append(all, u.Name)
		if u.File {
			file = append(file, u.Name)
		}
	}
	verb, them := "use", "them"
	if len(all) == 1 {
		verb, them = "uses", "it"
	}
	text := fmt.Sprintf("%s %s “%s”. Move %s to another version first, then you can delete it.", listed(all), verb, title, them)
	switch len(file) {
	case 0:
		return text
	case 1:
		return text + " " + file[0] + " is set in the configuration file of the server, so it is changed there."
	}
	return text + " " + listed(file) + " are set in the configuration file of the server, so they are changed there."
}

// listed is names as a sentence has them.
func listed(names []string) string {
	last := len(names) - 1
	if last < 1 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:last], ", ") + " and " + names[last]
}

// keptByPortal refuses a change to a catalog the platform keeps itself, which
// would be lost at the next start.
func (*handler) keptByPortal(w http.ResponseWriter, id string) bool {
	if !apicatalog.BuiltIn(id) {
		return false
	}
	httpjson.WriteError(w, http.StatusConflict, "This catalog belongs to the portal. The portal renews it at every start, so it cannot be changed.")
	return true
}

// copiedKind is where a copied description comes from: nothing renews a copy of
// one the platform keeps itself.
func copiedKind(kind string) string {
	if kind == apicatalog.SourceEmbedded {
		return apicatalog.SourceInline
	}
	return kind
}

// settle ends the change that waits for a decision about a description a person
// has given another text. The text is in use either way.
func (h *handler) settle(r *http.Request, id string, entry apicatalog.SpecEntry) {
	if h.cfg.Settle == nil {
		return
	}
	if err := h.cfg.Settle(r.Context(), id, entry.SpecName, entry.Content, h.cfg.Author(r)); err != nil {
		slog.WarnContext(r.Context(), "ending the change that waits failed", logKeyCatalogID, logsan.SanitizeForLog(id),
			logKeyError, logsan.SanitizeForLog(err.Error()))
	}
}
