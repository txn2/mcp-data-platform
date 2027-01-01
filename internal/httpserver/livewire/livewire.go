// Package livewire mounts the live updates of open portal pages (#3601) and the
// alerts of the desktop app that follow from them (#3752).
package livewire

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpserver/notifyhttp"
	"github.com/txn2/mcp-data-platform/internal/live"
	"github.com/txn2/mcp-data-platform/internal/notification/desktopalerts"
	"github.com/txn2/mcp-data-platform/internal/platform/notifydelivery"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/conversations"
	"github.com/txn2/mcp-data-platform/internal/portal/threadreach"
	"github.com/txn2/mcp-data-platform/pkg/browsersession"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// Build returns the hub of this replica, nil without a database.
func Build(p *platform.Platform) *live.Hub {
	if p == nil || p.DB() == nil {
		return nil
	}
	return live.New(p.DB(), p.Config().Database.DSN)
}

// Deps is what the portal already has.
type Deps struct {
	Wrap   func(http.Handler) http.Handler
	Notify *notifydelivery.Handle
	Reach  *threadreach.Reach
	// Device is the name of the computer a request of the desktop app comes from,
	// "" for any other request. Nil when the app's sessions carry no name.
	Device func(*http.Request) string
	// Chat reports whether the caller on ctx may know that a chat changed (#3602).
	Chat func(ctx context.Context, chat string) (bool, error)
}

// Mount serves the stream and the desktop alerts.
func Mount(mux *http.ServeMux, p *platform.Platform, hub *live.Hub, d Deps) {
	if hub == nil || d.Notify == nil || d.Reach == nil {
		return
	}
	serve(mux, source{db: p.DB(), sessions: p.BrowserSessionAuth(), portal: p.Config().Portal.PublicBaseURL}, hub, d)
}

// source is what Mount takes from the platform.
type source struct {
	db       *sql.DB
	sessions *browsersession.Authenticator
	portal   string
}

func serve(mux *http.ServeMux, from source, hub *live.Hub, d Deps) {
	db := from.db
	alerts := &desktopalerts.Alerts{
		Store: desktopalerts.Store{DB: db},
		Inbox: func(ctx context.Context, person string, id int64) (*notification.Notification, bool, error) {
			one, err := notifyhttp.One(ctx, db, person, id)
			if err != nil || one == nil {
				return nil, false, err
			}
			return &one.Notification, one.Unread, nil
		},
		MayTell: d.Notify.MayTell, Names: notifydelivery.Directory(db).People,
		Portal: from.portal, Now: time.Now,
	}
	talk := &conversations.API{DB: db, Reach: d.Reach}
	hub.Judged(live.Judge{
		Discussion: talk.MayHear, Chat: d.Chat,
		Note: func(ctx context.Context, person string, id int64, alert bool) (shown, alerted bool, err error) {
			if alert {
				a, shown, err := alerts.Of(ctx, person, id)
				return shown, a != nil, err
			}
			one, err := notifyhttp.One(ctx, db, person, id)
			return one != nil && one.Unread, false, err
		},
		Since: func(ctx context.Context, person string, away time.Duration, most int) ([]int64, error) {
			return notifyhttp.Since(ctx, db, person, away, most)
		},
	})
	(&live.API{Hub: hub, Wrap: d.Wrap, Who: caller(from.sessions, d.Device)}).Mount(mux)
	(&desktopalerts.API{Alerts: alerts, Test: tester(hub), UserEmail: address}).Mount(mux, d.Wrap)
}

// tester sends a test alert by the hub.
func tester(hub *live.Hub) func(context.Context, string) ([]string, error) {
	return func(ctx context.Context, person string) ([]string, error) {
		to, err := hub.TestAlert(ctx, person)
		switch {
		case errors.Is(err, live.ErrTesting):
			return nil, desktopalerts.ErrBusy
		case errors.Is(err, live.ErrNotHeard):
			return nil, desktopalerts.ErrNotReady
		}
		return to, err
	}
}

// SignOut is the sign-out, which ends the streams of the session on every replica.
func SignOut(hub *live.Hub, p *platform.Platform, next http.HandlerFunc) http.HandlerFunc {
	return hub.OnSignOut(next, p.BrowserSessionAuth().OpenSession)
}

// address is the caller's, "" for one without.
func address(r *http.Request) string {
	if u := access.GetUser(r.Context()); u != nil {
		return u.Email
	}
	return ""
}

// caller reads who opens a stream. Somebody without an address has no Inbox, and
// must not be taken for one whose address their id happens to be.
func caller(sessions *browsersession.Authenticator, device func(*http.Request) string) func(*http.Request) live.Caller {
	return func(r *http.Request) live.Caller {
		u := access.GetUser(r.Context())
		if u == nil {
			return live.Caller{}
		}
		c := live.Caller{Person: cmp.Or(notification.NormalizeAddress(u.Email), "id:"+u.UserID), Computer: computer(device, r)}
		c.Session, c.Ends = sessions.OpenSession(r)
		return c
	}
}

// computer is what the reader's computer is called: by the name it signed in with,
// or by what its app says of itself.
func computer(device func(*http.Request) string, r *http.Request) string {
	if device != nil {
		if name := device(r); name != "" {
			return name
		}
	}
	agent := r.UserAgent()
	switch {
	case strings.Contains(agent, "Macintosh"):
		return "a Mac"
	case strings.Contains(agent, "Windows"):
		return "a Windows computer"
	case strings.Contains(agent, "Linux"):
		return "a Linux computer"
	}
	return "a computer"
}
