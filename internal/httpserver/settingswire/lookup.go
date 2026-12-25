package settingswire

import (
	"net"

	"github.com/txn2/mcp-data-platform/internal/admin/settingchecks"
)

// systemNames looks up the pages domain an administrator types before saving
// it. It is only asked for addresses; portalproof connects, through the
// platform's guard. It stands in a
// file of its own because the egress gate excuses whole files.
var systemNames settingchecks.Resolver = net.DefaultResolver
