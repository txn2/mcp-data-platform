package structure_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// This gate keeps egress.deny_cidrs (#3181) read by every fetch whose
// destination someone other than an administrator chose. internal/egressguard
// reads the list at each dial, so a file that dials through a guard reads it.
// A file that dials, resolves or classifies an address any other way is
// listed below with why, and one that is not fails the gate.

const egressGuardPath = "github.com/txn2/mcp-data-platform/internal/egressguard"

// outboundShapes are the names a file reaches the network or judges an
// address by, per import path.
var outboundShapes = map[string][]string{
	"net":                         {"Dialer", "Dial", "DialTimeout", "DialTCP", "DialUDP", "DialIP", "DefaultResolver", "Resolver", "LookupIP", "LookupHost", "LookupAddr"},
	"net/http":                    {"Transport", "DefaultTransport", "DefaultClient", "Get", "Post", "Head", "PostForm"},
	"crypto/tls":                  {"Dial", "Dialer", "DialWithDialer"},
	"net/smtp":                    {"Dial", "SendMail"},
	"github.com/coder/websocket":  {"Dial"},
	"github.com/wneessen/go-mail": {"NewClient"},
	"github.com/txn2/mcp-data-platform/internal/outbound": {"NewClient", "Transport"},
}

// addressJudgments are the netip.Addr and net.IP methods a hand-written guard
// classifies an address with.
var addressJudgments = []string{"IsPrivate", "IsLoopback", "IsLinkLocalUnicast", "IsGlobalUnicast"}

// guardReaders are egressguard's functions that read the deny list. Classify,
// Internal and InternalName do not refuse a listed address, so calling one of
// those alone is not reading it.
var guardReaders = []string{"New", "Live", "Denied", "RefuseDenied", "ForRegistration"}

const (
	registered = "a connection an administrator registers, which may point at an internal host by design (#3184, decision 6)"
	configured = "an address the operator's configuration or an administrator's settings name"
)

// unguardedByDesign are the files that reach out without reading the deny
// list, each with the reason.
var unguardedByDesign = map[string]string{
	"internal/admin/connoauthapi/gateway_legacy.go":   registered,
	"internal/imapmail/client.go":                     registered,
	"internal/upstreamauth/transport.go":              registered + "; its additional hosts go through internal/hostlist's guard",
	"internal/upstreamauth/tokengrant/tokengrant.go":  registered,
	"pkg/connoauth/source.go":                         registered,
	"pkg/toolkits/gateway/client.go":                  registered,
	"pkg/toolkits/gateway/oauth.go":                   registered,
	"internal/botcheck/provider.go":                   "a bot check provider's fixed verification address",
	"internal/filescan/clamd.go":                      configured,
	"internal/headless/render.go":                     configured + ": the renderer; a page's public files go through the guarded client thumbwire builds",
	"internal/headless/cdp.go":                        configured + ": the renderer",
	"internal/httpserver/mapwire/mapwire.go":          configured,
	"internal/httpserver/operationswire/dashboard.go": configured + ": the metrics server",
	"internal/httpserver/storagewire/storagewire.go":  configured,
	"internal/notification/notifysend/sender.go":      configured,
	"internal/platform/branding/branding.go":          configured,
	"internal/platform/capacity/backend.go":           configured,
	"internal/platform/catalogimport/client.go":       configured,
	"internal/platform/platformstate/wire.go":         configured,
	"internal/platform/storagecap/service.go":         configured,
	"pkg/auth/oidc.go":                                configured,
	"pkg/browsersession/oidcflow.go":                  configured,
	"pkg/embedding/ollama.go":                         configured,
	"pkg/oauth/server.go":                             configured,
	"pkg/observability/proxy/handler.go":              configured,
	"internal/platform/utilhandler/fetch.go":          "dials through the guard handler.go builds",
	"internal/outbound/outbound.go":                   "the chain every client is built on; what it dials is its caller's",
	"pkg/toolkits/apigateway/internal_transport.go":   "calls an in-process handler and dials nothing",
	"internal/connlimit/transport.go":                 "wraps the transport it is given",
	"internal/secretref/transport.go":                 "wraps the transport it is given",
	"internal/useragent/useragent.go":                 "wraps the transport it is given",
	"internal/httpserver/settingswire/lookup.go":      "looks up the pages domain an administrator types and dials nothing",
	"internal/maps/sitegate.go":                       "reads whether a browser's origin is loopback and dials nothing",
	"internal/site/sitecert/service.go":               "names the resolver's type; checker.go resolves and dials, and reads the list",
}

// TestEveryGuardReadsTheDenyList fails on a file that builds a dialer, a
// client or a guard of its own and neither goes through internal/egressguard
// nor is listed above, and on a listed file that no longer does.
func TestEveryGuardReadsTheDenyList(t *testing.T) {
	root := moduleRoot(t)
	found := map[string][]string{}
	for _, dir := range []string{"cmd/mcp-data-platform", "internal", "pkg"} {
		maps.Copy(found, unguardedOutbound(t, os.DirFS(root), dir))
	}
	for _, file := range slices.Sorted(maps.Keys(found)) {
		if strings.HasPrefix(file, "internal/egressguard/") {
			continue
		}
		assert.Contains(t, unguardedByDesign, file,
			"%s uses %s and does not read egress.deny_cidrs. Build its client over egressguard.New(...).Transport() or ask egressguard.Denied for every address it resolves; "+
				"list it in unguardedByDesign only when an administrator or the operator's configuration names where it connects.", file, strings.Join(found[file], ", "))
	}
	for file, why := range unguardedByDesign {
		assert.Contains(t, found, file, "%s no longer reaches out past the guard; remove its entry", file)
		assert.NotEmpty(t, why)
	}
}

// TestUnguardedOutbound holds the gate to the shapes it is for.
func TestUnguardedOutbound(t *testing.T) {
	got := unguardedOutbound(t, os.DirFS(filepath.Join("testdata", "egressguard")), ".")
	assert.Equal(t, map[string][]string{
		"classifies.go": {"egressguard.Classify"},
		"client.go":     {"outbound.NewClient"},
		"dialer.go":     {"net.Dialer"},
		"handmade.go":   {".IsPrivate", "nhttp.Transport"},
	}, got, "guarded.go reads the list through egressguard.New, and asks.go through egressguard.Denied")
}

// unguardedOutbound is each Go file under dir that reaches the network or
// judges an address, and reads no deny list, with what it uses.
func unguardedOutbound(t *testing.T, fsys fs.FS, dir string) map[string][]string {
	t.Helper()
	out := map[string][]string{}
	require.NoError(t, fs.WalkDir(fsys, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		src, err := fs.ReadFile(fsys, p)
		if err != nil {
			return fmt.Errorf("reading %s: %w", p, err)
		}
		file, err := parser.ParseFile(token.NewFileSet(), p, src, parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("parsing %s: %w", p, err)
		}
		if uses := outboundUses(file); len(uses) > 0 {
			out[p] = uses
		}
		return nil
	}))
	return out
}

// outboundUses is what file reaches out with, nil when it reads the deny list.
func outboundUses(file *ast.File) []string {
	imports := map[string]string{}
	for _, imp := range file.Imports {
		target, _ := strconv.Unquote(imp.Path.Value)
		name := path.Base(target)
		if target == "github.com/wneessen/go-mail" {
			name = "mail"
		}
		if imp.Name != nil {
			name = imp.Name.Name
		}
		imports[name] = target
	}
	uses, reads := map[string]bool{}, false
	ast.Inspect(file, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if m, ok := call.Fun.(*ast.SelectorExpr); ok && slices.Contains(addressJudgments, m.Sel.Name) {
				uses["."+m.Sel.Name] = true
			}
			return true
		}
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		pkg, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		switch target := imports[pkg.Name]; {
		case target == egressGuardPath && slices.Contains(guardReaders, sel.Sel.Name):
			reads = true
		case target == egressGuardPath && slices.Contains([]string{"Classify", "Internal"}, sel.Sel.Name),
			slices.Contains(outboundShapes[target], sel.Sel.Name):
			uses[pkg.Name+"."+sel.Sel.Name] = true
		}
		return true
	})
	if reads {
		return nil
	}
	return slices.Sorted(maps.Keys(uses))
}
