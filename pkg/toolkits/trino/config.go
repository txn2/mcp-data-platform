package trino

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// MultiConfig holds configuration for a multi-connection Trino toolkit.
type MultiConfig struct {
	// DefaultConnection is the name of the default connection.
	DefaultConnection string

	// Instances maps connection names to their parsed configurations.
	Instances map[string]Config

	// Unread are the instances whose stored secret could not be read, by
	// name: one waiting for its value is served once it has one (#3199).
	Unread map[string]UnreadInstance
}

// UnreadInstance is an instance with no password to open it with.
type UnreadInstance struct {
	// Config is the instance without its password.
	Config Config
	// Err is why the secret could not be read.
	Err error
}

// SecretKeys are the configuration keys a trino connection may name a stored
// secret in as {{secret:<name>}} (#1806). The value is read as the
// connection's client is built.
var SecretKeys = []string{"password"}

// ParseMultiConfig builds a MultiConfig from the aggregate factory's instance map.
func ParseMultiConfig(defaultName string, instances map[string]map[string]any) (MultiConfig, error) {
	mc := MultiConfig{
		DefaultConnection: defaultName,
		Instances:         make(map[string]Config, len(instances)),
	}
	for name, raw := range instances {
		filled, unread := secretref.FillConfigKeys(context.Background(), name, raw, SecretKeys...)
		if unread != nil {
			slog.Warn("a trino connection is not served: its stored secret could not be read",
				"instance", logsan.SanitizeForLog(name), "error", logsan.SanitizeForLog(unread.Error()))
			filled = withoutSecrets(raw)
		}
		cfg, err := ParseConfig(filled)
		if err != nil {
			slog.Warn("skipping invalid connection instance",
				"kind", "trino", "instance", logsan.SanitizeForLog(name), "error", logsan.SanitizeForLog(err.Error()))
			continue
		}
		if cfg.ConnectionName == "" {
			cfg.ConnectionName = name
		}
		if unread != nil {
			if mc.Unread == nil {
				mc.Unread = map[string]UnreadInstance{}
			}
			mc.Unread[name] = UnreadInstance{Config: cfg, Err: unread}
			continue
		}
		mc.Instances[name] = cfg
	}
	return mc, nil
}

// withoutSecrets is a connection's configuration without the keys that may
// name a stored secret, so no reference is ever held as a credential.
func withoutSecrets(raw map[string]any) map[string]any {
	out := maps.Clone(raw)
	for _, key := range SecretKeys {
		delete(out, key)
	}
	return out
}

// ParseConfig parses a Trino toolkit configuration from a map.
func ParseConfig(cfg map[string]any) (Config, error) {
	c := Config{
		Port:         defaultPlainPort,
		DefaultLimit: defaultQueryLimit,
		MaxLimit:     defaultMaxLimit,
		Timeout:      defaultTrinoTimeout,
	}

	// Required fields
	v, ok := cfg["host"].(string)
	if !ok {
		return c, errors.New("host is required")
	}
	c.Host = v

	// Optional string fields
	c.User = getString(cfg, "user")
	c.Password = getString(cfg, "password")
	c.Catalog = getString(cfg, "catalog")
	c.Schema = getString(cfg, "schema")
	c.ConnectionName = getString(cfg, "connection_name")
	c.Description = getString(cfg, "description")

	// Optional int fields
	c.Port = getInt(cfg, "port", c.Port)
	c.DefaultLimit = getInt(cfg, "default_limit", c.DefaultLimit)
	c.MaxLimit = getInt(cfg, "max_limit", c.MaxLimit)

	// Optional bool fields
	// Tri-state: absent stays nil so a non-default connection can say plain
	// HTTP without a connection that never mentioned SSL losing auto-detect.
	// The defaults (SSL off, verification on) live in the Config accessors.
	c.SSL = getBoolPtr(cfg, "ssl")
	c.SSLVerify = getBoolPtr(cfg, "ssl_verify")
	c.ReadOnly = getBool(cfg, "read_only")
	c.Standalone = getBool(cfg, "standalone")
	c.unset.rows, c.unset.mostRows = getInt(cfg, "default_limit", 0) <= 0, getInt(cfg, "max_limit", 0) <= 0
	c.unset.timeout = configuredTimeout(cfg) <= 0

	// Where table registrations land on this connection.
	scratch, err := getScratchConfig(cfg)
	if err != nil {
		return c, err
	}
	c.Scratch = scratch

	// Timeout with duration parsing
	if timeout, err := getDuration(cfg, "timeout"); err != nil {
		return c, fmt.Errorf("invalid timeout: %w", err)
	} else if timeout > 0 {
		c.Timeout = timeout
	}

	// Optional description overrides
	c.Descriptions = getStringMap(cfg, "descriptions")

	// Optional annotation overrides
	c.Annotations = getAnnotationsMap(cfg, "annotations")

	// Platform-injected flags
	c.ProgressEnabled = getBool(cfg, "progress_enabled")
	c.Elicitation = getElicitationConfig(cfg)

	return c, nil
}

// getScratchConfig extracts the scratch registration target from a config map.
// A block that names only one of the two is not a usable target and is dropped
// with a warning rather than half-honored: a registration built on it would
// name a catalog with no schema, or the reverse, and fail at the DDL. A
// statement_timeout that does not parse is an error, like the connection's own
// timeout.
func getScratchConfig(cfg map[string]any) (ScratchConfig, error) {
	raw, ok := cfg["scratch"].(map[string]any)
	if !ok {
		return ScratchConfig{}, nil
	}
	timeout, err := getDuration(raw, "statement_timeout")
	if err != nil {
		return ScratchConfig{}, fmt.Errorf("invalid scratch.statement_timeout: %w", err)
	}
	sc := ScratchConfig{
		Catalog:          getString(raw, "catalog"),
		Schema:           getString(raw, "schema"),
		StatementTimeout: max(timeout, 0),
	}
	if sc.Catalog == "" || sc.Schema == "" {
		if sc.Catalog != "" || sc.Schema != "" {
			slog.Warn("ignoring trino scratch target: both catalog and schema are required",
				"catalog", logsan.SanitizeForLog(sc.Catalog),
				"schema", logsan.SanitizeForLog(sc.Schema))
		}
		return ScratchConfig{}, nil
	}
	return sc, nil
}

// getElicitationConfig extracts elicitation configuration from a config map.
func getElicitationConfig(cfg map[string]any) ElicitationConfig {
	raw, ok := cfg["elicitation"].(map[string]any)
	if !ok {
		return ElicitationConfig{}
	}

	ec := ElicitationConfig{
		Enabled: getBool(raw, "enabled"),
	}

	if costRaw, ok := raw["cost_estimation"].(map[string]any); ok {
		ec.CostEstimation = CostEstimationConfig{
			Enabled:      getBool(costRaw, "enabled"),
			RowThreshold: getInt64(costRaw, "row_threshold", 0),
		}
	}

	if piiRaw, ok := raw["pii_consent"].(map[string]any); ok {
		ec.PIIConsent = PIIConsentConfig{
			Enabled: getBool(piiRaw, "enabled"),
		}
	}

	return ec
}

// getInt64 extracts an int64 value from a config map with a default.
func getInt64(cfg map[string]any, key string, defaultVal int64) int64 {
	if v, ok := cfg[key].(int64); ok {
		return v
	}
	if v, ok := cfg[key].(int); ok {
		return int64(v)
	}
	if v, ok := cfg[key].(float64); ok {
		return int64(v)
	}
	return defaultVal
}

// AnnotationConfig holds tool annotation overrides from configuration.
type AnnotationConfig = toolkit.AnnotationConfig

// getAnnotationsMap extracts annotation overrides from a config map.
func getAnnotationsMap(cfg map[string]any, key string) map[string]AnnotationConfig { //nolint:unparam // consistent with getStringMap
	raw, ok := cfg[key].(map[string]any)
	if !ok {
		return nil
	}
	result := make(map[string]AnnotationConfig, len(raw))
	for k, v := range raw {
		toolCfg, ok := v.(map[string]any)
		if !ok {
			continue
		}
		ann := AnnotationConfig{}
		if b, ok := toolCfg["read_only_hint"].(bool); ok {
			ann.ReadOnlyHint = &b
		}
		if b, ok := toolCfg["destructive_hint"].(bool); ok {
			ann.DestructiveHint = &b
		}
		if b, ok := toolCfg["idempotent_hint"].(bool); ok {
			ann.IdempotentHint = &b
		}
		if b, ok := toolCfg["open_world_hint"].(bool); ok {
			ann.OpenWorldHint = &b
		}
		result[k] = ann
	}
	return result
}

// getString extracts a string value from a config map.
func getString(cfg map[string]any, key string) string {
	if v, ok := cfg[key].(string); ok {
		return v
	}
	return ""
}

// getInt extracts an int value from a config map with a default.
func getInt(cfg map[string]any, key string, defaultVal int) int {
	if v, ok := cfg[key].(int); ok {
		return v
	}
	if v, ok := cfg[key].(float64); ok {
		return int(v)
	}
	return defaultVal
}

// getBool extracts a bool value from a config map.
func getBool(cfg map[string]any, key string) bool {
	if v, ok := cfg[key].(bool); ok {
		return v
	}
	return false
}

// getBoolPtr extracts a bool value from a config map, returning nil when the
// key is absent or holds something else. It is what distinguishes a setting
// left out of the config from one set to false.
func getBoolPtr(cfg map[string]any, key string) *bool {
	if v, ok := cfg[key].(bool); ok {
		return &v
	}
	return nil
}

// getStringMap extracts a map[string]string value from a config map.
func getStringMap(cfg map[string]any, key string) map[string]string { //nolint:unparam // consistent with getString/getInt helpers
	raw, ok := cfg[key].(map[string]any)
	if !ok {
		return nil
	}
	result := make(map[string]string, len(raw))
	for k, v := range raw {
		if s, ok := v.(string); ok {
			result[k] = s
		}
	}
	return result
}

// getDuration extracts a duration value from a config map.
func getDuration(cfg map[string]any, key string) (time.Duration, error) {
	if v, ok := cfg[key].(string); ok {
		d, err := time.ParseDuration(v)
		if err != nil {
			return 0, fmt.Errorf("parsing duration %q: %w", v, err)
		}
		return d, nil
	}
	if v, ok := cfg[key].(int); ok {
		return time.Duration(v) * time.Second, nil
	}
	if v, ok := cfg[key].(float64); ok {
		return time.Duration(v) * time.Second, nil
	}
	return 0, nil
}
