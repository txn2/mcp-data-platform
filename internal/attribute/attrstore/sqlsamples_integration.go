//go:build integration

package attrstore

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	return map[string]string{
		"entriesSQL/held":    entriesSQL(heldQuery),
		"entriesSQL/holders": entriesSQL(holdersQuery),
		"entriesSQL/found":   entriesSQL(foundQuery),
		"carriersSQL":        carriersSQL,
		"usageSQL":           usageSQL(),
		"groupCountsSQL":     groupCountsSQL,
		"attributeCountsSQL": attributeCountsSQL,
		"optionCountsSQL":    optionCountsSQL,
	}
}
