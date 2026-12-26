// Package guestwire assembles what serves people without an account: the pages
// of a shared link that does not open for them (#1001, #3531), the one-time
// links they ask for, and the page that stops their emails (#2906, #3533).
package guestwire

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpserver/outsidebrand"
	"github.com/txn2/mcp-data-platform/internal/httpserver/personashare"
	"github.com/txn2/mcp-data-platform/internal/httpserver/unsubhttp"
	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/accessreq"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareguest"
)

// unsubscribeKeyLabel domain-separates the unsubscribe-token MAC key from the
// browser-session signing key it is derived from.
const unsubscribeKeyLabel = "notification-unsubscribe-v1"

// unsubscribePath is the page linked from notification emails. It lives
// outside the portal handler's mounts: it must work for people with no
// account and no session.
const unsubscribePath = "/portal/notifications/unsubscribe"

// SigningKey returns the decoded browser-session signing key, or nil when
// browser sessions are unconfigured or the key does not decode. It is the
// master secret the guest-session and unsubscribe-token keys are derived
// from; without it both features degrade away.
func SigningKey(p *platform.Platform) []byte {
	if p == nil {
		return nil
	}
	bs := p.Config().Auth.BrowserSession
	if !bs.Enabled || bs.SigningKey == "" {
		return nil
	}
	key, err := base64.StdEncoding.DecodeString(bs.SigningKey)
	if err != nil {
		return nil
	}
	return key
}

// Deps are what the pages of a shared link need beside the platform.
type Deps struct {
	// Name is the deployment's name.
	Name   string
	Notify *notifydelivery.Handle
	// Shares, Assets and Collections resolve a link and name what it shares.
	Shares      ShareReader
	Assets      AssetReader
	Collections CollectionReader
	DB          *sql.DB
	// External reports an address whose person signs in, who is sent no link.
	External func(ctx context.Context, email string) bool
	// Requests asks for access as the portal does; zero offers no asking.
	Requests accessreq.Deps
}

// ShareReader is the one share-store call a link is resolved by.
type ShareReader interface {
	GetByToken(ctx context.Context, token string) (*portaldomain.Share, error)
}

// AssetReader reads an asset's name.
type AssetReader interface {
	Get(ctx context.Context, id string) (*portaldomain.Asset, error)
}

// CollectionReader reads a collection's name.
type CollectionReader interface {
	Get(ctx context.Context, id string) (*portaldomain.Collection, error)
}

// Service assembles the pages. They are always there once the portal is
// mounted; the one-time links additionally need the database, a way to send
// email, the signing key and a public base URL.
func Service(p *platform.Platform, d Deps) *shareguest.Service {
	cfg := shareguest.Config{
		Resolve:       resolver(d.Shares),
		SessionKey:    SigningKey(p),
		BaseURL:       p.Config().Portal.PublicBaseURL,
		SecureCookie:  p.Config().Auth.BrowserSession.IsSecure(),
		Site:          outsidebrand.Of(p, d.Name),
		AccountHolder: d.External,
		NameOf:        Names(p),
	}
	if d.DB != nil {
		cfg.Links = shareguest.NewPostgresLinkStore(d.DB)
	}
	if d.Requests.Store != nil {
		cfg.Requests = asking{d.Requests}
	}
	if d.Notify != nil {
		cfg.SendLink = d.mailer(cfg.NameOf, UnsubscribeURL(p))
	}
	svc := shareguest.New(cfg)
	if svc.LinksAvailable() {
		slog.Info("Portal share guest links enabled (one-time email links)")
	}
	return svc
}

// Names returns the name of a person in the directory by their address, ""
// for one without a name or a deployment without a directory.
func Names(p *platform.Platform) func(ctx context.Context, email string) string {
	directory, ok := p.UserStore().(interface {
		Names(ctx context.Context, emails []string) (map[string]string, error)
	})
	if !ok {
		return func(context.Context, string) string { return "" }
	}
	return func(ctx context.Context, email string) string {
		names, err := directory.Names(ctx, []string{email})
		if err != nil {
			return ""
		}
		for _, name := range names {
			return name
		}
		return ""
	}
}

// resolver reads a share as the pages see it.
func resolver(shares ShareReader) shareguest.Resolver {
	return func(ctx context.Context, token string) (shareguest.ShareInfo, bool) {
		share, err := shares.GetByToken(ctx, token)
		if err != nil || share == nil {
			return shareguest.ShareInfo{}, false
		}
		return shareguest.InfoOf(share, time.Now()), true
	}
}

// mailer sends a one-time link in an email that names what it opens. Only the
// address the item was shared with reads it.
func (d Deps) mailer(nameOf func(ctx context.Context, email string) string, stop func(email, category string) string) shareguest.LinkMailer {
	return func(ctx context.Context, l shareguest.GuestLink) error {
		kind, item := d.item(ctx, l.Share)
		mail := notifyrender.GuestLink{
			To: l.Share.RecipientEmail, URL: l.URL, SharedBy: nameOf(ctx, l.Share.SharedBy), SharedByEmail: l.Share.SharedBy,
			Kind: kind, Item: item, Until: l.Until, Again: l.Again,
		}
		if stop != nil {
			mail.StopURL = stop(l.Share.RecipientEmail, "")
		}
		// Not waited for: how long the answer takes would tell whoever holds the
		// link whether the address is one that is sent no link. A failure is in
		// the log.
		go func() {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendTimeout)
			defer cancel()
			_ = d.Notify.SendGuestLink(ctx, mail)
		}()
		return nil
	}
}

// sendTimeout bounds the sending of one link.
const sendTimeout = time.Minute

// item is what a share shares: its kind in a word, and its name.
func (d Deps) item(ctx context.Context, s shareguest.ShareInfo) (kind, name string) {
	if s.CollectionID != "" {
		if d.Collections != nil {
			if c, err := d.Collections.Get(ctx, s.CollectionID); err == nil && c != nil {
				return "collection", c.Name
			}
		}
		return "collection", ""
	}
	if d.Assets != nil {
		if a, err := d.Assets.Get(ctx, s.AssetID); err == nil && a != nil {
			return "asset", a.Name
		}
	}
	return "asset", ""
}

// asking asks an item's owner for access through the portal's own requests.
type asking struct{ d accessreq.Deps }

// target is the item a share shares, as a request names it.
func target(s shareguest.ShareInfo) (kind, id string) {
	if s.CollectionID != "" {
		return portaldomain.TargetTypeCollection, s.CollectionID
	}
	return portaldomain.TargetTypeAsset, s.AssetID
}

// Pending is the request of who for what the share shares, if one waits.
func (a asking) Pending(ctx context.Context, share shareguest.ShareInfo, who *shareguest.Person) (shareguest.Asked, bool) {
	kind, id := target(share)
	req, err := a.d.Store.Pending(ctx, kind, id, who.UserID)
	if err != nil {
		return shareguest.Asked{}, false
	}
	return shareguest.Asked{At: req.CreatedAt, Owner: req.OwnerEmail}, true
}

// Ask sends the owner the request of who to open what the share shares.
func (a asking) Ask(ctx context.Context, share shareguest.ShareInfo, who *shareguest.Person, message string) error {
	kind, id := target(share)
	err := a.d.Ask(ctx, &access.User{UserID: who.UserID, Email: who.Email, Roles: who.Roles}, kind, id, message)
	switch {
	case errors.Is(err, accessreq.ErrTooMany):
		return shareguest.ErrAskedOften
	case errors.Is(err, accessreq.ErrHasAccess):
		return shareguest.ErrHasAccess
	case errors.Is(err, accessreq.ErrNotFound):
		return shareguest.ErrGone
	}
	return err
}

// UnsubscribeURL builds the link under an email that leads to the page where
// its emails are stopped, or nil when that page cannot be served (no signing
// key or no public base URL to absolutize the link with). The link names the
// email's category when it has one, so the page is about that one (#2906).
func UnsubscribeURL(p *platform.Platform) func(email, category string) string {
	master := SigningKey(p)
	if master == nil || p.Config().Portal.PublicBaseURL == "" {
		return nil
	}
	key := shareguest.DeriveKey(master, unsubscribeKeyLabel)
	base := p.Config().Portal.PublicBaseURL
	return func(email, category string) string {
		link := base + unsubscribePath + "?tok=" + unsubhttp.UnsubToken(key, email)
		if category != "" {
			link += "&c=" + url.QueryEscape(category)
		}
		return link
	}
}

// MountUnsubscribe registers that page when the notification substrate and
// the token key are both available. name is the deployment's.
func MountUnsubscribe(mux *http.ServeMux, p *platform.Platform, notify *notifydelivery.Handle, name string) {
	master := SigningKey(p)
	if notify.Choices() == nil || master == nil {
		return
	}
	handler := &unsubhttp.UnsubscribeHandler{
		Choices: notify.Choices(),
		Key:     shareguest.DeriveKey(master, unsubscribeKeyLabel),
		Site:    outsidebrand.Of(p, name),
		Daily:   Daily(p),
	}
	if users := p.UserStore(); users != nil {
		handler.HasAccount = personashare.HasAccount(users)
	}
	mux.Handle("GET "+unsubscribePath, handler)
	// RFC 8058 one-click: mail providers POST to the same URL the header
	// names, so the opt-out records without any page interaction.
	mux.Handle("POST "+unsubscribePath, handler)
	slog.Info("Notification unsubscribe endpoint enabled", "path", unsubscribePath)
}

// Daily is when the deployment sends the one email a day.
func Daily(p *platform.Platform) notification.DailyAt {
	c := p.Config()
	return c.Notifications.Daily(c.Portal.Timezone)
}
