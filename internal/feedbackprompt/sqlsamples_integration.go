//go:build integration

package feedbackprompt

// SQLSamples renders this package's statements for the gate that hands store
// SQL to a real PostgreSQL to parse and plan (#1512). Every statement is a
// constant; the package joins the gate because the prompts it writes are
// built by appending strings, which the gate cannot tell from SQL.
func SQLSamples() map[string]string {
	return map[string]string{
		"recordSQL":     recordSQL,
		"giveSQL":       giveSQL,
		"sweepCallsSQL": sweepCallsSQL,
		"sweepGivenSQL": sweepGivenSQL,
	}
}
