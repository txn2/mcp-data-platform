package pglex

import (
	"errors"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/sqltables"
)

// wordRollback ends a transaction, or a savepoint's work.
const wordRollback = "rollback"

// transactionControl are the leading keywords of a statement that begins,
// ends or splits a transaction. The tools hold the transaction themselves, so
// such a statement would commit part of a statements list or end the READ ONLY
// transaction a query runs in.
var transactionControl = map[string]bool{
	"begin": true, "start": true, "commit": true, "end": true, wordRollback: true, "abort": true,
	"savepoint": true, "release": true, "prepare": true,
}

// EndsTransaction reports whether word, a statement's first, begins, ends or
// splits a transaction.
func EndsTransaction(word string) bool { return transactionControl[word] }

// sessionControl are the leading keywords of a statement that changes what
// the platform keeps on a pooled connection: its prepared statements, which
// the statement cache owns (stmtcache.go).
var sessionControl = map[string]bool{"deallocate": true, "discard": true}

// RefuseControl refuses a statement whose first word is one of
// transactionControl or sessionControl, works a savepoint, or is COPY (#2453):
// COPY FROM PROGRAM runs a program on the server for a user allowed to, and
// copy_in and copy_out are how rows are copied.
func RefuseControl(sql string) error {
	word := sqltables.StatementKind(sql)
	if word == sqltables.KindOther {
		word = FirstWord(sql)
	}
	if word == "copy" {
		return errors.New("a COPY statement is not run: copy rows with platform.copy_in and platform.copy_out, which " +
			"keep their values bound and reach no file or program on the database server")
	}
	if savepointControl(word, sql) {
		return fmt.Errorf("a %s statement is not run: the platform names and closes savepoints; run the "+
			"statements in tx.savepoint(fn), which rolls back only fn's work when it fails", savepointWords(word))
	}
	if transactionControl[word] {
		return fmt.Errorf("a %s statement is not run: the platform holds the transaction; use "+
			"platform.transaction to run statements that commit together", strings.ToUpper(word))
	}
	if sessionControl[word] {
		return fmt.Errorf("a %s statement is not run: the platform resets each connection's session "+
			"when a call releases it", strings.ToUpper(word))
	}
	return nil
}

// savepointControl reports whether a statement starting with word works a
// savepoint: SAVEPOINT, RELEASE, or ROLLBACK TO (#2452).
func savepointControl(word, sql string) bool {
	switch word {
	case "savepoint", "release":
		return true
	case wordRollback:
		rest := strings.Fields(strings.ToLower(sql))
		for i, w := range rest {
			if w == "to" && i > 0 {
				return true
			}
		}
	}
	return false
}

// savepointWords names the statement a savepoint refusal is about.
func savepointWords(word string) string {
	if word == wordRollback {
		return "ROLLBACK TO"
	}
	return strings.ToUpper(word)
}
