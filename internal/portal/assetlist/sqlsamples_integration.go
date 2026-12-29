//go:build integration

package assetlist

import (
	"context"

	sq "github.com/Masterminds/squirrel"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// SQLSamples renders the statements this package assembles, for the gate that
// hands store SQL to a real PostgreSQL to parse and plan (#1512).
func SQLSamples() map[string]string {
	reach := portaldomain.NewReach("sub-ann", "ann@example.com", "finance", portaldomain.ScopeAll)
	store := &Store{Embed: func(context.Context, string) []float32 { return make([]float32, 768) }}
	out := map[string]string{}
	for who, c := range map[string]Caller{
		"person":   {Reach: reach, Key: "ann@example.com"},
		"owned":    {Reach: reach, Key: "ann@example.com", OwnedOnly: true},
		"everyone": {Reach: reach, Key: "root@example.com", Everyone: true},
	} {
		assets := c.list(map[string][]string{filterConnection: {"warehouse"}})
		out["assets/"+who] = assets.Sample(rowColumns, c.facts())
		out["collections/"+who] = c.collectionList().Sample(collectionID, collectionOwner)
		text, _, err := store.foundSQL(context.Background(), assets.Reach, "two words").ToSql()
		if err != nil {
			text = "cannot be built: " + err.Error()
		}
		out["found/"+who] = text
		for name, q := range map[string]sq.SelectBuilder{"names/": c.collectionNames(), "opened/": c.openedIn("col_1")} {
			text, _, err := q.ToSql()
			if err != nil {
				text = "cannot be built: " + err.Error()
			}
			out[name+who] = text
		}
	}
	return out
}
