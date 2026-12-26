package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/basedon"
)

// Every thing of an application that a page edits has a version, which the page
// sends back with a save, so that a save over somebody else's is refused
// (#3584). It is taken from the content alone: two saves of the same text leave
// one version, and a release that changes nothing a page edits leaves it as it
// is.

// versionLength is how many characters a version has.
const versionLength = 16

// VersionOf is the version of a content.
func VersionOf(content any) string {
	raw, err := json.Marshal(content)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])[:versionLength]
}

// RecordVersion is the version of an application's description, owner and
// interface version.
func RecordVersion(a *Application) string {
	return VersionOf([]any{a.Description, a.OwnerEmail, a.ContractVersion})
}

// SecretConnectionsVersion is the version of the connections an application's
// secrets may be sent through.
func SecretConnectionsVersion(conns []string) string {
	return VersionOf(append([]string{}, conns...))
}

// RulesVersion is the version of an environment's rules: who releases into it
// and what it runs.
func RulesVersion(e *Environment) string {
	return VersionOf([]any{e.WhoMayRelease, e.ReleasedOnly})
}

// VariableVersion is the version of the variable named name, with its value in
// every environment. A variable that is not set has one too, which a page sends
// when it creates one.
func VariableVersion(vars []Variable, name string) string {
	held := [][2]string{}
	for _, v := range vars {
		if v.Name == name {
			held = append(held, [2]string{v.Environment, v.Value})
		}
	}
	slices.SortFunc(held, func(a, b [2]string) int { return strings.Compare(a[0], b[0]) })
	return VersionOf(held)
}

// VariableChange is one save of a variable: the environments it is given a
// value in ("" for the default) and the ones it is taken out of.
type VariableChange struct {
	Name   string
	Set    map[string]string
	Remove []string
	By     string
}

// NextWrite is ctx for the later writes of one request: its first compared the
// version the page was opened with and made a newer one.
func NextWrite(ctx context.Context) context.Context { return basedon.Without(ctx) }

// Unrecorded is err, why a move was not recorded, with what the move did to the
// schema before: these migrations "were applied" or "were taken back", and
// that stays.
func Unrecorded(err error, migrations []int, did string) error {
	if len(migrations) == 0 {
		return err
	}
	if late, ok := basedon.Staying(err, fmt.Sprintf("The release was not moved, but migrations %v %s, and that stays.", migrations, did)); ok {
		return late
	}
	return fmt.Errorf("migrations %v %s, but the move was not recorded; make it again: %w", migrations, did, err)
}

// Looked refuses a promotion of the release asked of the environment env when
// it runs another one now; 0 is a caller that did not say what it looked at.
func Looked(env string, asked int, now Release) error {
	return basedon.Current(asked, basedon.NewerError{Of: env, Noun: "release", Current: now.Number, By: now.CreatedBy, At: now.CreatedAt})
}
