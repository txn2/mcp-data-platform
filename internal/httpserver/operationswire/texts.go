package operationswire

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/admin/textsapi"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// texts mounts the Description and the Agent instructions (#3445, #3446).
func (of parts) texts(mux *http.ServeMux, auth func(http.Handler) http.Handler) {
	p, cfg := of.p, of.p.Config()
	textsapi.Register(mux, auth, &textsapi.Config{
		DB: of.db, Name: cfg.Server.Name, Description: cfg.ServerDescription, Instructions: cfg.ServerAgentInstructions,
		Originals: p.FileDefaults(), Editable: p.ConfigStore() != nil && p.ConfigStore().Mode() == "database", Personas: p.PersonaRegistry().All,
		Tools: func() []string {
			return platform.RegisteredToolNames(p.ToolkitRegistry().AllTools(), p.PlatformTools())
		},
		DescriptionKey: platform.ConfigKeyServerDescription, InstructionsKey: platform.ConfigKeyServerAgentInstructions,
	})
}
