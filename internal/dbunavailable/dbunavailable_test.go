package dbunavailable_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"syscall"
	"testing"

	"github.com/lib/pq"
	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/dbunavailable"
)

// TestIs separates a database that is not there from one that
// answered.
func TestIs(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("finish script run: %w", &pq.Error{Code: "57P03"}), &pq.Error{Code: "57P01"}, &pq.Error{Code: "57P02"}, &pq.Error{Code: "08006"},
		&pq.Error{Code: "53300"}, &pq.Error{Code: "25006"},
		driver.ErrBadConn, sql.ErrConnDone, io.EOF, io.ErrUnexpectedEOF, net.ErrClosed, syscall.ECONNRESET,
		&net.OpError{Op: "dial", Err: errors.New("no route to host")},
	} {
		assert.True(t, dbunavailable.Is(err), "%v", err)
	}
	for _, err := range []error{
		errors.New("marshal run metrics"), context.Canceled,
		&pq.Error{Code: "23505"}, &pq.Error{Code: "57014"},
	} {
		assert.False(t, dbunavailable.Is(err), "%v", err)
	}
}
