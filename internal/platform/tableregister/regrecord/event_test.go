package regrecord

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/txn2/mcp-data-platform/internal/platform/tablecsv"
)

// TestMoved_NamesWhoAsked: a follow is the registration's own and recorded
// under its maker; a table a person made again is recorded under them.
func TestMoved_NamesWhoAsked(t *testing.T) {
	from := Registration{
		Connection: "scratch", Catalog: "scratch", Schema: "uploads", Table: "stores", RegisteredBy: "alice@example.com",
		Columns: []tablecsv.Column{{Name: "store", Type: "VARCHAR"}},
	}
	to := from
	to.Columns = []tablecsv.Column{{Name: "shop", Type: "VARCHAR"}}
	ev := MoveEvent(Move{From: from, To: to, DDL: []string{"a", "b"}, Version: 3})
	assert.Equal(t, "alice@example.com", ev.UserEmail)
	assert.Equal(t, "follow", ev.Source)
	assert.Equal(t, "a;\nb", ev.Parameters["sql"])
	assert.Equal(t, 3, ev.Parameters["followed_version"])
	assert.NotNil(t, ev.Parameters["columns_after"])
	assert.True(t, ev.Success)

	ev = MoveEvent(Move{From: from, To: from, Actor: Actor{UserID: "s", Email: "sam@example.com"}, Err: errors.New("refused")})
	assert.Equal(t, "sam@example.com", ev.UserEmail)
	assert.Equal(t, "portal", ev.Source)
	assert.Equal(t, "refused", ev.ErrorMessage)
	assert.NotContains(t, ev.Parameters, "columns_after")
}

// TestRegistration_WithNoTargetNamesNoTable, and a persona refused its
// connection is not an authorized call.
func TestRegistration_WithNoTargetNamesNoTable(t *testing.T) {
	ev := RegistrationEvent(Record{Registration: Registration{Connection: "scratch"}, Err: errors.New("no"), Denied: true})
	assert.NotContains(t, ev.Parameters, "table")
	assert.False(t, ev.Authorized)
	assert.Equal(t, "portal", ev.Source)
}
