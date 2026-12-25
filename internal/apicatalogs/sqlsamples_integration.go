//go:build integration

package apicatalogs

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
// Its statements are constants; the package joins the gate because it puts
// other texts together by appending, which the gate cannot tell from SQL.
func SQLSamples() map[string]string {
	return map[string]string{
		"keepSQL": keepSQL, "putBackSQL": putBackSQL, "watchBackSQL": watchBackSQL, "describeSQL": describeSQL,
		"unreadSQL": unreadSQL, "saveFactsSQL": saveFactsSQL, "knowledgeSQL": knowledgeSQL,
		"copySpecs": copySQL[0], "copyEmbeddings": copySQL[1],
	}
}
