//go:build integration

package configlog

// SQLSamples renders each way a change is recorded, for the gate that hands
// store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	returning := Change{
		Kind: KindSetting, Key: "$1", By: "$3",
		Prior: `SELECT to_jsonb(s) AS row FROM platform_settings s WHERE section = $1`,
		Write: `INSERT INTO platform_settings (section, value, updated_by) VALUES ($1, $2, $3)
	RETURNING to_jsonb(platform_settings) AS row, updated_at`,
	}
	return map[string]string{
		"saveSection":      saveSection,
		"saveConnection":   saveConnection,
		"deleteConnection": deleteConnection,
		"SavedReturning":   returning.SavedReturning("updated_at"),
	}
}
