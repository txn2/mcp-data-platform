package connsave

import (
	"context"
	"fmt"
	"maps"

	"github.com/txn2/mcp-data-platform/internal/upstreamauth"
	"github.com/txn2/mcp-data-platform/internal/upstreamauth/sessionlogin"
)

// trySession signs in once with the settings of a session_login connection and
// says what its answer holds (#3471). The place of the token may still be
// missing: finding it is what the sign-in is tried for. The request goes out
// as a saved connection's does.
func trySession(ctx context.Context, kind, name, endpointURL string, config map[string]any) ([]sessionlogin.Place, error) {
	config = maps.Clone(config)
	missing := config[keySessionToken] == nil || config[keySessionToken] == ""
	if missing {
		config[keySessionToken] = placeNotChosen
	}
	config["auth_mode"] = upstreamauth.AuthModeSessionLogin
	cfg, err := upstreamauth.Parse(kind, kind, endpointURL, config)
	if err != nil {
		return nil, err
	}
	session := cfg.Session
	session.Connection = name
	if missing {
		session.TokenSource = ""
	}
	base := upstreamauth.NewHTTPTransport(cfg)
	defer base.CloseIdleConnections()
	places, err := sessionlogin.Try(ctx, session, kind, base)
	if err != nil {
		return nil, fmt.Errorf("trying the sign-in: %w", err)
	}
	return places, nil
}
