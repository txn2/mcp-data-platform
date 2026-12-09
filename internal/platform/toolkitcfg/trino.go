package toolkitcfg

// TrinoDefaults is the platform-wide configuration every Trino instance takes
// unless it sets its own: progress notifications and the elicitation block.
type TrinoDefaults struct {
	Progress     bool
	Elicitation  bool
	CostEstimate bool
	RowThreshold int64
	PIIConsent   bool
}

// InjectTrino writes the platform-wide defaults into each Trino instance's
// config map in toolkits, before the registry loader reads them. An instance
// that sets progress_enabled or elicitation keeps its own.
func InjectTrino(toolkits map[string]any, d TrinoDefaults) {
	instances := trinoInstances(toolkits)
	if instances == nil || (!d.Progress && !d.Elicitation) {
		return
	}
	for name, v := range instances {
		cfg, ok := v.(map[string]any)
		if !ok {
			continue
		}
		if _, set := cfg["progress_enabled"]; d.Progress && !set {
			cfg["progress_enabled"] = true
		}
		if _, set := cfg["elicitation"]; d.Elicitation && !set {
			cfg["elicitation"] = map[string]any{
				keyEnabled: true,
				"cost_estimation": map[string]any{
					keyEnabled:      d.CostEstimate,
					"row_threshold": d.RowThreshold,
				},
				"pii_consent": map[string]any{keyEnabled: d.PIIConsent},
			}
		}
		instances[name] = cfg
	}
}

// trinoInstances is the Trino kind's instances map, nil when there is none.
func trinoInstances(toolkits map[string]any) map[string]any {
	kind, ok := toolkits["trino"].(map[string]any)
	if !ok {
		return nil
	}
	instances, _ := kind["instances"].(map[string]any)
	return instances
}
