package scripttest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptdecide"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptenv"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptlive"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptnotify"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptpace"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptres"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptrun"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptscan"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptsession"
	"github.com/txn2/mcp-data-platform/internal/platform/scripttx"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/toolwrite"
)

// Namer is the tools a deployment serves beside the ones internal/toolwrite
// names (internal/toolanswer). A Contracts that is not one adds none.
type Namer interface {
	ToolNames() []string
}

// gatewaySeparator is between the connection and the tool in the name an MCP
// gateway connection gives each tool it serves.
const gatewaySeparator = "__"

// recordedMembers are the platform members whose calls are recorded, and so
// answered, under the member's own whole name.
var recordedMembers = []string{
	scripttoken.CapabilityMint, scripttoken.CapabilityVerify, scripttoken.CapabilityDecrypt,
	scripttoken.CapabilitySecretPut, scripttoken.CapabilitySecretDelete, scripttoken.CapabilitySecretExists,
	scriptscan.Capability,
}

// What a test does in place of declaring an answer for a member that makes no
// call.
const (
	readOutputs = "what it did is read with testing.outputs()"
	setRun      = "what it returns is set with testing.set_run"
	noAnswer    = "it makes no call, so a test declares nothing for it"
)

// answeredElsewhere is what to write for a platform member whose calls are
// recorded under another name, or that makes none.
var answeredElsewhere = map[string]string{
	scriptrun.CapabilityQuery:              under(scriptrun.ToolQuery, scriptsession.AppDBQuery),
	scriptrun.CapabilityExecute:            under(scriptrun.ToolExecute, scriptsession.AppDBExecute),
	scriptrun.CapabilityCall:               "its call is answered under the name of the tool it calls",
	scriptrun.CapabilityNotify:             under(scriptnotify.Tool),
	scriptrun.CapabilityPublish:            under(scriptnotify.Tool),
	scriptres.CapabilityRead:               under(scriptsession.ResourceRead),
	scriptres.CapabilityRequireApproved:    under(scriptsession.ApprovalRequire),
	scripttx.CapabilityTransaction:         under(scriptsession.AppDBTxQuery, scriptsession.AppDBTxExecute),
	scripttx.CapabilityBatch:               under(scriptsession.AppDBBatch, scriptsession.AppDBTxBatch),
	scripttx.CapabilityQueryIter:           under(scriptsession.AppDBCursorOpen, scriptsession.AppDBCursorFetch),
	scripttx.CapabilityCopyIn:              under(scriptsession.AppDBCopyIn),
	scripttx.CapabilityCopyOut:             under(scriptsession.AppDBCopyOut),
	scripttx.CapabilityMaintain:            under(scriptsession.AppDBMaintain),
	scriptrun.CapabilityExport:             readOutputs,
	scriptrun.CapabilityPublishData:        readOutputs,
	scriptrun.CapabilitySaveState:          readOutputs,
	scriptrun.CapabilityCheckpoint:         readOutputs,
	scriptrun.CapabilityRemainingMS:        setRun,
	scriptenv.CapabilityEnv:                setRun,
	scriptenv.CapabilityEnvironment:        setRun,
	scriptlive.CapabilityResult:            readOutputs,
	scriptlive.CapabilityProgress:          noAnswer,
	scriptpace.SleepCapability:             noAnswer,
	scriptdecide.CapabilityAllow:           noAnswer,
	scriptdecide.CapabilityDeny:            noAnswer,
	scriptdecide.CapabilityRequireApproval: noAnswer,
	scriptdecide.CapabilityCount:           noAnswer,
}

// under says which names a member's calls are answered under.
func under(names ...string) string {
	return "its calls are answered under " + strings.Join(names, " or ")
}

// callable refuses a name nothing a script does is recorded under (#3185),
// so an answer declared for it would answer no call, naming the closest one
// that is. A tool an MCP gateway serves is known by its connection's prefix
// alone: a test is also run while the connection is down.
func (d *declared) callable(name string) error {
	served := d.served()
	if toolwrite.Classified(name) || slices.Contains(recordedMembers, name) || slices.Contains(served, name) {
		return nil
	}
	if connection, tool, ok := strings.Cut(name, gatewaySeparator); ok && connection != "" && tool != "" {
		return nil
	}
	for _, member := range []string{name, "platform." + name} {
		if instead, ok := answeredElsewhere[member]; ok {
			return fmt.Errorf("no call a script makes is recorded under %q: for %s, %s", name, member, instead)
		}
	}
	return fmt.Errorf("no call a script makes is named %q; the closest is %q",
		name, closest(name, slices.Concat(recordedMembers, toolwrite.Names(), served)))
}

// served is the tools the deployment adds to the ones the platform names.
func (d *declared) served() []string {
	if n, ok := d.contracts.(Namer); ok {
		return n.ToolNames()
	}
	return nil
}

// closest is the one of names fewest edits from name, the prefix before a dot
// left out on both sides, the first of those as near.
func closest(name string, names []string) string {
	best, fewest := "", -1
	for _, candidate := range names {
		if n := edits(unprefixed(name), unprefixed(candidate)); fewest < 0 || n < fewest {
			best, fewest = candidate, n
		}
	}
	return best
}

// unprefixed is the name after its last dot.
func unprefixed(name string) string {
	return name[strings.LastIndex(name, ".")+1:]
}

// edits is how many single-character changes turn a into b.
func edits(a, b string) int {
	if b == "" {
		return len(a)
	}
	// row[j] is how many turn what has been read of a into b through j.
	row := make([]int, len(b))
	for j := range row {
		row[j] = j + 1
	}
	for i := range len(a) {
		diagonal, left := i, i+1
		for j := range row {
			replaced := diagonal
			if a[i] != b[j] {
				replaced++
			}
			diagonal = row[j]
			left = min(replaced, diagonal+1, left+1)
			row[j] = left
		}
	}
	return row[len(row)-1]
}
