package accessreq

import (
	"context"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
)

// AskSite records user's request to view one environment of a site and tells
// its owner (#3535). The site's own address asks, after it refused the person.
// It is held to the limit a day of any request, counted for the whole site.
func (d Deps) AskSite(ctx context.Context, user *access.User, siteID, env, message string) error {
	msg, err := CleanMessage(message)
	if err != nil {
		return err
	}
	t, err := d.Resolve(ctx, TargetSite, siteID)
	if err != nil {
		return ErrNotFound
	}
	_, _, err = d.record(ctx, Request{
		TargetType: TargetSite, TargetID: siteID, Environment: env, RequesterID: user.UserID, RequesterEmail: user.Email,
		OwnerEmail: t.OwnerEmail, Message: msg, Wanted: WantView,
	}, t)
	return err
}

// BeforeSite is what a person asked for a site before.
func (d Deps) BeforeSite(ctx context.Context, siteID, userID string) (History, error) {
	h, err := d.Store.Before(ctx, TargetSite, siteID, userID)
	if err != nil {
		return h, fmt.Errorf("reading requests for a site: %w", err)
	}
	return h, nil
}
