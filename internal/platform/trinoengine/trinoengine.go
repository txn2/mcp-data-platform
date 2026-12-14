// Package trinoengine decides whether two Trino connections reach one engine
// (#3039, #3040). Two names for one coordinator see the same tables, so a
// table's columns read through one are read for the other, and a catalog entry
// retired on one may still be live under the other.
//
// The answer comes from the connections' own configuration, never from table
// names that match: the coordinator's host, ignoring case and a trailing dot,
// and its port, after the defaults and inherited values the engine client
// itself applies. A connection's catalog and schema are only what an
// unqualified name resolves in, so they do not tell engines apart. Two
// addresses that may be one server (an alias, an IP address beside a name) are
// two engines here: treating one as two costs a second read, and treating two
// as one would describe one system's data as another's.
//
// Nothing is cached. Connections are added, changed and removed while the
// platform runs, and every answer is read from the live toolkits.
package trinoengine

import (
	"crypto/sha256"
	"encoding/hex"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/txn2/mcp-trino/pkg/multiserver"

	"github.com/txn2/mcp-data-platform/pkg/registry"
	trinokit "github.com/txn2/mcp-data-platform/pkg/toolkits/trino"
)

// Kind is the connection kind engines are told apart for.
const Kind = "trino"

// keyBytes is how much of the address's digest names an engine.
const keyBytes = 12

// ToolkitLister lists the live toolkits.
type ToolkitLister interface {
	All() []registry.Toolkit
}

// Key names the engine a connection reaches: a digest of its address, so the
// address itself is not stored wherever a key is. It is "" for a connection
// with no host.
func Key(info multiserver.ConnectionInfo) string {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(info.Host)), ".")
	if host == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(net.JoinHostPort(host, strconv.Itoa(info.Port))))
	return hex.EncodeToString(sum[:keyBytes])
}

// Peers lists the live connections that reach the same engine as the named
// one, itself included, sorted. It is empty for a connection no live toolkit
// serves: with no configuration there is nothing to decide by.
func Peers(toolkits ToolkitLister, connection string) []string {
	infos := connections(toolkits)
	i := slices.IndexFunc(infos, func(c multiserver.ConnectionInfo) bool { return c.Name == connection })
	if i < 0 {
		return []string{}
	}
	key := Key(infos[i])
	if key == "" {
		return []string{connection}
	}
	out := make([]string, 0, len(infos))
	for _, c := range infos {
		if Key(c) == key {
			out = append(out, c.Name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// connections is every connection the live Trino toolkits serve.
func connections(toolkits ToolkitLister) []multiserver.ConnectionInfo {
	if toolkits == nil {
		return nil
	}
	var out []multiserver.ConnectionInfo
	for _, tk := range toolkits.All() {
		t, ok := tk.(*trinokit.Toolkit)
		if !ok || t.Manager() == nil {
			continue
		}
		out = append(out, t.Manager().ConnectionInfos()...)
	}
	return out
}
