package connsave

import (
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/cfgmap"
	"github.com/txn2/mcp-data-platform/internal/connkeys"
	"github.com/txn2/mcp-data-platform/internal/siteaddr"
	gatewaykit "github.com/txn2/mcp-data-platform/pkg/toolkits/gateway"
)

// What counts as another place, for a try and a save alike (#3470). A secret
// that was not entered again is only sent where it was saved for.
//
// Another place is another host or another port, an address where there was
// none, one more host that calls may go to, and any less protection on the way:
// https to http, a check of the certificate that is turned off or weaker, and
// another CA to trust.
//
// The same place is another path at the same host and port, since the same
// server answers there; http to https at the same host, with the port kept or
// each on its usual one; more protection; the same port written out or left
// out; an address or a host that is taken away; and every setting that sends
// nothing, such as the address for people's browsers of a file store, the page
// where people sign in, which gets the name of the client and no secret, and
// the connection that throwaway databases are made on, which has a password of
// its own. A changed user name is the same place too: the server that is asked is
// the one that has the password.

// changed reports whether a setting sends to another place than before. Both
// are the whole settings, since a sign-in address may be the end of another.
type changed func(key string, now, before map[string]any) bool

// places are the settings that decide where a connection's secrets go and who
// can read them on the way. A new one belongs here.
var places = map[string]changed{
	"host": otherHost, "port": otherPort, "additional_hosts": oneMoreHost,
	"base_url": otherAddress, "endpoint_url": otherAddress, "endpoint": otherAddress,
	"oauth_token_url":   otherAddress,
	"session_login_url": otherAddress, "session_logout_url": otherAddress,
	"ssl":         weaker("false", "", "true"),
	"ssl_verify":  weaker("false", "true"),
	"disable_ssl": weaker("true", "false"),
	"sslmode":     weaker("disable", "require", "verify-ca", "verify-full"),
	"tls_ca_bundle_pem": func(key string, now, before map[string]any) bool {
		return text(now[key]) != "" && text(now[key]) != text(before[key])
	},
}

// elsewhere are the settings, in order, by which now sends to another place
// than before does, or less protected on the way. One the kind does not read
// decides nothing.
func elsewhere(kind string, now, before map[string]any) []string {
	now, before = gatewaykit.FlattenOAuth(now), gatewaykit.FlattenOAuth(before)
	out := []string{}
	for _, key := range connkeys.Known(kind) {
		if other, ok := places[key]; ok && other(key, now, before) {
			out = append(out, key)
		}
	}
	return out
}

func text(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func otherHost(key string, now, before map[string]any) bool {
	return siteaddr.Host(text(now[key])) != siteaddr.Host(text(before[key]))
}

// usualPort is the port of an application database that names none.
const usualPort = "5432"

func otherPort(key string, now, before map[string]any) bool {
	port := func(config map[string]any) string {
		p := text(config[key])
		if _, database := config["database"]; database && (p == "" || p == "0") {
			return usualPort
		}
		return p
	}
	return port(now) != port(before)
}

func oneMoreHost(key string, now, before map[string]any) bool {
	had := cfgmap.Strings(before, key)
	return slices.ContainsFunc(cfgmap.Strings(now, key), func(h string) bool {
		return !slices.ContainsFunc(had, func(old string) bool { return siteaddr.Host(old) == siteaddr.Host(h) })
	})
}

// weaker compares a setting that protects the way, whose values are given from
// the weakest on. One that is not set has the place of "" when that is among
// them, and else the usual value, which is the last one.
func weaker(values ...string) changed {
	strength := func(v any) int {
		if i := slices.Index(values, strings.ToLower(text(v))); i >= 0 {
			return i
		}
		return len(values) - 1
	}
	return func(key string, now, before map[string]any) bool { return strength(now[key]) < strength(before[key]) }
}

// otherAddress compares two addresses by their scheme, host and port. The end
// of a sign-in address, as "/login", is at the connection's own.
func otherAddress(key string, now, before map[string]any) bool {
	to, was := address(key, now), address(key, before)
	if to == was || (to == site{} && key != "endpoint") {
		return false // it sends nothing there anymore; a file store without an address is at Amazon
	}
	return to.whole != was.whole || !was.Covers(to.Site)
}

// site is where an address leads: whole is one that cannot be told apart.
type site struct {
	siteaddr.Site
	whole string
}

// ownAddress is the setting that holds the address of the connection itself.
func ownAddress(config map[string]any) string {
	for _, key := range []string{"base_url", "endpoint_url"} {
		if text(config[key]) != "" {
			return key
		}
	}
	return ""
}

func address(key string, config map[string]any) site {
	at := text(config[key])
	if at == "" {
		return site{}
	}
	u, err := url.Parse(at)
	if err != nil {
		return site{whole: at}
	}
	if u.Host == "" {
		if own := ownAddress(config); u.Scheme == "" && own != "" && strings.HasPrefix(key, "session_") {
			return address(own, config)
		}
		return site{whole: at}
	}
	return site{Site: siteaddr.Of(u)}
}
