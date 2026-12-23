package mcpregister

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
)

const (
	// DocumentPath is where the platform publishes itself as an OAuth client.
	DocumentPath = "/oauth/client-metadata.json"
	// CallbackPath is where every sign-in to a connection comes back to.
	CallbackPath = "/api/v1/admin/oauth/callback"
)

// DocumentURL is the address of the platform's client metadata document, which
// is also its client id where the document is accepted: "" unless baseURL is a
// plain https address, the only kind an authorization server reads one from.
func DocumentURL(baseURL string) string {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	u, err := url.Parse(base)
	if err != nil || u.Scheme != schemeHTTPS || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	return base + DocumentPath
}

// Handler serves the document: the platform's name, its callback and what it
// asks for, and nothing else, to anyone. A deployment with no https address
// has none.
func Handler(name, baseURL string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		id := DocumentURL(baseURL)
		if id == "" {
			httpjson.WriteError(w, http.StatusNotFound, "this deployment has no https address to be identified by")
			return
		}
		base := strings.TrimSuffix(id, DocumentPath)
		doc := metadata(name, base+CallbackPath, authNone)
		doc["client_id"], doc["client_uri"] = id, base
		w.Header().Set("Cache-Control", "public, max-age=3600")
		httpjson.WriteJSON(w, http.StatusOK, doc)
	})
}
