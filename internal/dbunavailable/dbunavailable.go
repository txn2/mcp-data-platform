// Package dbunavailable tells a database that could not take a statement now
// from one that answered it.
package dbunavailable

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"syscall"

	"github.com/lib/pq"
)

// states are the SQLSTATEs of a server that is not taking this statement now
// and will shortly: shutting down, starting up or recovering, failing over to a
// primary, or out of connections. Class 08, the connection exceptions, is
// matched by its prefix.
var states = map[string]bool{
	"57P01": true, // admin_shutdown
	"57P02": true, // crash_shutdown
	"57P03": true, // cannot_connect_now
	"53300": true, // too_many_connections
	"25006": true, // read_only_sql_transaction: a primary that became a standby
}

// connectionClass is the SQLSTATE class of the connection exceptions.
const connectionClass = "08"

// Is reports whether err is a database that could not be reached or was not
// taking statements, which the same write meets no longer a moment later.
// Anything the server answered about the statement itself is not.
func Is(err error) bool {
	if answered, ok := errors.AsType[*pq.Error](err); ok {
		return states[string(answered.Code)] || string(answered.Code.Class()) == connectionClass
	}
	for _, dropped := range []error{
		driver.ErrBadConn, sql.ErrConnDone, io.EOF, io.ErrUnexpectedEOF, net.ErrClosed,
		syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.EPIPE,
	} {
		if errors.Is(err, dropped) {
			return true
		}
	}
	var network net.Error
	return errors.As(err, &network)
}
