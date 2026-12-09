package toolkitcfg

import (
	"reflect"
	"testing"
)

func TestInjectTrino(t *testing.T) {
	toolkits := map[string]any{"trino": map[string]any{"instances": map[string]any{
		"plain": map[string]any{"host": "a"},
		"own":   map[string]any{"progress_enabled": false, "elicitation": map[string]any{"enabled": false}},
		"odd":   "not a map",
	}}}
	InjectTrino(toolkits, TrinoDefaults{Progress: true, Elicitation: true, CostEstimate: true, RowThreshold: 5, PIIConsent: true})
	instances := toolkits["trino"].(map[string]any)["instances"].(map[string]any) //nolint:errcheck,forcetypeassert // built above
	plain := instances["plain"].(map[string]any)                                  //nolint:errcheck,forcetypeassert // built above
	if on, _ := plain["progress_enabled"].(bool); !on {
		t.Errorf("progress_enabled = %v, want true", plain["progress_enabled"])
	}
	want := map[string]any{
		"enabled":         true,
		"cost_estimation": map[string]any{"enabled": true, "row_threshold": int64(5)},
		"pii_consent":     map[string]any{"enabled": true},
	}
	if !reflect.DeepEqual(plain["elicitation"], want) {
		t.Errorf("elicitation = %#v", plain["elicitation"])
	}
	own := instances["own"].(map[string]any) //nolint:errcheck,forcetypeassert // built above
	if on, _ := own["progress_enabled"].(bool); on || !reflect.DeepEqual(own["elicitation"], map[string]any{"enabled": false}) {
		t.Errorf("an instance's own settings were overwritten: %#v", own)
	}
}

func TestInjectTrinoLeavesNothingToDo(t *testing.T) {
	InjectTrino(nil, TrinoDefaults{Progress: true})
	InjectTrino(map[string]any{"trino": "not a map"}, TrinoDefaults{Progress: true})
	toolkits := map[string]any{"trino": map[string]any{"instances": map[string]any{"a": map[string]any{}}}}
	InjectTrino(toolkits, TrinoDefaults{})
	a := toolkits["trino"].(map[string]any)["instances"].(map[string]any)["a"].(map[string]any) //nolint:errcheck,forcetypeassert // built above
	if len(a) != 0 {
		t.Errorf("with both settings off nothing is written, got %#v", a)
	}
}
