// Package hostlist is an HTTP connection's additional hosts (#3130): the
// hosts besides its base URL's that its calls may go to with its
// authentication. It checks the list an administrator saves, reads the host
// a call names, builds the base URL a request to it starts from, and guards
// the dial to it.
package hostlist

import (
	"cmp"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/pathtemplate"
)

// Max is the most hosts a connection may list besides its base URL's.
const Max = 10

const schemeHTTPS = "https"

// slash separates a URL path's segments.
const slash = "/"

// hostnamePattern is a DNS name: dot-separated labels of letters, digits and
// hyphens, no label starting or ending with a hyphen.
var hostnamePattern = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

// List is a connection's base URL and its additional hosts, as Normalize
// gives them.
type List struct {
	BaseURL string
	Hosts   []string
	// ErrPrefix starts every error Resolve and BaseFor return, so a refusal
	// reads as the kind's own ("apigateway: ...").
	ErrPrefix string
}

// Normalize is the hosts as compared: trimmed and lower case. Nil when there
// are none.
func Normalize(hosts []string) []string {
	if len(hosts) == 0 {
		return nil
	}
	out := make([]string, 0, len(hosts))
	for _, h := range hosts {
		out = append(out, strings.ToLower(strings.TrimSpace(h)))
	}
	return out
}

// BaseHost is the lower-case hostname of the base URL, empty when it does not
// parse.
func (l List) BaseHost() string {
	u, err := url.Parse(l.BaseURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// Validate refuses a list an administrator could not have meant: more than
// Max, a scheme, port, path, user name or wildcard, a name that is not a
// hostname, the base host again, a host listed twice, an internal host when
// the base host is not one, and any list beside a base URL that is not https.
func (l List) Validate() error {
	if len(l.Hosts) == 0 {
		return nil
	}
	if len(l.Hosts) > Max {
		return fmt.Errorf("additional_hosts lists %d hosts; at most %d are allowed", len(l.Hosts), Max)
	}
	base, err := url.Parse(l.BaseURL)
	if err != nil || base.Scheme != schemeHTTPS {
		return errors.New("additional_hosts needs an https base_url: the hosts are called over https")
	}
	baseHost := strings.ToLower(base.Hostname())
	baseInternal := egressguard.InternalName(baseHost)
	seen := map[string]bool{}
	for _, h := range l.Hosts {
		if err := checkHost(h, baseHost, baseInternal); err != nil {
			return fmt.Errorf("additional_hosts: %w", err)
		}
		if seen[h] {
			return fmt.Errorf("additional_hosts: %q is listed twice", h)
		}
		seen[h] = true
	}
	return nil
}

// checkHost is why one listed host is refused, nil when it is not.
func checkHost(h, baseHost string, baseInternal bool) error {
	switch {
	case strings.Contains(h, "*"):
		return fmt.Errorf("additional host %q: wildcards are not allowed; list each host", h)
	case strings.Contains(h, "://"), strings.ContainsAny(h, "/?#"):
		return fmt.Errorf("additional host %q: enter a hostname only, without https://, a port or a path", h)
	case strings.Contains(h, "@"):
		return fmt.Errorf("additional host %q: enter a hostname only, without a user name", h)
	case h == baseHost:
		return fmt.Errorf("additional host %q is the base URL's host already", h)
	}
	if err := checkName(h); err != nil {
		return err
	}
	if egressguard.InternalName(h) && !baseInternal {
		return fmt.Errorf("additional host %q is a private or internal address; hosts that resolve to private addresses are refused unless the base URL's host is one", h)
	}
	return nil
}

// checkName refuses a listed host that is neither an address nor a bare
// hostname: one carrying a port, or one a hostname cannot be spelled as.
func checkName(h string) error {
	if _, err := netip.ParseAddr(h); err == nil {
		return nil
	}
	if _, port, err := net.SplitHostPort(h); err == nil && port != "" {
		return fmt.Errorf("additional host %q: remove the port; the base URL's port is used", h)
	}
	if !hostnamePattern.MatchString(strings.TrimSuffix(h, ".")) {
		return fmt.Errorf("additional host %q is not a hostname", h)
	}
	return nil
}

// Listed reports whether host is one of the additional hosts.
func (l List) Listed(host string) bool {
	return slices.Contains(l.Hosts, strings.ToLower(host))
}

// refusal names the hosts a call may go to, base first.
func (l List) refusal(host string) error {
	return l.prefixed(l.offList(host))
}

// offList is the refusal of a host off the list, without the caller's prefix.
func (l List) offList(host string) error {
	allowed := strings.Join(append([]string{l.BaseHost()}, l.Hosts...), ", ")
	return fmt.Errorf("host %q is not one this connection may call; allowed hosts: %s", host, allowed)
}

func (l List) prefixed(err error) error {
	if err == nil || l.ErrPrefix == "" {
		return err
	}
	return prefixedError{prefix: l.ErrPrefix, err: err}
}

// prefixedError is err with the caller's prefix written before it, still
// unwrapping to err.
type prefixedError struct {
	prefix string
	err    error
}

func (e prefixedError) Error() string { return e.prefix + e.err.Error() }

func (e prefixedError) Unwrap() error { return e.err }

// Resolve reads the host a call names, by host or by a path written as a
// whole URL, and the path on it. path is the call's path alone, the query
// written after it already split off (pathtemplate.ReadAddress). The host is
// empty for the base URL's; the path of a whole URL is returned relative to
// the base URL's path, as a call that writes only the path gives it, so route
// rules read the same path on every host. A URL with a user name, another scheme or port, or a path
// outside the base URL's, and a host not on the list, are refused.
func (l List) Resolve(host, path string) (resolvedHost, resolvedPath string, err error) {
	if strings.Contains(path, "://") {
		urlHost, urlPath, err := l.splitAbsolute(path)
		if err != nil {
			return "", "", l.prefixed(err)
		}
		if host != "" && !strings.EqualFold(host, urlHost) {
			return "", "", l.prefixed(fmt.Errorf("host %q and the host of path, %q, differ; send one of them", host, urlHost))
		}
		host, path = urlHost, urlPath
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	if host == "" || host == l.BaseHost() {
		return "", path, nil
	}
	if !l.Listed(host) {
		return "", "", l.refusal(host)
	}
	return host, path, nil
}

func (l List) splitAbsolute(raw string) (host, path string, err error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", errors.New("path is written as a URL that does not parse")
	}
	base, err := url.Parse(l.BaseURL)
	if err != nil {
		return "", "", fmt.Errorf("parsing base_url: %w", err)
	}
	// A host off the list is refused as one before its scheme or port is
	// read, so the refusal names the hosts the caller may use.
	host = strings.ToLower(u.Hostname())
	switch {
	case u.User != nil:
		return "", "", errors.New("a URL in path may not carry a user name or password")
	case host != l.BaseHost() && !l.Listed(host):
		return "", "", l.offList(host)
	case !strings.EqualFold(u.Scheme, base.Scheme):
		return "", "", fmt.Errorf("a URL in path must use %s://, the base URL's scheme", base.Scheme)
	case effectivePort(u) != effectivePort(base):
		return "", "", fmt.Errorf("a URL in path must use port %s, the base URL's port", effectivePort(base))
	}
	path, ok := underBasePath(pathtemplate.AddressOf(u).Path, strings.TrimSuffix(base.EscapedPath(), slash))
	if !ok {
		return "", "", fmt.Errorf("a URL in path must start with the base URL's path, %s", base.EscapedPath())
	}
	return host, path, nil
}

// underBasePath is path with the base URL's path taken off its start, at a
// segment boundary, and whether it started with it.
func underBasePath(path, basePath string) (string, bool) {
	if basePath == "" {
		return cmp.Or(path, slash), true
	}
	if path == basePath {
		return slash, true
	}
	rest, ok := strings.CutPrefix(path, basePath+slash)
	return slash + rest, ok
}

// effectivePort is a URL's port, its scheme's default when it names none.
func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, schemeHTTPS) {
		return "443"
	}
	return "80"
}

// BaseFor is the base URL a request to host is built on: the connection's own
// for the base host, the same URL with the host replaced for an additional
// host. Any other host is refused here as well as where the call is read, so
// no request with the connection's authentication can reach one.
func (l List) BaseFor(host string) (string, error) {
	if host == "" || strings.EqualFold(host, l.BaseHost()) {
		return l.BaseURL, nil
	}
	if !l.Listed(host) {
		return "", l.refusal(host)
	}
	u, err := url.Parse(l.BaseURL)
	if err != nil {
		return "", l.prefixed(fmt.Errorf("parsing base_url: %w", err))
	}
	port := u.Port()
	u.Host = host
	if strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
	}
	if port != "" {
		u.Host = net.JoinHostPort(host, port)
	}
	return u.String(), nil
}

// AbsoluteOn is path, relative to the base URL's path, as a whole URL on host:
// what Resolve reads back as host and path.
func (l List) AbsoluteOn(host, path string) string {
	base, err := l.BaseFor(host)
	if err != nil {
		return path
	}
	return strings.TrimSuffix(base, slash) + path
}

// ServerHost is the first additional host an operation's own servers entry
// names, or empty: a catalog may name the host per operation.
func (l List) ServerHost(servers *openapi3.Servers) string {
	if servers == nil {
		return ""
	}
	for _, s := range *servers {
		if s == nil {
			continue
		}
		if u, err := url.Parse(s.URL); err == nil && l.Listed(u.Hostname()) {
			return strings.ToLower(u.Hostname())
		}
	}
	return ""
}
