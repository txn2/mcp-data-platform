package s3

import (
	"context"
	"log/slog"
	"maps"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/secretref"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

const (
	// DefaultTimeout is the default HTTP client timeout for S3 operations.
	DefaultTimeout = 30 * time.Second

	// DefaultMaxGetSize is the default maximum size for S3 GET operations (10MB).
	DefaultMaxGetSize = 10 * 1024 * 1024

	// DefaultMaxPutSize is the default maximum size for S3 PUT operations (100MB).
	DefaultMaxPutSize = 100 * 1024 * 1024
)

// ParseConfig parses an S3 toolkit configuration from a map.
func ParseConfig(cfg map[string]any) (Config, error) {
	c := Config{
		Region:     defaultS3Region,
		Timeout:    DefaultTimeout,
		MaxGetSize: DefaultMaxGetSize,
		MaxPutSize: DefaultMaxPutSize,
	}

	// String fields
	c.Region = getStringDefault(cfg, "region", c.Region)
	c.Endpoint = getString(cfg, "endpoint")
	c.PublicEndpoint = getString(cfg, "public_endpoint")
	c.AccessKeyID = getString(cfg, "access_key_id")
	c.SecretAccessKey = getString(cfg, "secret_access_key")
	c.SessionToken = getString(cfg, "session_token")
	c.Profile = getString(cfg, "profile")
	c.ConnectionName = getString(cfg, "connection_name")
	c.Description = getString(cfg, "description")
	c.BucketPrefix = getString(cfg, "bucket_prefix")

	// Bool fields
	c.UsePathStyle = getBool(cfg, "use_path_style")
	c.DisableSSL = getBool(cfg, "disable_ssl")
	c.ReadOnly = getBool(cfg, "read_only")

	// Timeout
	c.Timeout = getDuration(cfg, "timeout", c.Timeout)

	// Size limits
	c.MaxGetSize = getInt64(cfg, "max_get_size", c.MaxGetSize)
	c.MaxPutSize = getInt64(cfg, "max_put_size", c.MaxPutSize)

	// Optional description overrides
	c.Descriptions = getStringMap(cfg, "descriptions")

	// Optional annotation overrides
	c.Annotations = getAnnotationsMap(cfg, "annotations")

	return c, nil
}

// SecretKeys are the configuration keys an s3 connection may name a stored
// secret in as {{secret:<name>}} (#1806). The value is read as the
// connection's client is built.
var SecretKeys = []string{"access_key_id", "secret_access_key", "session_token"}

// ParseMultiConfig parses every instance of the s3 kind. An instance whose
// config does not parse is logged and skipped rather than blocking startup.
func ParseMultiConfig(defaultName string, instances map[string]map[string]any) (MultiConfig, error) {
	mc := MultiConfig{DefaultConnection: defaultName, Instances: make(map[string]Config, len(instances))}
	for name, raw := range instances {
		filled, unread := secretref.FillConfigKeys(context.Background(), name, raw, SecretKeys...)
		if unread != nil {
			slog.Warn("an s3 connection is not served: its stored secret could not be read",
				"instance", logsan.SanitizeForLog(name), "error", logsan.SanitizeForLog(unread.Error()))
			filled = withoutSecrets(raw)
		}
		cfg, err := ParseConfig(filled)
		if err != nil {
			slog.Warn("skipping invalid connection instance", "kind", "s3", "instance", logsan.SanitizeForLog(name), "error", logsan.SanitizeForLog(err.Error()))
			continue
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

// getString extracts a string value from a config map.
func getString(cfg map[string]any, key string) string {
	if v, ok := cfg[key].(string); ok {
		return v
	}
	return ""
}

// getStringDefault extracts a string value from a config map with a default.
func getStringDefault(cfg map[string]any, key, defaultVal string) string {
	if v, ok := cfg[key].(string); ok {
		return v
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

// getDuration extracts a duration value from a config map.
func getDuration(cfg map[string]any, key string, defaultVal time.Duration) time.Duration {
	if v, ok := cfg[key].(string); ok {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	if v, ok := cfg[key].(int); ok {
		return time.Duration(v) * time.Second
	}
	if v, ok := cfg[key].(float64); ok {
		return time.Duration(v) * time.Second
	}
	return defaultVal
}

// getInt64 extracts an int64 value from a config map with a default.
func getInt64(cfg map[string]any, key string, defaultVal int64) int64 {
	if v, ok := cfg[key].(int); ok {
		return int64(v)
	}
	if v, ok := cfg[key].(float64); ok {
		return int64(v)
	}
	return defaultVal
}
