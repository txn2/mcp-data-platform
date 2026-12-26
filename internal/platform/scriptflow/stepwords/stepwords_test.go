package stepwords

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow"
)

// Every kind of step a source can have, named from the source.
func TestOf(t *testing.T) {
	for _, c := range []struct {
		source string
		want   Words
	}{
		{`platform.query("SELECT * FROM weekly_store_sales", connection="warehouse")`, Words{"Reads weekly_store_sales", "warehouse", "warehouse"}},
		{`platform.query("SELECT * FROM a JOIN b ON true JOIN c ON true", connection="warehouse")`, Words{"Reads a, b and c", "warehouse", "warehouse"}},
		{`platform.query("SELECT 1")`, Words{"Reads from default connection", "default connection", ""}},
		{`platform.execute("INSERT INTO returns VALUES (1)", connection="store")`, Words{"Adds rows to returns", "store", "store"}},
		{`platform.execute("DELETE FROM returns", connection="store")`, Words{"Deletes rows from returns", "store", "store"}},
		{`platform.execute("UPDATE returns SET a = 1", connection="store")`, Words{"Changes returns", "store", "store"}},
		{`platform.execute(run.params["sql"], connection="store")`, Words{"Writes data", "store", "store"}},
		{`platform.batch("store", [("INSERT INTO a VALUES (1)", None)])`, Words{"Changes data in store", "store", "store"}},
		{`platform.copy_in("store", "returns", [])`, Words{"Adds rows to returns", "store", "store"}},
		{`platform.export(name="weekly-sales", rows=[], format="csv")`, Words{"Saves the file weekly-sales", "CSV in Assets", ""}},
		{`platform.export(name="weekly-sales", rows=[], format="csv", destination="resources", key="a.csv")`, Words{"Saves the file weekly-sales", "CSV in Resources", ""}},
		{`platform.publish_data(name="weekly-sales", rows=[])`, Words{"Updates the data of weekly-sales", "Assets", ""}},
		{`platform.notify("ops", "Done", "It is done")`, Words{"Sends a message to ops", "Done", ""}},
		{`platform.save_state({"a": 1})`, Words{"Saves values for the next run", memory, ""}},
		{`platform.call("api_invoke_endpoint", {"connection": "shop", "method": "GET", "path": "/orders"})`, Words{"Reads /orders", "shop", "shop"}},
		{`platform.call("api_invoke_endpoint", {"connection": "shop", "method": "POST", "path": "/orders"})`, Words{"Sends to /orders", "shop", "shop"}},
		{`platform.call("api_invoke_endpoint", {"connection": "shop", "method": "DELETE", "path": "/orders/1"})`, Words{"Deletes /orders/1", "shop", "shop"}},
		{`platform.call("manage_asset", {"action": "set_tags", "asset_id": "a1"})`, Words{"Set tags (manage asset)", "asset_id a1", ""}},
		{`platform.result({"a": 1})`, Words{"Returns the result", "Whoever started the run", ""}},
		{`platform.query(run.params["sql"], connection="store")`, Words{"Reads from store", "store", "store"}},
		{`platform.transaction("store", run.params["fn"], read_only=True)`, Words{"Reads from store", "store", "store"}},
		{`platform.query_iter("store", "SELECT * FROM returns")`, Words{"Reads returns", "store", "store"}},
		{`platform.copy_out("store", "returns", "SELECT * FROM returns")`, Words{"Saves the file returns", "CSV in Assets", ""}},
		{`platform.maintain("store", "vacuum", "returns")`, Words{"Runs maintenance on store", "store", "store"}},
		{`platform.checkpoint({"a": 1})`, Words{"Saves values for the next run", memory, ""}},
		{`platform.count("k", "1h")`, Words{"Counts how often this happened", "k", ""}},
		{`platform.deny("too many")`, Words{"Refuses the call", "too many", ""}},
		{`platform.call("trino_browse", {})`, Words{"Runs the tool trino browse", "", ""}},
	} {
		g := scriptflow.Derive("def main():\n    " + c.source + "\n")
		require.True(t, g.OK, "%s: %v", c.source, g.Findings)
		require.NotEmpty(t, g.Nodes, c.source)
		assert.Equal(t, c.want, Of(g)[g.Nodes[len(g.Nodes)-1].ID], c.source)
	}
}
