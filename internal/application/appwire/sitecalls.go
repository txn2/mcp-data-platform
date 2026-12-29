package appwire

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
	"github.com/txn2/mcp-data-platform/internal/application/appdiagram"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitepatch"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
	"github.com/txn2/mcp-data-platform/pkg/textpatch"
)

// sitePages is the site service, as a diagram reads a site's pages.
type sitePages interface {
	EnvironmentOwner(ctx context.Context, name, environment string) (string, error)
	LocateTree(ctx context.Context, actor sitesvc.Actor, ref site.Ref, q textpatch.LocateQuery, page sitepatch.Page) (*sitepatch.TreeMatches, error)
}

// siteCalls reads which endpoints the pages of a site's release call (#3374),
// for the owner of the site and administrators. The files of a release do not
// change, so what was read of one is held.
type siteCalls struct {
	pages sitePages
	mu    sync.Mutex
	held  map[string][]string
}

// The bounds of one read: how long the diagram waits for it, how many calls it
// reads, and how many releases are held.
const (
	siteReadTime = 5 * time.Second
	siteMatches  = 500
	siteContext  = 80
	sitesHeld    = 200
)

func (c *siteCalls) of(ctx context.Context, actor application.Actor, partID string, release int) ([]string, bool) {
	name, env, ok := application.ParseSitePartID(partID)
	if !ok {
		return nil, false
	}
	if owner, err := c.pages.EnvironmentOwner(ctx, name, env); err != nil || (!actor.Admin && !strings.EqualFold(owner, actor.Email)) {
		return nil, false
	}
	key := partID + "@" + strconv.Itoa(release)
	c.mu.Lock()
	calls, held := c.held[key]
	c.mu.Unlock()
	if held {
		return calls, true
	}
	ctx, cancel := context.WithTimeout(ctx, siteReadTime)
	defer cancel()
	found, err := c.pages.LocateTree(ctx, sitesvc.Actor{Email: actor.Email, Admin: actor.Admin}, site.Ref{Site: name, Environment: env},
		textpatch.LocateQuery{Find: "/endpoints/", Limit: siteMatches, ContextBytes: siteContext}, sitepatch.Page{Release: release})
	if err != nil {
		return nil, false
	}
	var text strings.Builder
	for _, f := range found.Files {
		for _, m := range f.Matches {
			_, _ = text.WriteString(m.Context + "\n")
		}
	}
	calls = appdiagram.EndpointsIn(text.String())
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.held) >= sitesHeld {
		clear(c.held)
	}
	c.held[key] = calls
	return calls, true
}
