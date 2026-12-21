package admin

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/txn2/mcp-data-platform/internal/agentinstructions"
	"github.com/txn2/mcp-data-platform/internal/connredacted"
	"github.com/txn2/mcp-data-platform/pkg/configstore"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
	"github.com/txn2/mcp-data-platform/pkg/platform/instructions"
)

// defaultChangelogLimit is the page size used when no limit is requested.
const defaultChangelogLimit = 50

// maxChangelogLimit caps a client-supplied page size so a single changelog
// request cannot pull an unbounded window (CWE-770), mirroring the clamp every
// other paginated store applies.
const maxChangelogLimit = 200

// Config key aliases for the whitelisted, database-overridable settings.
// Source of truth lives in pkg/platform — these are local references so
// the admin package depends on the same canonical wire-protocol keys
// the platform reads (a rename on one side without the other would
// silently misroute admin writes from platform reads, dropping live
// overrides).
const (
	cfgKeyServerDescription       = platform.ConfigKeyServerDescription
	cfgKeyServerAgentInstructions = platform.ConfigKeyServerAgentInstructions
)

// Config store source modes for the merged "effective" view.
const (
	configSourceDatabase = "database"
	configSourceFile     = "file"
)

// configEntryWhitelist defines the static keys that can be set via the
// admin API. Dynamic per-tool keys (tool.<name>.description) are accepted
// in addition to these via isConfigKeyAllowed when the named tool exists
// in the toolkit registry. The "tools.deny" key carries a JSON-encoded
// []string and is normally written through the per-tool visibility
// endpoint, but can also be edited directly via /config/entries.
var configEntryWhitelist = map[string]bool{
	cfgKeyServerDescription:       true,
	cfgKeyServerAgentInstructions: true,
	toolsDenyConfigKey:            true,
}

// toolDescriptionPrefix and toolDescriptionSuffix bracket the dynamic
// per-tool description override key. A key like "tool.trino_query.description"
// is editable iff the substring between them matches a registered tool name.
const (
	toolDescriptionPrefix = "tool."
	toolDescriptionSuffix = ".description"
)

// extractToolNameFromDescriptionKey returns the tool name embedded in a
// "tool.<name>.description" key, or ("", false) if the key does not match
// the pattern.
func extractToolNameFromDescriptionKey(key string) (string, bool) {
	if len(key) <= len(toolDescriptionPrefix)+len(toolDescriptionSuffix) {
		return "", false
	}
	if !strings.HasPrefix(key, toolDescriptionPrefix) || !strings.HasSuffix(key, toolDescriptionSuffix) {
		return "", false
	}
	return key[len(toolDescriptionPrefix) : len(key)-len(toolDescriptionSuffix)], true
}

// isConfigKeyAllowed returns true if the key is editable via PUT/DELETE
// /api/v1/admin/config/entries/{key}. Static whitelist always wins;
// otherwise tool.<name>.description is allowed when <name> matches a
// tool currently registered in the toolkit registry OR a platform-level
// tool registered directly on the MCP server (platform_info,
// list_connections, manage_prompt). A typo for an unregistered name is
// rejected so config_entries doesn't accumulate orphan rows.
func (h *Handler) isConfigKeyAllowed(key string) bool {
	if configEntryWhitelist[key] {
		return true
	}
	name, ok := extractToolNameFromDescriptionKey(key)
	if !ok {
		return false
	}
	if h.deps.ToolkitRegistry != nil &&
		slices.Contains(h.deps.ToolkitRegistry.AllTools(), name) {
		return true
	}
	for _, pt := range h.deps.PlatformTools {
		if pt.Name == name {
			return true
		}
	}
	return false
}

// Sensitive config-key name constants. These match exact keys (lower-cased)
// inside YAML/JSON config maps that should be redacted when serialized for
// admin clients.
//
// The full set must match (or be a superset of) the at-rest encryption
// list in pkg/platform/fieldcrypt.go::sensitiveConfigKeys — any key
// the encryption layer treats as a secret must also be redacted by the
// admin endpoints, or a misconfigured deployment (e.g. ENCRYPTION_KEY
// unset, plaintext at rest) leaks through /api/admin/config.
const (
	sensKeyKey                = "key"
	sensKeySecret             = "secret"
	sensKeyPassword           = "password"
	sensKeyToken              = "token"
	sensKeySigningKey         = "signing_key"
	sensKeyPrevSigningKeys    = "previous_signing_keys"
	sensKeyDSN                = "dsn"
	sensKeySecretAccessKey    = "secret_access_key"
	sensKeyClientSecret       = "client_secret"
	sensKeyAPIKey             = "api_key"
	sensKeyCredential         = "credential"
	sensKeyOAuthClientSecret  = "oauth_client_secret"  // #nosec G101 -- field name, not a credential
	sensKeyOAuth2ClientSecret = "oauth2_client_secret" // #nosec G101 -- field name, not a credential
	sensKeySecretKey          = "secret_key"           // #nosec G101 -- field name, not a credential
	sensKeyAccessToken        = "access_token"         // #nosec G101 -- field name, not a credential
	sensKeyRefreshToken       = "refresh_token"        // #nosec G101 -- field name, not a credential
	sensKeyMTLSClientKeyPEM   = "mtls_client_key_pem"  // #nosec G101 -- field name, not a credential
	sensKeyJWTClientSecret    = "jwt_client_secret"    // #nosec G101 -- field name, not a credential
	sensKeyJWTPrivateKeyPEM   = "jwt_private_key_pem"  // #nosec G101 -- field name, not a credential
	sensKeyPathSecret         = "path_secret"          // #nosec G101 -- field name, not a credential
	sensKeySessionLoginSecret = "session_login_secret" // #nosec G101 -- field name, not a credential
	// sensKeyGoogleServiceAccountJSON is a Google service account's whole
	// key file (#2061).
	sensKeyGoogleServiceAccountJSON = "google_service_account_json" // #nosec G101 -- field name, not a credential
)

// connectionSensitiveKeys and nestedMapSensitiveKeys are the encryption
// layer's own sets, so a key encrypted at rest is always redacted here (#2359).
var (
	connectionSensitiveKeys = fieldcrypt.SensitiveConfigKeyList()
	nestedMapSensitiveKeys  = fieldcrypt.SensitiveNestedMapKeyList()
)

// sensitiveKeys contains key name patterns that should be redacted.
// isSensitiveKey uses exact case-insensitive matching against this list,
// so every distinct field name that may carry a secret must appear here
// in its canonical (lowercase) form.
//
// isSensitiveKey also reads the encryption layer's set
// (connectionSensitiveKeys), and redactMap its nested-map set, so any field
// encrypted at rest is redacted here too (#2359).
// TestSensitiveKeysCoverFieldcryptSet locks this in.
var sensitiveKeys = []string{
	sensKeyKey,
	sensKeySecret,
	sensKeyPassword,
	sensKeyToken,
	sensKeySigningKey,
	sensKeyPrevSigningKeys,
	sensKeyDSN,
	sensKeySecretAccessKey,
	sensKeyClientSecret,
	sensKeyAPIKey,
	sensKeyCredential,
	// A connection's own fields: Config.Toolkits is serialized through
	// redactMap too.
	sensKeySecretKey,
	sensKeyAccessToken,
	sensKeyRefreshToken,
	sensKeyOAuthClientSecret,
	sensKeyOAuth2ClientSecret,
	sensKeyMTLSClientKeyPEM,
	sensKeyJWTClientSecret,
	sensKeyJWTPrivateKeyPEM,
	sensKeyPathSecret,
	sensKeySessionLoginSecret,
	sensKeyGoogleServiceAccountJSON,
}

// configToMap converts a config struct to map[string]any via YAML round-trip.
func configToMap(v any) (map[string]any, error) {
	yamlBytes, err := yaml.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("marshaling config: %w", err)
	}
	var m map[string]any
	if err := yaml.Unmarshal(yamlBytes, &m); err != nil {
		return nil, fmt.Errorf("unmarshaling config: %w", err)
	}
	return m, nil
}

// getConfig handles GET /api/v1/admin/config.
//
// @Summary      Get config
// @Description  Returns the current configuration as JSON with sensitive values redacted.
// @Tags         Config
// @Produce      json
// @Success      200  {object}  map[string]any
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config [get]
func (h *Handler) getConfig(w http.ResponseWriter, r *http.Request) {
	if h.deps.Config == nil {
		writeError(w, http.StatusInternalServerError, "no config available")
		return
	}
	// Serialized from the effective config, not the file config: the
	// overridable keys live in the store, and rendering the YAML values here
	// would hide every override an operator has authored.
	configMap, err := configToMap(h.deps.Config.EffectiveCopy(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to process config")
		return
	}
	redactMap(configMap)
	writeJSON(w, http.StatusOK, configMap)
}

// configModeResponse describes the current config store mode.
type configModeResponse struct {
	Mode     string `json:"mode" example:"database"`
	ReadOnly bool   `json:"read_only" example:"false"`
}

// configMode handles GET /api/v1/admin/config/mode.
//
// @Summary      Get config mode
// @Description  Returns the current config store mode (file or database).
// @Tags         Config
// @Produce      json
// @Success      200  {object}  configModeResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/mode [get]
func (h *Handler) configMode(w http.ResponseWriter, _ *http.Request) {
	mode := configModeFile
	if h.deps.ConfigStore != nil {
		mode = h.deps.ConfigStore.Mode()
	}
	writeJSON(w, http.StatusOK, configModeResponse{
		Mode:     mode,
		ReadOnly: mode == configModeFile,
	})
}

// exportConfig handles GET /api/v1/admin/config/export.
//
// @Summary      Export config
// @Description  Returns the current configuration as downloadable YAML. Sensitive values are redacted by default.
// @Tags         Config
// @Produce      application/x-yaml
// @Param        secrets  query  string  false  "Set to 'true' to include sensitive values"
// @Success      200      {string}  string
// @Failure      500      {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/export [get]
func (h *Handler) exportConfig(w http.ResponseWriter, r *http.Request) {
	if h.deps.Config == nil {
		writeError(w, http.StatusInternalServerError, "no config available")
		return
	}

	// Exported from the effective config so a downloaded platform.yaml
	// carries the operator's stored overrides rather than the pre-override
	// file values.
	yamlBytes, err := yaml.Marshal(h.deps.Config.EffectiveCopy(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to marshal config")
		return
	}

	// Redact by default unless ?secrets=true
	if r.URL.Query().Get("secrets") != "true" {
		yamlBytes, err = redactYAML(yamlBytes)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "failed to redact config")
			return
		}
	}

	w.Header().Set("Content-Type", "application/x-yaml")
	w.Header().Set("Content-Disposition", `attachment; filename="platform-config.yaml"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(yamlBytes)
}

// --- Effective config (merged file defaults + DB overrides) ---

// effectiveConfigEntry is an entry with its source indicated.
type effectiveConfigEntry struct {
	Key       string  `json:"key" example:"server.description"`
	Value     string  `json:"value" example:"ACME Corp analytics platform"`
	Source    string  `json:"source" example:"database"` // "file" or "database"
	UpdatedBy *string `json:"updated_by,omitempty" example:"admin@example.com"`
	UpdatedAt *string `json:"updated_at,omitempty" example:"2026-01-15T14:30:00Z"`
}

// listEffectiveConfig handles GET /api/v1/admin/config/effective.
// Returns the merged view: for each whitelisted key, the DB override if present, otherwise the file default.
//
// @Summary      List effective config
// @Description  Returns the merged config view: for each whitelisted key, the database override if present, otherwise the file default.
// @Tags         Config
// @Produce      json
// @Success      200  {array}   effectiveConfigEntry
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/effective [get]
func (h *Handler) listEffectiveConfig(w http.ResponseWriter, r *http.Request) {
	// Get DB overrides.
	dbEntries, err := h.deps.ConfigStore.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load config entries")
		return
	}
	dbMap := make(map[string]configstore.Entry)
	for _, e := range dbEntries {
		dbMap[e.Key] = e
	}

	// Build sorted list of whitelisted keys for deterministic order.
	keys := make([]string, 0, len(configEntryWhitelist))
	for k := range configEntryWhitelist {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	result := make([]effectiveConfigEntry, 0, len(keys))
	for _, key := range keys {
		if dbEntry, ok := dbMap[key]; ok {
			updatedAt := dbEntry.UpdatedAt.Format("2006-01-02T15:04:05Z07:00")
			result = append(result, effectiveConfigEntry{
				Key:       key,
				Value:     dbEntry.Value,
				Source:    configSourceDatabase,
				UpdatedBy: &dbEntry.UpdatedBy,
				UpdatedAt: &updatedAt,
			})
		} else if fileVal, ok := h.deps.FileDefaults[key]; ok {
			result = append(result, effectiveConfigEntry{
				Key:    key,
				Value:  fileVal,
				Source: configSourceFile,
			})
		}
	}

	writeJSON(w, http.StatusOK, result)
}

// agentInstructionsBaselineResponse is the body for
// GET /api/v1/admin/config/agent-instructions-baseline.
type agentInstructionsBaselineResponse struct {
	Baseline string `json:"baseline"`
	// LimitBytes and AdvisoryBytes are the customized layer's byte bounds
	// (#1607), so the editor shows the operator the size they are shipping to
	// every session against the size the write path will accept, rather than
	// leaving them to discover the limit by being refused.
	LimitBytes    int `json:"limit_bytes"`
	AdvisoryBytes int `json:"advisory_bytes"`
}

// getAgentInstructionsBaseline handles
// GET /api/v1/admin/config/agent-instructions-baseline.
//
// @Summary      Get agent-instruction baseline
// @Description  Returns the platform-owned instruction baseline (#646) for this deployment — the "how to operate" guidance composed beneath the admin's agent_instructions. It names only tools registered on this platform, so admins can see what the platform already covers and write business context rather than restating the operating model. It also returns the customized layer's byte limit and advisory threshold (#1607).
// @Tags         Config
// @Produce      json
// @Success      200  {object}  agentInstructionsBaselineResponse
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/agent-instructions-baseline [get]
func (h *Handler) getAgentInstructionsBaseline(w http.ResponseWriter, _ *http.Request) {
	var tools []string
	if h.deps.ToolkitRegistry != nil {
		tools = h.deps.ToolkitRegistry.AllTools()
	}
	writeJSON(w, http.StatusOK, agentInstructionsBaselineResponse{
		Baseline:      instructions.Build(tools),
		LimitBytes:    agentinstructions.MaxCustomizedBytes,
		AdvisoryBytes: agentinstructions.AdviseCustomizedBytes,
	})
}

// --- Config Entry CRUD ---

// listConfigEntries handles GET /api/v1/admin/config/entries.
//
// @Summary      List config entries
// @Description  Returns all database-backed config override entries.
// @Tags         Config
// @Produce      json
// @Success      200  {array}   configstore.Entry
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/entries [get]
func (h *Handler) listConfigEntries(w http.ResponseWriter, r *http.Request) {
	entries, err := h.deps.ConfigStore.List(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to list config entries")
		return
	}
	if entries == nil {
		entries = []configstore.Entry{}
	}
	writeJSON(w, http.StatusOK, entries)
}

// getConfigEntry handles GET /api/v1/admin/config/entries/{key}.
//
// @Summary      Get config entry
// @Description  Returns a single database-backed config override entry by key.
// @Tags         Config
// @Produce      json
// @Param        key  path  string  true  "Config entry key"
// @Success      200  {object}  configstore.Entry
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/entries/{key} [get]
func (h *Handler) getConfigEntry(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	entry, err := h.deps.ConfigStore.Get(r.Context(), key)
	if err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			writeError(w, http.StatusNotFound, "config entry not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to get config entry")
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// setConfigEntryRequest is the body for PUT /api/v1/admin/config/entries/{key}.
type setConfigEntryRequest struct {
	Value string `json:"value" example:"ACME Corp analytics platform"`
}

// configEntryResponse is the stored entry plus, for the customized
// agent-instruction layer, the advisory that says the layer is getting long
// (#1607). The entry's own fields are embedded, so every key answers with the
// shape it always did and only an oversized instruction layer adds a field.
type configEntryResponse struct {
	configstore.Entry
	// Notice is the size advisory for server.agent_instructions: the write
	// succeeded, and the layer has grown past the point where it should be a
	// short set of rules. Absent for every other key and for a layer under the
	// advisory.
	Notice string `json:"notice,omitempty"`
}

// setConfigEntry handles PUT /api/v1/admin/config/entries/{key}.
//
// @Summary      Set config entry
// @Description  Creates or updates a database-backed config override entry. The stored value is authoritative and is in force on every replica from the next read. A write to server.agent_instructions is byte-bounded (the value is composed into every session's first response): an over-limit value is refused with 400, and one past the advisory succeeds and carries a "notice" naming what belongs on a knowledge page instead.
// @Tags         Config
// @Accept       json
// @Produce      json
// @Param        key   path  string                 true  "Config entry key"
// @Param        body  body  setConfigEntryRequest  true  "Config entry value"
// @Success      200  {object}  configEntryResponse
// @Failure      400  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/entries/{key} [put]
func (h *Handler) setConfigEntry(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !h.isConfigKeyAllowed(key) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("key %q is not editable", key))
		return
	}

	var req setConfigEntryRequest
	if err := decodeStrict(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// The customized agent-instruction layer is byte-bounded, and the bound
	// belongs to the layer rather than to whichever writer produced it: the
	// apply_knowledge agent_instructions sink enforces the same limit (#1607).
	// The value is composed into the first response of every session, so an
	// over-limit write is refused here rather than paid for by every later caller.
	if key == cfgKeyServerAgentInstructions {
		if err := agentinstructions.CheckCustomizedSize(req.Value); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	author := requestAuthor(r)

	if err := h.deps.ConfigStore.Set(r.Context(), key, req.Value, author); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save config entry")
		return
	}

	// The store is the authority. Nothing is applied to an in-memory copy
	// here: the platform resolves this key from the store on every read, so
	// the write is live for every replica the moment it commits.

	// Return the stored entry, carrying the size advisory when the instruction
	// layer has grown past the point where it should still be a set of rules.
	notice := ""
	if key == cfgKeyServerAgentInstructions {
		notice = agentinstructions.CustomizedNotice(req.Value)
	}
	entry, err := h.deps.ConfigStore.Get(r.Context(), key)
	if err != nil {
		writeJSON(w, http.StatusOK, configEntryResponse{
			Entry: configstore.Entry{Key: key, Value: req.Value}, Notice: notice,
		})
		return
	}
	writeJSON(w, http.StatusOK, configEntryResponse{Entry: *entry, Notice: notice})
}

// deleteConfigEntry handles DELETE /api/v1/admin/config/entries/{key}.
//
// @Summary      Delete config entry
// @Description  Removes a database-backed config override entry. Subsequent reads on every replica fall through to the file-config default.
// @Tags         Config
// @Produce      json
// @Param        key  path  string  true  "Config entry key"
// @Success      204  "No Content"
// @Failure      400  {object}  problemDetail
// @Failure      404  {object}  problemDetail
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/entries/{key} [delete]
func (h *Handler) deleteConfigEntry(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if !h.isConfigKeyAllowed(key) {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("key %q is not editable", key))
		return
	}

	author := requestAuthor(r)

	if err := h.deps.ConfigStore.Delete(r.Context(), key, author); err != nil {
		if errors.Is(err, configstore.ErrNotFound) {
			writeError(w, http.StatusNotFound, "config entry not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to delete config entry")
		return
	}

	// Removing the row is the whole revert. With the override gone, every
	// replica's next read falls through to the file-config default.

	w.WriteHeader(http.StatusNoContent)
}

// changelogListResponse is the paginated config-changelog envelope: a page of
// entries plus the full-history total so the UI can page through every change
// (#972), not just the most-recent window.
type changelogListResponse struct {
	Entries []configstore.ChangelogEntry `json:"entries"`
	Total   int                          `json:"total"`
}

// getConfigChangelog handles GET /api/v1/admin/config/changelog.
//
// @Summary      Get config changelog
// @Description  Returns a page of config change history entries, newest first, with the total count.
// @Tags         Config
// @Produce      json
// @Param        limit   query  int  false  "Max entries to return (default 50, max 200)"
// @Param        offset  query  int  false  "Pagination offset (default 0)"
// @Success      200  {object}  admin.changelogListResponse
// @Failure      500  {object}  problemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/config/changelog [get]
func (h *Handler) getConfigChangelog(w http.ResponseWriter, r *http.Request) {
	limit := intQueryParam(r.URL.Query().Get("limit"), defaultChangelogLimit)
	if limit <= 0 {
		limit = defaultChangelogLimit
	}
	if limit > maxChangelogLimit {
		limit = maxChangelogLimit
	}
	offset := intQueryParam(r.URL.Query().Get("offset"), 0)

	entries, total, err := h.deps.ConfigStore.Changelog(r.Context(), limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to load config changelog")
		return
	}
	if entries == nil {
		entries = []configstore.ChangelogEntry{}
	}
	writeJSON(w, http.StatusOK, changelogListResponse{Entries: entries, Total: total})
}

// --- Redaction helpers ---

// redactYAML marshals YAML, redacts sensitive values, then re-marshals.
func redactYAML(data []byte) ([]byte, error) {
	var m map[string]any
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("unmarshaling for redaction: %w", err)
	}
	redactMap(m)
	out, err := yaml.Marshal(m)
	if err != nil {
		return nil, fmt.Errorf("marshaling redacted config: %w", err)
	}
	return out, nil
}

// redactMap recursively walks the map and replaces sensitive values with "[REDACTED]".
func redactMap(m map[string]any) {
	for k, v := range m {
		if isSensitiveKey(k) {
			redactSensitiveValue(m, k, v)
			continue
		}
		if isSensitiveNestedMapKey(k) {
			m[k] = connredacted.RedactMap(v)
			continue
		}
		switch val := v.(type) {
		case map[string]any:
			redactMap(val)
		case []any:
			redactSlice(val)
		}
	}
}

// redactSensitiveValue redacts the value stored at a key already known to be
// sensitive. It handles both a scalar secret (e.g. signing_key) and a list of
// secrets (e.g. previous_signing_keys), redacting each non-empty string in the
// list so no element leaks.
func redactSensitiveValue(m map[string]any, key string, v any) {
	switch val := v.(type) {
	case string:
		if val != "" {
			m[key] = connredacted.Placeholder
		}
	case []any:
		for i, item := range val {
			if s, ok := item.(string); ok && s != "" {
				val[i] = connredacted.Placeholder
			}
		}
	}
}

// redactSlice walks a slice and redacts any maps found within.
func redactSlice(s []any) {
	for _, item := range s {
		if m, ok := item.(map[string]any); ok {
			redactMap(m)
		}
	}
}

// isSensitiveKey checks if a key matches any sensitive pattern.
func isSensitiveKey(key string) bool {
	k := strings.ToLower(key)
	return slices.Contains(sensitiveKeys, k) || slices.Contains(connectionSensitiveKeys, k)
}

// isSensitiveNestedMapKey reports whether a key's value is a map whose inner
// values are secrets, such as static_headers (#2359).
func isSensitiveNestedMapKey(key string) bool {
	return slices.Contains(nestedMapSensitiveKeys, strings.ToLower(key))
}
