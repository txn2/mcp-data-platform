package platform

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/filescan"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcelimits"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/audit"

	"gopkg.in/yaml.v3"

	"github.com/txn2/mcp-data-platform/internal/dbobs"
	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
	"github.com/txn2/mcp-data-platform/internal/platform/configenv"
	"github.com/txn2/mcp-data-platform/internal/platform/configwarn"
	"github.com/txn2/mcp-data-platform/internal/platform/datasetindex"
	"github.com/txn2/mcp-data-platform/internal/platform/dedup"
	"github.com/txn2/mcp-data-platform/internal/platform/personacfg"
	"github.com/txn2/mcp-data-platform/internal/platform/portalcfg"
	"github.com/txn2/mcp-data-platform/internal/platform/reflexivecapture"
	"github.com/txn2/mcp-data-platform/internal/platform/resultbudget"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptadmit"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptbgdraft"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptexec"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptstmt"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptwiring"
	"github.com/txn2/mcp-data-platform/internal/platform/taskwiring"
	"github.com/txn2/mcp-data-platform/internal/platform/thumbworker"
	"github.com/txn2/mcp-data-platform/internal/platform/toolargs"
	"github.com/txn2/mcp-data-platform/internal/platform/toolkitcfg"
	"github.com/txn2/mcp-data-platform/internal/portal/assetrefs"
	"github.com/txn2/mcp-data-platform/internal/portal/embedhosts"
	"github.com/txn2/mcp-data-platform/internal/portal/generalfeedback"
	"github.com/txn2/mcp-data-platform/internal/unarchive"
	"github.com/txn2/mcp-data-platform/internal/webhook/whconfig"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/portal/knowledgepage"
	"github.com/txn2/mcp-data-platform/pkg/ratelimit"
	"github.com/txn2/mcp-data-platform/pkg/script"
	apigatewaycatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

// defaultServerName is the default server name used when none is configured.
const defaultServerName = "mcp-data-platform"

// Constants for repeated identifiers used throughout the platform package.
// Defined in one place so the same literal does not appear repeatedly
// across platform.go, info_tool.go, prompt_tool.go, etc.
const (
	// instanceDefault is the conventional instance *name* used for the
	// default connection of any toolkit kind. This is a value, not a
	// config-map key (the "default" schema key lives in the toolkitcfg
	// package that resolves instance config).
	instanceDefault = "default"
	// kindPlatform identifies tools provided directly by the platform
	// (not a toolkit), e.g. platform_info, list_connections.
	kindPlatform = "platform"
	// Toolkit kind identifiers used across the platform for connection-source
	// mapping, semantic-provider selection, and auto-enable defaulting. The
	// prompt layer keeps its own copy for capability bullets and workflow gating.
	kindTrino   = "trino"
	kindS3      = "s3"
	kindMCP     = "mcp"
	kindAPI     = "api"
	kindGraphQL = "graphql"
	// toolListConns is the unified platform-provided list-connections
	// tool name.
	toolListConns = "list_connections"
	// entryPointHTML is the conventional MCP App entry point file.
	entryPointHTML = "index.html"
	// ConfigKeyServerDescription is the config_entries key for the live
	// server description override. Exported so admin handlers can use
	// the same canonical key (a divergent rename in either package
	// would silently misroute admin writes from platform reads).
	ConfigKeyServerDescription = "server.description"
	// ConfigKeyServerAgentInstructions is the config_entries key for
	// the live MCP `instructions` field (server-side agent guidance).
	ConfigKeyServerAgentInstructions = "server.agent_instructions"
	// ConfigKeyToolsDeny is the config_entries key for the JSON-encoded
	// platform-wide tool deny list (controls tools/list visibility).
	ConfigKeyToolsDeny = "tools.deny"

	// Backwards-compatible aliases retained so this file's call sites
	// stay tidy without re-flowing every reference.
	cfgKeyServerDescription       = ConfigKeyServerDescription
	cfgKeyServerAgentInstructions = ConfigKeyServerAgentInstructions
)

// Default configuration values.
const (
	defaultMaxOpenConns       = 25
	defaultRetentionDays      = 90
	defaultQualityThreshold   = 0.7
	defaultElicitRowThreshold = 1_000_000
)

// Session store backend names.
const (
	SessionStoreMemory   = "memory"
	SessionStoreDatabase = "database"
)

// Default durations for configuration.
var (
	defaultCacheTTL         = 5 * time.Minute
	defaultSessionTimeout   = 30 * time.Minute
	defaultGracePeriod      = 25 * time.Second
	defaultPreShutdownDelay = 2 * time.Second
	defaultCleanupInterval  = 1 * time.Minute
)

// Config holds the complete platform configuration.
type Config struct {
	APIVersion string           `yaml:"apiVersion"`
	Meta       ConfigMeta       `yaml:"config"`
	Server     ServerConfig     `yaml:"server"`
	Auth       AuthConfig       `yaml:"auth"`
	OAuth      OAuthConfig      `yaml:"oauth"`
	Database   DatabaseConfig   `yaml:"database"`
	Personas   PersonasConfig   `yaml:"personas"`
	Toolkits   map[string]any   `yaml:"toolkits"`
	Tools      ToolsConfig      `yaml:"tools"`
	Semantic   SemanticConfig   `yaml:"semantic"`
	Query      QueryConfig      `yaml:"query"`
	Enrichment EnrichmentConfig `yaml:"enrichment"`
	Tuning     TuningConfig     `yaml:"tuning"`

	// EnrichmentDeprecated accepts the legacy "injection" key so configs written
	// before the rename to "enrichment" still load. applyEnrichmentCompat folds it
	// onto Enrichment and warns. Remove in a future apiVersion.
	EnrichmentDeprecated *EnrichmentConfig        `yaml:"injection"`
	Audit                AuditConfig              `yaml:"audit"`
	MCPApps              MCPAppsConfig            `yaml:"mcpapps"`
	Sessions             SessionsConfig           `yaml:"sessions"`
	Knowledge            KnowledgeConfig          `yaml:"knowledge"`
	Memory               MemoryConfig             `yaml:"memory"`
	Portal               PortalConfig             `yaml:"portal"`
	Admin                AdminConfig              `yaml:"admin"`
	Resources            ResourcesConfig          `yaml:"resources"`
	Progress             ProgressConfig           `yaml:"progress"`
	Tasks                taskwiring.Config        `yaml:"tasks"`
	Thumbnails           ThumbnailsConfig         `yaml:"thumbnails"`
	Webhooks             whconfig.Config          `yaml:"webhooks"`
	Sites                scriptwiring.SitesConfig `yaml:"sites"`
	FileScan             filescan.Config          `yaml:"file_scan"` // the file scanner until an administrator saves another (#3032)
	Egress               egressguard.Config       `yaml:"egress"`    // ranges no guarded fetch reaches (#3181)
	ClientLogging        ClientLoggingConfig      `yaml:"client_logging"`
	Icons                IconsConfig              `yaml:"icons"`
	Elicitation          ElicitationConfig        `yaml:"elicitation"`
	Workflow             WorkflowConfig           `yaml:"workflow"`
	Notifications        NotificationsConfig      `yaml:"notifications"`
	Scripts              ScriptsConfig            `yaml:"scripts"`
	Calls                CallsConfig              `yaml:"calls"`
	Retention            RetentionConfig          `yaml:"retention"`
	SessionGate          SessionGateConfig        `yaml:"session_gate"`
	Purpose              PurposeConfig            `yaml:"purpose"`
	RateLimit            RateLimitConfig          `yaml:"rate_limit"`
	APIGateway           APIGatewayConfig         `yaml:"apigateway"`
	Observability        ObservabilityConfig      `yaml:"observability"`

	// DataHubImport is the DataHub a configuration upgrading from it names in
	// toolkits.datahub, which the catalog import reads once (#2124); nil when
	// it names none.
	DataHubImport *DataHubImport `yaml:"-"`

	// overrides resolves the database-overridable settings (server
	// description, agent instructions, tools.deny, per-tool description
	// overrides) on every read. No field of this struct is mutated after
	// load: an override lives in the store, never in a copy here, so
	// replicas sharing one database cannot disagree. Nil means file config
	// only.
	//
	// Held behind a pointer so Config itself carries no lock and stays
	// copyable — the admin export builds a copy with the resolved values
	// substituted. Unexported so YAML marshaling ignores it.
	overrides *overrideBinding

	// declared names the connection instances the config file declared, taken
	// before any stored connection is merged into Toolkits. Read through
	// DeclaresConnection; nil declares nothing.
	declared toolkitcfg.DeclaredConnections
}

// SnapshotDeclaredConnections records the connection instances Toolkits
// currently holds as the file's. Call it once, before any stored connection is
// merged into Toolkits; calling it after would claim those for the file too.
func (c *Config) SnapshotDeclaredConnections() {
	c.declared = toolkitcfg.Declared(c.Toolkits)
}

// DeclaresConnection reports whether the config file declared this connection
// as an instance of its kind, rather than it arriving from the connection
// store. The distinction survives nowhere else once the platform is running:
// stored connections merge into the same Toolkits instances map the file
// produced, and the connection backfill seeds a connection_instances row for
// every file-configured connection, so the store holds a row either way. A nil
// Config declares nothing, the same answer an empty snapshot gives.
func (c *Config) DeclaresConnection(kind, name string) bool {
	if c == nil {
		return false
	}
	return c.declared.Has(kind, name)
}

// ServedConfig is the configuration a stored connection runs on: the file's when the file declares it.
func (c *Config) ServedConfig(inst *ConnectionInstance) map[string]any {
	if !c.DeclaresConnection(inst.Kind, inst.Name) {
		return inst.Config
	}
	return toolkitcfg.InstanceConfig(c.Toolkits, inst.Kind, inst.Name)
}

// ConfigMeta holds meta-configuration controlling how the config file itself is
// parsed. It is read from the top-level `config:` block.
type ConfigMeta struct {
	// Strict controls how unrecognized YAML keys are handled. When nil (the
	// default for this release) unknown keys are logged as a prominent warning
	// and ignored, so existing configs keep loading while operators are alerted
	// to drift. Set `config.strict: true` to reject unknown keys with a hard
	// error instead (recommended: catches typos and stale keys at startup).
	//
	// A future release will flip the default so unknown keys are an error
	// unless `config.strict: false` is set as a temporary escape hatch.
	Strict *bool `yaml:"strict"`
}

// IsStrict reports whether unrecognized YAML keys should be a hard error.
// Defaults to false (warn-and-continue) for this release.
func (m ConfigMeta) IsStrict() bool {
	return m.Strict != nil && *m.Strict
}

// strictDecode decodes expanded YAML into cfg with KnownFields(true). It
// returns the list of unrecognized-key errors (empty when every key is
// recognized) and a non-nil error only for malformed YAML. cfg is populated
// with all recognized fields even when unknown keys are present, so a single
// decode both parses the config and detects drift.
//
// Only keys that map to a typed struct field are inspected. Keys nested under
// free-form maps — the `toolkits` tree, each persona definition's *name*, and a
// toolkit's `config:` map — accept arbitrary keys by design and are not
// flagged. (The fields *within* a persona definition are typed and are
// checked.) The doc round-trip test validates toolkit shape separately.
func strictDecode(expanded []byte, cfg *Config) ([]string, error) {
	dec := yaml.NewDecoder(bytes.NewReader(expanded))
	dec.KnownFields(true)

	if err := dec.Decode(cfg); err != nil {
		var typeErr *yaml.TypeError
		if errors.As(err, &typeErr) {
			return typeErr.Errors, nil
		}
		return nil, fmt.Errorf("parsing config: %w", err)
	}
	return nil, nil
}

// detectUnknownFields reports the unrecognized keys in expanded YAML, or nil
// when every key maps to a known field. It decodes into a throwaway Config and
// is intended for tests and validation tooling.
func detectUnknownFields(expanded []byte) []string {
	var probe Config
	unknown, _ := strictDecode(expanded, &probe)
	return unknown
}

// decodeConfigStrict parses expanded YAML into a Config in a single pass,
// enforcing the config.strict unknown-key policy: unrecognized keys are a hard
// error when config.strict is true, otherwise a logged warning.
func decodeConfigStrict(expanded []byte) (*Config, error) {
	upgrade, uploads := readDataHubUpgrade(expanded), personacfg.ReadLegacyUploads(expanded)
	cfg := &Config{}
	unknown, err := strictDecode(expanded, cfg)
	if err != nil {
		return nil, err
	}
	unknown = slices.DeleteFunc(unknown, func(k string) bool { return upgrade.accepts(k) || uploads.Accepts(k) })
	upgrade.apply(cfg)
	uploads.Apply(&cfg.Personas)
	if len(unknown) > 0 {
		if cfg.Meta.IsStrict() {
			return nil, fmt.Errorf(
				"strict config parsing: %d unrecognized key(s): %s",
				len(unknown), strings.Join(unknown, "; "))
		}
		configwarn.Warn(context.Background(), configwarn.CodeUnrecognizedKeys, "config contains unrecognized keys that are ignored; "+
			"fix or remove them, or set config.strict: true to reject them "+
			"(a future release will make rejection the default)",
			"unknown_keys", unknown)
	}
	return cfg, nil
}

// defaultAdminPersona is the persona name that grants platform admin.
const defaultAdminPersona = "admin"

// AdminConfig configures the admin REST API.
// Enabled by default (nil = enabled); set enabled: false to disable. The mounted
// routes still sit behind the platform's normal persona/role auth, so enabling
// exposes the route, not unauthenticated access.
type AdminConfig struct {
	Enabled    *bool  `yaml:"enabled"`
	Persona    string `yaml:"persona"`     // required admin persona (default: "admin")
	PathPrefix string `yaml:"path_prefix"` // URL prefix (default: "/api/v1/admin")
}

// IsEnabled reports whether the admin REST API is enabled, defaulting to true
// when not explicitly set.
func (c *AdminConfig) IsEnabled() bool {
	return !isExplicitlyDisabled(c.Enabled)
}

// KnowledgeConfig configures the knowledge capture feature.
// Enabled by default when a database is available. Set enabled: false to disable.
type KnowledgeConfig struct {
	Enabled *bool                          `yaml:"enabled"`
	Apply   KnowledgeApplyConfig           `yaml:"apply"`
	Pages   knowledgepage.PageGuardsConfig `yaml:"pages"` // write guards (#705); see knowledgepage
	// ReflexiveCapture configures auto-capture of query-error corrections (#635):
	// when a query errors and a later related query on the same connection
	// succeeds in the same session, the platform mints a "misconception + fix"
	// memory. Captures enter review (reviewed sink-class), so the blast radius is
	// a pending insight, not live catalog state. Auto-enabled with the memory
	// subsystem; see pkg/platform/reflexivecapture.
	ReflexiveCapture reflexivecapture.Config `yaml:"reflexive_capture"`

	// CatalogIndex configures the platform's own semantic index over catalog
	// dataset descriptions (#1131), which is what makes a fact applied to a
	// dataset's description reachable from a topical query that names no
	// entity. Enabled by default wherever the platform catalog and a database
	// are present; see internal/platform/datasetindex.
	CatalogIndex datasetindex.Config `yaml:"catalog_index"`

	// VerifiableInsights marks a delivered insight as checkable (#1220): when the
	// entity its claim is about resolves through the query provider, every
	// delivery surface (search hits, fetch, and the memory_context enrichment
	// block) names the table and connection one query would settle the claim
	// against. Enabled by default (nil = enabled); set false to deliver insights
	// with no verification marker. Inert without a query provider, which resolves
	// nothing.
	VerifiableInsights *bool `yaml:"verifiable_insights"`

	// IndexReconcileInterval is how often the index queue checks every consumer
	// for work it owes: a catalog changed since its last sweep, a vector from
	// an old model. Zero uses the queue's default of five minutes.
	IndexReconcileInterval time.Duration `yaml:"index_reconcile_interval"`
	// SearchProviderTimeout bounds each knowledge provider arm in the `search`
	// fan-out; default 5s, a negative value disables it.
	SearchProviderTimeout time.Duration `yaml:"search_provider_timeout"`
	// SearchEmbedTimeout bounds the serial intent-embedding step in `search`,
	// independent of the fan-out bound; default 5s, a negative value disables it.
	SearchEmbedTimeout time.Duration `yaml:"search_embed_timeout"`
}

// IsVerifiableInsightsEnabled reports whether a delivered insight carries the
// queryable identity of its subject, defaulting to true when not explicitly set.
func (c *KnowledgeConfig) IsVerifiableInsightsEnabled() bool {
	return !isExplicitlyDisabled(c.VerifiableInsights)
}

// KnowledgeApplyConfig configures the apply_knowledge tool.
// Enabled by default when a database is available (nil = enabled); set
// enabled: false to disable. Still gated behind database availability.
type KnowledgeApplyConfig struct {
	Enabled             *bool `yaml:"enabled"`
	RequireConfirmation bool  `yaml:"require_confirmation"`
}

// IsEnabled reports whether apply_knowledge is enabled, defaulting to true when
// not explicitly set.
func (c *KnowledgeApplyConfig) IsEnabled() bool {
	return !isExplicitlyDisabled(c.Enabled)
}

// MemoryConfig configures the persistent memory layer.
// Memory is enabled by default when a database is available.
// Set enabled: false to explicitly disable.
type MemoryConfig struct {
	Enabled   *bool           `yaml:"enabled"`
	Embedding EmbeddingConfig `yaml:"embedding"`
	Staleness StalenessConfig `yaml:"staleness"`
	// ArchivedRetentionDays: days an archived record is kept (#1904); 0 = 90,
	// negative = forever.
	ArchivedRetentionDays int `yaml:"archived_retention_days"`
}

// EmbeddingConfig configures the embedding provider for vector search.
type EmbeddingConfig struct {
	Provider string            `yaml:"provider"` // "ollama" or "noop"
	Ollama   OllamaEmbedConfig `yaml:"ollama"`
}

// OllamaEmbedConfig configures the Ollama embedding provider.
type OllamaEmbedConfig struct {
	URL string `yaml:"url"`
	// InteractiveURL, when set, is the Ollama server the embeds a person
	// waits on (search, discovery, dedup probes) go to, while the index
	// worker keeps URL (#2839). It must serve the same model, so the
	// vectors it returns are in the index's space. A CPU-only embedder
	// finishes the input it is computing before it answers anything
	// else, so a search on the same server waits up to one input's time
	// behind indexing; a second server gives it none.
	InteractiveURL string        `yaml:"interactive_url"`
	Model          string        `yaml:"model"`
	Timeout        time.Duration `yaml:"timeout"`
	// MaxInputBytes caps the byte length of each text sent to Ollama.
	// Zero selects embedding.DefaultMaxInputBytes. Raise it only when
	// running an embedding model with a larger context than
	// nomic-embed-text's 2048 tokens. See embedding.DefaultMaxInputBytes
	// and #623.
	MaxInputBytes int `yaml:"max_input_bytes"`
}

// StalenessConfig configures the memory staleness watcher.
type StalenessConfig struct {
	Enabled   bool          `yaml:"enabled"`
	Interval  time.Duration `yaml:"interval"`
	BatchSize int           `yaml:"batch_size"`
}

// PortalConfig configures the asset portal for saving AI-generated assets.
// Enabled by default when a database is available. Set enabled: false to disable.
type PortalConfig struct {
	Enabled         *bool  `yaml:"enabled"`
	Title           string `yaml:"title"`             // sidebar/branding title (default: "<brand_name> Portal", or "MCP Data Platform" with no brand)
	BrandName       string `yaml:"brand_name"`        // deployment brand (e.g. "ACME"); falls back to the mcpapps platform-info brand_name
	BrandURL        string `yaml:"brand_url"`         // brand home page the portal's brand mark links to; falls back to the mcpapps platform-info brand_url
	VersionURL      string `yaml:"version_url"`       // optional link target for the version number in the portal header (e.g. a changelog)
	Tagline         string `yaml:"tagline"`           // login-screen subtitle (default: "Sign in to access the platform.")
	OIDCButtonLabel string `yaml:"oidc_button_label"` // login-screen SSO button text (default: "Sign in with your work account")
	Logo            string `yaml:"logo"`              // URL to logo (fallback for both themes)
	LogoLight       string `yaml:"logo_light"`        // URL to logo for light theme
	LogoDark        string `yaml:"logo_dark"`         // URL to logo for dark theme
	LogoEmail       string `yaml:"logo_email"`        // URL to raster PNG logo for notification emails (clients strip SVG); unset renders the text wordmark alone
	S3Connection    string `yaml:"s3_connection"`     // name of the S3 toolkit instance to use
	S3Bucket        string `yaml:"s3_bucket"`         // bucket for asset storage (default: "portal-assets")
	S3Prefix        string `yaml:"s3_prefix"`         // key prefix within the bucket (default: "artifacts/")
	PublicBaseURL   string `yaml:"public_base_url"`   // base URL for portal links (e.g., "https://portal.example.com")
	MaxContentSize  int    `yaml:"max_content_size"`  // max asset size in bytes (default: 10MB)
	// MaxVersions: versions an asset keeps by default. 0 keeps every version,
	// unset selects 100, negative is refused at startup; *int because 0 and
	// unset differ. Any asset overrides it (docs/server/portal-user.md).
	MaxVersions    *int                  `yaml:"max_versions"`
	Implementor    ImplementorConfig     `yaml:"implementor"`     // optional implementor brand (far-left header zone)
	TermsURL       string                `yaml:"terms_url"`       // optional terms-of-service link rendered in notification email footers
	PrivacyURL     string                `yaml:"privacy_url"`     // optional privacy-policy link rendered in notification email footers
	AboutText      string                `yaml:"about_text"`      // optional sentence or two about the platform, rendered as a footer block on all outgoing email
	SupportContact string                `yaml:"support_contact"` // optional help contact (email address or http(s) URL) rendered with about_text in email footers
	ReplyTo        string                `yaml:"reply_to"`        // optional Reply-To address applied to all outgoing email; unset leaves the header off
	RateLimit      PortalRateLimitConfig `yaml:"rate_limit"`
	Export         PortalExportConfig    `yaml:"export"`     // trino_export configuration
	AssetRefs      assetrefs.Config      `yaml:"asset_refs"` // per-asset reference cap (#2021)
	Embeds         embedhosts.Config     `yaml:"embeds"`     // hosts an HTML asset may embed (#2069); see embedhosts.Config
	// DeletedRetentionDays: days a deleted asset, collection, thread or page is
	// kept before it is purged with its objects (#1904); 0 = 30, negative = forever.
	DeletedRetentionDays int `yaml:"deleted_retention_days"`
	// OrphanedProducerRetentionDays: days a producer record outlives its file
	// (#1904); 0 = 90, negative = forever.
	OrphanedProducerRetentionDays int `yaml:"orphaned_producer_retention_days"`
	// LoginRedirect and AllowAPIKeyLogin: see portalcfg.LoginRedirect (#2242).
	LoginRedirect    bool                   `yaml:"login_redirect"`
	AllowAPIKeyLogin *bool                  `yaml:"allow_api_key_login"`
	Feedback         generalfeedback.Config `yaml:"feedback"` // who hears about a General feedback post (#2603)
}

// PortalExportConfig configures the trino_export tool.
type PortalExportConfig struct {
	Enabled        *bool  `yaml:"enabled"`         // auto-enabled when portal+trino are configured
	MaxRows        int    `yaml:"max_rows"`        // hard row cap (default: 100000)
	MaxBytes       int64  `yaml:"max_bytes"`       // hard byte cap (default: 100MB)
	DefaultTimeout string `yaml:"default_timeout"` // default query timeout (default: "5m")
	MaxTimeout     string `yaml:"max_timeout"`     // max query timeout (default: "10m")
}

// ImplementorConfig is the portal's implementor brand (portalcfg.Implementor).
type ImplementorConfig = portalcfg.Implementor

// PortalRateLimitConfig is the public viewer's rate limit (portalcfg.RateLimit).
type PortalRateLimitConfig = portalcfg.RateLimit

// ServerConfig configures the MCP server.
type ServerConfig struct {
	Name              string           `yaml:"name"`
	Version           string           `yaml:"version"`
	Description       string           `yaml:"description"`
	Tags              []string         `yaml:"tags"`               // Discovery keywords for routing
	AgentInstructions string           `yaml:"agent_instructions"` // Inline operational guidance for AI agents
	Prompts           []PromptConfig   `yaml:"prompts"`            // Platform-level MCP prompts
	BuiltinPrompts    map[string]bool  `yaml:"builtin_prompts"`    // Enable/disable built-in workflow prompts
	Transport         string           `yaml:"transport"`          // "stdio", "http" (or "sse" for backward compat)
	Address           string           `yaml:"address"`
	TLS               TLSConfig        `yaml:"tls"`
	Streamable        StreamableConfig `yaml:"streamable"`
	Shutdown          ShutdownConfig   `yaml:"shutdown"`
	// SlowRequestThreshold is how long an inbound HTTP request may take before
	// it is logged at WARN with its route template (#1889). Defaults to 5s.
	SlowRequestThreshold time.Duration `yaml:"slow_request_threshold"`
	// StateProbeInterval is how often dependency_up and the connection-state
	// gauge re-probe, at most once per interval and only when scraped (#1898).
	// Defaults to 1m.
	StateProbeInterval time.Duration `yaml:"state_probe_interval"`
	// TrustedProxies are the CIDRs whose X-Forwarded-For an endpoint reads a
	// client's address from (#2556); portal and OAuth limits use them when theirs are empty.
	TrustedProxies []string `yaml:"trusted_proxies"`
	// ReferenceScheme is the scheme the references the platform hands out
	// start with (#2776): acme:asset:<id> rather than mcp:asset:<id>. Both
	// are read; stored references keep mcp:. Default "mcp".
	ReferenceScheme string `yaml:"reference_scheme"`
}

// ShutdownConfig configures graceful shutdown timing.
type ShutdownConfig struct {
	// GracePeriod is the maximum time to drain in-flight requests after
	// receiving a shutdown signal. Defaults to 25s (fits within K8s 30s
	// terminationGracePeriodSeconds with headroom for pre-shutdown delay).
	GracePeriod time.Duration `yaml:"grace_period"`

	// PreShutdownDelay is the time to sleep after marking the pod as
	// not-ready and before starting the HTTP drain. This gives the K8s
	// load balancer time to deregister the pod. Defaults to 2s.
	PreShutdownDelay time.Duration `yaml:"pre_shutdown_delay"`
}

// StreamableConfig configures the Streamable HTTP transport.
type StreamableConfig struct {
	// SessionTimeout is how long an idle session persists before cleanup.
	// Defaults to 30 minutes.
	SessionTimeout time.Duration `yaml:"session_timeout"`
	// Stateless disables session tracking (no Mcp-Session-Id validation).
	Stateless bool `yaml:"stateless"`
}

// PromptArgumentConfig defines an argument for a platform-level MCP prompt.
type PromptArgumentConfig struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Required    bool   `yaml:"required"`
}

// PromptConfig defines a platform-level MCP prompt.
type PromptConfig struct {
	Name        string                 `yaml:"name"`
	DisplayName string                 `yaml:"display_name"`
	Description string                 `yaml:"description"`
	Content     string                 `yaml:"content"`
	Arguments   []PromptArgumentConfig `yaml:"arguments"`
}

// TLSConfig configures TLS.
type TLSConfig struct {
	Enabled  bool   `yaml:"enabled"`
	CertFile string `yaml:"cert_file"`
	KeyFile  string `yaml:"key_file"`
}

// AuthConfig configures authentication.
type AuthConfig struct {
	OIDC           OIDCAuthConfig       `yaml:"oidc"`
	APIKeys        APIKeyAuthConfig     `yaml:"api_keys"`
	BrowserSession BrowserSessionConfig `yaml:"browser_session"`
	AllowAnonymous bool                 `yaml:"allow_anonymous"` // default: false
}

// OIDCAuthConfig configures OIDC authentication.
type OIDCAuthConfig struct {
	Enabled       bool     `yaml:"enabled"`
	Issuer        string   `yaml:"issuer"`
	ClientID      string   `yaml:"client_id"`
	ClientSecret  string   `yaml:"client_secret"` // #nosec G117 -- OIDC secret from admin config
	Audience      string   `yaml:"audience"`
	RoleClaimPath string   `yaml:"role_claim_path"`
	RolePrefix    string   `yaml:"role_prefix"`
	Scopes        []string `yaml:"scopes"` // default: [openid, profile, email]
}

// BrowserSessionConfig configures cookie-based browser sessions.
type BrowserSessionConfig struct {
	Enabled    bool          `yaml:"enabled"`
	CookieName string        `yaml:"cookie_name"` // default: "mcp_session"
	TTL        time.Duration `yaml:"ttl"`         // default: 8h
	SigningKey string        `yaml:"signing_key"` // base64-encoded HMAC key
	Secure     *bool         `yaml:"secure"`      // HTTPS-only cookie; defaults to true, set false only for local HTTP
	Domain     string        `yaml:"domain"`
	// SameSite is the cookie SameSite attribute: "lax" (default), "strict", or
	// "none". "none" requires secure=true and makes X-CSRF-Token the sole CSRF
	// defense (a startup warning is logged).
	SameSite string `yaml:"same_site"`
}

// IsSecure reports whether the session cookie carries the Secure attribute,
// defaulting to true (nil); set secure: false only for local HTTP.
func (b *BrowserSessionConfig) IsSecure() bool {
	if b.Secure == nil {
		return true
	}
	return *b.Secure
}

// APIKeyAuthConfig configures API key authentication.
type APIKeyAuthConfig struct {
	Enabled bool        `yaml:"enabled"`
	Keys    []APIKeyDef `yaml:"keys"`
}

// APIKeyDef defines an API key.
type APIKeyDef struct {
	Key         string   `yaml:"key"`
	Name        string   `yaml:"name"`
	Email       string   `yaml:"email"`
	Description string   `yaml:"description"`
	Roles       []string `yaml:"roles"`
	// Attributes are named values the key carries as claims, which a script
	// parameter bound to caller.<name> reads (#1846).
	Attributes map[string]string `yaml:"attributes"`
}

// OAuthConfig configures the OAuth server.
type OAuthConfig struct {
	Enabled    bool   `yaml:"enabled"`
	Issuer     string `yaml:"issuer"`
	SigningKey string `yaml:"signing_key"` // Base64-encoded HMAC key for JWT signing
	// PreviousSigningKeys are base64-encoded HMAC keys retained for verification
	// only after a signing-key rotation. New tokens are always signed with
	// SigningKey; tokens minted with a prior key still verify while that key
	// remains here. Rotate in two phases (add the new key here as verify-only
	// everywhere first, then promote it to signing_key) so no replica signs with
	// a key its peers have not yet learned; see the "Rotating the signing key"
	// runbook in docs/auth/oauth-server.md.
	PreviousSigningKeys []string `yaml:"previous_signing_keys"`
	// AllowEphemeralSigningKey permits an HTTP deployment to boot without a
	// configured signing_key, generating a per-process key instead. UNSAFE for
	// multi-replica deployments: each replica mints tokens its peers reject.
	// Intended only for single-replica HTTP dev setups. Default false.
	AllowEphemeralSigningKey bool                 `yaml:"allow_ephemeral_signing_key"`
	Clients                  []OAuthClientConfig  `yaml:"clients"`
	DCR                      DCRConfig            `yaml:"dcr"`
	RateLimit                OAuthRateLimitConfig `yaml:"rate_limit"`
	Upstream                 *UpstreamIDPConfig   `yaml:"upstream,omitempty"`
}

// errOAuthSigningKeyRequiredMsg is the message emitted by both the config
// validation gate and the boot-time signing-key gate when an HTTP OAuth
// deployment has no configured key. Shared so the two gates stay in sync.
const errOAuthSigningKeyRequiredMsg = "oauth.signing_key is required for http transport " +
	"(set oauth.allow_ephemeral_signing_key: true only for a single-replica dev setup)"

// requiresConfiguredSigningKey reports whether the deployment must supply an
// explicit OAuth signing key rather than fall back to a per-process ephemeral
// key. It is true when the OAuth server is enabled on an HTTP-family transport
// and the ephemeral escape hatch is not set: across replicas every token must be
// signed with the same key, or a replica rejects tokens minted by its peers
// (an intermittent-auth-failure class of bug). stdio is single-process by
// construction, so it keeps the auto-generate behavior.
func (c *Config) requiresConfiguredSigningKey() bool {
	return c.OAuth.Enabled &&
		isHTTPTransport(c.Server.Transport) &&
		!c.OAuth.AllowEphemeralSigningKey
}

// OAuthRateLimitConfig configures rate limiting for the unauthenticated OAuth
// /token and /register endpoints. Limiting is on by default (Enabled nil ==
// enabled); each endpoint has a per-IP limit plus an internal global backstop
// that bounds total throughput regardless of client attribution.
type OAuthRateLimitConfig struct {
	Enabled *bool `yaml:"enabled"`
	// TrustedProxies lists CIDRs whose X-Forwarded-For headers are trusted for
	// client attribution. Empty (the default) trusts none: the direct peer
	// address is used and forwarding headers are ignored, which is the correct
	// safe default when the deployment's proxy topology is unknown.
	TrustedProxies []string           `yaml:"trusted_proxies"`
	Token          OAuthRateLimitRule `yaml:"token"`    // default: 60 rpm, burst 10
	Register       OAuthRateLimitRule `yaml:"register"` // default: 10 rpm, burst 3
}

// OAuthRateLimitRule configures a single endpoint's per-IP limit.
type OAuthRateLimitRule struct {
	RequestsPerMinute int `yaml:"requests_per_minute"`
	Burst             int `yaml:"burst"`
}

// OAuthClientConfig defines a pre-registered OAuth client.
type OAuthClientConfig struct {
	ID           string   `yaml:"id"`
	Secret       string   `yaml:"secret"` // #nosec G117 -- API key secret from admin YAML config
	RedirectURIs []string `yaml:"redirect_uris"`
}

// DCRConfig configures Dynamic Client Registration.
type DCRConfig struct {
	Enabled bool `yaml:"enabled"`
	// AllowedRedirectPatterns are regex patterns for redirect URIs that
	// dynamically registered clients may use. The registration endpoint is
	// unauthenticated, so registration is denied when this is empty unless
	// AllowAllRedirectURIs explicitly opts out of pattern matching.
	AllowedRedirectPatterns []string `yaml:"allowed_redirect_patterns"`
	AllowAllRedirectURIs    bool     `yaml:"allow_all_redirect_uris"`
}

// UpstreamIDPConfig configures the upstream identity provider (e.g., Keycloak).
type UpstreamIDPConfig struct {
	Issuer       string `yaml:"issuer"`        // OIDC issuer URL (any OIDC-compliant IdP, e.g. Keycloak)
	ClientID     string `yaml:"client_id"`     // MCP Server's client ID in the upstream IdP
	ClientSecret string `yaml:"client_secret"` // #nosec G117 -- MCP Server's client secret from admin YAML config
	RedirectURI  string `yaml:"redirect_uri"`  // Callback URL (e.g., http://localhost:8080/oauth/callback)

	// AuthorizationEndpoint and TokenEndpoint optionally override OIDC discovery.
	// By default the broker discovers these from
	// <issuer>/.well-known/openid-configuration; set them only for IdPs whose
	// discovery document is broken or unreachable. Discovery is skipped entirely
	// only when BOTH are set.
	AuthorizationEndpoint string `yaml:"authorization_endpoint,omitempty"`
	TokenEndpoint         string `yaml:"token_endpoint,omitempty"`
}

// DatabaseConfig configures the database connection.
type DatabaseConfig struct {
	DSN          string `yaml:"dsn"`
	MaxOpenConns int    `yaml:"max_open_conns"`
}

// Persona configuration lives in internal/platform/personacfg, which also
// holds the one conversion from a definition to the runtime persona. Aliased
// here so a config file and every caller naming platform.PersonaDef are
// unchanged.
type (
	// PersonasConfig holds persona definitions.
	PersonasConfig = personacfg.PersonasConfig
	// PersonaDef defines a persona.
	PersonaDef = personacfg.PersonaDef
	// APIRouteDef defines one per-(connection, method, path) API gateway rule.
	APIRouteDef = personacfg.APIRouteDef
	// ToolRulesDef defines tool access rules.
	ToolRulesDef = personacfg.ToolRulesDef
	// ConnectionRulesDef defines connection access rules in config.
	ConnectionRulesDef = personacfg.ConnectionRulesDef
	// ContextDef defines per-persona context overrides.
	ContextDef = personacfg.ContextDef
	// RoleMappingConfig configures role mapping.
	RoleMappingConfig = personacfg.RoleMappingConfig
)

// ToolsConfig configures global tool visibility filtering for tools/list responses.
// This is a visibility filter to reduce token usage — not a security boundary.
// Persona auth continues to gate tools/call independently. ResultBudget is
// the context budget on a model's tool results (#1878).
type ToolsConfig struct {
	Allow                []string            `yaml:"allow"`
	Deny                 []string            `yaml:"deny"`
	DescriptionOverrides map[string]string   `yaml:"description_overrides"`
	ResultBudget         resultbudget.Config `yaml:"result_budget"`
}

// SemanticConfig configures the semantic layer. With a database the platform
// catalog is the semantic layer; Provider "noop" turns it off.
type SemanticConfig struct {
	Provider string      `yaml:"provider"` // "" (the platform catalog), "noop"
	Cache    CacheConfig `yaml:"cache"`
}

// CacheConfig configures caching.
type CacheConfig struct {
	Enabled bool          `yaml:"enabled"`
	TTL     time.Duration `yaml:"ttl"`
}

// QueryConfig configures the query provider.
type QueryConfig struct {
	Provider string `yaml:"provider"` // "trino", "noop"
	Instance string `yaml:"instance"`
}

// EnrichmentConfig configures cross-enrichment.
type EnrichmentConfig struct {
	// The two cross-enrichment flags default to true (nil = enabled). They are
	// the platform's core differentiator and are read-only: each no-ops safely
	// when the semantic provider is absent, so defaulting on is safe and removes
	// the need to opt every deployment into enrichment. Set the flag to false
	// explicitly to disable. Read via the Is*Enabled helpers.
	TrinoSemanticEnrichment *bool              `yaml:"trino_semantic_enrichment"`
	EstimateRowCounts       bool               `yaml:"estimate_row_counts"`
	SessionDedup            SessionDedupConfig `yaml:"session_dedup"`

	// UnwrapJSON defaults the unwrap_json parameter to true on trino_query
	// and trino_execute, so single-row VARCHAR-of-JSON responses (e.g. from
	// OpenSearch/Elasticsearch raw_query) are returned as parsed objects
	// instead of double-encoded strings. Defaults to true (nil = enabled).
	UnwrapJSON *bool `yaml:"unwrap_json"`

	// ColumnContextFiltering limits column-level semantic enrichment to
	// columns referenced in the SQL query. Saves tokens when queries
	// touch a subset of a wide table. Defaults to true (nil = enabled).
	ColumnContextFiltering *bool `yaml:"column_context_filtering"`

	// LineageInheritance lets a column with no description or glossary terms
	// of its own show the same-named column's from the nearest upstream
	// dataset in the catalog's lineage (up to two hops), marked with where it
	// came from, from datasets the caller's persona reaches. Defaults to true
	// (nil = enabled). Issue #2130.
	LineageInheritance *bool `yaml:"lineage_inheritance"`

	// SemanticFallback enables the issue #444 fallback path: when a
	// URN-equality lookup for a Trino table misses on the semantic
	// provider, the platform calls SearchTables with Mode=semantic
	// and surfaces the top hit as a SUGGESTED match (annotated with
	// match_kind=semantic so the model knows it is similarity-
	// inferred, not URN-resolved). Audit rows record
	// enrichment_match_kind so operators can measure false-positive
	// rate. Default off.
	SemanticFallback *bool `yaml:"semantic_fallback"`

	// SemanticFallbackTopK is how many similarity-search hits the
	// fallback surfaces per miss. Default 1. Caps at 10 to keep
	// suggested-match output bounded; operators wanting broader
	// recall should adjust persona scope or query patterns, not
	// flood the response with low-rank suggestions.
	SemanticFallbackTopK *int `yaml:"semantic_fallback_top_k"`

	// MemoryLimit caps how many memory records the platform recalls and
	// renders into the memory_context enrichment block per tool call.
	// Defaults to 5 (nil = 5). Issue #761.
	MemoryLimit *int `yaml:"memory_limit"`

	// MemoryContextBudgetBytes bounds the byte size of the rendered memory
	// summaries appended per tool call. Records beyond the budget are listed
	// as compact id+reference stubs (still fetchable, not dropped); at least
	// one record is always rendered. Defaults to 1500 (nil = 1500). Set to 0
	// to disable the budget (render every recalled record). Issue #761.
	MemoryContextBudgetBytes *int `yaml:"memory_context_budget_bytes"`

	// MemorySummaryBytes caps each rendered memory record to a summary-first
	// excerpt so the agent fetches the full record by reference only when it
	// matters. Defaults to 280 (nil = 280). Set to 0 to render full content.
	// Issue #761.
	MemorySummaryBytes *int `yaml:"memory_summary_bytes"`
}

// IsUnwrapJSONEnabled returns whether unwrap_json defaults to true,
// defaulting to true when not explicitly set.
func (c *EnrichmentConfig) IsUnwrapJSONEnabled() bool {
	if c.UnwrapJSON == nil {
		return true
	}
	return *c.UnwrapJSON
}

// IsColumnContextFilteringEnabled returns whether column context filtering
// is enabled, defaulting to true when not explicitly set.
func (c *EnrichmentConfig) IsColumnContextFilteringEnabled() bool {
	if c.ColumnContextFiltering == nil {
		return true
	}
	return *c.ColumnContextFiltering
}

// IsLineageInheritanceEnabled reports whether columns inherit curation along
// the catalog's lineage, defaulting to true when not explicitly set.
func (c *EnrichmentConfig) IsLineageInheritanceEnabled() bool {
	if c.LineageInheritance == nil {
		return true
	}
	return *c.LineageInheritance
}

// IsTrinoSemanticEnrichmentEnabled reports whether Trino results are enriched
// with semantic context, defaulting to true when not explicitly set. The
// enrichment no-ops when no semantic provider is configured.
func (c *EnrichmentConfig) IsTrinoSemanticEnrichmentEnabled() bool {
	return c.TrinoSemanticEnrichment == nil || *c.TrinoSemanticEnrichment
}

// defaultSemanticFallbackTopK is the default number of similarity-
// search results surfaced per URN miss when the semantic fallback
// fires.
const defaultSemanticFallbackTopK = 1

// maxSemanticFallbackTopK caps the configurable top-K so a stray
// large value cannot dominate a response with low-rank suggestions.
const maxSemanticFallbackTopK = 10

// IsSemanticFallbackEnabled returns whether the issue #444 fallback
// is enabled. Defaults to false; operators opt in explicitly because
// similarity matches are heuristic and may surface false positives.
func (c *EnrichmentConfig) IsSemanticFallbackEnabled() bool {
	if c.SemanticFallback == nil {
		return false
	}
	return *c.SemanticFallback
}

// EffectiveSemanticFallbackTopK returns the configured top-K for the
// semantic fallback, clamped to [1, maxSemanticFallbackTopK]. Returns
// defaultSemanticFallbackTopK when unset; clamps to bounds when set
// outside the valid range.
func (c *EnrichmentConfig) EffectiveSemanticFallbackTopK() int {
	if c.SemanticFallbackTopK == nil {
		return defaultSemanticFallbackTopK
	}
	k := *c.SemanticFallbackTopK
	if k < 1 {
		return 1
	}
	if k > maxSemanticFallbackTopK {
		return maxSemanticFallbackTopK
	}
	return k
}

// Memory-enrichment budget defaults (issue #761). The limit preserves the
// historical hardcoded count; the byte budget and summary cap are new bounds
// tuned so a mature deployment's per-query enrichment stays a supporting note
// rather than crowding out the analyzed data.
const (
	defaultMemoryLimit              = 5
	defaultMemoryContextBudgetBytes = 1500
	defaultMemorySummaryBytes       = 280
)

// EffectiveMemoryLimit returns the configured memory-enrichment record limit,
// defaulting to 5 when unset and flooring non-positive values at the default.
func (c *EnrichmentConfig) EffectiveMemoryLimit() int {
	if c.MemoryLimit == nil || *c.MemoryLimit <= 0 {
		return defaultMemoryLimit
	}
	return *c.MemoryLimit
}

// EffectiveMemoryContextBudgetBytes returns the configured memory_context byte
// budget, defaulting to 1500 when unset. A configured 0 disables the budget
// (every recalled record is rendered); negative values are treated as the
// default rather than as "disabled" to avoid a stray sign silently unbounding
// the payload.
func (c *EnrichmentConfig) EffectiveMemoryContextBudgetBytes() int {
	if c.MemoryContextBudgetBytes == nil {
		return defaultMemoryContextBudgetBytes
	}
	if *c.MemoryContextBudgetBytes < 0 {
		return defaultMemoryContextBudgetBytes
	}
	return *c.MemoryContextBudgetBytes
}

// EffectiveMemorySummaryBytes returns the configured per-record summary cap,
// defaulting to 280 when unset. A configured 0 disables truncation (full
// content is rendered); negative values fall back to the default.
func (c *EnrichmentConfig) EffectiveMemorySummaryBytes() int {
	if c.MemorySummaryBytes == nil {
		return defaultMemorySummaryBytes
	}
	if *c.MemorySummaryBytes < 0 {
		return defaultMemorySummaryBytes
	}
	return *c.MemorySummaryBytes
}

// SessionDedupConfig configures session-level metadata deduplication. It lives in
// the dedup sub-package (extracted to keep pkg/platform under its size budget);
// the alias keeps the platform.SessionDedupConfig name stable for callers.
type SessionDedupConfig = dedup.Config

// TuningConfig configures AI tuning.
type TuningConfig struct {
	Rules      RulesConfig `yaml:"rules"`
	PromptsDir string      `yaml:"prompts_dir"`
}

// RulesConfig configures operational rules.
type RulesConfig struct {
	QualityThreshold float64 `yaml:"quality_threshold"`
}

// Audit delivery modes select how an audit event travels from the middleware to
// the store. See AuditConfig.Delivery.
const (
	// AuditDeliveryAsync (the default) enqueues each event on the bounded async
	// writer: the tool call is never blocked, but a sustained store outage sheds
	// events (counted by audit_events_dropped_total).
	AuditDeliveryAsync = "async"

	// AuditDeliverySync writes each event on the request goroutine with a
	// per-write timeout. It trades tool-call latency for backpressure and zero
	// queue-overflow drops, which compliance deployments require.
	AuditDeliverySync = "sync"
)

// AuditConfig configures audit logging.
// Enabled by default when a database is available. Set enabled: false to disable.
// LogToolCalls is also enabled by default (nil = enabled) whenever audit is
// enabled; set log_tool_calls: false to keep audit on but skip per-tool-call rows.
type AuditConfig struct {
	Enabled      *bool `yaml:"enabled"`
	LogToolCalls *bool `yaml:"log_tool_calls"`
	// LogParameters controls whether tool-call arguments are stored on the
	// event. Enabled by default (nil = enabled); set log_parameters: false to
	// store a null Parameters field when the arguments may carry sensitive data
	// that even redaction cannot make safe to retain.
	LogParameters *bool `yaml:"log_parameters"`
	// RedactKeys lists top-level argument keys whose values are replaced with
	// "[REDACTED]" in the middleware, before the event ever leaves the request
	// path. Matching is case-insensitive; nested keys are not matched (top-level
	// only, by design).
	RedactKeys []string `yaml:"redact_keys"`
	// Delivery selects the store-write path: "async" (default) or "sync". See
	// the Audit delivery mode constants.
	Delivery      string `yaml:"delivery"`
	RetentionDays int    `yaml:"retention_days"`
	// ParameterLimits bound one row's arguments (#2970).
	audit.ParameterLimits `yaml:",inline"`
}

// IsToolCallLoggingEnabled reports whether per-tool-call audit logging is
// enabled. It requires audit itself to be enabled and defaults to true when
// log_tool_calls is not explicitly set.
func (c *AuditConfig) IsToolCallLoggingEnabled() bool {
	return !isExplicitlyDisabled(c.Enabled) && !isExplicitlyDisabled(c.LogToolCalls)
}

// IsParameterLoggingEnabled reports whether tool-call parameters are stored on
// audit events. Defaults to true (nil = enabled); set log_parameters: false to
// store a null Parameters field.
func (c *AuditConfig) IsParameterLoggingEnabled() bool {
	return !isExplicitlyDisabled(c.LogParameters)
}

// normalizedDelivery returns the trimmed, lowercased delivery value.
func (c *AuditConfig) normalizedDelivery() string {
	return strings.ToLower(strings.TrimSpace(c.Delivery))
}

// DeliveryMode returns the effective audit delivery mode, defaulting to async
// when unset. An unrecognized value also resolves to async here; callers that
// must reject a typo (config validation, boot) use ValidateDelivery instead.
func (c *AuditConfig) DeliveryMode() string {
	if c.normalizedDelivery() == AuditDeliverySync {
		return AuditDeliverySync
	}
	return AuditDeliveryAsync
}

// ValidateDelivery rejects an unrecognized audit.delivery value so a typo like
// "synch" fails fast at boot instead of silently resolving to async and
// dropping the durability guarantee a compliance deployment asked for.
func (c *AuditConfig) ValidateDelivery() error {
	switch c.normalizedDelivery() {
	case "", AuditDeliveryAsync, AuditDeliverySync:
		return nil
	default:
		return fmt.Errorf("audit.delivery=%q is invalid (want %q or %q)",
			c.Delivery, AuditDeliveryAsync, AuditDeliverySync)
	}
}

// ObservabilityConfig configures the portal-facing observability
// features that read from Prometheus. The metrics emitters themselves
// are configured via environment (see pkg/observability/config.go);
// this YAML section configures the authenticated PromQL query proxy
// that the portal uses to read those metrics back.
type ObservabilityConfig struct {
	Prometheus PrometheusConfig `yaml:"prometheus"`
}

// PrometheusConfig points the PromQL query proxy at a Prometheus
// instance. An empty URL leaves the proxy unconfigured: its endpoints
// return 503 so the portal can render a clean empty state.
type PrometheusConfig struct {
	URL       string          `yaml:"url"`
	Timeout   time.Duration   `yaml:"timeout"`
	BasicAuth BasicAuthConfig `yaml:"basic_auth"`
	// RateLimitPerSecond caps proxied queries per persona per second.
	// Zero selects the default (10).
	RateLimitPerSecond int `yaml:"rate_limit_per_second"`
}

// BasicAuthConfig holds optional HTTP basic-auth credentials forwarded
// to Prometheus. Both empty means no auth header is sent.
type BasicAuthConfig struct {
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

// MCPAppsConfig configures MCP Apps support for interactive UI components.
type MCPAppsConfig struct {
	// Enabled is the master switch for MCP Apps support.
	// Nil (not set) defaults to true — the built-in platform-info app is always registered.
	// Set to false explicitly to disable all MCP Apps.
	Enabled *bool `yaml:"enabled"`

	// Apps configures individual MCP Apps.
	Apps map[string]AppConfig `yaml:"apps"`
}

// IsEnabled returns whether MCP Apps support is enabled.
// Defaults to true when not explicitly set.
func (c *MCPAppsConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// AppConfig configures an individual MCP App.
type AppConfig struct {
	// Enabled controls whether this app is active.
	Enabled bool `yaml:"enabled"`

	// Tools lists the tool names this app attaches to.
	Tools []string `yaml:"tools"`

	// AssetsPath is the absolute filesystem path to the app's assets directory.
	// This should point to a directory containing the app's HTML/JS/CSS files.
	// Optional for built-in apps that use embedded assets; setting it overrides the embedded content.
	AssetsPath string `yaml:"assets_path"`

	// ResourceURI is the MCP resource URI for this app (e.g., "ui://query-results").
	// If not specified, defaults to "ui://<app-name>".
	ResourceURI string `yaml:"resource_uri"`

	// EntryPoint is the main HTML file within AssetsPath (e.g., "index.html").
	// Defaults to "index.html" if not specified.
	EntryPoint string `yaml:"entry_point"`

	// CSP defines Content Security Policy requirements for the app.
	CSP *CSPAppConfig `yaml:"csp"`

	// Config holds app-specific configuration that will be injected
	// into the HTML as JSON.
	Config map[string]any `yaml:"config"`
}

// CSPAppConfig defines Content Security Policy requirements for an MCP App.
type CSPAppConfig struct {
	// ResourceDomains lists origins for static resources (scripts, images, styles, fonts).
	ResourceDomains []string `yaml:"resource_domains"`

	// ConnectDomains lists origins for network requests (fetch/XHR/WebSocket).
	ConnectDomains []string `yaml:"connect_domains"`

	// FrameDomains lists origins for nested iframes.
	FrameDomains []string `yaml:"frame_domains"`

	// ClipboardWrite requests write access to the clipboard.
	ClipboardWrite bool `yaml:"clipboard_write"`
}

// ResourcesConfig configures MCP resource templates and managed resources.
type ResourcesConfig struct {
	// Enabled gates the schema/glossary/availability resource templates.
	// Read-only serving, so it defaults to true (nil = enabled); set false to
	// disable. Read via IsEnabled.
	Enabled *bool               `yaml:"enabled"`
	Custom  []CustomResourceDef `yaml:"custom"`  // always registered when non-empty
	Managed ManagedResourcesCfg `yaml:"managed"` // human-uploaded resources via portal
	// Index decides how a resource is indexed for search when its writer does
	// not say (#2111); see internal/indexpolicy.
	Index indexpolicy.Config `yaml:"index"`
}

// IsEnabled reports whether the resource templates are served, defaulting to
// true when not explicitly set.
func (c *ResourcesConfig) IsEnabled() bool {
	return c.Enabled == nil || *c.Enabled
}

// defaultManagedResourcesS3Bucket is the default S3 bucket for managed resources.
const defaultManagedResourcesS3Bucket = "managed-resources"

// ManagedResourcesCfg configures human-uploaded resources stored in S3/Postgres.
// Enabled by default when a database is available. Set enabled: false to disable.
type ManagedResourcesCfg struct {
	Enabled      *bool  `yaml:"enabled"`       // nil = auto (enabled when DB available)
	URIScheme    string `yaml:"uri_scheme"`    // default: "mcp", written out as server.reference_scheme (#2776)
	S3Connection string `yaml:"s3_connection"` // name of S3 toolkit instance
	S3Bucket     string `yaml:"s3_bucket"`     // bucket for resource blobs (default: "managed-resources")
	// MaxVersions caps the content revisions a resource keeps, counting the
	// current one; a revision past the cap prunes the oldest blob (#1014).
	// Non-positive selects resource.DefaultMaxVersions (10), and a value below
	// 2 is raised to 2 (a cap of 1 would keep no history at all).
	MaxVersions int `yaml:"max_versions"`
	// MaxUploadBytes is the largest file the resource write routes accept
	// (#1628); non-positive selects resource.MaxUploadBytes (1 GiB, #2069). It
	// bounds bytes streamed, not held (#1631, #2395). See configuration.md.
	MaxUploadBytes int64 `yaml:"max_upload_bytes"`
	// TableRegistrationMaxBytes is the largest CSV or JSON-lines file a table
	// registration reads whole (#2069), else 100 MB; a larger CSV converts to
	// Parquet up to MaxUploadBytes (#3147). Parquet registers at any size.
	TableRegistrationMaxBytes int64 `yaml:"table_registration_max_bytes"`
	// Extract bounds manage_resource extract (#1879): the largest member, the
	// most the selected members may add up to, how many entries an archive
	// may hold, and how far a member may expand past its compressed size.
	// Each non-positive field takes its default (2 GiB, 4 GiB, 10000, 500).
	// It is apart from MaxUploadBytes on purpose: an archive is delivered by
	// an upstream rather than picked at an upload form, and the file inside
	// it is routinely larger than anything a person uploads.
	Extract unarchive.Limits `yaml:"extract"`
}

// Limits is what this section says of the limits an administrator may set
// over it in Admin > Settings > Resources (#3572).
func (c ManagedResourcesCfg) Limits() resourcelimits.Config {
	return resourcelimits.Config{MaxUploadBytes: c.MaxUploadBytes, Extract: c.Extract}
}

// CustomResourceDef defines a user-configured static MCP resource.
type CustomResourceDef struct {
	URI         string `yaml:"uri"`
	Name        string `yaml:"name"`
	Description string `yaml:"description,omitempty"`
	MIMEType    string `yaml:"mime_type"`
	Content     string `yaml:"content,omitempty"`      // inline text/JSON/SVG
	ContentFile string `yaml:"content_file,omitempty"` // absolute or relative path
}

// ThumbnailsConfig configures the tiles the platform draws of every asset,
// resource and collection (#1787). It lives in the thumbworker seam that reads
// it; the alias keeps the section beside the rest of the platform's config.
type ThumbnailsConfig = thumbworker.Config

// ProgressConfig configures progress notifications during tool execution.
// Enabled by default (nil = enabled); set enabled: false to disable.
type ProgressConfig struct {
	Enabled *bool `yaml:"enabled"`
}

// IsEnabled reports whether progress notifications are enabled, defaulting
// to true when not explicitly set.
func (c *ProgressConfig) IsEnabled() bool {
	return !isExplicitlyDisabled(c.Enabled)
}

// ClientLoggingConfig configures server-to-client log message notifications.
// Enabled by default (nil = enabled); set enabled: false to disable.
type ClientLoggingConfig struct {
	Enabled *bool `yaml:"enabled"`
}

// IsEnabled reports whether client logging is enabled, defaulting to true
// when not explicitly set.
func (c *ClientLoggingConfig) IsEnabled() bool {
	return !isExplicitlyDisabled(c.Enabled)
}

// IconsConfig configures visual metadata for tools, resources, and prompts.
type IconsConfig struct {
	// Enabled is the master switch for icon injection.
	// Enabled by default (nil = enabled); set enabled: false to disable.
	Enabled *bool `yaml:"enabled"`

	// Tools maps tool names to their icon definitions.
	Tools map[string]IconDef `yaml:"tools"`

	// Resources maps resource URI templates to their icon definitions.
	Resources map[string]IconDef `yaml:"resources"`

	// Prompts maps prompt names to their icon definitions.
	Prompts map[string]IconDef `yaml:"prompts"`
}

// IsEnabled reports whether icon injection is enabled, defaulting to true
// when not explicitly set.
func (c *IconsConfig) IsEnabled() bool {
	return !isExplicitlyDisabled(c.Enabled)
}

// IconDef defines an icon for config-driven injection.
type IconDef struct {
	// Source is the icon URL (HTTP/HTTPS) or data URI.
	Source string `yaml:"src"`

	// MIMEType is the optional MIME type (e.g., "image/svg+xml").
	MIMEType string `yaml:"mime_type,omitempty"`
}

// ElicitationConfig configures user confirmation for expensive operations.
type ElicitationConfig struct {
	// Enabled is the master switch for all elicitation features.
	// Enabled by default (nil = enabled); set enabled: false to disable.
	Enabled *bool `yaml:"enabled"`

	// CostEstimation configures query cost estimation and confirmation.
	CostEstimation CostEstimationConfig `yaml:"cost_estimation"`

	// PIIConsent configures PII access consent.
	PIIConsent PIIConsentConfig `yaml:"pii_consent"`
}

// IsEnabled reports whether elicitation is enabled, defaulting to true when
// not explicitly set.
func (c *ElicitationConfig) IsEnabled() bool {
	return !isExplicitlyDisabled(c.Enabled)
}

// CostEstimationConfig configures query cost estimation.
type CostEstimationConfig struct {
	// Enabled controls whether query cost estimation triggers elicitation.
	// Off by default (nil = off, #2586): the row limit already bounds a result.
	Enabled *bool `yaml:"enabled"`

	// RowThreshold is the estimated rows a query returns (capped by its row
	// limit) above which confirmation is requested. Default: 1000000.
	RowThreshold int64 `yaml:"row_threshold"`
}

// IsEnabled reports whether cost estimation is enabled; unset is off (#2586).
func (c *CostEstimationConfig) IsEnabled() bool { return c.Enabled != nil && *c.Enabled }

// PIIConsentConfig configures PII access consent.
type PIIConsentConfig struct {
	// Enabled controls whether PII table access triggers elicitation.
	// Enabled by default (nil = enabled); set enabled: false to disable.
	Enabled *bool `yaml:"enabled"`
}

// IsEnabled reports whether PII consent prompting is enabled, defaulting to
// true when not explicitly set.
func (c *PIIConsentConfig) IsEnabled() bool {
	return !isExplicitlyDisabled(c.Enabled)
}

// WorkflowConfig configures the search-first gate that refuses Trino query
// tools until a discovery tool has been called in the session.
type WorkflowConfig struct {
	// RequireSearch is the search-first hard gate. Enabled by default
	// (nil = enabled); set require_search: false to fully disable gating.
	// When enabled, query tools are refused (the handler never runs) until a
	// discovery tool has been called at least once in the session.
	RequireSearch *bool `yaml:"require_search"`

	// DiscoveryTools lists tool names that satisfy the gate.
	// Defaults to just "search", the universal discovery front door.
	DiscoveryTools []string `yaml:"discovery_tools"`

	// QueryTools lists tool names that are gated by discovery.
	// Defaults to trino_query and trino_execute.
	QueryTools []string `yaml:"query_tools"`

	// RequireSchema refuses SQL against a table whose columns the session has
	// not read, returning its schema (#2386). Default on; false turns it off.
	RequireSchema *bool `yaml:"require_schema"`
}

// IsRequireSchemaEnabled reports whether the schema gate refuses, default true.
func (c *WorkflowConfig) IsRequireSchemaEnabled() bool {
	return !isExplicitlyDisabled(c.RequireSchema)
}

// IsRequireSearchEnabled reports whether the search-first gate is enabled,
// defaulting to true when not explicitly set.
func (c *WorkflowConfig) IsRequireSearchEnabled() bool {
	return !isExplicitlyDisabled(c.RequireSearch)
}

// ScriptsConfig configures managed-script execution. Authoring needs no
// configuration; what a deployment chooses here is how long the record of what
// its automations did is kept, and which bucket destinations scripts may
// write to.
type ScriptsConfig struct {
	// RunRetentionDays is how long a finished run row is kept. It defaults to
	// a year, far beyond the queue-shaped retention of the notification table,
	// because a scheduled script's run history is its refresh history — what a
	// dashboard was showing and when it last succeeded — which people read.
	// Zero or negative takes the default.
	RunRetentionDays int `yaml:"run_retention_days"`

	// Destinations declares the named bucket destinations a script's
	// platform.export may write to, each a complete address: the platform S3
	// connection, the bucket, and an optional key prefix. A run resolves the
	// name a script writes against this list at run time, so repointing a
	// destination here takes effect on the next run. The portal is built in
	// and never declared.
	Destinations []script.Destination `yaml:"destinations"`

	// Worker decides whether this replica executes queued runs or only
	// enqueues them for another deployment to execute.
	Worker ScriptsWorkerConfig `yaml:"worker"`
	// SQL bounds how long a statement may run (#2073), Draft an administrator's run_draft (#2117).
	SQL   scriptstmt.Config    `yaml:"sql"`
	Draft scriptbgdraft.Config `yaml:"draft"`
	// Events bounds the runs a script's webhook source enqueues (#2332).
	Events ScriptsEventsConfig `yaml:"events"`
}

// ScriptsEventsConfig bounds event runs (#2332): a script that names a
// webhook source holds at most MaxQueued pending event runs, and an event
// past them is recorded as a run with status skipped_backlog and never
// executed. Zero or negative takes the default, 100.
type ScriptsEventsConfig struct {
	MaxQueued int `yaml:"max_queued"`
}

// ScriptDestinations returns the configured destinations normalized, with the
// kind defaulted to s3: configuration declares only bucket destinations.
func (c *ScriptsConfig) ScriptDestinations() []script.Destination {
	out := make([]script.Destination, 0, len(c.Destinations))
	for _, d := range c.Destinations {
		d = d.Normalized()
		if d.Kind == "" {
			d.Kind = script.DestinationKindS3
		}
		out = append(out, d)
	}
	return out
}

// ScriptsWorkerConfig configures the run worker on this replica.
type ScriptsWorkerConfig struct {
	// Enabled runs the queue worker here. Nil (the default) runs it, so the
	// single-binary deployment executes what it enqueues. False leaves the
	// replica serving, enqueueing, and waiting on results while a separate
	// deployment with the worker on claims and executes them, which is how
	// script execution is scaled and isolated apart from serving.
	Enabled *bool `yaml:"enabled"`

	// Config is how many runs this replica executes at once and a platform
	// run's ceilings (#1843), owned by the admission policy that reads it.
	scriptadmit.Config `yaml:",inline"`
}

// IsWorkerEnabled reports whether this replica claims and executes queued runs,
// defaulting to true when not explicitly set.
func (c *ScriptsConfig) IsWorkerEnabled() bool {
	return !isExplicitlyDisabled(c.Worker.Enabled)
}

// RunRetention returns the configured run retention, applying the default when
// unset.
func (c *ScriptsConfig) RunRetention() time.Duration {
	return scriptexec.RetentionDays(c.RunRetentionDays)
}

// CallsConfig configures the catalog of recorded data-access calls (#1321).
// Nothing here turns the catalog on: it is written from the audit pipeline and
// so exists wherever audit does. What a deployment chooses is how long a call
// that came to nothing is kept, and whose calls are worth keeping at all.
type CallsConfig struct {
	// RetentionDays is how long a recorded call is kept when nothing came of
	// it. A record an asset or a capture cites, one that was promoted or
	// declined, and one another session re-ran are evidence and are never
	// swept, whatever their age. Zero or negative takes the default (90 days).
	RetentionDays int `yaml:"retention_days"`

	// ExcludePersonas names the personas whose calls are machinery: audited
	// and not cataloged, with the records they wrote before being named here
	// swept whatever their age. Empty catalogs every call. The rule and the
	// reasoning behind keying on persona live with the catalog itself
	// (internal/platform/callrecord/exclusion.go, #1614).
	ExcludePersonas []string `yaml:"exclude_personas"`
}

// NotificationsConfig configures the email notification substrate: the
// delivery queue, send worker, and daily digest scheduling. SMTP connection
// settings are admin-configured at runtime (platform_settings), not here.
type NotificationsConfig struct {
	// Enabled is the master switch for notification enqueue and delivery.
	// Enabled by default when a database is available (nil = enabled); set
	// enabled: false to disable.
	Enabled *bool `yaml:"enabled"`

	// DigestHourUTC is the UTC hour of day (0-23) daily digest emails are
	// scheduled for. Defaults to 13:00 UTC.
	DigestHourUTC *int `yaml:"digest_hour_utc"`

	// InboxRetentionDays is how long a notification addressed to a person is
	// kept in their Inbox, whatever was emailed (#2906). Unset or below one
	// day is 90 (notifydelivery.InboxRetention).
	InboxRetentionDays *int `yaml:"inbox_retention_days"`

	// PeoplePerHour is how many people one person's messages to others by
	// name, and their automations' messages, may reach in an hour (#3044).
	// Unset or below one is 100.
	PeoplePerHour int `yaml:"people_per_hour"`
}

// DefaultDigestHourUTC is the digest send hour applied when unset.
const DefaultDigestHourUTC = 13

// maxHourOfDay bounds a valid hour-of-day value.
const maxHourOfDay = 23

// IsEnabled reports whether email notifications are enabled, defaulting to
// true when not explicitly set.
func (c *NotificationsConfig) IsEnabled() bool {
	return !isExplicitlyDisabled(c.Enabled)
}

// DigestHour returns the configured digest hour clamped to [0,23], applying
// the default when unset.
func (c *NotificationsConfig) DigestHour() int {
	if c.DigestHourUTC == nil {
		return DefaultDigestHourUTC
	}
	h := *c.DigestHourUTC
	if h < 0 || h > maxHourOfDay {
		return DefaultDigestHourUTC
	}
	return h
}

// SessionGateConfig configures the session initialization gate that requires
// agents to call platform_info before using any other tool.
type SessionGateConfig struct {
	// Enabled activates the session initialization gate.
	Enabled bool `yaml:"enabled"`

	// InitTool is the tool that initializes the session (default: "platform_info").
	InitTool string `yaml:"init_tool"`

	// ExemptTools lists tool names that bypass the gate (e.g., "list_connections").
	ExemptTools []string `yaml:"exempt_tools"`
}

// RateLimitConfig configures the per-identity token-bucket limiter on
// authenticated MCP tools/call requests (issue #929). It is a safety net, not
// a throughput throttle: the default limit is generous enough that ordinary
// interactive and agent use never touches it, but a runaway agent loop or a
// compromised account hammering an expensive tool is bounded before it can
// saturate the audit pipeline, the shared database pool, or an upstream
// (Trino, S3, a proxied MCP server).
//
// The limit is per authenticated user (see PlatformContext.RateLimitKey), not
// per IP: a multi-user connector delivers every user's traffic from one egress
// address, so per-IP limiting would be both useless (one bucket for everyone)
// and harmful (one busy user starves the rest). Keying on identity matches the
// abuse shape the limiter exists to catch — a single runaway authenticated
// principal — regardless of source address.
//
// The bucket is in-memory per replica: behind a load balancer the effective
// ceiling is (replica count x the configured limit). This is intentional for a
// backstop — distributed coordination (Redis/DB round-trips on the hot tool
// path) is not warranted to bound abuse that per-replica limiting already
// bounds. Size the limit with the per-replica semantics in mind.
type RateLimitConfig struct {
	// Enabled toggles the limiter. Enabled by default (nil = enabled); set
	// enabled: false to remove the limiter from the chain entirely. The
	// generous default keeps default-on safe for existing deployments.
	Enabled *bool `yaml:"enabled"`

	// RequestsPerMinute is the sustained per-user tools/call rate. Non-positive
	// values fall back to the default (defaultRateLimitRPM).
	RequestsPerMinute int `yaml:"requests_per_minute"`

	// Burst is the token-bucket depth: the largest instantaneous burst a single
	// user may issue before the sustained rate governs. Non-positive values fall
	// back to the default (defaultRateLimitBurst).
	Burst int `yaml:"burst"`

	// ExemptTools lists tool names that are never rate limited. platform_info is
	// always exempt (added implicitly) so a throttled agent can still re-read
	// the platform guidance it needs to back off intelligently; add others here.
	ExemptTools []string `yaml:"exempt_tools"`
}

// Rate-limit defaults. The limit is a backstop, so the defaults are deliberately
// high: 240 requests/minute is 4 sustained tool calls per second per user, and a
// burst of 60 absorbs a short flurry of parallel calls. A misbehaving agent loop
// issuing tens of calls per second drains the burst in ~1.5s and is then held to
// 4/s; normal interactive and agent workflows never approach either bound.
const (
	defaultRateLimitRPM   = 240
	defaultRateLimitBurst = 60
)

// IsEnabled reports whether the per-user tool-call rate limiter is enabled,
// defaulting to true when not explicitly set.
func (c *RateLimitConfig) IsEnabled() bool {
	return !isExplicitlyDisabled(c.Enabled)
}

// EffectiveRPM returns the configured sustained rate, or the default when the
// operator left it unset or non-positive.
func (c *RateLimitConfig) EffectiveRPM() int {
	if c.RequestsPerMinute <= 0 {
		return defaultRateLimitRPM
	}
	return c.RequestsPerMinute
}

// EffectiveBurst returns the configured bucket depth, or the default when the
// operator left it unset or non-positive.
func (c *RateLimitConfig) EffectiveBurst() int {
	if c.Burst <= 0 {
		return defaultRateLimitBurst
	}
	return c.Burst
}

// APIGatewayConfig holds platform-level tuning for the api-kind toolkit.
// Connection-level configuration (base_url, auth_mode, credentials, etc.)
// lives in the connection store; this struct is for cluster-wide knobs that
// affect every api connection, primarily the embedding-job queue's
// concurrency.
type APIGatewayConfig struct {
	// EmbedJobs tunes the api-gateway embedding job queue.
	EmbedJobs APIGatewayEmbedJobsConfig `yaml:"embed_jobs"`
	// CatalogFetch is what a spec fetched for a catalog may reach (#2483).
	CatalogFetch apigatewaycatalog.FetchConfig `yaml:"catalog_fetch"`
	// Memory bounds the gateway's response-body memory footprint across
	// all connections so a burst of large responses cannot OOMKill the
	// pod (issue #535).
	Memory APIGatewayMemoryConfig `yaml:"memory"`
	// SelfConnection configures the built-in platform-admin connection
	// that points the API gateway at the platform's own admin REST API.
	SelfConnection APIGatewaySelfConnectionConfig `yaml:"self_connection"`

	// UtilConnection configures the built-in util connection whose
	// operations (fetch_url) are handled in-process by the gateway.
	UtilConnection apiGatewayUtilConnectionConfig `yaml:"util_connection"`
}

// APIGatewaySelfConnectionConfig configures the built-in "platform-admin"
// API-gateway connection (issue #543), which lets an admin drive the
// platform's own /api/v1/admin/* surface through api_discover /
// api_invoke_endpoint. Its catalog is sourced from the OpenAPI document
// embedded in the binary, so it stays in sync with the running version
// with no manual catalog maintenance.
//
// Auto-enabled when the prerequisites are met (HTTP transport with the
// admin API mounted, a database, and the API-gateway toolkit). Set
// enabled: false to opt out.
type APIGatewaySelfConnectionConfig struct {
	// Enabled gates self-registration. Nil = auto (on when prerequisites
	// are met); set explicitly to override.
	Enabled *bool `yaml:"enabled"`
	// BaseURL overrides the loopback admin API base URL the connection
	// targets. Empty derives http://127.0.0.1:<port> from the server
	// listen address. Set this only when the admin API is reachable at a
	// different loopback address than the main listener.
	BaseURL string `yaml:"base_url"`
}

// SelfConnectionEnabled reports whether the built-in platform-admin
// connection should self-register, given whether its runtime
// prerequisites are satisfied. A nil Enabled defaults to the
// prerequisite result (auto); an explicit value overrides it but an
// operator cannot force it on when the prerequisites are absent.
func (c APIGatewaySelfConnectionConfig) SelfConnectionEnabled(prereqsMet bool) bool {
	if c.Enabled == nil {
		return prereqsMet
	}
	return *c.Enabled && prereqsMet
}

// apiGatewayUtilConnectionConfig configures the built-in "util"
// API-gateway connection (issue #1005): utility operations (fetch_url)
// resolved by an in-process handler instead of an upstream proxy,
// discovered and invoked through the normal api gateway tools.
//
// Auto-enabled when the prerequisites are met (an API-gateway toolkit
// and a database-backed catalog store). Set enabled: false to opt out.
type apiGatewayUtilConnectionConfig struct {
	// Enabled gates registration. Nil = auto (on when prerequisites
	// are met); set explicitly to override.
	Enabled *bool `yaml:"enabled"`
	// AllowPrivateCIDRs exempts address prefixes from fetch_url's
	// internal-range block. The default posture is public destinations
	// open, internal address space (loopback, RFC1918, link-local and
	// cloud metadata, CGNAT) closed; list a prefix here only when a
	// deployment must fetch from a trusted internal host.
	AllowPrivateCIDRs []string `yaml:"allow_private_cidrs"`
}

// UtilConnectionEnabled reports whether the built-in util connection
// should register, given whether its runtime prerequisites are
// satisfied. A nil Enabled defaults to the prerequisite result (auto);
// an explicit value overrides it but cannot force registration when
// the prerequisites are absent.
func (c apiGatewayUtilConnectionConfig) UtilConnectionEnabled(prereqsMet bool) bool {
	if c.Enabled == nil {
		return prereqsMet
	}
	return *c.Enabled && prereqsMet
}

// APIGatewayMemoryConfig bounds the memory the api gateway commits to
// response-body handling, the structural fix for issue #535: per-request
// size caps bound a single call, but nothing bounded the SUM of
// concurrent calls, so a burst of large responses (each under its cap)
// could collectively exhaust the heap and get the container OOMKilled.
type APIGatewayMemoryConfig struct {
	// MaxInFlightBytes is the global ceiling on bytes committed to
	// api_invoke_endpoint response-body buffering across all api
	// connections. A buffered read that would push committed bytes past
	// this is rejected with a structured 429 (retryable) before the
	// buffer is allocated. 0 = disabled (no global cap; per-connection
	// max_response_bytes still applies per request). api_export is exempt:
	// it streams directly to S3 (issue #537) and never buffers the full
	// body, so it does not consume this budget.
	//
	// Sizing: budget roughly 3x the raw body size per concurrent large
	// request (raw body + decoded copy + JSON-escaped envelope copy) and
	// leave headroom for GC and the other toolkits' working set. A safe
	// target keeps
	//   max_in_flight_bytes ≈ (container_memory_limit × 0.6) / 3
	// so peak buffering stays well under the heap even at full
	// utilization. Do NOT set this to the whole container limit or
	// GOMEMLIMIT — that leaves no room for the transient marshaling
	// copies or for GC.
	MaxInFlightBytes int64 `yaml:"max_in_flight_bytes"`

	// RawMaxBytes caps a single raw passthrough response on the
	// /api/v1/gateway/{connection}/invoke-raw REST route
	// (all-or-nothing). An upstream whose declared Content-Length
	// exceeds this is rejected with 413 (non-retryable) before any bytes
	// are streamed. 0 = no cap: the raw path streams (io.Copy) instead
	// of buffering, so process memory stays bounded regardless of body
	// size — the cap is a policy guard, not a memory guard.
	RawMaxBytes int64 `yaml:"raw_max_bytes"`
}

// APIGatewayEmbedJobsConfig tunes the per-pod embedding worker.
type APIGatewayEmbedJobsConfig struct {
	// Workers is the number of goroutines per pod that claim and
	// process jobs in parallel. Multiple goroutines share the queue;
	// the lease + SKIP LOCKED predicate in Claim prevents two
	// goroutines (in the same pod or across pods) from picking the
	// same job. Zero or negative falls back to 1, which preserves
	// the pre-#430 single-goroutine behavior. Production deployments
	// with many specs and a fast embedder benefit from 2-4; CPU-only
	// embedders typically saturate at 1 because the bottleneck is
	// the embedding model, not the gateway. See #430.
	Workers int `yaml:"workers"`

	// EmbedTimeout caps an individual batched embedding HTTP call the
	// worker issues to Ollama's /api/embed endpoint. The shared
	// embedding.DefaultTimeout (30s) is tuned for the singular
	// /api/embeddings path used by request-path callers (memory recall,
	// capture_insight, etc.) where Ollama returns in 1-3s. The batched
	// path can take 60+ seconds for a 32-text chunk on CPU-only Ollama;
	// using the 30s default makes the worker timeout-storm on every
	// spec write (#445). Zero or negative falls back to 5 minutes,
	// which covers a 32-text batch on CPU Ollama with margin. Operators
	// on GPU embedders can lower this to keep the failure floor tight.
	EmbedTimeout time.Duration `yaml:"embed_timeout"`

	// BatchSize is the number of operations the worker hands to
	// the embedding provider per upstream EmbedBatch call.
	// Smaller batches keep one slow chunk's lost progress small
	// at the cost of more per-call overhead; larger batches
	// amortize that overhead. Zero or negative falls back to
	// 32 (embedjobs.DefaultEmbedBatchSize), the value that
	// shipped before this knob was operator-controlled.
	//
	// Tune lower (e.g. 16) when a CPU-only provider's per-batch
	// latency exceeds EmbedTimeout on full chunks; tune higher
	// (e.g. 64) on GPU providers where per-call overhead
	// dominates per-text compute. See #479.
	BatchSize int `yaml:"batch_size"`

	// BatchBytes caps the text one upstream EmbedBatch call carries,
	// summed over its texts (#2839). A background call holds a
	// CPU-only embedder for as long as its texts take, and a search
	// that preempts it loses that work. Zero selects the embedder's
	// input cap (memory.embedding.ollama.max_input_bytes, default
	// 6000): one full-size input, or several shorter ones, per call.
	// Negative bounds a call by batch_size alone.
	BatchBytes int `yaml:"batch_bytes"`

	// LeaseDuration is the lifetime a Claim stamps on a job and
	// the cadence the worker's heartbeat goroutine renews it.
	// The reaper releases leases past this window so a pod that
	// genuinely crashed mid-embed has its job picked up by
	// another worker. Zero or negative falls back to 10 minutes
	// (embedjobs.DefaultLeaseDuration), the value that shipped
	// before this knob was operator-controlled.
	//
	// On CPU-only embedders processing large specs (~150+ ops),
	// total compute can exceed 10 minutes even though every
	// individual batch finishes in 2-3 minutes. The heartbeat
	// (lease_duration / 3 cadence) keeps the lease alive while
	// chunks are completing, so this value caps "pod went
	// silent" rather than "embed batch is slow" — but it must
	// still be greater than EmbedTimeout so a single batch can
	// finish inside one lease window before the heartbeat fires
	// its first renewal. See #479.
	LeaseDuration time.Duration `yaml:"lease_duration"`

	// RetentionDays bounds how long finished index_jobs history is
	// kept. The queue records one row per reconciler sweep per unit
	// (every 5 minutes, on every replica), so succeeded history grows
	// without limit; the retainer periodically deletes succeeded and
	// resolved-failed rows older than this window. Open failures
	// (status='failed' with no resolved_at) and in-flight rows
	// (pending / running) are never purged regardless of age, so the
	// failure-triage surface and the active queue are unaffected.
	//
	// Zero falls back to 14 days (indexjobs.DefaultRetentionDays), a
	// window that keeps a useful span of throughput / latency / job-log
	// history for the admin Indexing dashboard while bounding the table.
	// A negative value disables retention entirely (history grows
	// unbounded), for deployments that prefer to manage cleanup
	// externally. See #523.
	RetentionDays int `yaml:"retention_days"`

	// FailedRetentionDays: days an unresolved failed job is kept (#1904), which
	// RetentionDays leaves for triage; 0 = 90, negative = until resolved.
	FailedRetentionDays int `yaml:"failed_retention_days"`
}

// RetentionConfig paces the #1904 sweeps; how long each keeps rows is set
// beside what it keeps (portal.deleted_retention_days and the others).
type RetentionConfig struct {
	Every time.Duration `yaml:"every"` // how often they run; zero or negative = a day
}

// isExplicitlyDisabled returns true only when the pointer is non-nil and false.
// A nil pointer means "use the default" (enabled when prerequisites are met).
func isExplicitlyDisabled(b *bool) bool {
	return b != nil && !*b
}

// SessionsConfig configures session externalization.
type SessionsConfig struct {
	// Store selects the session storage backend: "memory" (default) or "database".
	Store string `yaml:"store"`

	// TTL is the session lifetime. Defaults to streamable.session_timeout.
	TTL time.Duration `yaml:"ttl"`

	// CleanupInterval is how often the cleanup routine runs. Defaults to 1m.
	CleanupInterval time.Duration `yaml:"cleanup_interval"`

	// BroadcastChannel overrides the postgres LISTEN/NOTIFY channel name
	// used for cross-replica MCP notification fan-out. Defaults to
	// "mcp_notifications". Override when multiple deployments share a
	// single postgres instance and must NOT cross-broadcast
	// tools/list_changed events to each other's downstream agents.
	BroadcastChannel string `yaml:"broadcast_channel"`

	// Handles configures explicit session handles (issue #792). When enabled,
	// platform_info mints a session_id that the model threads back as an
	// ordinary argument on every subsequent tool call — the pattern the MCP
	// 2026-07-28 spec recommends after removing the protocol-level session and
	// the Mcp-Session-Id header (SEP-2567).
	Handles SessionHandlesConfig `yaml:"handles"`
}

// SessionHandlesConfig configures explicit session handles (issue #792): the
// platform_info-minted session_id the model passes back on every tool call.
// Defined in internal/platform/toolargs and aliased here so operator YAML and
// library callers address it unchanged; see that package for the field contract.
type SessionHandlesConfig = toolargs.SessionHandles

// PurposeConfig configures the purpose argument (issue #1317): the one sentence
// the agent states about the wider task a data-access call serves. Defined in
// internal/platform/toolargs and aliased here so operator YAML and library
// callers address it unchanged; see that package for the field contract.
type PurposeConfig = toolargs.Purpose

// LoadConfig loads configuration from a file.
// The path is expected to come from command line arguments, controlled by the administrator.
func LoadConfig(path string) (*Config, error) {
	// #nosec G304 -- path is from CLI args, controlled by admin
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading config file: %w", err)
	}
	return LoadConfigFromBytes(data)
}

// LoadConfigFromBytes loads configuration from raw YAML bytes.
// Environment variables are expanded before parsing. The apiVersion field
// is validated against the default version registry.
func LoadConfigFromBytes(data []byte) (*Config, error) {
	return loadConfigWithRegistry(data, defaultRegistry())
}

// loadConfigWithRegistry is LoadConfigFromBytes with the version registry
// injected so the version-dispatch branches (deprecated warning, converter
// path) can be exercised in tests; the default registry ships only the current
// v1.
func loadConfigWithRegistry(data []byte, reg *versionRegistry) (*Config, error) {
	// Expand environment variables
	expanded := []byte(configenv.Expand(string(data)))

	// Peek at the version before full parse
	version := peekVersion(expanded)

	info, err := resolveVersion(reg, version)
	if err != nil {
		return nil, fmt.Errorf("config version: %w", err)
	}

	// Warn on deprecated versions
	if info.Status == versionDeprecated {
		configwarn.Warn(context.Background(), configwarn.CodeDeprecatedAPIVersion, "config apiVersion is deprecated",
			"version", version,
			"message", info.DeprecationMessage,
		)
	}

	// Parse the config
	var cfg *Config
	if info.Converter != nil {
		// Legacy apiVersions are translated by their converter, which owns the
		// legacy schema. Unknown-key detection (below) is scoped to the current
		// schema and does not run here; today only v1 exists with a nil
		// converter, so every real config takes the strict-checked path.
		cfg, err = info.Converter(expanded)
		if err != nil {
			return nil, fmt.Errorf("converting config from %s: %w", version, err)
		}
	} else if cfg, err = decodeConfigStrict(expanded); err != nil {
		return nil, err
	}

	// Ensure APIVersion is set
	if cfg.APIVersion == "" {
		cfg.APIVersion = version
	}

	applyDefaults(cfg)

	return cfg, nil
}

// applyDefaults applies default values to the config.
func applyDefaults(cfg *Config) {
	applyEnrichmentCompat(cfg)
	warnRetiredWebhookKeys(cfg)
	applyServerDefaults(cfg)
	applyServiceDefaults(cfg)
	applySessionDedupDefaults(cfg)
	applySessionDefaults(cfg)
	applyAdminDefaults(cfg)
	applyPortalDefaults(cfg)
	applyResourceDefaults(cfg)
	applyElicitationDefaults(cfg)
	applySessionGateDefaults(cfg)
}

// warnRetiredWebhookKeys logs the webhook settings set in the configuration
// that nothing reads any more (#2140), so an operator removes them; the
// configuration still starts.
func warnRetiredWebhookKeys(cfg *Config) {
	if keys := cfg.Webhooks.RetiredKeys(); len(keys) > 0 {
		configwarn.Warn(context.Background(), configwarn.CodeDeprecatedKey,
			"webhook settings no longer read: the open window is no longer rolled up, so these do nothing; remove them",
			"settings", keys)
	}
}

// applyEnrichmentCompat folds the deprecated "injection" config key onto the
// canonical Enrichment field. The new "enrichment" key wins when both are set.
func applyEnrichmentCompat(cfg *Config) {
	if cfg.EnrichmentDeprecated == nil {
		return
	}
	configwarn.Warn(context.Background(), configwarn.CodeDeprecatedKey, "config key 'injection' is deprecated; rename it to 'enrichment'")
	if reflect.ValueOf(cfg.Enrichment).IsZero() {
		cfg.Enrichment = *cfg.EnrichmentDeprecated
	}
	cfg.EnrichmentDeprecated = nil
}

// applyPortalDefaults sets defaults for portal config. The title is composed
// before the brand fallback runs, so only a brand named in the portal block
// renames the portal: a deployment that branded its platform-info app keeps
// the title it renders today.
func applyPortalDefaults(cfg *Config) {
	p := &cfg.Portal
	p.Title = portalcfg.Title(p.Title, p.BrandName)
	p.BrandName, p.BrandURL = portalcfg.Brand(p.BrandName, p.BrandURL,
		cfg.MCPApps.IsEnabled(), cfg.MCPApps.Apps[builtinPlatformInfoName].Config)
	p.MaxContentSize = portalcfg.MaxContentSize(p.MaxContentSize)
	p.S3Bucket, p.S3Prefix = portalcfg.S3Location(p.S3Bucket, p.S3Prefix)
	var ignored bool
	if p.LoginRedirect, ignored = portalcfg.LoginRedirect(p.LoginRedirect, cfg.Auth.OIDC.Enabled && cfg.Auth.BrowserSession.Enabled); ignored {
		configwarn.Warn(context.Background(), configwarn.CodeLoginRedirectIgnored, portalcfg.LoginRedirectIgnored)
	}
}

// applyResourceDefaults sets defaults for managed resources config.
func applyResourceDefaults(cfg *Config) {
	if cfg.Resources.Managed.S3Bucket == "" {
		cfg.Resources.Managed.S3Bucket = defaultManagedResourcesS3Bucket
	}
}

// applyElicitationDefaults sets defaults for elicitation config.
func applyElicitationDefaults(cfg *Config) {
	if cfg.Elicitation.CostEstimation.RowThreshold == 0 {
		cfg.Elicitation.CostEstimation.RowThreshold = defaultElicitRowThreshold
	}
}

// defaultInitTool is the tool that initializes a session.
const defaultInitTool = "platform_info"

// applySessionGateDefaults sets defaults for session gate config.
func applySessionGateDefaults(cfg *Config) {
	if cfg.SessionGate.InitTool == "" {
		cfg.SessionGate.InitTool = defaultInitTool
	}
}

// applyConfigStoreDefaults sets defaults for config store settings.
// applyAdminDefaults sets defaults for admin API config.
func applyAdminDefaults(cfg *Config) {
	if cfg.Admin.Persona == "" {
		cfg.Admin.Persona = defaultAdminPersona
	}
	if cfg.Admin.PathPrefix == "" {
		cfg.Admin.PathPrefix = "/api/v1/admin"
	}
}

// applyServerDefaults sets defaults for server-related config fields.
func applyServerDefaults(cfg *Config) {
	if cfg.Server.Name == "" {
		cfg.Server.Name = defaultServerName
	}
	if cfg.Server.Transport == "" {
		cfg.Server.Transport = "stdio"
	}
	if cfg.Server.Streamable.SessionTimeout == 0 {
		cfg.Server.Streamable.SessionTimeout = defaultSessionTimeout
	}
	if cfg.Server.Shutdown.GracePeriod == 0 {
		cfg.Server.Shutdown.GracePeriod = defaultGracePeriod
	}
	if cfg.Server.Shutdown.PreShutdownDelay == 0 {
		cfg.Server.Shutdown.PreShutdownDelay = defaultPreShutdownDelay
	}
}

// applyServiceDefaults sets defaults for database, semantic, audit, and tuning config.
func applyServiceDefaults(cfg *Config) {
	if cfg.Database.MaxOpenConns == 0 {
		cfg.Database.MaxOpenConns = defaultMaxOpenConns
	}
	if cfg.Semantic.Cache.TTL == 0 {
		cfg.Semantic.Cache.TTL = defaultCacheTTL
	}
	if cfg.Audit.RetentionDays == 0 {
		cfg.Audit.RetentionDays = defaultRetentionDays
	}
	if cfg.Tuning.Rules.QualityThreshold == 0 {
		cfg.Tuning.Rules.QualityThreshold = defaultQualityThreshold
	}
}

// applySessionDedupDefaults sets session dedup defaults from related config values.
func applySessionDedupDefaults(cfg *Config) {
	if cfg.Enrichment.SessionDedup.EntryTTL == 0 {
		cfg.Enrichment.SessionDedup.EntryTTL = cfg.Semantic.Cache.TTL
	}
	if cfg.Enrichment.SessionDedup.SessionTimeout == 0 {
		cfg.Enrichment.SessionDedup.SessionTimeout = cfg.Server.Streamable.SessionTimeout
	}
}

// applySessionDefaults sets session config defaults from related config values.
func applySessionDefaults(cfg *Config) {
	if cfg.Sessions.Store == "" {
		cfg.Sessions.Store = SessionStoreMemory
	}
	if cfg.Sessions.TTL == 0 {
		cfg.Sessions.TTL = cfg.Server.Streamable.SessionTimeout
	}
	if cfg.Sessions.CleanupInterval == 0 {
		cfg.Sessions.CleanupInterval = defaultCleanupInterval
	}
}

// parseToolsDenyValue decodes the JSON-encoded []string stored in the
// "tools.deny" config_entry. Returns (nil, nil) for empty/blank input
// (an explicit empty deny list). Returns an error for malformed JSON or
// non-array values so the caller can refuse to clobber the live slice.
func parseToolsDenyValue(value string) ([]string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		return nil, fmt.Errorf("tools.deny: %w", err)
	}
	return out, nil
}

// toolDescriptionKey returns the tool name embedded in a
// "tool.<name>.description" config key, or ("", false) if the key does
// not match the pattern.
func toolDescriptionKey(key string) (string, bool) {
	const prefix = "tool."
	const suffix = ".description"
	if len(key) <= len(prefix)+len(suffix) {
		return "", false
	}
	if key[:len(prefix)] != prefix || key[len(key)-len(suffix):] != suffix {
		return "", false
	}
	return key[len(prefix) : len(key)-len(suffix)], true
}

// Validate validates the configuration.
func (c *Config) Validate() error {
	var errs []string

	if c.Auth.OIDC.Enabled && c.Auth.OIDC.Issuer == "" {
		errs = append(errs, "auth.oidc.issuer is required when OIDC is enabled")
	}

	// A kind with several instances and no "default" leaves the platform to
	// pick which connection an unqualified lookup (query.instance,
	// storage.instance) means. Refuse here and name the candidates rather than resolve to one
	// the operator did not choose.
	errs = append(errs, toolkitcfg.MissingDefaults(c.Toolkits)...)

	errs = c.validateOAuth(errs)
	errs = c.validateSessions(errs)
	errs = c.validateBrowserSession(errs)
	errs = c.validatePersonas(errs)
	errs = c.validateScriptDestinations(errs)
	_, admission := c.Scripts.Worker.Admission()
	_, runBudget := c.Scripts.Worker.RunMemoryBudget(0)
	_, thumbs := c.Thumbnails.Tuning()
	_, thumbSources := c.Thumbnails.SourceLimits()
	for _, err := range []error{admission, runBudget, thumbs, thumbSources, dbobs.CheckPoolSize(c.Database.MaxOpenConns), c.Scripts.SQL.Validate(), c.Scripts.Draft.Validate(), c.Webhooks.Validate(), c.Resources.Index.Validate(), c.Tools.ResultBudget.Validate(), c.Portal.AssetRefs.Validate(), c.Portal.Embeds.Validate(), c.FileScan.Validate(), c.Sites.Check(c.Portal.PublicBaseURL, c.Auth.BrowserSession.Domain), ratelimit.CheckTrustedProxies("server.trusted_proxies", c.Server.TrustedProxies), refscheme.Validate(c.Server.ReferenceScheme), c.Egress.Validate()} {
		if err != nil {
			errs = append(errs, err.Error())
		}
	}
	if msg := portalcfg.MaxVersionsError(c.Portal.MaxVersions); msg != "" {
		errs = append(errs, msg)
	}
	if err := c.Audit.ValidateDelivery(); err != nil {
		errs = append(errs, err.Error())
	}

	if len(errs) > 0 {
		return fmt.Errorf("config validation errors: %s", strings.Join(errs, "; "))
	}

	return nil
}

// validateScriptDestinations checks the configured script destinations
// against the domain's declaration rules.
func (c *Config) validateScriptDestinations(errs []string) []string {
	if err := script.ValidateDeclaredDestinations(c.Scripts.ScriptDestinations()); err != nil {
		errs = append(errs, "scripts.destinations: "+err.Error())
	}
	return errs
}

// validateOAuth checks OAuth configuration validity and appends any errors.
func (c *Config) validateOAuth(errs []string) []string {
	if !c.OAuth.Enabled {
		return errs
	}
	if c.OAuth.Issuer == "" {
		errs = append(errs, "oauth.issuer is required when OAuth is enabled")
	}
	// On an HTTP deployment a missing signing key would auto-generate a
	// per-process key each replica's peers reject. Refuse to boot unless the
	// operator opts into the ephemeral key explicitly.
	if c.requiresConfiguredSigningKey() && c.OAuth.SigningKey == "" {
		errs = append(errs, errOAuthSigningKeyRequiredMsg)
	}
	// Upstream IdP is required for the authorization flow.
	if c.OAuth.Upstream == nil {
		return errs
	}
	if c.OAuth.Upstream.Issuer == "" {
		errs = append(errs, "oauth.upstream.issuer is required")
	}
	if c.OAuth.Upstream.ClientID == "" {
		errs = append(errs, "oauth.upstream.client_id is required")
	}
	if c.OAuth.Upstream.RedirectURI == "" {
		errs = append(errs, "oauth.upstream.redirect_uri is required")
	}
	return errs
}

// validateBrowserSession checks browser session configuration validity and appends any errors.
func (c *Config) validateBrowserSession(errs []string) []string {
	bs := c.Auth.BrowserSession
	return append(errs, browsersession.CheckSettings(bs.Enabled, c.Auth.OIDC.Enabled, bs.SigningKey != "", bs.SameSite, bs.IsSecure())...)
}

// errDefaultPersonaRemovedMsg tells an operator what to do about a config that
// still sets personas.default_persona. The key granted its persona to every
// identity the IdP would issue a token for, whether or not anyone had been
// given a role, so it is refused rather than ignored: silently dropping it
// would change who has access with no signal in the logs.
const errDefaultPersonaRemovedMsg = "personas.default_persona is no longer supported: " +
	"it granted that persona to every authenticated caller whose roles matched no persona. " +
	"Remove the key and grant access by listing the caller's roles on a persona"

// validatePersonas rejects persona configuration that no longer has an effect.
func (c *Config) validatePersonas(errs []string) []string {
	if c.Personas.DefaultPersona != "" {
		errs = append(errs, errDefaultPersonaRemovedMsg)
	}
	if m := c.Personas.Combine; m != "" && m != "priority" && m != "all" {
		errs = append(errs, "personas.combine must be priority or all") // #2882
	}
	return errs
}

// validateSessions checks session configuration validity and appends any errors.
func (c *Config) validateSessions(errs []string) []string {
	if c.Sessions.Store == SessionStoreDatabase && c.Database.DSN == "" {
		errs = append(errs, "database.dsn is required when sessions.store is \"database\"")
	}
	// BroadcastChannel only takes effect for database-backed sessions
	// (the sessionsync broadcasters consult it only on the postgres path). Skip
	// validation entirely on memory-store deployments so an operator
	// who set the field experimentally and switched back to memory
	// doesn't get blocked at startup over a value the platform will
	// never read.
	if c.Sessions.Store == SessionStoreDatabase {
		// Postgres truncates LISTEN identifiers at NAMEDATALEN-1
		// (63 bytes by default) but pg_notify accepts the full
		// string. A long-name override would silently misroute:
		// LISTEN registers the truncated name, NOTIFY uses the full
		// one, and replicas never hear each other — exactly the
		// multi-tenant isolation failure mode the override is meant
		// to prevent. Reject up front.
		const maxListenIdentifier = 63
		if len(c.Sessions.BroadcastChannel) > maxListenIdentifier {
			errs = append(errs, fmt.Sprintf(
				"sessions.broadcast_channel must be ≤%d bytes (postgres LISTEN identifier limit); got %d",
				maxListenIdentifier, len(c.Sessions.BroadcastChannel)))
		}
		// Postgres unquoted identifier grammar: starts with a letter
		// or underscore, then letters/digits/underscores/dollar-signs.
		// pq.Listener.Listen accepts this without explicit quoting,
		// so an invalid character set would error at runtime in
		// NewBroadcaster rather than at config validation. Catching
		// it here gives the operator a precise message instead of the
		// "memory (postgres unavailable, cross-replica fan-out
		// disabled)" fallback log.
		if c.Sessions.BroadcastChannel != "" && !listenIdentifier.MatchString(c.Sessions.BroadcastChannel) {
			errs = append(errs, fmt.Sprintf(
				"sessions.broadcast_channel %q is not a valid postgres identifier (must match [A-Za-z_][A-Za-z0-9_$]*)",
				c.Sessions.BroadcastChannel))
		}
	}
	return errs
}

// listenIdentifier is postgres's unquoted identifier grammar.
var listenIdentifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_$]*$`)
