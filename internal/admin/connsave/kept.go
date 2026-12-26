package connsave

import (
	"slices"

	"github.com/txn2/mcp-data-platform/internal/connredacted"
	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

// secrets are the secret texts of config by their path.
func secrets(config map[string]any) map[string]string {
	out := map[string]string{}
	for _, key := range fieldcrypt.SensitiveConfigKeyList() {
		if s, ok := config[key].(string); ok && s != "" {
			out[key] = s
		}
	}
	for _, key := range fieldcrypt.SensitiveNestedMapKeyList() {
		for name, s := range texts(config[key]) {
			if s != "" {
				out[key+"."+name] = s
			}
		}
	}
	return out
}

// texts are the texts of a map, in either form a configuration holds one.
func texts(v any) map[string]string {
	if m, ok := v.(map[string]string); ok {
		return m
	}
	out := map[string]string{}
	m, _ := v.(map[string]any)
	for name, item := range m {
		if s, ok := item.(string); ok {
			out[name] = s
		}
	}
	return out
}

// held are the paths of the secrets config keeps, in order: the ones it holds
// the placeholder of.
func held(config map[string]any) []string {
	out := []string{}
	for path, v := range secrets(config) {
		if v == connredacted.Placeholder {
			out = append(out, path)
		}
	}
	slices.Sort(out)
	return out
}
