// Package connredacted is how a connection's secret fields are read and saved
// back through the admin API: a read shows each as "[REDACTED]" (Redact), a
// form that was loaded and saved sends the placeholder back, and the stored
// value takes its place (Fill), so a secret is never overwritten with it.
// Which fields those are is the encryption layer's own list
// (pkg/platform/fieldcrypt).
package connredacted

import "github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"

// Placeholder is what a secret field reads as.
const Placeholder = "[REDACTED]"

// sensitiveKeys are the config keys that hold a secret, and nestedKeys those
// whose value is a map of them.
var (
	sensitiveKeys = fieldcrypt.SensitiveConfigKeyList()
	nestedKeys    = fieldcrypt.SensitiveNestedMapKeyList()
)

// Held reports whether any secret field of config holds the placeholder.
func Held(config map[string]any) bool {
	for _, key := range sensitiveKeys {
		if v, ok := config[key]; ok {
			if s, isStr := v.(string); isStr && s == Placeholder {
				return true
			}
		}
	}
	for _, key := range nestedKeys {
		if nestedHeld(config[key]) {
			return true
		}
	}
	return false
}

// nestedHeld reports whether any inner string value equals
// Placeholder. Used so an update that only re-asserts the existing
// (redacted) header values triggers Fill and preserves
// the stored secret instead of overwriting it with "[REDACTED]".
func nestedHeld(raw any) bool {
	switch v := raw.(type) {
	case map[string]any:
		for _, val := range v {
			if s, ok := val.(string); ok && s == Placeholder {
				return true
			}
		}
	case map[string]string:
		for _, s := range v {
			if s == Placeholder {
				return true
			}
		}
	}
	return false
}

// Fill replaces "[REDACTED]" values in submitted config with
// their existing counterparts from the stored config.
func Fill(submitted, existing map[string]any) map[string]any {
	for _, key := range sensitiveKeys {
		if v, ok := submitted[key]; ok {
			if s, isStr := v.(string); isStr && s == Placeholder {
				if existingVal, found := existing[key]; found {
					submitted[key] = existingVal
				}
			}
		}
	}
	for _, key := range nestedKeys {
		if _, present := submitted[key]; !present {
			continue
		}
		submitted[key] = fillNested(submitted[key], existing[key])
	}
	return submitted
}

// fillNested merges a submitted nested map with the stored
// one: any inner string value equal to Placeholder is replaced with
// the stored counterpart. Inner names absent from submitted are
// dropped (operator deleted that header); names absent from existing
// are kept (operator added a new header). Returns the submitted value
// unchanged when it is not a map (defensive passthrough — a non-map
// shape under a sensitive nested key is an upstream bug, not this
// function's to silently rewrite).
func fillNested(submitted, existing any) any {
	subMap := asMap(submitted)
	if subMap == nil {
		return submitted
	}
	existMap := asMap(existing)
	for k, v := range subMap {
		s, isStr := v.(string)
		if !isStr || s != Placeholder {
			continue
		}
		if existVal, ok := existMap[k]; ok {
			subMap[k] = existVal
		}
	}
	return subMap
}

// asMap coerces a value into map[string]any if it's a map,
// or returns nil. map[string]string is upcast for uniform handling.
func asMap(raw any) map[string]any {
	switch v := raw.(type) {
	case map[string]any:
		return v
	case map[string]string:
		out := make(map[string]any, len(v))
		for k, s := range v {
			out[k] = s
		}
		return out
	}
	return nil
}
