package formpublishwire

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/pkg/connview"
	"github.com/txn2/mcp-data-platform/pkg/registry"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// kit is a toolkit that serves connections, or the platform's own tools.
type kit struct {
	registry.Toolkit
	kind, name string
}

func (k kit) Kind() string       { return k.kind }
func (k kit) Name() string       { return k.name }
func (k kit) Connection() string { return k.name }

// many serves several connections.
type many struct {
	kit
	serves []string
}

func (m many) ListConnections() []toolkit.ConnectionDetail {
	out := make([]toolkit.ConnectionDetail, 0, len(m.serves))
	for _, name := range m.serves {
		out = append(out, toolkit.ConnectionDetail{Name: name})
	}
	return out
}

type store struct {
	rows []connview.Stored
	err  error
}

func (s store) ListStoredConnections(context.Context) ([]connview.Stored, error) {
	return s.rows, s.err
}

func (store) ServedWithoutRow(_, name string) bool { return name == "in-the-file" }

func TestConnections_AreTheOnesNobodyDeleted(t *testing.T) {
	all := func() []registry.Toolkit {
		return []registry.Toolkit{
			many{kit{kind: "api", name: "api"}, []string{"mail", "in-the-file", "deleted-elsewhere"}},
			kit{kind: "knowledge", name: "knowledge"},
		}
	}
	rows := []connview.Stored{{Kind: "api", Name: "mail"}, {Kind: "trino", Name: "served-by-another"}}
	have := connections(all, store{rows: rows})(context.Background())
	for _, name := range []string{"mail", "in-the-file", "served-by-another", "knowledge"} {
		assert.True(t, have[name], name)
	}
	assert.False(t, have["deleted-elsewhere"], "its row is gone")
	assert.False(t, have["never-there"])
	assert.True(t, connections(all, nil)(context.Background())["mail"], "without a store the process says what there is")
	assert.Nil(t, connections(all, store{err: errors.New("down")})(context.Background()), "a failed read is no answer")
}
