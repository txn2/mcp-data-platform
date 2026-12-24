package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"

	"github.com/txn2/mcp-data-platform/internal/admin/personaaccess"
	"github.com/txn2/mcp-data-platform/internal/admin/personarules"
	"github.com/txn2/mcp-data-platform/internal/configlog"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/configwarn"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/platform/personastore"
)

// personaSummary is a lightweight persona representation for list responses.
//
// Roles is declared []string and ships as a JSON array, NEVER null. The
// UI iterates p.roles directly (RolesPage, PersonasPanel) so a wire-level
// null crashes the persona list. MarshalJSON enforces this invariant.
type personaSummary struct {
	Name        string   `json:"name" example:"data-engineer"`
	DisplayName string   `json:"display_name" example:"Data Engineer"`
	Description string   `json:"description,omitempty" example:"ETL pipeline development and schema management"`
	Roles       []string `json:"roles" example:"data_engineer"`
	ToolCount   int      `json:"tool_count" example:"19"`
	Source      string   `json:"source,omitempty" example:"file"` // "file", "database", or "both"
	// External marks a persona for people outside the organization (#2092).
	External bool `json:"external,omitempty" example:"false"`
}

// MarshalJSON enforces the non-nil wire invariant for Roles.
func (p personaSummary) MarshalJSON() ([]byte, error) {
	type alias personaSummary
	v := alias(p)
	if v.Roles == nil {
		v.Roles = []string{}
	}
	return json.Marshal(v) //nolint:wrapcheck // value struct of basic types cannot fail to marshal
}

// personaContextDetail holds context override fields nested under "context" in JSON.
type personaContextDetail struct {
	DescriptionPrefix         string `json:"description_prefix,omitempty" example:"This user is a data engineer responsible for ETL pipelines."`
	DescriptionOverride       string `json:"description_override,omitempty"`
	AgentInstructionsSuffix   string `json:"agent_instructions_suffix,omitempty" example:"Focus on schema details, data lineage, and query optimization."`
	AgentInstructionsOverride string `json:"agent_instructions_override,omitempty"`
}

// personaDetail includes resolved tool lists.
//
// Roles, AllowTools, DenyTools, and Tools ship as JSON arrays, NEVER
// null. The PersonaEditor UI accesses .length / .filter on these
// directly. AllowConnections / DenyConnections have omitempty so they
// are absent when nil rather than null. MarshalJSON enforces the
// non-nil invariant for the required arrays.
type personaDetail struct {
	Name             string                `json:"name" example:"data-engineer"`
	DisplayName      string                `json:"display_name" example:"Data Engineer"`
	Description      string                `json:"description,omitempty" example:"ETL pipeline development and schema management"`
	Roles            []string              `json:"roles" example:"data_engineer"`
	Priority         int                   `json:"priority" example:"10"`
	AllowTools       []string              `json:"allow_tools" example:"trino_*,search,fetch,s3_*"`
	DenyTools        []string              `json:"deny_tools" example:"trino_execute"`
	AllowConnections []string              `json:"allow_connections,omitempty"`
	DenyConnections  []string              `json:"deny_connections,omitempty"`
	Tools            []string              `json:"tools" example:"trino_query,trino_describe_table,search"`
	Context          *personaContextDetail `json:"context,omitempty"`
	Source           string                `json:"source,omitempty" example:"file"` // "file", "database", or "both"
	// APIRoutes are the persona's per-(connection, method, path) rules for
	// api-kind connections. Ships as a JSON array, NEVER null: the persona
	// editor's API-endpoint scope maps over it directly.
	APIRoutes []persona.APIRouteRule `json:"api_routes"`
	// ServiceAccount marks the persona an automated caller signs in under:
	// its calls are audited but not added to the call catalog (#1980).
	ServiceAccount bool `json:"service_account" example:"false"`
	// Portal is the persona's portal block, every area resolved (#2225), as
	// stored: an external persona's limits are not applied, so the editor
	// saves back what the administrator chose (#2257).
	Portal persona.PortalAccess `json:"portal"`
	// EffectivePortal is what the persona's people may do in the portal,
	// with the limits External sets applied.
	EffectivePortal persona.PortalAccess `json:"effective_portal"`
	// CappedByExternal names the areas External lowered from Portal.
	CappedByExternal []string `json:"capped_by_external"`
	// External marks the persona for people outside the organization, whose
	// accounts the platform creates (#2092).
	External bool `json:"external" example:"false"`
	// AllowSharing lets the persona's people share what they own, with a
	// person or to a channel (#2241). True unless the persona was denied it.
	AllowSharing bool `json:"allow_sharing" example:"true"`
	// MessagePeople lets the persona's people send messages and reports to
	// other users by name, from the assistant or an automation (#3044).
	MessagePeople bool `json:"message_people" example:"false"`
}

// MarshalJSON enforces the non-nil wire invariant for the required arrays.
func (p personaDetail) MarshalJSON() ([]byte, error) {
	type alias personaDetail
	v := alias(p)
	if v.Roles == nil {
		v.Roles = []string{}
	}
	if v.AllowTools == nil {
		v.AllowTools = []string{}
	}
	if v.DenyTools == nil {
		v.DenyTools = []string{}
	}
	if v.Tools == nil {
		v.Tools = []string{}
	}
	if v.APIRoutes == nil {
		v.APIRoutes = []persona.APIRouteRule{}
	}
	if v.CappedByExternal == nil {
		v.CappedByExternal = []string{}
	}
	return json.Marshal(v) //nolint:wrapcheck // value struct of basic types cannot fail to marshal
}

// personaCreateRequest is the request body for creating/updating a persona.
type personaCreateRequest struct {
	Name                      string   `json:"name" example:"viewer"`
	DisplayName               string   `json:"display_name" example:"Data Viewer"`
	Description               string   `json:"description,omitempty" example:"Read-only access to the catalog"`
	Roles                     []string `json:"roles" example:"viewer"`
	AllowTools                []string `json:"allow_tools" example:"search,fetch"`
	DenyTools                 []string `json:"deny_tools,omitempty"`
	AllowConnections          []string `json:"allow_connections,omitempty"`
	DenyConnections           []string `json:"deny_connections,omitempty"`
	Priority                  int      `json:"priority,omitempty" example:"0"`
	DescriptionPrefix         string   `json:"description_prefix,omitempty"`
	DescriptionOverride       string   `json:"description_override,omitempty"`
	AgentInstructionsSuffix   string   `json:"agent_instructions_suffix,omitempty"`
	AgentInstructionsOverride string   `json:"agent_instructions_override,omitempty"`
	// APIRoutes replaces the persona's API route rules wholesale. Absent
	// leaves the persona with none, which is the same "no rule touches this
	// connection" state a persona that never had any is in.
	APIRoutes []persona.APIRouteRule `json:"api_routes,omitempty"`
	// ServiceAccount marks the persona an automated caller signs in under.
	// Saving it true removes the call records the persona already wrote on a
	// sweep started at once. Absent is false.
	ServiceAccount bool `json:"service_account,omitempty" example:"false"`
	// Portal is what the persona's people may do in the portal, one setting
	// per area (#2225); an administrator has every area. Absent, and any
	// field left out, resolves to what the persona's tools reached before the
	// setting existed.
	Portal *persona.PortalAccess `json:"portal,omitempty"`
	// External marks the persona for people outside the organization: no
	// MCP tool, only what is shared with its people, no sharing, keys or
	// people directory (#2092). Absent is false.
	External bool `json:"external,omitempty" example:"false"`
	// AllowSharing lets the persona's people share what they own: an asset,
	// collection or prompt with a person, and an asset to a notification
	// channel; an administrator always can. Absent is true, which allows it.
	AllowSharing *bool `json:"allow_sharing,omitempty" example:"true"`
	// MessagePeople lets the persona's people send messages and reports to
	// other users by name, from the assistant or an automation; an
	// administrator always can, an external persona never can. Absent is
	// false, which refuses it (#3044).
	MessagePeople bool `json:"message_people,omitempty" example:"false"`
}

// personaListResponse wraps a list of personas.
type personaListResponse struct {
	Personas []personaSummary `json:"personas"`
	Total    int              `json:"total" example:"6"`
}

// listPersonas handles GET /api/v1/admin/personas.
//
// @Summary      List personas
// @Description  Returns all configured personas with tool counts.
// @Tags         Personas
// @Produce      json
// @Success      200  {object}  personaListResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas [get]
func (h *Handler) listPersonas(w http.ResponseWriter, _ *http.Request) {
	all := h.deps.PersonaRegistry.All()
	summaries := make([]personaSummary, 0, len(all))

	for _, p := range all {
		summaries = append(summaries, personaSummary{
			Name:        p.Name,
			DisplayName: p.DisplayName,
			Description: p.Description,
			Roles:       p.Roles,
			ToolCount:   len(h.allowedTools(p)),
			Source:      p.Source,
			External:    p.External,
		})
	}

	sort.Slice(summaries, func(i, j int) bool { return summaries[i].Name < summaries[j].Name })
	writeJSON(w, http.StatusOK, personaListResponse{Personas: summaries, Total: len(summaries)})
}

// getPersona handles GET /api/v1/admin/personas/{name}.
//
// @Summary      Get persona
// @Description  Returns a single persona with resolved tool list.
// @Tags         Personas
// @Produce      json
// @Param        name  path  string  true  "Persona name"
// @Success      200  {object}  personaDetail
// @Failure      404  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name} [get]
func (h *Handler) getPersona(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	p, ok := h.storedPersona(r, name)
	if !ok {
		p, ok = h.deps.PersonaRegistry.Get(name)
	}
	if !ok {
		writeError(w, http.StatusNotFound, "persona not found")
		return
	}

	writeJSON(w, http.StatusOK, toPersonaDetail(p, h.resolveTools(p)))
}

// storedPersona reads a persona from the store when there is one. A save
// writes the store before it returns and reaches other replicas' registries
// a moment later, so a read through another replica straight after a save
// answered with the persona as it was (#2218). A store that cannot answer, or
// holds no such persona (one defined only in the file), leaves the registry
// to answer.
func (h *Handler) storedPersona(r *http.Request, name string) (*persona.Persona, bool) {
	if h.deps.PersonaStore == nil {
		return nil, false
	}
	def, err := h.deps.PersonaStore.Get(r.Context(), name)
	if err != nil || def == nil {
		return nil, false
	}
	p := def.ToPersona()
	p.Source = platform.SourceDatabase
	if h.deps.FilePersonaNames[name] {
		p.Source = platform.SourceBoth
	}
	return p, true
}

// createPersona handles POST /api/v1/admin/personas.
//
// @Summary      Create persona
// @Description  Creates a new persona. Only available in database config mode.
// @Tags         Personas
// @Accept       json
// @Produce      json
// @Param        body  body  personaCreateRequest  true  "Persona definition"
// @Success      201  {object}  personaDetail
// @Failure      400  {object}  problemDetail
// @Failure      409  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas [post]
func (h *Handler) createPersona(w http.ResponseWriter, r *http.Request) {
	var req personaCreateRequest
	if err := decodeStrict(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "name is required")
		return
	}
	if req.DisplayName == "" {
		writeError(w, http.StatusBadRequest, "display_name is required")
		return
	}

	// Check for existing persona with same name
	if _, exists := h.deps.PersonaRegistry.Get(req.Name); exists {
		writeError(w, http.StatusConflict, "persona already exists")
		return
	}

	p := buildPersonaFromRequest(req)
	p.Source = platform.SourceDatabase
	// The registry validates these rules too, but it runs AFTER the store
	// write below — a rule Register would refuse would already be persisted.
	if err := personarules.Validate(p, h.adminPersonaName()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.savePersona(r, p); err != nil {
		slog.Warn(msgPersonaNotPersisted, logKeyName, logsan.SanitizeForLog(p.Name), logKeyError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusInternalServerError, msgPersonaNotPersisted)
		return
	}
	h.warnIncoherentPersona(p)
	if h.deps.ReloadNotifier != nil {
		h.deps.ReloadNotifier.PublishPersonaReload()
	}
	h.sweepServiceAccountCalls(p)

	writeJSON(w, http.StatusCreated, toPersonaDetail(p, h.resolveTools(p)))
}

// updatePersona handles PUT /api/v1/admin/personas/{name}.
//
// @Summary      Update persona
// @Description  Updates an existing persona. Only available in database config mode.
// @Tags         Personas
// @Accept       json
// @Produce      json
// @Param        name  path  string                true  "Persona name"
// @Param        body  body  personaCreateRequest  true  "Persona definition"
// @Success      200  {object}  personaDetail
// @Failure      400  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name} [put]
func (h *Handler) updatePersona(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req personaCreateRequest
	if err := decodeStrict(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if req.DisplayName == "" {
		writeError(w, http.StatusBadRequest, "display_name is required")
		return
	}

	// Override name from path
	req.Name = name
	p := buildPersonaFromRequest(req)
	if h.deps.FilePersonaNames[name] {
		p.Source = platform.SourceBoth
	} else {
		p.Source = platform.SourceDatabase
	}
	if err := personarules.Validate(p, h.adminPersonaName()); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.savePersona(r, p); err != nil {
		slog.Warn(msgPersonaNotPersisted, logKeyName, logsan.SanitizeForLog(p.Name), logKeyError, logsan.SanitizeForLog(err.Error()))
		writeError(w, http.StatusInternalServerError, msgPersonaNotPersisted)
		return
	}
	h.warnIncoherentPersona(p)
	if h.deps.ReloadNotifier != nil {
		h.deps.ReloadNotifier.PublishPersonaReload()
	}
	h.sweepServiceAccountCalls(p)

	writeJSON(w, http.StatusOK, toPersonaDetail(p, h.resolveTools(p)))
}

// deletePersona handles DELETE /api/v1/admin/personas/{name}.
//
// @Summary      Delete persona
// @Description  Deletes a persona. Only available in database config mode. Cannot delete the admin persona. While stored secrets, script grants or versions, prompts, shares, webhook sources, external accounts or API keys still name the persona, answers 409 listing them unless confirm=true: a persona created later under the name would inherit them (#2257).
// @Tags         Personas
// @Produce      json
// @Param        name     path   string  true   "Persona name"
// @Param        confirm  query  bool    false  "Delete although other objects still name the persona"
// @Success      200  {object}  statusResponse
// @Failure      404  {object}  problemDetail
// @Failure      409  {object}  personaDeleteConflict
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name} [delete]
func (h *Handler) deletePersona(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	// Block deletion of the admin persona.
	if name == h.adminPersonaName() && name != "" {
		writeError(w, http.StatusConflict, "cannot delete the admin persona")
		return
	}

	// Block deletion of file-only personas — they would reappear on restart.
	if h.isFileOnlyPersona(name) {
		writeError(w, http.StatusConflict,
			"this persona is defined in the config file and cannot be deleted via the admin API")
		return
	}

	if refs, ok := h.unconfirmedReferences(r, name); ok {
		const detail = "other objects still name this persona; delete with confirm=true to leave them"
		writeJSON(w, http.StatusConflict, personaDeleteConflict{problemDetail{"about:blank", http.StatusText(http.StatusConflict), http.StatusConflict, detail}, refs})
		return
	}

	switch err := h.removePersona(r, name); {
	case errors.Is(err, personastore.ErrNotFound):
		writeError(w, http.StatusNotFound, "persona not found")
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "failed to delete persona from database")
		return
	}
	if h.deps.ReloadNotifier != nil {
		h.deps.ReloadNotifier.PublishPersonaReload()
	}

	writeJSON(w, http.StatusOK, statusResponse{Status: statusDeleted})
}

// msgPersonaNotPersisted is what a failed persona save logs and answers.
const msgPersonaNotPersisted = "failed to persist persona"

// holdPersonaStore keeps a reload of the personas from running between this
// handler's store write and its registry change (persona.Registry.HoldStore).
func (h *Handler) holdPersonaStore() (release func()) {
	if reg, ok := h.deps.PersonaRegistry.(interface{ HoldStore() func() }); ok {
		return reg.HoldStore()
	}
	return func() {}
}

// savePersona stores p and then registers it: a persona that cannot be stored
// is not served.
func (h *Handler) savePersona(r *http.Request, p *persona.Persona) error {
	release := h.holdPersonaStore()
	defer release()
	if h.deps.PersonaStore != nil {
		if err := h.deps.PersonaStore.Set(r.Context(), personastore.DefinitionFromPersona(p, extractAuthor(r))); err != nil {
			return fmt.Errorf("storing the persona: %w", err)
		}
	}
	if err := h.deps.PersonaRegistry.Register(p); err != nil {
		return fmt.Errorf("registering the persona: %w", err)
	}
	return nil
}

// removePersona deletes the persona from the store and this replica's
// registry, where the file's definition, if there is one, serves again. It
// returns personastore.ErrNotFound when there was none to delete. The stored
// row decides that, not what this replica has loaded: another replica may have
// created it a moment ago, or deleted it and not been heard yet. Only a
// deployment with no store has nothing else to ask.
func (h *Handler) removePersona(r *http.Request, name string) error {
	release := h.holdPersonaStore()
	defer release()
	err := h.deletePersonaFromStore(r, name)
	if err != nil && !errors.Is(err, personastore.ErrNotFound) {
		return err
	}
	unregistered := h.deps.PersonaRegistry.Unregister(name)
	if err == nil && h.deps.PersonaStore == nil && unregistered != nil {
		err = personastore.ErrNotFound
	}
	if err == nil && h.deps.FilePersonaNames[name] {
		h.revertToFilePersona(name)
	}
	return err
}

// personaDeleteConflict is the 409 a delete answers while other objects
// still name the persona.
type personaDeleteConflict struct {
	problemDetail
	References personaaccess.References `json:"references"`
}

// unconfirmedReferences are the references naming the persona when the
// delete was not confirmed and there are any. References that cannot be read
// do not hold the delete up.
func (h *Handler) unconfirmedReferences(r *http.Request, name string) (personaaccess.References, bool) {
	if h.deps.PersonaReferences == nil || r.URL.Query().Get("confirm") == queryTrue {
		return personaaccess.References{}, false
	}
	refs, err := h.deps.PersonaReferences(r.Context(), name)
	return refs, err == nil && !refs.Empty()
}

// adminPersonaName is the configured administrator persona, "" without a configuration.
func (h *Handler) adminPersonaName() string {
	if h.deps.Config == nil {
		return ""
	}
	return h.deps.Config.Admin.Persona
}

// isFileOnlyPersona returns true if the persona exists in the file config
// and has not been overridden by a database entry.
func (h *Handler) isFileOnlyPersona(name string) bool {
	if !h.deps.FilePersonaNames[name] {
		return false
	}
	existing, _ := h.deps.PersonaRegistry.Get(name)
	return existing != nil && existing.Source == platform.SourceFile
}

// deletePersonaFromStore removes a persona from the database store.
// Returns nil if no store is configured or if the persona has a file fallback
// and the DB entry was already absent; an absent row otherwise comes back as
// personastore.ErrNotFound, which the caller answers rather than logs.
func (h *Handler) deletePersonaFromStore(r *http.Request, name string) error {
	if h.deps.PersonaStore == nil {
		return nil
	}
	err := h.deps.PersonaStore.Delete(configlog.WithAuthor(r.Context(), extractAuthor(r)), name)
	if err == nil {
		return nil
	}
	// Tolerate "not found" when a file fallback exists — the DB entry
	// may have already been removed or never existed.
	if errors.Is(err, personastore.ErrNotFound) {
		if h.deps.FilePersonaNames[name] {
			return nil
		}
		return fmt.Errorf("deleting persona %q: %w", name, err)
	}
	slog.Warn("failed to delete persona from database", logKeyName, logsan.SanitizeForLog(name), logKeyError, err) // #nosec G706 -- name is sanitized
	return fmt.Errorf("deleting persona %q: %w", name, err)
}

// revertToFilePersona re-registers the file-based version of a persona after
// its database override has been deleted.
func (h *Handler) revertToFilePersona(name string) {
	if h.deps.Config == nil {
		return
	}
	def, ok := h.deps.Config.Personas.Definitions[name]
	if !ok {
		return
	}
	// PersonaDef.ToPersona is the one construction of a file persona, shared
	// with the platform's own startup load. Rebuilding the struct here is what
	// let a revert silently drop whatever the file declared that this handler
	// had not been taught about.
	p := def.ToPersona(name, platform.SourceFile)
	if err := h.deps.PersonaRegistry.Register(p); err != nil {
		slog.Warn("failed to revert persona to file version", logKeyName, logsan.SanitizeForLog(name), logKeyError, err) // #nosec G706 -- name is sanitized
		return
	}
	// The persona now in force is the file version, not the one any earlier
	// write logged about, so it gets its own coherence check.
	h.warnIncoherentPersona(p)
}

// warnIncoherentPersona runs the persona checks a boot runs (#1174, #1898)
// for a persona just written through the admin API, so an operator who narrows
// a persona into a shape that cannot complete its own capability, or names a
// tool this deployment does not register, finds out at write time rather than
// from an unauthorized audit row weeks later. Each finding is logged and
// counted in config_validation_warnings_total.
//
// Advisory only: the write has already succeeded and is never rolled back. A
// restricted persona may be exactly what the operator intended, and the rules
// describe an incoherent tool set, not an unauthorized one.
//
// Findings are scoped to the tools this deployment actually registered, so a
// deployment with no search toolkit never warns about withholding fetch.
func (h *Handler) warnIncoherentPersona(p *persona.Persona) {
	if h.deps.ToolkitRegistry == nil {
		return
	}
	toolkitTools := h.deps.ToolkitRegistry.AllTools()
	registered := platform.RegisteredToolNames(toolkitTools, h.deps.PlatformTools)
	configwarn.CheckPersona(context.Background(), p, registered, toolkitTools)
}

// callSweeper is the part of the call catalog that starts a sweep on request.
// The catalog the admin handler is given implements it when it is the
// database-backed one; a catalog that cannot sweep is simply not asked.
type callSweeper interface{ RequestSweep() }

// sweepServiceAccountCalls asks the call catalog to sweep now when a persona
// was saved as a service account (#1980). The persona is already registered,
// so the sweep reads it as marked and removes the records it wrote before,
// rather than leaving them for the next daily sweep. Saving an unmarked
// persona asks for nothing.
func (h *Handler) sweepServiceAccountCalls(p *persona.Persona) {
	if !p.ServiceAccount {
		return
	}
	if sweeper, ok := h.deps.CallCatalog.(callSweeper); ok {
		sweeper.RequestSweep()
	}
}

// allowedTools returns, in registration order, the tools this deployment
// registered that the persona's rules allow. It is the one evaluation of a
// persona against the live tool set, shared by the tool count on the list
// response and the resolved list on every detail response.
//
// Empty means the persona's rules match no registered tool, except with no
// toolkit registry at all, where nothing can be resolved and the count is
// reported as zero. Deps.ToolkitRegistry is always set by the composition root
// (internal/httpserver/mounts.go), so that branch is a guard, not a state a
// deployment reaches.
func (h *Handler) allowedTools(p *persona.Persona) []string {
	if h.deps.ToolkitRegistry == nil {
		return nil
	}
	return persona.NewToolFilter(nil).FilterTools(p, h.deps.ToolkitRegistry.AllTools())
}

// resolveTools is allowedTools sorted, as personaDetail.Tools ships it. Every
// persona response carrying a tool list is built from this one call, so a
// create or update answers with the same list a later read of that persona
// returns rather than a hard-coded empty one (#1510).
//
// Never returns nil: personaDetail.Tools ships as a JSON array.
func (h *Handler) resolveTools(p *persona.Persona) []string {
	tools := h.allowedTools(p)
	if tools == nil {
		return []string{}
	}
	sort.Strings(tools)
	return tools
}

// toPersonaDetail builds a personaDetail response from a persona and its resolved tool list.
func toPersonaDetail(p *persona.Persona, tools []string) personaDetail {
	ctx := &personaContextDetail{
		DescriptionPrefix:         p.Context.DescriptionPrefix,
		DescriptionOverride:       p.Context.DescriptionOverride,
		AgentInstructionsSuffix:   p.Context.AgentInstructionsSuffix,
		AgentInstructionsOverride: p.Context.AgentInstructionsOverride,
	}
	// Omit empty context object from JSON.
	if *ctx == (personaContextDetail{}) {
		ctx = nil
	}
	return personaDetail{
		Name:             p.Name,
		DisplayName:      p.DisplayName,
		Description:      p.Description,
		Roles:            p.Roles,
		Priority:         p.Priority,
		AllowTools:       p.Tools.Allow,
		DenyTools:        p.Tools.Deny,
		AllowConnections: p.Connections.Allow,
		DenyConnections:  p.Connections.Deny,
		Tools:            tools,
		Context:          ctx,
		Source:           p.Source,
		APIRoutes:        p.APIRoutes,
		ServiceAccount:   p.ServiceAccount,
		Portal:           p.StoredPortal(persona.PortalGrants(p, tools)),
		EffectivePortal:  p.PortalPermissions(persona.PortalGrants(p, tools)),
		CappedByExternal: persona.Differs(p.StoredPortal(persona.PortalGrants(p, tools)), p.PortalPermissions(persona.PortalGrants(p, tools))),
		External:         p.External,
		// The stored choice, which External overrides without changing.
		AllowSharing:  p.AllowSharing == nil || *p.AllowSharing,
		MessagePeople: p.MessagePeople,
	}
}

// buildPersonaFromRequest converts a create request into a persona. A rule
// list left out is an empty one, never nil.
func buildPersonaFromRequest(req personaCreateRequest) *persona.Persona {
	if req.Portal != nil {
		// external in a portal block is reported, never set: the persona's
		// own external field is the setting (#2092).
		block := *req.Portal
		block.External = false
		req.Portal = &block
	}
	return &persona.Persona{
		Name:        req.Name,
		DisplayName: req.DisplayName,
		Description: req.Description,
		Roles:       req.Roles,
		Tools: persona.ToolRules{
			Allow: append([]string{}, req.AllowTools...),
			Deny:  append([]string{}, req.DenyTools...),
		},
		Connections: persona.ConnectionRules{
			Allow: append([]string{}, req.AllowConnections...),
			Deny:  append([]string{}, req.DenyConnections...),
		},
		APIRoutes: personarules.Normalize(req.APIRoutes),
		Context: persona.ContextOverrides{
			DescriptionPrefix:         req.DescriptionPrefix,
			DescriptionOverride:       req.DescriptionOverride,
			AgentInstructionsSuffix:   req.AgentInstructionsSuffix,
			AgentInstructionsOverride: req.AgentInstructionsOverride,
		},
		Priority:       req.Priority,
		ServiceAccount: req.ServiceAccount,
		Portal:         req.Portal,
		External:       req.External,
		AllowSharing:   req.AllowSharing,
		MessagePeople:  req.MessagePeople,
	}
}

// extractAuthor returns the author identifier from the request context.
// Returns "unknown" and logs a warning if no user is present.
func extractAuthor(r *http.Request) string {
	if user := GetUser(r.Context()); user != nil {
		if user.Email != "" {
			return user.Email
		}
		return user.UserID
	}
	slog.Warn("no user in request context for author extraction")
	return "unknown"
}

// testPersonaAccessRequest is the body for POST /personas/{name}/test-access.
//
// Two questions share the route. With tool_name set it asks whether the
// persona may call a tool. With connection set it asks whether the persona may
// invoke method on path of that api-kind connection, which is the question the
// persona editor's API-endpoint scope asks of a rule it is about to save.
type testPersonaAccessRequest struct {
	ToolName string `json:"tool_name,omitempty" example:"trino_query"`
	// Connection selects the API route case. Empty asks the tool question.
	Connection string `json:"connection,omitempty" example:"crm-prod"`
	Method     string `json:"method,omitempty" example:"DELETE"`
	// Path is the operation path, as the connection's catalog declares it.
	Path string `json:"path,omitempty" example:"/v1/orders/{id}"`
}

// testPersonaAccessResponse mirrors persona.AccessDecision for the API.
// We re-export it here so the OpenAPI generator picks up the field
// descriptions and examples without coupling the persona package to
// swagger annotations.
type testPersonaAccessResponse struct {
	Allowed        bool                 `json:"allowed" example:"true"`
	MatchedPattern string               `json:"matched_pattern,omitempty" example:"trino_*"`
	Source         persona.AccessSource `json:"source" example:"allow"`
	// MatchedRule is the API route rule that decided the route case. Absent
	// for the tool case, and absent when no rule touched the connection —
	// which is the "default" source, an allow the connection-level check is
	// the sole gate for.
	MatchedRule *persona.APIRouteRule `json:"matched_rule,omitempty"`
}

// testPersonaAccess handles POST /api/v1/admin/personas/{name}/test-access.
//
// @Summary      Preview a persona's decision for a tool or an API route
// @Description  Evaluates the named persona's rules and returns the decision with what produced it. With tool_name set it answers the tool question and returns the matching pattern. With connection set it answers whether the persona may invoke method on path of that api-kind connection and returns the matching API route rule.
// @Tags         Personas
// @Accept       json
// @Produce      json
// @Param        name  path  string                    true  "Persona name"
// @Param        body  body  testPersonaAccessRequest  true  "Tool to evaluate"
// @Success      200   {object}  testPersonaAccessResponse
// @Failure      400   {object}  problemDetail
// @Failure      404   {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/personas/{name}/test-access [post]
func (h *Handler) testPersonaAccess(w http.ResponseWriter, r *http.Request) {
	if h.deps.PersonaRegistry == nil {
		writeError(w, http.StatusServiceUnavailable, "persona registry not available")
		return
	}
	name := r.PathValue(pathKeyName)
	if name == "" {
		writeError(w, http.StatusBadRequest, "persona name is required")
		return
	}
	p, ok := h.deps.PersonaRegistry.Get(name)
	if !ok {
		writeError(w, http.StatusNotFound, "persona not found")
		return
	}

	var req testPersonaAccessRequest
	if err := decodeStrict(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if req.Connection != "" {
		if req.ToolName != "" {
			writeError(w, http.StatusBadRequest, "provide tool_name or connection, not both")
			return
		}
		testPersonaRouteAccess(w, p, req)
		return
	}
	if req.ToolName == "" {
		writeError(w, http.StatusBadRequest, "tool_name or connection is required")
		return
	}

	decision := persona.NewToolFilter(nil).WhyAllowed(p, req.ToolName)
	writeJSON(w, http.StatusOK, testPersonaAccessResponse{
		Allowed:        decision.Allowed,
		MatchedPattern: decision.MatchedPattern,
		Source:         decision.Source,
	})
}
