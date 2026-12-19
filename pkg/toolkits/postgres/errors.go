package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/txn2/mcp-data-platform/internal/pgproto"
	"github.com/txn2/mcp-data-platform/internal/timeoutcap"
)

// StatementError is a PostgreSQL error as the caller reads it: everything the
// server said about the failure, under the field names its protocol uses.
//
// It is returned to the caller alone. Message, Detail, Hint and Where can
// repeat a value from the data or from a bound parameter ("Key (email)=(...)
// already exists", "invalid input syntax for type integer: \"...\""), so none
// of them reaches the result's first text block, which is what the audit row's
// error text, the reflexive capture and the logs read: those carry Summary,
// built from the SQLSTATE and the names of the objects involved. A failed
// migration's (#3180) are in the second block, for a caller who may read the
// schema's migrations (pgmigration.Failure).
type StatementError struct {
	SQLState   string `json:"sqlstate"`
	Condition  string `json:"condition,omitempty"`
	Message    string `json:"message"`
	Detail     string `json:"detail,omitempty"`
	Hint       string `json:"hint,omitempty"`
	Where      string `json:"where,omitempty"`
	Schema     string `json:"schema,omitempty"`
	Table      string `json:"table,omitempty"`
	Column     string `json:"column,omitempty"`
	Constraint string `json:"constraint,omitempty"`
	DataType   string `json:"data_type,omitempty"`
	Position   int32  `json:"position,omitempty"`
	// Statement is the index of the failed statement in a statements list.
	Statement *int `json:"statement,omitempty"`
}

// summary is the failure in words that name no value: the SQLSTATE, its
// condition, and the objects the server named.
func (e *StatementError) summary() string {
	var b strings.Builder
	_, _ = b.WriteString("postgres: statement failed with SQLSTATE ")
	_, _ = b.WriteString(e.SQLState)
	if e.Condition != "" {
		fmt.Fprintf(&b, " (%s)", e.Condition)
	}
	if e.Statement != nil {
		fmt.Fprintf(&b, " in statement %d", *e.Statement)
	}
	for _, part := range []struct{ name, value string }{
		{"constraint", e.Constraint}, {"table", qualified(e.Schema, e.Table)}, {"column", e.Column}, {"type", e.DataType},
	} {
		if part.value != "" {
			fmt.Fprintf(&b, "; %s %s", part.name, part.value)
		}
	}
	return b.String()
}

func qualified(schema, table string) string {
	if table == "" || schema == "" {
		return table
	}
	return schema + "." + table
}

// statementError reads a PostgreSQL error, or returns nil for any other.
func statementError(err error) *StatementError {
	pg, ok := errors.AsType[*pgconn.PgError](err)
	if !ok {
		return nil
	}
	return &StatementError{
		SQLState:   pg.Code,
		Condition:  pgproto.Condition(pg.Code),
		Message:    pg.Message,
		Detail:     pg.Detail,
		Hint:       pg.Hint,
		Where:      pg.Where,
		Schema:     pg.SchemaName,
		Table:      pg.TableName,
		Column:     pg.ColumnName,
		Constraint: pg.ConstraintName,
		DataType:   pg.DataTypeName,
		Position:   pg.Position,
	}
}

// callerText is the server's own account of the failure, for the caller.
func callerText(se *StatementError) string {
	var b strings.Builder
	fmt.Fprintf(&b, "PostgreSQL said: %s", se.Message)
	for _, part := range []struct{ name, value string }{{"DETAIL", se.Detail}, {"HINT", se.Hint}, {"WHERE", se.Where}} {
		if part.value != "" {
			fmt.Fprintf(&b, "\n%s: %s", part.name, part.value)
		}
	}
	return b.String()
}

// scrubDriverError keeps what a connection failure says about the network and
// the handshake, and drops what pgconn's error repeats of the connection
// settings: the user, the database and, through a password failure, nothing of
// the password itself (pgconn never echoes it, but the settings are not the
// caller's to read either).
func scrubDriverError(err error) string {
	if ce, ok := errors.AsType[*pgconn.ConnectError](err); ok {
		if inner := errors.Unwrap(ce); inner != nil {
			if se := statementError(inner); se != nil {
				return se.summary()
			}
			return firstLine(inner.Error())
		}
	}
	return firstLine(err.Error())
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// cappedBy is the connection's ceiling in seconds when a call's
// timeout_seconds asked for more than it, zero when the call runs under what
// it asked for (#3165).
func cappedBy(cfg Config, seconds int) int {
	if seconds <= 0 || time.Duration(seconds)*time.Second <= cfg.StatementTimeout {
		return 0
	}
	return timeoutcap.WholeSeconds(cfg.StatementTimeout)
}

// bounded is failure for a statement bounded by the connection's
// statement_timeout, seconds being the timeout_seconds its call asked for. A
// failure of a call that asked for more than the ceiling carries the ceiling,
// and a statement the server stopped at its timeout says which limit stopped
// it and how that limit is raised. The text names limits and the setting,
// never a value.
func (c *conn) bounded(ctx context.Context, err error, seconds int) error {
	out := c.failure(ctx, err)
	failed, ok := errors.AsType[*FailedError](out)
	if !ok {
		return out
	}
	failed.TimeoutCappedBy = cappedBy(c.cfg, seconds)
	if !stoppedAtTimeout(failed.Statement) {
		return out
	}
	if effectiveTimeout(c.cfg, seconds) < c.cfg.StatementTimeout {
		failed.Stopped = fmt.Sprintf("Stopped at the timeout_seconds of %d it asked for.", seconds)
		return out
	}
	failed.TimeoutCappedBy = timeoutcap.WholeSeconds(c.cfg.StatementTimeout)
	failed.Stopped = timeoutcap.StoppedAtCeiling(c.cfg.ConnectionName, c.cfg.StatementTimeout, MaxStatementTimeout, seconds)
	return out
}

// stoppedAtTimeout reports whether the server canceled the statement for its
// statement_timeout. The same SQLSTATE is a person's cancel, which the
// message tells apart.
func stoppedAtTimeout(se *StatementError) bool {
	return se != nil && se.SQLState == queryCanceled && strings.Contains(se.Message, "statement timeout")
}
