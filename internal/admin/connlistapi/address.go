package connlistapi

import (
	"fmt"
	"net/url"
	"strings"
)

// Address is where a connection goes, for a person to read and search: the
// host and the path. The scheme, a sign-in inside the address and its query
// are left out, since some services take a key there.
func Address(kind string, config map[string]any) string {
	text := func(key string) string {
		s, _ := config[key].(string)
		return strings.TrimSpace(s)
	}
	switch kind {
	case "trino":
		return withPort(shown(text("host")), config["port"])
	case kindDatabase:
		at := withPort(shown(text("host")), config["port"])
		if name := text("database"); at != "" && name != "" {
			at += "/" + name
		}
		return at
	case "s3":
		return storeAddress(shown(text("endpoint")), text("region"))
	case kindGraphQL:
		return shown(text("endpoint_url"))
	case "mcp":
		return shown(text("endpoint"))
	default:
		return shown(text("base_url"))
	}
}

// storeAddress is where a file store is: its own address, or Amazon's region.
func storeAddress(at, region string) string {
	if at == "" && region != "" {
		return "Amazon S3, " + region
	}
	return at
}

func withPort(at string, port any) string {
	if at == "" || port == nil {
		return at
	}
	if p := strings.TrimSpace(fmt.Sprint(port)); p != "" && p != "0" {
		return at + ":" + p
	}
	return at
}

// shown is an address without its scheme, sign-in and query. One that does not
// parse is not repeated.
func shown(raw string) string {
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "//" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host + strings.TrimSuffix(u.EscapedPath(), "/")
}
