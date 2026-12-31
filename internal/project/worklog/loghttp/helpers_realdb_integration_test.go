//go:build integration

package loghttp_test

import (
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logdef"
	"github.com/txn2/mcp-data-platform/internal/project/worklog/logtest"
)

// logDef is a logbook with one field, Amount.
func logDef(label, typ string) logdef.Input {
	return logdef.Input{Label: label, EveryProject: true, Fields: []logdef.Field{logtest.Field("Amount", typ)}}
}
