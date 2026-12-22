package scriptflow

import (
	"testing"

	"go.starlark.net/syntax"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptdialect"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptflow/scriptdefs"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// anEndpoint is a script bound to an endpoint: no main(), a handle(req) the
// platform calls with each request (#2172).
const anEndpoint = `
def handle(req):
    rows = platform.query("SELECT id, total FROM hive.sales.orders WHERE id = ?", [req["params"]["id"]], connection="trino")
    if not rows["rows"]:
        return {"status": 404, "body": "no such order"}
    return {"status": 200, "body": rows["rows"][0]}
`

func TestDerive_AnEndpointsHandlerIsDrawn(t *testing.T) {
	g := deriveGraph(anEndpoint, nil)
	require.True(t, g.OK, "%+v", g.Findings)
	q := nodeByTitle(t, g, "Query trino")
	assert.Equal(t, []string{"hive.sales.orders"}, q.Detail)
	assert.NotEmpty(t, g.Structure.Nodes, "the handler is drawn in the order it runs")
}

// aForm is a form script (#2176): form_spec(req) reads the plans, and
// form_submit(req, values) writes the submission.
const aForm = `
def form_spec(req):
    plans = platform.query("SELECT name FROM hive.sales.plans", connection="trino")
    return {"fields": [{"name": "plan", "type": "single_choice", "choices": plans["rows"]}]}

def form_submit(req, values):
    platform.call("api_invoke_endpoint", {"connection": "crm", "method": "POST", "path": "/v1/leads", "body": values})
    return None
`

func TestDerive_AFormsTwoHandlersAreDrawn(t *testing.T) {
	g := deriveGraph(aForm, nil)
	require.True(t, g.OK, "%+v", g.Findings)
	q := nodeByTitle(t, g, "Query trino")
	assert.Equal(t, []string{"hive.sales.plans"}, q.Detail)
	nodeByTitle(t, g, "API crm")
	steps := 0
	for _, n := range g.Structure.Nodes {
		if n.Kind == "step" {
			steps++
		}
	}
	assert.Equal(t, 2, steps, "the spec's query and the submission's call")
	assert.Nil(t, scriptdefs.EntryCalls(parsed(t, "def form_spec(req):\n    pass\n")), "a spec handler alone is not a form")
}

// parsed parses source for scriptdefs.EntryCalls.
func parsed(t *testing.T, source string) *syntax.File {
	t.Helper()
	file, err := scriptdialect.Options.Parse("s", source, 0)
	require.NoError(t, err)
	return file
}

// anEndpointRunByHand answers an endpoint and can also be run by hand (#3243):
// handle(req) writes the signup, main() counts them.
const anEndpointRunByHand = `
DB = "shopdb"
ADD = "INSERT INTO signups (email) VALUES (:email)"

def handle(req):
    platform.execute(ADD, connection = DB, params = {"email": req["json"]["email"]})
    return {"status": 201}

def main():
    platform.result(platform.query("SELECT count(*) AS n FROM signups", connection = DB)["rows"])
`

func TestDataRefs_EveryEntryIsRead(t *testing.T) {
	var reads, writes []string
	for _, r := range DataRefs(anEndpointRunByHand) {
		reads = append(reads, r.Reads...)
		writes = append(writes, r.Writes...)
	}
	assert.Contains(t, writes, "signups", "the write handle() makes is read beside main()")
	assert.Contains(t, reads, "signups", "the read main() makes is still read")
}

func TestDerive_EachEntryIsItsOwnStart(t *testing.T) {
	g := deriveGraph(anEndpointRunByHand, nil)
	require.True(t, g.OK, "%+v", g.Findings)
	var starts []string
	ends := 0
	for _, n := range g.Structure.Nodes {
		switch n.Kind {
		case StructStart:
			starts = append(starts, n.Label)
		case StructEnd:
			ends++
		}
	}
	assert.Equal(t, []string{"main()", "handle(req)"}, starts, "each entry starts its own chain, named by it")
	assert.Equal(t, 2, ends)
	for _, e := range g.Structure.Edges {
		from, to := structNode(t, g, e.From), structNode(t, g, e.To)
		assert.False(t, from.Kind == StructStep && to.Kind == StructStep && from.Line > 9 && to.Line < 9,
			"no edge runs from main()'s steps into handle()'s")
	}
}

func TestDerive_AFormWithAMainKeepsItsTwoCallsInOneChain(t *testing.T) {
	g := deriveGraph(aForm+"\ndef main():\n    platform.result(platform.query(\"SELECT 1\", connection=\"trino\")[\"rows\"])\n", nil)
	require.True(t, g.OK, "%+v", g.Findings)
	var starts []string
	for _, n := range g.Structure.Nodes {
		if n.Kind == StructStart {
			starts = append(starts, n.Label)
		}
	}
	assert.Equal(t, []string{"main()", "form_spec(req), form_submit(req, values)"}, starts)
}

func structNode(t *testing.T, g Graph, id string) StructNode {
	t.Helper()
	for _, n := range g.Structure.Nodes {
		if n.ID == id {
			return n
		}
	}
	t.Fatalf("no structure node %s", id)
	return StructNode{}
}
