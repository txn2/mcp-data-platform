package scripttest

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/toolanswer"
	"github.com/txn2/mcp-data-platform/pkg/toolkits/portal"
)

// readsAsset reads one asset and reports its name: a script whose test
// declares the manage_asset get answer (#3115).
const readsAsset = `def main():
    """Report an asset's name."""
    a = platform.call("manage_asset", {"action": "get", "asset_id": "a1"})
    platform.result({"name": a["name"]})
`

func runSampled(t *testing.T, source string, c Contracts) *Report {
	t.Helper()
	report, err := Run(context.Background(), Request{Source: source, Name: "reads", Contracts: c})
	require.NoError(t, err)
	require.Len(t, report.Tests, 1)
	return report
}

func portalContracts() toolanswer.Live {
	return toolanswer.Live{Extra: (&portal.Toolkit{}).AnswerContracts()}
}

func TestSampleUsedUnchangedPassesTheContract(t *testing.T) {
	report := runSampled(t, readsAsset+`
def test_reads():
    testing.answer("manage_asset", {"action": "get"}, testing.sample("manage_asset", "get"))
    main()
    assert.eq(testing.outputs().result, {"name": ""})
`, portalContracts())
	assert.True(t, report.Tests[0].Passed, report.Tests[0].Failure)
}

func TestSampleWithAnOverrideIsReadByTheScript(t *testing.T) {
	report := runSampled(t, readsAsset+`
def test_reads():
    a = testing.sample("manage_asset", "get")
    a["name"] = "Q3 revenue"
    testing.answer("manage_asset", {"action": "get"}, a)
    main()
    assert.eq(testing.outputs().result, {"name": "Q3 revenue"})
`, portalContracts())
	assert.True(t, report.Tests[0].Passed, report.Tests[0].Failure)
}

func TestSampleOfAnUnknownToolOrActionIsRefusedNamingTheKnownOnes(t *testing.T) {
	report := runSampled(t, readsAsset+`
def test_reads():
    testing.sample("manage_asset", "rename")
`, portalContracts())
	assert.False(t, report.Tests[0].Passed)
	assert.Contains(t, report.Tests[0].Failure, "manage_asset declares an answer for action get, share, export, not rename")

	report = runSampled(t, readsAsset+`
def test_reads():
    testing.sample("no_such_tool")
`, portalContracts())
	assert.False(t, report.Tests[0].Passed)
	assert.Contains(t, report.Tests[0].Failure, "no_such_tool declares no answer to start from; the tools that do are ")
	assert.Contains(t, report.Tests[0].Failure, "manage_asset")
}

func TestAnAnswerMissingThreeFieldsIsRefusedOnceNamingAll(t *testing.T) {
	report := runSampled(t, readsAsset+`
def test_reads():
    a = testing.sample("manage_asset", "get")
    a.pop("id")
    a.pop("name")
    a.pop("owner_id")
    testing.answer("manage_asset", {"action": "get"}, a)
    main()
`, portalContracts())
	got := report.Tests[0]
	assert.False(t, got.Passed)
	assert.Contains(t, got.Failure, `lacks "id", "owner_id", "name"`, "one refusal names all three")
	assert.Equal(t, 1, strings.Count(got.Failure, "lacks"))
	assert.Contains(t, got.Failure, `testing.sample("manage_asset", "get")`)
	assert.Contains(t, got.Failure, "error=")
}

func TestSampleWithNoContractsHasNothingToGive(t *testing.T) {
	report := runSampled(t, readsAsset+`
def test_reads():
    testing.sample("manage_asset", "get")
`, nil)
	assert.False(t, report.Tests[0].Passed)
	assert.Contains(t, report.Tests[0].Failure, "no tool declares its answers here")
}
