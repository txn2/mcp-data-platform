package scriptsave

import (
	"context"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/platform/scriptlib"
	"github.com/txn2/mcp-data-platform/internal/platform/scriptres"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// resourceForms is the res: addresses a save reads, said with a refused load
// (#3103): the file's mcp:// address after the scheme, read with the saver's
// own access, as run_draft reads it.
const resourceForms = "A load names a file by its address after mcp://: res:global/<path>, res:persona/<persona>/<path> " +
	"or res:user/<user id>/<path> (manage_resource answers each file's address), and the save reads it with your own access, as run_draft does"

// pinResources resolves every res: load of source under the saver's access
// and records the version of each file it reads, which the version the save
// creates keeps (#2113). It returns why a load refuses the save, or "".
func (g *Gate) pinResources(ctx context.Context, req Request, source string, res *Result) string {
	pins, problems := scriptres.Pin(ctx, g.Resources, source, callerClaims(req.Caller))
	if len(problems) > 0 {
		return "a load names a file that cannot be read, so the source was not saved: " + strings.Join(problems, " | ") + ". " + resourceForms
	}
	res.ResourcePins = pins
	return ""
}

// libraries is where a test or a replay at the save reads its loads: the
// library versions, and each file as it is now under the saver's access,
// which is the version the save pins.
func (g *Gate) libraries(caller Caller) scriptlib.Source {
	claims := callerClaims(caller)
	return scriptres.With(g.Libraries, g.Resources, nil, &claims)
}

// callerClaims is the saver as the managed-resource rules read them: a run of
// the version presents the saver's roles. A save from a session reads with the
// claims a draft run reads with (#3103), so a file that loads in a draft also
// saves; never broader than the saver's own.
func callerClaims(c Caller) resource.Claims {
	if c.Resources != nil {
		return *c.Resources
	}
	return resource.BuildClaims(c.Email, c.Email, c.Persona, c.Roles, c.Admin)
}
