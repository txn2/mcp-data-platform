package requestbody

import (
	"fmt"
	"math"

	"github.com/txn2/mcp-data-platform/internal/cfgmap"
)

// The largest stored file a connection sends.
const (
	// KeyMaxFileMB is the connection setting, in megabytes.
	KeyMaxFileMB = "max_file_mb"
	// DefaultMaxFileMB is what a connection that sets none sends.
	DefaultMaxFileMB = 100
	minMaxFileMB     = 1
	maxMaxFileMB     = 2048
)

// bytesPerMB is one megabyte, as the setting counts them.
const bytesPerMB = 1 << 20

// ConfigSchemaProperty declares the setting in the kind's config schema.
const ConfigSchemaProperty = `
    "max_file_mb": {"type": "integer", "minimum": 1, "maximum": 2048, "default": 100, "description": "The largest stored file a call on this connection may send, in megabytes (body_ref, or content_ref in a multipart part). Defaults to 100. A call that names a larger file is refused before anything is sent."}`

// MaxFileMB reads the setting from a connection's config.
func MaxFileMB(cfg map[string]any) (int64, error) {
	raw, ok := cfg[KeyMaxFileMB]
	if !ok || raw == nil || raw == "" {
		return DefaultMaxFileMB, nil
	}
	mb := cfgmap.Int64(cfg, KeyMaxFileMB, 0)
	if f, isFloat := raw.(float64); isFloat && f != math.Trunc(f) {
		mb = 0
	}
	if mb < minMaxFileMB || mb > maxMaxFileMB {
		return 0, fmt.Errorf("apigateway: %s must be a whole number from %d to %d, got %v", KeyMaxFileMB, minMaxFileMB, maxMaxFileMB, raw)
	}
	return mb, nil
}
