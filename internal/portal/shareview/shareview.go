// Package shareview serves what a shared link opens: the page of one asset
// (#3529), the page of a collection and of each item in it (#3530), and the
// content and pictures those pages load.
//
// Every route goes through one gate, Gate, which resolves the token and
// decides who may see it (#999). What a refusal and a fault look like is
// pkg/portal/shareguest's; the policy the pages carry is
// internal/portal/publicviewer's.
package shareview

import (
	"context"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/sharecache"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareaccess"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareguest"
)

// Deps are what the pages read. Assets and Shares are required.
type Deps struct {
	Assets      portaldomain.AssetStore
	Versions    portaldomain.VersionStore
	Collections portaldomain.CollectionStore
	Shares      portaldomain.ShareStore
	Objects     portaldomain.S3Client
	Bucket      string
	// Viewer is who is signed in on a request, nil for nobody.
	Viewer func(r *http.Request) *access.User
	// FormToken is the token a form of someone signed in by cookie carries, for
	// their id. nil makes none.
	FormToken func(userID string) string
	// Persona is the persona roles resolve to, "" for none.
	Persona func(roles []string) string
	// Admits reports whether the portal application would be served to someone
	// with these roles. nil answers no: a reader is then never sent there.
	Admits func(roles []string) bool
	// Guest writes the refusals and admits the holders of one-time links. nil
	// answers in plain text and admits none.
	Guest *shareguest.Service
	// Refs rewrites the resource references in an asset's text for serving.
	Refs func(r *http.Request, assetID, contentType string, data []byte) []byte
	// EmbedHosts are the hosts an asset may frame and play from (#2069).
	EmbedHosts func(r *http.Request) []string
	// BaseURL is the deployment's public address, "" for the request's own.
	BaseURL string
}

// Pages serves the shared links.
type Pages struct{ Deps }

// New returns the pages over d.
func New(d Deps) *Pages { return &Pages{d} }

// pathToken and pathAsset are the path parameters of the routes.
const (
	pathToken = "token"
	pathAsset = "assetId"
)

// Register mounts the routes. page and content are the rate limits of a page
// and of a file's bytes; each stands outside the gate, so that a flood is
// shed before it costs a lookup.
func (p *Pages) Register(mux *http.ServeMux, page, content func(http.Handler) http.Handler) {
	for _, route := range []struct {
		pattern string
		limit   func(http.Handler) http.Handler
		serve   http.HandlerFunc
	}{
		{"GET /portal/view/{token}", page, p.shared},
		{"GET /portal/view/{token}/content", content, p.assetContent},
		{"GET /portal/view/{token}/thumbnail", page, p.assetThumbnail},
		{"GET /portal/view/{token}/collection-thumbnail", page, p.collectionThumbnail},
		{"GET /portal/view/{token}/items/{assetId}/view", page, p.item},
		{"GET /portal/view/{token}/items/{assetId}/content", content, p.itemContent},
		{"GET /portal/view/{token}/items/{assetId}/thumbnail", page, p.itemThumbnail},
	} {
		mux.Handle(route.pattern, route.limit(p.gate(route.serve)))
	}
	if p.Guest == nil {
		return
	}
	// Outside the gate: their whole audience is people it refuses (#1001).
	mux.Handle("POST /portal/view/{token}/request-link", page(http.HandlerFunc(p.Guest.HandleRequestLink)))
	mux.Handle("GET /portal/view/{token}/guest", page(http.HandlerFunc(p.Guest.HandleClaim)))
	mux.Handle("POST /portal/view/{token}/ask", page(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.Guest.HandleAsk(w, r, func(r *http.Request) *shareguest.Person { return p.person(p.viewer(r)) })
	})))
}

// admitted is the gate's verdict for a request it let through: the share the
// token names, who is signed in, and whether the caller came with a one-time
// link (#1001). A guest is never a viewer.
type admitted struct {
	share  *portaldomain.Share
	viewer *access.User
	guest  bool
}

type admittedKey struct{}

// from returns the gate's verdict. A handler reached without the gate gets an
// empty share, which matches no asset and no collection.
func from(r *http.Request) admitted {
	if a, ok := r.Context().Value(admittedKey{}).(admitted); ok {
		return a
	}
	return admitted{share: &portaldomain.Share{}}
}

func (p *Pages) viewer(r *http.Request) *access.User {
	if p.Viewer == nil {
		return nil
	}
	return p.Viewer(r)
}

// gate resolves the token, refuses a share that ended or that the caller may
// not see, and passes the verdict on through the request's context. It also
// owns how the answer is cached (internal/portal/sharecache): either decision
// made in a handler would leave a route open by omission.
//
// Whether the share is still there is decided first, so that turning one off
// refuses its guests at once, without waiting for their cookies to end.
func (p *Pages) gate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		share, err := p.Shares.GetByToken(r.Context(), r.PathValue(pathToken))
		if err != nil || share == nil {
			p.Guest.Unknown(w, r)
			return
		}
		sharecache.Apply(w, share.AccessMode)
		viewer := p.viewer(r)
		if msg := shareaccess.Availability(share.Revoked, share.ExpiresAt, time.Now()); msg != "" {
			p.deny(w, r, http.StatusGone, msg, admitted{share: share, viewer: viewer})
			return
		}
		msg, ok := p.authorize(share, viewer)
		guest := !ok && viewer == nil && p.Guest.Admit(r, share.ID) != nil
		if !ok && !guest {
			p.deny(w, r, http.StatusForbidden, msg, admitted{share: share, viewer: viewer})
			return
		}
		ctx := context.WithValue(r.Context(), admittedKey{}, admitted{share: share, viewer: viewer, guest: guest})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (p *Pages) authorize(share *portaldomain.Share, viewer *access.User) (refusal string, ok bool) {
	target := shareaccess.Share{
		Mode: share.AccessMode, RecipientUserID: share.SharedWithUserID, RecipientEmail: share.SharedWithEmail,
		RecipientPersona: share.SharedWithPersona, CreatorEmail: share.CreatedBy,
	}
	if share.Origin == portaldomain.OriginEditor {
		target.CreatorEmail = "" // an editor's own access decides what they open (#2940)
	}
	if viewer == nil {
		return shareaccess.Authorize(target, nil)
	}
	caller := &shareaccess.Viewer{UserID: viewer.UserID, Email: viewer.Email}
	if p.Persona != nil {
		caller.Persona = p.Persona(viewer.Roles)
	}
	return shareaccess.Authorize(target, caller)
}

// deny writes a refusal. It is never stored: a cached one, keyed on the
// address, would answer the person the share was made for.
func (p *Pages) deny(w http.ResponseWriter, r *http.Request, status int, message string, of admitted) {
	sharecache.Refuse(w)
	if p.Guest == nil {
		http.Error(w, message, status)
		return
	}
	p.Guest.Deny(w, r, shareguest.Denial{Status: status, Message: message, Share: shareguest.InfoOf(of.share, time.Now()), Viewer: p.person(of.viewer)})
}

// person is a viewer as the refusals read them.
func (p *Pages) person(viewer *access.User) *shareguest.Person {
	if viewer == nil {
		return nil
	}
	who := &shareguest.Person{UserID: viewer.UserID, Email: viewer.Email, Roles: viewer.Roles, Stated: viewer.UnverifiedEmail}
	// An answer goes to their address, so it has to be known to be theirs.
	who.MayAsk = p.admits(viewer) && viewer.Email != "" && viewer.UnverifiedEmail == ""
	if viewer.FromCookie && p.FormToken != nil {
		who.FormToken = p.FormToken(viewer.UserID)
	}
	return who
}

// admits reports whether this person would be served the portal: a share
// admits on its own terms and says nothing about that.
func (p *Pages) admits(viewer *access.User) bool {
	return viewer != nil && p.Admits != nil && p.Admits(viewer.Roles)
}
