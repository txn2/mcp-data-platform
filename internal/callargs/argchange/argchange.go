// Package argchange records when an API connection stopped or started keeping
// its call arguments, and who changed it (#3183): the connection's page says
// which calls have none from it, and each change is its own audit row. The
// platform writes it when the setting changes; it is not part of the
// connection's configuration, so a save cannot rewrite it. A connection deleted
// and created again under its name keeps its history, as the records of its
// calls do.
package argchange

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/txn2/mcp-data-platform/internal/callargs"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/pkg/audit"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// ToolName is the name a change's audit row carries.
const ToolName = "connection_keep_call_arguments"

var errNoDatabase = errors.New("no database holds the connections")

// Change is one change of the setting.
type Change struct {
	// Kept is what it was changed to.
	Kept bool      `json:"kept" example:"false"`
	By   string    `json:"by" example:"pat@example.com"`
	At   time.Time `json:"at"`
}

// State is the setting as a connection's page shows it.
type State struct {
	Kept bool `json:"kept" example:"false"`
	// Changes are oldest first, [] for a connection whose setting was never
	// changed here: one the configuration file declares is changed there.
	Changes []Change `json:"changes"`
}

// Log records the changes.
type Log struct {
	DB    *sql.DB
	Audit middleware.AuditLogger
}

// Saved records the change a save of the connection made, if it made one:
// before is the stored configuration, empty for a new connection, and after the
// saved one. The save has happened, so a failure to record it is logged.
func (l *Log) Saved(ctx context.Context, name, by string, before, after map[string]any) {
	kept := callargs.Keeps(after)
	if l == nil || kept == callargs.Keeps(before) {
		return
	}
	at := time.Now().UTC()
	if l.DB != nil {
		if _, err := l.DB.ExecContext(ctx, `INSERT INTO connection_call_argument_changes (connection, kept, changed_by, changed_at)
			VALUES ($1, $2, $3, $4)`, name, kept, by, at); err != nil {
			warn(ctx, "connections: recording a change of keep_call_arguments failed", err)
		}
	}
	if l.Audit == nil {
		return
	}
	if err := l.Audit.Log(ctx, middleware.AuditEvent{
		ID: audit.NewEventID(), Timestamp: at, ToolName: ToolName, ToolkitKind: "admin",
		Source: "admin", Transport: "http", EventKind: string(audit.EventTypeAdmin), Connection: name,
		Authorized: true, Success: true, UserID: by, UserEmail: by,
		Purpose:    name + ": Keep call arguments turned " + onOff(kept),
		Parameters: map[string]any{"connection": name, callargs.ConfigKey: kept},
	}); err != nil {
		warn(ctx, "connections: auditing a change of keep_call_arguments failed", err)
	}
}

// Stored is the setting alone of a saved API connection, as a configuration
// holding it or nothing. It is read past the rest of the configuration, so a
// connection whose secrets no longer open can be saved over.
func (l *Log) Stored(ctx context.Context, name string) (map[string]any, error) {
	if l == nil || l.DB == nil {
		return nil, errNoDatabase
	}
	var raw []byte
	err := l.DB.QueryRowContext(ctx, `SELECT config -> $2 FROM connection_instances WHERE kind = 'api' AND name = $1`,
		name, callargs.ConfigKey).Scan(&raw)
	if err != nil {
		return nil, fmt.Errorf("reading whether the connection keeps its call arguments: %w", err)
	}
	if raw == nil {
		return map[string]any{}, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, fmt.Errorf("reading whether the connection keeps its call arguments: %w", err)
	}
	return map[string]any{callargs.ConfigKey: v}, nil
}

// States is the setting of the API connections named, read from each one's
// configuration, with its changes.
func (l *Log) States(ctx context.Context, configs map[string]map[string]any) (map[string]*State, error) {
	out := make(map[string]*State, len(configs))
	for name, config := range configs {
		out[name] = &State{Kept: callargs.Keeps(config), Changes: []Change{}}
	}
	if l == nil || l.DB == nil || len(configs) == 0 {
		return out, nil
	}
	rows, err := l.DB.QueryContext(ctx, `SELECT connection, kept, changed_by, changed_at
		FROM connection_call_argument_changes ORDER BY changed_at, id`)
	if err != nil {
		return nil, fmt.Errorf("reading when connections stopped keeping call arguments: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var name string
		var c Change
		if err := rows.Scan(&name, &c.Kept, &c.By, &c.At); err != nil {
			return nil, fmt.Errorf("reading when connections stopped keeping call arguments: %w", err)
		}
		if s := out[name]; s != nil {
			s.Changes = append(s.Changes, c)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading when connections stopped keeping call arguments: %w", err)
	}
	return out, nil
}

func onOff(kept bool) string {
	if kept {
		return "on"
	}
	return "off"
}

func warn(ctx context.Context, msg string, err error) {
	slog.WarnContext(ctx, msg, "error", logsan.SanitizeForLog(err.Error()))
}
