// Package nojittest tells a mocked database what a read of internal/nojit asks
// of it.
package nojittest

import "github.com/DATA-DOG/go-sqlmock"

// Opens expects the transaction such a read runs in to open. What the read
// asks follows, and then the transaction's end.
func Opens(m sqlmock.Sqlmock) {
	m.ExpectBegin()
	m.ExpectExec("^SET LOCAL jit = off$").WillReturnResult(sqlmock.NewResult(0, 0))
}
