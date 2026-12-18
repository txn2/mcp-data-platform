package pglex

import (
	"strings"
	"testing"
)

func TestRefuseControl(t *testing.T) {
	for sql, want := range map[string]string{
		"BEGIN":                       "the platform holds the transaction",
		"/* x */ commit":              "a COMMIT statement is not run",
		"ROLLBACK":                    "platform.transaction",
		"ROLLBACK TO SAVEPOINT a":     "tx.savepoint(fn)",
		"SAVEPOINT a":                 "a SAVEPOINT statement is not run",
		"DISCARD ALL":                 "resets each connection's session",
		"COPY orders TO PROGRAM 'sh'": "a COPY statement is not run",
	} {
		err := RefuseControl(sql)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("RefuseControl(%q) = %v; want it to say %q", sql, err, want)
		}
	}
	if err := RefuseControl("SELECT 1"); err != nil {
		t.Errorf("a query is refused: %v", err)
	}
	if !EndsTransaction("commit") || EndsTransaction("select") {
		t.Error("EndsTransaction reads commit as ending a transaction and select as not")
	}
}
